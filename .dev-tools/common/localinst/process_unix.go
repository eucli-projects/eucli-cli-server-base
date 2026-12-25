//go:build !windows

package localinst

import (
	"os/exec"
	"syscall"
	"time"
)

type platformHandle struct{}

func (*platformHandle) cleanup() {}

func preparePlatformProcess(cmd *exec.Cmd) (*platformHandle, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return &platformHandle{}, nil
}

func attachPlatformProcess(_ *platformHandle, _ *exec.Cmd) error {
	return nil
}

func terminatePlatformTree(_ *platformHandle, cmd *exec.Cmd, done <-chan struct{}, grace time.Duration) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	if done != nil {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-done:
			return nil
		case <-timer.C:
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	return nil
}
