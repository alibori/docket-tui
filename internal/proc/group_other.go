//go:build !unix

package proc

import "os/exec"

// OwnGroup does nothing here: only cmd itself is killed.
func OwnGroup(*exec.Cmd) {}

// StopGently does nothing here: cmd is killed at once.
func StopGently(*exec.Cmd) {}

// KillGroup kills cmd.
func KillGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
