//go:build !windows

package runner

import (
	"os/exec"
	"syscall"
)

// setProcAttr は子プロセスを新しいプロセスグループで起動する。
// 端末の Ctrl+C（SIGINT）が子プロセスに直接届かないようにし、停止はこのアプリが行う。
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// processTree はローカル実行の PHP のプロセスグループ。
type processTree struct {
	pid int
}

func attachTree(cmd *exec.Cmd, local bool) *processTree {
	if !local || cmd.Process == nil {
		return &processTree{}
	}
	return &processTree{pid: cmd.Process.Pid}
}

// kill は PHP と子プロセスをまとめて終了する。
func (t *processTree) kill(cmd *exec.Cmd) {
	if t.pid > 1 {
		_ = syscall.Kill(-t.pid, syscall.SIGKILL)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (t *processTree) close() {}
