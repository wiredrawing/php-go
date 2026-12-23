//go:build windows

package runner

import (
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// setProcAttr は子プロセスを新しいプロセスグループで起動する。
// コンソールの Ctrl+C が PHP や wsl.exe・docker.exe に直接届かないようにし、
// 停止はこのアプリが受け取って行う（Docker・WSL ではリモート側も止めるため）。
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// processTree はローカル実行の PHP と子プロセスを Job Object でまとめる。
type processTree struct {
	job windows.Handle
}

func attachTree(cmd *exec.Cmd, local bool) *processTree {
	t := &processTree{}
	if !local || cmd.Process == nil {
		return t
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return t
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	t.job = job
	return t
}

// kill は PHP と子プロセスをまとめて終了する。
func (t *processTree) kill(cmd *exec.Cmd) {
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
	} else if cmd.Process != nil {
		kill := exec.Command("taskkill", "/pid", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		setProcAttr(kill)
		_ = kill.Run()
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// close は Job Object を閉じる。KILL_ON_JOB_CLOSE により残った子プロセスも終了する。
func (t *processTree) close() {
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
}
