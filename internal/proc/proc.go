// Package proc has what docket and its add-ons share to run programs:
// reading a command line and stopping a whole process group.
package proc

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// SplitCommand turns a command line into leading VAR=value assignments and
// the program, like a shell alias: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude".
// $VARS and a leading ~ are expanded; quoting is not supported, and nothing
// may follow the program.
func SplitCommand(command string) (env []string, program string, err error) {
	env, program, _, err = SplitCommandLine(command, false)
	return env, program, err
}

// SplitCommandLine is SplitCommand, plus the arguments after the program
// when withArgs (expanded the same way).
func SplitCommandLine(command string, withArgs bool) (env []string, program string, args []string, err error) {
	for _, f := range strings.Fields(command) {
		switch {
		case program == "" && envAssign.MatchString(f):
			k, v, _ := strings.Cut(f, "=")
			env = append(env, k+"="+expandPath(v))
		case program == "":
			program = expandPath(f)
		case withArgs:
			args = append(args, expandPath(f))
		default:
			return nil, "", nil, fmt.Errorf("command %q: only NAME=value settings and one program are allowed, so remove %q", command, f)
		}
	}
	if program == "" {
		return nil, "", nil, errors.New("the command can't be empty")
	}
	return env, program, args, nil
}

func expandPath(s string) string {
	s = os.ExpandEnv(s)
	if s == "~" || strings.HasPrefix(s, "~/") {
		home, _ := os.UserHomeDir()
		s = home + s[1:]
	}
	return s
}
