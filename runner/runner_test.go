package runner

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestProtocolStripsControlLines(t *testing.T) {
	p := newProtocol("__nonce__")
	var visible []byte
	var events []map[string]any
	for _, b := range []byte("warning\n__nonce__{\"group\":234,\"distribution\":\"Ubuntu\"}\nreal") {
		v, e := p.push([]byte{b})
		visible = append(visible, v...)
		events = append(events, e...)
	}
	visible = append(visible, p.flush()...)
	if string(visible) != "warning\nreal" {
		t.Fatalf("visible = %q", visible)
	}
	if len(events) != 1 || events[0]["group"] != float64(234) {
		t.Fatalf("events = %v", events)
	}
}

func TestNormalizeWSL(t *testing.T) {
	project, distro, err := NormalizeWSL(`\\wsl.localhost\Ubuntu\home\me\app`, "")
	if err != nil || project != "/home/me/app" || distro != "Ubuntu" {
		t.Fatalf("got %q %q %v", project, distro, err)
	}
	project, distro, err = NormalizeWSL(`\\wsl$\Debian\srv`, "debian")
	if err != nil || project != "/srv" || distro != "Debian" {
		t.Fatalf("got %q %q %v", project, distro, err)
	}
	if _, _, err := NormalizeWSL(`\\wsl$\Debian\srv`, "Ubuntu"); err == nil {
		t.Fatal("mismatched distribution must fail")
	}
	if _, _, err := NormalizeWSL(`C:\work`, ""); err == nil {
		t.Fatal("windows path must fail")
	}
}

