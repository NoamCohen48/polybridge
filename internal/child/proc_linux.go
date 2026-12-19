//go:build linux

package child

import (
	"os/exec"
	"runtime"
	"syscall"
)

func sysProcAttr() *syscall.SysProcAttr {
	// Own process group so we can signal the whole tree (uv -> python, npx -> node).
	// Pdeathsig kills the child if the shim dies, even by SIGKILL.
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// startLocked starts cmd from a goroutine pinned to its OS thread, and keeps that
// thread alive until the child exits. Pdeathsig fires when the *thread* that
// forked the child dies, so the thread must outlive the child.
func startLocked(cmd *exec.Cmd, c *Child) error {
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := cmd.Start(); err != nil {
			errc <- err
			return
		}
		errc <- nil
		c.waitErr = cmd.Wait()
		close(c.exited)
		// Thread stays locked; the goroutine exits after the child is gone.
	}()
	return <-errc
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
