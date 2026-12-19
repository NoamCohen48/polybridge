//go:build !linux && !windows

package child

import (
	"os/exec"
	"syscall"
)

func sysProcAttr() *syscall.SysProcAttr {
	// No Pdeathsig outside Linux: the child exits when its stdin (the shim's pipe) closes.
	return &syscall.SysProcAttr{Setpgid: true}
}

func startLocked(cmd *exec.Cmd, c *Child) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		c.waitErr = cmd.Wait()
		close(c.exited)
	}()
	return nil
}

func signalGroup(pid int, sig syscall.Signal) {
	_ = syscall.Kill(-pid, sig)
}

// groupAlive reports whether any process in the group led by pid is left.
func groupAlive(pid int) bool {
	return syscall.Kill(-pid, 0) != syscall.ESRCH
}

func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) != syscall.ESRCH
}
