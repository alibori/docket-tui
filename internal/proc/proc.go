// Package proc has what docket needs to run programs:
// reading a command line and stopping a whole process group.
package proc

import (
	"errors"
	"os"
	"regexp"
	"strings"
)

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// SplitCommandLine turns a command line into leading VAR=value assignments,
// the program and its arguments, like a shell alias:
// "GH_HOST=$MY_HOST ~/bin/list --all". $VARS and a leading ~ are expanded;
// quoting is not supported.
func SplitCommandLine(command string) (env []string, program string, args []string, err error) {
	for _, f := range strings.Fields(command) {
		switch {
		case program == "" && envAssign.MatchString(f):
			k, v, _ := strings.Cut(f, "=")
			env = append(env, k+"="+expandPath(v))
		case program == "":
			program = expandPath(f)
		default:
			args = append(args, expandPath(f))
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
