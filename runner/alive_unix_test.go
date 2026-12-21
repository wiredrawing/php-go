//go:build !windows

package runner

import (
	"os"
	"strings"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 1 || syscall.Kill(pid, 0) != nil {
		return false
	}
	// 回収待ちのゾンビは終了済みとみなす
	if stat, err := os.ReadFile("/proc/" + itoa(pid) + "/stat"); err == nil {
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(fields) > 0 && fields[0] == "Z" {
			return false
		}
	}
	return true
}