func TestWSLPlanKeepsCodeOutOfArguments(t *testing.T) {
	s := DefaultSettings()
	s.Target = "wsl"
	s.Project = "/home/a & b"
	s.WslDistribution = "Ubuntu"
	code := `dump("' & $x");`
	p, err := buildPlan(s, code, "code", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p.args {
		if strings.Contains(a, `dump("'`) {
			t.Fatalf("code leaked into arguments: %q", a)
		}
	}
	if p.payload["code"] != code || p.cwd != "" || p.marker == "" {
		t.Fatalf("unexpected plan: %+v", p)
	}
}

func TestDockerExecArguments(t *testing.T) {
	d := &dockerConn{host: "local", context: "default", container: strings.Repeat("a", 64),
		php: "/usr/bin/php", user: "sail", runID: "token"}
	a := d.execArgs("echo 'code';", "/var/www/my app", true)
	joined := strings.Join(a, "\x00")
	if !strings.Contains(joined, "/var/www/my app") || strings.Contains(joined, "\x00-t\x00") {
		t.Fatalf("args = %q", a)
	}
	if a[len(a)-1] != "echo 'code';" || !strings.Contains(joined, "PHP_WORKBENCH_RUN_ID=token") {
		t.Fatalf("args = %q", a)
	}
}

func TestTrustIsBoundToTarget(t *testing.T) {
	s := DefaultSettings()
	s.Target = "docker"
	s.DockerContainer = "app"
	s.DockerContext = "desktop-linux"
	s.Project = "/var/www/html"
	s.TrustProject = true
	n, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	if !n.EffectiveTrust() {
		t.Fatal("trust must be effective")
	}
	n.DockerContainer = "other"
	if n.EffectiveTrust() {
		t.Fatal("trust must not follow another container")
	}
}

func TestDecodeUTF16(t *testing.T) {
	utf16le := []byte{0xFF, 0xFE, 'O', 0, 'K', 0, 0x42, 0x30} // BOM + "OKあ"
	if got := string(decode(utf16le)); got != "OKあ" {
		t.Fatalf("decode = %q", got)
	}
	if got := string(decode([]byte("日本語"))); got != "日本語" {
		t.Fatalf("decode = %q", got)
	}
}

// ---- 実際の PHP を使うテスト ----

type collected struct {
	mu             sync.Mutex
	stdout, stderr bytes.Buffer
}

func (c *collected) output() Output {
	return Output{
		Stdout: func(b []byte) { c.mu.Lock(); c.stdout.Write(b); c.mu.Unlock() },
		Stderr: func(b []byte) { c.mu.Lock(); c.stderr.Write(b); c.mu.Unlock() },
	}
}

func phpBinary(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("PHP_BINARY"); p != "" {
		return p
	}
	if p, err := exec.LookPath("php"); err == nil {
		return p
	}
	t.Skip("PHP が見つからないためスキップ（PHP_BINARY で指定できます）")
	return ""
}

func localSettings(t *testing.T) Settings {
	s := DefaultSettings()
	s.PhpPath = phpBinary(t)
	s.Project = t.TempDir()
	s.Timeout = 10
	n, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func run(t *testing.T, s Settings, code, mode string, ctl *Control) (Result, *collected) {
	t.Helper()
	c := &collected{}
	res, err := Execute(s, code, mode, c.output(), ctl)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return res, c
}

func TestLocalExecution(t *testing.T) {
	s := localSettings(t)

	res, c := run(t, s, `echo "日本語"; return ["ok"=>true];`, "code", nil)
	if res.ExitCode != 0 || !strings.Contains(c.stdout.String(), "日本語") || !strings.Contains(c.stdout.String(), "bool(true)") {
		t.Fatalf("exit=%d reason=%q stdout=%q stderr=%q", res.ExitCode, res.Reason, c.stdout.String(), c.stderr.String())
	}
	if res.Runtime != "php" {
		t.Fatalf("runtime = %q", res.Runtime)
	}

	_, c = run(t, s, `array_sum([1,2,3]);`, "expression", nil)
	if !strings.Contains(c.stdout.String(), "int(6)") {
		t.Fatalf("expression stdout = %q", c.stdout.String())
	}

	_, c = run(t, s, `echo "before"; trigger_error("warning",E_USER_WARNING);`, "code", nil)
	if c.stdout.String() != "before" || !strings.Contains(c.stderr.String(), "warning") {
		t.Fatalf("stdout=%q stderr=%q", c.stdout.String(), c.stderr.String())
	}

	res, c = run(t, s, `$bad = ;`, "code", nil)
	if res.ExitCode == 0 || !strings.Contains(c.stderr.String(), "Parse error") {
		t.Fatalf("exit=%d stderr=%q", res.ExitCode, c.stderr.String())
	}

	// 入力コードはコマンドライン引数ではなく標準入力で渡る
	_, c = run(t, s, `echo count($argv ?? []), "|", getcwd() === `+strconv.Quote(s.Project)+` ? "cwd-ok" : getcwd();`, "code", nil)
	if !strings.Contains(c.stdout.String(), "cwd-ok") {
		t.Fatalf("stdout=%q stderr=%q", c.stdout.String(), c.stderr.String())
	}
}

func TestLocalTimeoutStopAndOutputLimit(t *testing.T) {
	s := localSettings(t)

	short := s
	short.Timeout = 1
	res, _ := run(t, short, `sleep(15);`, "code", nil)
	if res.Reason != ReasonTimeout || res.Duration > 6*time.Second {
		t.Fatalf("reason=%q duration=%v", res.Reason, res.Duration)
	}

	ctl := NewControl()
	go func() {
		time.Sleep(300 * time.Millisecond)
		if !StopActive() {
			ctl.Stop("not-active")
		}
	}()
	res, _ = run(t, s, `sleep(15);`, "code", ctl)
	if res.Reason != ReasonStopped || res.Duration > 6*time.Second {
		t.Fatalf("reason=%q duration=%v", res.Reason, res.Duration)
	}
	if StopActive() {
		t.Fatal("no run must be active after Execute returns")
	}

	res, c := run(t, s, `while(true){echo str_repeat('x',65536);}`, "code", nil)
	if res.Reason != ReasonOutputLimit || c.stdout.Len() > 1024*1024 {
		t.Fatalf("reason=%q stdout=%d", res.Reason, c.stdout.Len())
	}

	custom := s
	custom.OutputLimitMB = 2
	res, c = run(t, custom, `echo str_repeat('x',2*1024*1024);`, "code", nil)
	if res.ExitCode != 0 || res.Reason != "" || c.stdout.Len() != 2*1024*1024 {
		t.Fatalf("exit=%d reason=%q stdout=%d stderr=%q", res.ExitCode, res.Reason, c.stdout.Len(), c.stderr.String())
	}
	res, c = run(t, custom, `echo str_repeat('x',1024*1024);fwrite(STDERR,str_repeat('y',2*1024*1024));`, "code", nil)
	if res.Reason != ReasonOutputLimit || c.stdout.Len()+c.stderr.Len() > 2*1024*1024 {
		t.Fatalf("reason=%q total=%d", res.Reason, c.stdout.Len()+c.stderr.Len())
	}
	custom.OutputLimitMB = 0
	res, c = run(t, custom, `echo str_repeat('x',2*1024*1024);fwrite(STDERR,str_repeat('y',64));`, "code", nil)
	if res.ExitCode != 0 || res.Reason != "" || c.stdout.Len() != 2*1024*1024 || c.stderr.Len() != 64 {
		t.Fatalf("exit=%d reason=%q stdout=%d stderr=%d", res.ExitCode, res.Reason, c.stdout.Len(), c.stderr.Len())
	}
}

// 停止すると PHP が起動した子プロセスも終了する（Windows は Job Object、それ以外はプロセスグループ）
func TestLocalStopKillsChildProcesses(t *testing.T) {
	s := localSettings(t)
	s.Timeout = 2
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	code := `$p = proc_open([PHP_BINARY, '-r', 'sleep(60);'], [], $pipes);
file_put_contents(` + strconv.Quote(pidFile) + `, proc_get_status($p)['pid']);
sleep(60);`
	res, c := run(t, s, code, "code", nil)
	if res.Reason != ReasonTimeout {
		t.Fatalf("reason=%q stderr=%q", res.Reason, c.stderr.String())
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	deadline := time.Now().Add(3 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child process %d is still running", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Laravel を模したプロジェクトで、laravel-runner.php への受け渡しを確認する
func TestLocalLaravelRunnerWiring(t *testing.T) {
	s := localSettings(t)
	dir := s.Project
	writeFile(t, filepath.Join(dir, "bootstrap", "app.php"), "<?php\n")
	writeFile(t, filepath.Join(dir, "boot.php"), "<?php\n$bootValue = 'booted';\n")
	writeFile(t, filepath.Join(dir, "vendor", "autoload.php"), `<?php
namespace Laravel\Tinker\Console { class TinkerCommand {} }
namespace { function dump(...$v) { foreach ($v as $x) var_dump($x); } }
`)
	writeFile(t, filepath.Join(dir, "artisan"), `<?php
$code = null;
foreach ($_SERVER['argv'] as $a) { if (strncmp($a, '--execute=', 10) === 0) $code = substr($a, 10); }
echo "[fake-tinker trust=", getenv('PSYSH_TRUST_PROJECT') ?: '0', "]\n";
eval($code);
`)
	if ResolveRuntime(s) != "laravel" {
		t.Fatalf("runtime = %q", ResolveRuntime(s))
	}
	res, c := run(t, s, `echo "hello";`, "code", nil)
	if res.ExitCode != 0 || res.Runtime != "laravel" || !strings.Contains(c.stdout.String(), "[fake-tinker trust=0]") || !strings.Contains(c.stdout.String(), "hello") {
		t.Fatalf("exit=%d runtime=%q stdout=%q stderr=%q", res.ExitCode, res.Runtime, c.stdout.String(), c.stderr.String())
	}
	_, c = run(t, s, `1 + 2`, "expression", nil)
	if !strings.Contains(c.stdout.String(), "int(3)") {
		t.Fatalf("stdout=%q stderr=%q", c.stdout.String(), c.stderr.String())
	}
	withBoot := s
	withBoot.Bootstrap = "boot.php"
	_, c = run(t, withBoot, `echo $bootValue;`, "code", nil)
	if !strings.Contains(c.stdout.String(), "booted") {
		t.Fatalf("stdout=%q stderr=%q", c.stdout.String(), c.stderr.String())
	}
	trusted := s
	trusted.TrustProject = true
	trusted, err := trusted.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	_, c = run(t, trusted, `echo "x";`, "code", nil)
	if !strings.Contains(c.stdout.String(), "[fake-tinker trust=1]") {
		t.Fatalf("stdout=%q stderr=%q", c.stdout.String(), c.stderr.String())
	}
}

// ---- WSL・Docker（環境変数を指定した場合だけ実行） ----

// remoteStopChecks は停止後にリモートの PHP が残っていないことを確認する。
func remoteStopChecks(t *testing.T, s Settings) {
	short := s
	short.Timeout = 2
	pidFile := "/tmp/phpgo-test-" + newRandomID() + ".pid"
	res, c := run(t, short, `file_put_contents('`+pidFile+`', getmypid()); sleep(60);`, "code", nil)
	if res.Reason != ReasonTimeout || res.Duration > 10*time.Second {
		t.Fatalf("reason=%q duration=%v stderr=%q", res.Reason, res.Duration, c.stderr.String())
	}
	ctl := NewControl()
	pidFile2 := "/tmp/phpgo-test-" + newRandomID() + ".pid"
	go func() {
		time.Sleep(1500 * time.Millisecond)
		ctl.Stop(ReasonStopped)
	}()
	res, c = run(t, s, `file_put_contents('`+pidFile2+`', getmypid()); sleep(60);`, "code", ctl)
	if res.Reason != ReasonStopped || res.Duration > 10*time.Second {
		t.Fatalf("reason=%q duration=%v stderr=%q", res.Reason, res.Duration, c.stderr.String())
	}
	time.Sleep(time.Second)
	check := `foreach ([` + strconv.Quote(pidFile) + `, ` + strconv.Quote(pidFile2) + `] as $f) {
  $pid = (int) @file_get_contents($f); @unlink($f);
  echo $pid > 0 && file_exists("/proc/$pid") ? "alive " : "dead ";
}`
	_, c = run(t, s, check, "code", nil)
	if strings.TrimSpace(c.stdout.String()) != "dead dead" {
		t.Fatalf("remote processes after stop: %q stderr=%q", c.stdout.String(), c.stderr.String())
	}
}

func TestWSLExecution(t *testing.T) {
	distro := os.Getenv("PHPGO_TEST_WSL_DISTRO")
	if distro == "" {
		t.Skip("PHPGO_TEST_WSL_DISTRO を指定すると実行します")
	}
	s := DefaultSettings()
	s.Target = "wsl"
	s.WslDistribution = distro
	s.Project = "/tmp"
	s.Timeout = 20
	s, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	res, c := run(t, s, `echo "日本語", PHP_EOL; return getcwd();`, "code", nil)
	if res.ExitCode != 0 || res.Runtime != "php" || !strings.Contains(c.stdout.String(), "日本語") || !strings.Contains(c.stdout.String(), `string(4) "/tmp"`) {
		t.Fatalf("exit=%d runtime=%q stdout=%q stderr=%q", res.ExitCode, res.Runtime, c.stdout.String(), c.stderr.String())
	}
	if strings.Contains(c.stderr.String(), "__PHP_WORKBENCH_") {
		t.Fatalf("protocol leaked: %q", c.stderr.String())
	}
	missing := s
	missing.Project = "/no/such/dir/phpgo"
	res, c = run(t, missing, `echo 1;`, "code", nil)
	if res.ExitCode == 0 || c.stderr.Len() == 0 {
		t.Fatalf("exit=%d stderr=%q", res.ExitCode, c.stderr.String())
	}
	remoteStopChecks(t, s)
}

func TestDockerExecution(t *testing.T) {
	container := os.Getenv("PHPGO_TEST_DOCKER_CONTAINER")
	if container == "" {
		t.Skip("PHPGO_TEST_DOCKER_CONTAINER を指定すると実行します")
	}
	s := DefaultSettings()
	s.Target = "docker"
	s.DockerContainer = container
	if host := os.Getenv("PHPGO_TEST_DOCKER_HOST"); host != "" {
		s.DockerHost = host
		s.WslDistribution = os.Getenv("PHPGO_TEST_WSL_DISTRO")
	}
	s.Project = "/tmp"
	s.Timeout = 20
	s, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	res, c := run(t, s, `echo "日本語", PHP_EOL; return getcwd();`, "code", nil)
	if res.ExitCode != 0 || res.Runtime != "php" || !strings.Contains(c.stdout.String(), "日本語") || !strings.Contains(c.stdout.String(), `string(4) "/tmp"`) {
		t.Fatalf("exit=%d runtime=%q stdout=%q stderr=%q", res.ExitCode, res.Runtime, c.stdout.String(), c.stderr.String())
	}
	if strings.Contains(c.stderr.String(), "__PHP_WORKBENCH_") {
		t.Fatalf("protocol leaked: %q", c.stderr.String())
	}
	// 2回目はキャッシュした接続を使う
	res, c = run(t, s, `echo 1 + 1;`, "code", nil)
	if res.ExitCode != 0 || c.stdout.String() != "2" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", res.ExitCode, c.stdout.String(), c.stderr.String())
	}
	containers, ctx, err := ListContainers(s)
	if err != nil || ctx == "" || len(containers) == 0 {
		t.Fatalf("containers=%v ctx=%q err=%v", containers, ctx, err)
	}
	remoteStopChecks(t, s)
}
