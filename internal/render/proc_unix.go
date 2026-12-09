//go:build !windows

package render

import (
	"os/exec"
	"syscall"
)

type processHandle struct {
	pgid int
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachProcessCleanup(cmd *exec.Cmd) (*processHandle, error) {
	if cmd == nil || cmd.Process == nil {
		return &processHandle{}, nil
	}
	return &processHandle{pgid: cmd.Process.Pid}, nil
}

func (h *processHandle) killTree(cmd *exec.Cmd) {
	if h != nil && h.pgid > 0 {
		_ = syscall.Kill(-h.pgid, syscall.SIGKILL)
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (h *processHandle) release() {}
