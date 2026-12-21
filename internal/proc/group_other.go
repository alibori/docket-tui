//go:build !unix

package proc

import "os/exec"

// StopGently does nothing here: cmd is killed at once.
func StopGently(*exec.Cmd) {}
