//go:build unix

package proc

import (
	"os/exec"
	"syscall"
	"time"
)

// StopGently starts cmd in its own process group and makes cancelling stop
// the whole group: the program and everything it started, which would
// otherwise keep its output open and outlive us. It first asks (SIGTERM), so
// a program can stop what it started in other groups, and kills what is left
// after grace.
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
