package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 停止理由
const (
	ReasonTimeout     = "timeout"
	ReasonStopped     = "stopped"
	ReasonOutputLimit = "output-limit"
)

// Result は1回の実行結果。出力は Output のコールバックへ逐次渡す。
type Result struct {
	ExitCode      int    // 終了コード。取得できない場合は -1
	Reason        string // 停止理由（timeout・stopped・output-limit）。正常終了は空
	Duration      time.Duration
	Runtime       string // 実際に使った実行環境（php・laravel）
	Target        string
	Distribution  string
	Container     string
	DockerContext string
}

// Output は標準出力・標準エラーの受け取り先。どちらも同じ goroutine から順に呼ばれる。
type Output struct {
	Stdout func([]byte)
	Stderr func([]byte)
}

// Control は実行の停止要求を伝える。
type Control struct {
	mu     sync.Mutex
	reason string
	done   chan struct{}
}

// NewControl は停止要求の受け付け口を作る。
func NewControl() *Control {
	return &Control{done: make(chan struct{})}
}

// Stop は停止を要求する。最初の理由だけを残す。
func (c *Control) Stop(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reason == "" {
		c.reason = reason
		close(c.done)
	}
}

// Reason は停止理由。停止要求がなければ空。
func (c *Control) Reason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reason
}

func (c *Control) Done() <-chan struct{} { return c.done }

var active atomic.Pointer[Control]

// StopActive は実行中の処理があれば停止を要求し、true を返す（Ctrl+C 用）。
func StopActive() bool {
	if c := active.Load(); c != nil {
		c.Stop(ReasonStopped)
		return true
	}
	return false
}

// Execute はコードを1回実行する。mode は code（通常）か expression（式の値を表示）。
// 設定の誤りなど実行前のエラーは error で返す。PHP 側のエラーは Output.Stderr と
// Result.ExitCode で返す。ctl が nil なら内部で作る。
func Execute(s Settings, code, mode string, out Output, ctl *Control) (Result, error) {
	if ctl == nil {
		ctl = NewControl()
	}
	if out.Stdout == nil {
		out.Stdout = func([]byte) {}
	}
	if out.Stderr == nil {
		out.Stderr = func([]byte) {}
	}
	active.Store(ctl)
	defer active.CompareAndSwap(ctl, nil)

	limit, err := s.OutputLimitBytes()
	if err != nil {
		return Result{}, err
	}
	p, err := buildPlan(s, code, mode, true)
	if err != nil {
		return Result{}, err
	}
	res, started, held := executePlan(s, p, limit, out, ctl)
	// キャッシュしたコンテナIDが古い（コンテナを作り直した）場合は接続し直して1回だけ再実行する。
	if s.Target == "docker" && p.dockerFromCache && !started && res.ExitCode != 0 && ctl.Reason() == "" {
		invalidateDocker(s)
		fresh, err := buildPlan(s, code, mode, false)
		if err == nil && !fresh.docker.sameTarget(p.docker) {
			res, _, held = executePlan(s, fresh, limit, out, ctl)
		}
	}
	flushHeld(held, out)
	return res, nil
}

type chunk struct {
	stderr bool
	data   []byte
}

// chanWriter は exec が子プロセスの出力をコピーする先。受け取ったデータをチャネルへ送る。
type chanWriter struct {
	stderr bool
	ch     chan<- chunk
	quit   <-chan struct{}
}

func (w *chanWriter) Write(p []byte) (int, error) {
	data := append([]byte(nil), p...)
	select {
	case w.ch <- chunk{stderr: w.stderr, data: data}:
		return len(p), nil
	case <-w.quit:
		return 0, io.ErrClosedPipe
	}
}

func flushHeld(held []chunk, out Output) {
	for _, c := range held {
		data := decode(c.data)
		if c.stderr {
			out.Stderr(data)
		} else {
			out.Stdout(data)
		}
	}
}

