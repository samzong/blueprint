//go:build windows

package render

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processHandle struct {
	job windows.Handle
}

func configureProcessGroup(_ *exec.Cmd) {}

func attachProcessCleanup(cmd *exec.Cmd) (*processHandle, error) {
	if cmd == nil || cmd.Process == nil {
		return &processHandle{}, nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return &processHandle{}, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return &processHandle{}, err
	}
	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return &processHandle{}, err
	}
	assignErr := windows.AssignProcessToJobObject(job, procHandle)
	_ = windows.CloseHandle(procHandle)
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return &processHandle{}, assignErr
	}
	return &processHandle{job: job}, nil
}

func (h *processHandle) killTree(cmd *exec.Cmd) {
	if h != nil && h.job != 0 {
		_ = windows.TerminateJobObject(h.job, 1)
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (h *processHandle) release() {
	if h != nil && h.job != 0 {
		_ = windows.CloseHandle(h.job)
		h.job = 0
	}
}
