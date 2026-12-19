//go:build unix

package proc

import (
	"os/exec"
	"syscall"
	"time"
)

// OwnGroup starts cmd in its own process group and makes cancelling kill
// the whole group: the program and everything it started (MCP servers, hooks),
// which would otherwise keep its output open and outlive us.
func OwnGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return KillGroup(cmd) }
}

// KillGroup kills cmd's process group, started with OwnGroup.
func KillGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// StopGently starts cmd in its own process group like OwnGroup, but
// cancelling first asks the group to stop (SIGTERM), so a program can stop
// what it started in other groups, and kills what is left after grace.
func StopGently(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		group := -cmd.Process.Pid
		time.AfterFunc(grace, func() { _ = syscall.Kill(group, syscall.SIGKILL) }) // fails if all are gone: fine
		return syscall.Kill(group, syscall.SIGTERM)
	}
}

// grace is how long a program may take to stop; docket waits 3 s on quit.
const grace = 2 * time.Second