func targetLabel(target string) string {
	switch target {
	case "wsl":
		return "WSL"
	case "docker":
		return "Docker"
	}
	return "PHP"
}

// executePlan は Rust版の execute_plan に相当する。
// WSL・Docker では実行テンプレートが runtime を通知するまで出力を保留し、
// その前に終了した場合は保留分を返す（接続し直す場合は捨てるため）。
func executePlan(s Settings, p *plan, limit int, out Output, ctl *Control) (Result, bool, []chunk) {
	started := time.Now()
	res := Result{ExitCode: -1, Runtime: p.runtime, Target: s.Target, Distribution: s.WslDistribution, Container: s.DockerContainer}
	if p.docker != nil {
		res.Distribution = p.docker.distro
		res.DockerContext = p.docker.context
	}
	payload, err := json.Marshal(p.payload)
	if err != nil {
		out.Stderr([]byte(err.Error() + "\n"))
		return res, false, nil
	}

	ch := make(chan chunk, 64)
	quit := make(chan struct{})
	defer close(quit)
	cmd := exec.Command(p.executable, p.args...)
	cmd.Dir = p.cwd
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stdout = &chanWriter{stderr: false, ch: ch, quit: quit}
	cmd.Stderr = &chanWriter{stderr: true, ch: ch, quit: quit}
	// 終了後もパイプを持ち続ける孫プロセスがあっても待ち続けない
	cmd.WaitDelay = 2 * time.Second
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		out.Stderr([]byte(fmt.Sprintf("%sを起動できません: %v\n", targetLabel(s.Target), err)))
		res.Duration = time.Since(started)
		return res, false, nil
	}
	tree := attachTree(cmd, s.Target == "local")
	defer tree.close()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	var proto *protocol
	gated := false
	if p.marker != "" {
		proto = newProtocol(p.marker)
		gated = true
	}
	var held []chunk
	total := 0
	dockerStarted := false
	remoteGroup := 0
	remoteDistro := ""
	killed := false
	clientKilled := false
	var stopAt time.Time
	timeout := time.Duration(s.ExecutionTimeout()) * time.Second

	emit := func(stderr bool, b []byte) {
		if len(b) == 0 {
			return
		}
		n := len(b)
		if limit > 0 {
			remaining := limit - total
			if remaining < 0 {
				remaining = 0
			}
			if n > remaining {
				n = remaining
			}
		}
		total += len(b)
		if limit > 0 && total > limit {
			ctl.Stop(ReasonOutputLimit)
		}
		if n == 0 {
			return
		}
		part := b[:n]
		if gated {
			held = append(held, chunk{stderr: stderr, data: append([]byte(nil), part...)})
			return
		}
		if stderr {
			out.Stderr(part)
		} else {
			out.Stdout(part)
		}
	}
	openGate := func() {
		if !gated {
			return
		}
		gated = false
		for _, c := range held {
			if c.stderr {
				out.Stderr(c.data)
			} else {
				out.Stdout(c.data)
			}
		}
		held = nil
	}
	handle := func(c chunk) {
		visible := c.data
		var events []map[string]any
		if c.stderr && proto != nil {
			visible, events = proto.push(c.data)
		}
		for _, event := range events {
			if d, ok := event["distribution"].(string); ok && d != "" && !strings.ContainsAny(d, "\x00\r\n") {
				res.Distribution = d
			}
			if g, ok := event["group"].(float64); ok && g > 1 && g <= math.MaxUint32 {
				if s.Target == "docker" && p.docker != nil && event["runId"] == p.docker.runID {
					dockerStarted = true
					remoteGroup = int(g)
				} else if s.Target == "wsl" && res.Distribution != "" {
					remoteGroup = int(g)
					remoteDistro = res.Distribution
				}
			}
			if r, ok := event["runtime"].(string); ok && (r == "php" || r == "laravel") {
				res.Runtime = r
				openGate()
			}
		}
		emit(c.stderr, visible)
	}

	timeoutTimer := time.NewTimer(timeout)
	defer timeoutTimer.Stop()
	timeoutC := timeoutTimer.C
	ctlDone := ctl.Done()

	var killTimer *time.Timer
	var killC <-chan time.Time
	killFired := false
	defer func() {
		if killTimer != nil {
			killTimer.Stop()
		}
	}()

	exited := false
	for !exited {
		select {
		case c := <-ch:
			handle(c)
		case <-done:
			exited = true
		case <-timeoutC:
			timeoutC = nil
			ctl.Stop(ReasonTimeout)
		case <-ctlDone:
			ctlDone = nil
		case <-killC:
			killC = nil
			killFired = true
		}
		if exited {
			break
		}
		if ctl.Reason() == "" {
			continue
		}
		// 一度クローズされた ctl.Done() を select し続けてビジースピンしないよう無効化する。
		ctlDone = nil
		if stopAt.IsZero() {
			stopAt = time.Now()
			switch s.Target {
			case "docker":
				wait := 15 * time.Second
				if remaining := (timeout + 15*time.Second) - time.Since(started); remaining < wait {
					wait = remaining
				}
				if wait < 0 {
					wait = 0
				}
				killTimer = time.NewTimer(wait)
				killC = killTimer.C
			case "wsl":
				killTimer = time.NewTimer(10 * time.Second)
				killC = killTimer.C
			}
		}
		switch s.Target {
		case "docker":
			if !killed && remoteGroup > 0 {
				p.docker.cancel(remoteGroup)
				killed = true
			}
			// クライアントを閉じてもコンテナ内の PHP は止まらない。監視処理が時間上限で止める。
			if !clientKilled && (killFired || time.Since(stopAt) > 15*time.Second || time.Since(started) > timeout+15*time.Second) {
				_ = cmd.Process.Kill()
				clientKilled = true
				emit(true, []byte("\nDockerの停止応答を確認できません。コンテナ内の監視処理が実行時間上限で停止します。\n"))
			}
		case "wsl":
			if !killed && remoteGroup > 0 {
				stopWSL(remoteDistro, remoteGroup)
				killed = true
			}
			if !clientKilled && (killFired || time.Since(stopAt) > 10*time.Second) {
				_ = cmd.Process.Kill()
				clientKilled = true
			}
		default:
			if !killed {
				tree.kill(cmd)
				killed = true
			}
		}
	}
	// Wait が返った時点で残っている出力を読み切る
	for drained := false; !drained; {
		select {
		case c := <-ch:
			handle(c)
		default:
			drained = true
		}
	}
	if proto != nil {
		emit(true, proto.flush())
	}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}
	res.Reason = ctl.Reason()
	res.Duration = time.Since(started)
	if !gated {
		held = nil
	}
	return res, dockerStarted, held
}

// Describe は停止理由や終了コードを表示用の文にする。正常終了なら空文字。
func Describe(res Result, s Settings) string {
	switch res.Reason {
	case ReasonTimeout:
		return fmt.Sprintf("[実行時間の上限（%d秒）に達したため停止しました]", s.ExecutionTimeout())
	case ReasonStopped:
		return "[停止しました]"
	case ReasonOutputLimit:
		return fmt.Sprintf("[出力上限（%dMB）を超えたため停止しました]", s.OutputLimitMB)
	}
	if res.ExitCode != 0 {
		return fmt.Sprintf("[終了コード %d]", res.ExitCode)
	}
	return ""
}

// stopWSL は WSL 内のこの実行のプロセスグループを強制終了する。
func stopWSL(distro string, group int) {
	if group <= 1 || distro == "" {
		return
	}
	go func() {
		args := append(distributionArgs(distro), "--exec", "sh", "-c", `kill -9 "-$1"`, "php-workbench-stop", strconv.Itoa(group))
		cmd := exec.Command("wsl.exe", args...)
		setProcAttr(cmd)
		if err := cmd.Start(); err != nil {
			return
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()
}

func itoa(n int) string { return strconv.Itoa(n) }
