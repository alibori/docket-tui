//go:build unix

package sources

import (
	"os/exec"
	"syscall"
)

// ownGroup starts cmd in its own process group and makes cancelling kill
// the whole group: claude and everything it started (MCP servers, hooks),
// which would otherwise keep its output open and outlive docket.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
}

func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
