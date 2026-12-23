package runner

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// dockerConn は接続を確定した Docker コンテナ。
type dockerConn struct {
	host       string
	distro     string
	context    string
	container  string // 64桁のコンテナID（inspect後）
	php        string
	user       string
	runID      string
	workingDir string
}

type dockerCacheKey struct {
	host, distro, context, container string
}

type dockerCached struct {
	distro, context, container, workingDir string
}

var (
	dockerCacheMu sync.Mutex
	dockerCache   = map[dockerCacheKey]dockerCached{}
)

func dockerKey(s Settings) dockerCacheKey {
	k := dockerCacheKey{host: s.DockerHost, context: s.DockerContext, container: s.DockerContainer}
	if s.DockerHost == "wsl" {
		k.distro = s.WslDistribution
	}
	return k
}

// invalidateDocker は接続先のキャッシュを破棄する。
func invalidateDocker(s Settings) {
	dockerCacheMu.Lock()
	defer dockerCacheMu.Unlock()
	delete(dockerCache, dockerKey(s))
}

func (d *dockerConn) sameTarget(o *dockerConn) bool {
	return o != nil && d.host == o.host && d.distro == o.distro && d.context == o.context && d.container == o.container
}

// dockerExecutable は Windows では Docker Desktop の標準の場所を優先する。
func dockerExecutable() string {
	if runtime.GOOS == "windows" {
		fallback := `C:\Program Files\Docker\Docker\resources\bin\docker.exe`
		if isFile(fallback) {
			return fallback
		}
	}
	return "docker"
}

func (d *dockerConn) command(args ...string) *exec.Cmd {
	var full []string
	executable := dockerExecutable()
	if d.host == "wsl" {
		executable = "wsl.exe"
		full = append(full, "--distribution", d.distro, "--exec", "docker")
	}
	if d.context != "" {
		full = append(full, "--context", d.context)
	}
	full = append(full, args...)
	return exec.Command(executable, full...)
}

func (d *dockerConn) query(args ...string) (string, error) {
	return capture(d.command(args...))
}

// execArgs は docker exec でテンプレートを実行する引数を返す。
// ユーザーのコードは引数に含めず、標準入力で渡す。
func (d *dockerConn) execArgs(source, project string, run bool) []string {
	args := []string{"exec", "-i"}
	if d.user != "" {
		args = append(args, "--user", d.user)
	}
	if project != "" {
		args = append(args, "--workdir", project)
	}
	if run {
		args = append(args, "--env", "PHP_WORKBENCH_RUN_ID="+d.runID)
	}
	args = append(args, d.container, d.php)
	return append(args, phpArgs(source)...)
}

// cancel はコンテナ内のこの実行の PHP プロセス（と子プロセス）だけを停止する。
// docker-stop.php は PHP_WORKBENCH_RUN_ID が一致するプロセスだけを対象にする。
func (d *dockerConn) cancel(pid int) {
	conn := *d
	go func() {
		args := conn.execArgs(dockerStopSource, "", false)
		args = append(args, strconv.Itoa(pid), conn.runID)
		_, _ = capture(conn.command(args...))
	}()
}

var containerIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// connectDocker は接続先を確定する。inspect が true ならコンテナが起動中か確認し、
// コンテナIDと WorkingDir を取得する。useCache が true なら確定済みの結果を再利用する。
func connectDocker(s Settings, inspect, useCache bool) (*dockerConn, bool, error) {
	if !oneOf(s.DockerHost, "local", "wsl") {
		return nil, false, errors.New("Dockerの接続方法が不正です。")
	}
	for _, value := range []string{s.DockerContext, s.DockerContainer, s.DockerPhpPath, s.DockerUser, s.WslDistribution} {
		if invalidArg(value) {
			return nil, false, errors.New("Docker接続設定に不正な文字が含まれています。")
		}
	}
	php := strings.TrimSpace(s.DockerPhpPath)
	if php == "" {
		php = "php"
	}
	if inspect && s.DockerContainer == "" {
		return nil, false, errors.New("起動中のPHPコンテナを指定してください（:containers で一覧を表示できます）。")
	}
	key := dockerKey(s)
	if inspect && useCache {
		dockerCacheMu.Lock()
		cached, ok := dockerCache[key]
		dockerCacheMu.Unlock()
		if ok {
			return &dockerConn{
				host: s.DockerHost, distro: cached.distro, context: cached.context,
				container: cached.container, php: php, user: s.DockerUser,
				runID: newRandomID(), workingDir: cached.workingDir,
			}, true, nil
		}
	}
	conn := &dockerConn{
		host: s.DockerHost, distro: s.WslDistribution, context: s.DockerContext,
		container: s.DockerContainer, php: php, user: s.DockerUser,
		runID: newRandomID(), workingDir: "/",
	}
	if conn.host == "wsl" && conn.distro == "" {
		distro, err := capture(exec.Command("wsl.exe", "--exec", "sh", "-c", `printf '%s' "$WSL_DISTRO_NAME"`))
		if err != nil {
			return nil, false, err
		}
		if distro == "" {
			return nil, false, errors.New("WSLディストリビューションを指定してください。")
		}
		conn.distro = distro
	}
	if conn.context == "" {
		ctx, err := conn.query("context", "show")
		if err != nil {
			return nil, false, err
		}
		conn.context = ctx
	}
	if conn.context == "" || invalidArg(conn.context) {
		return nil, false, errors.New("Docker contextを確認できません。")
	}
	if inspect {
		out, err := conn.query("inspect", "--type", "container", "--format",
			`{"id":{{json .Id}},"running":{{json .State.Running}},"workingDir":{{json .Config.WorkingDir}}}`,
			conn.container)
		if err != nil {
			return nil, false, err
		}
		var info struct {
			ID         string `json:"id"`
			Running    bool   `json:"running"`
			WorkingDir string `json:"workingDir"`
		}
		if err := json.Unmarshal([]byte(out), &info); err != nil {
			return nil, false, fmt.Errorf("コンテナ情報を読み取れません: %v", err)
		}
		if !info.Running {
			return nil, false, errors.New("指定したコンテナが起動していません。")
		}
		if !containerIDPattern.MatchString(info.ID) {
			return nil, false, errors.New("コンテナIDを確認できません。")
		}
		conn.container = info.ID
		if strings.HasPrefix(info.WorkingDir, "/") {
			conn.workingDir = info.WorkingDir
		}
		dockerCacheMu.Lock()
		dockerCache[key] = dockerCached{distro: conn.distro, context: conn.context, container: conn.container, workingDir: conn.workingDir}
		dockerCacheMu.Unlock()
	}
	return conn, false, nil
}

// Container は docker ps の1行。
type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
}

// ListContainers は起動中のコンテナと、確定した Docker context を返す。
func ListContainers(s Settings) ([]Container, string, error) {
	conn, _, err := connectDocker(s, false, false)
	if err != nil {
		return nil, "", err
	}
	out, err := conn.query("ps", "--format", `{"id":{{json .ID}},"name":{{json .Names}},"image":{{json .Image}}}`)
	if err != nil {
		return nil, conn.context, err
	}
	var containers []Container
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var c Container
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, conn.context, err
		}
		containers = append(containers, c)
	}
	return containers, conn.context, nil
}

// limitedBuffer は先頭の max バイトだけを保持する。
type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

// capture は補助コマンドを12秒の上限付きで実行し、標準出力を返す。
func capture(cmd *exec.Cmd) (string, error) {
	stdout := &limitedBuffer{max: 1024 * 1024}
	stderr := &limitedBuffer{max: 1024 * 1024}
	cmd.Stdin = nil
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("Dockerを起動できません: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		out := strings.TrimSpace(string(decode(stdout.buf.Bytes())))
		errText := strings.TrimSpace(string(decode(stderr.buf.Bytes())))
		if err != nil {
			if errText == "" {
				errText = out
			}
			if errText == "" {
				errText = err.Error()
			}
			return "", fmt.Errorf("Docker: %s", errText)
		}
		return out, nil
	case <-time.After(12 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		return "", errors.New("Dockerからの応答がありません。Dockerの起動と接続設定を確認してください。")
	}
}

func newRandomID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16) + strconv.Itoa(os.Getpid())
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
