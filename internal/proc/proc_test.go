package proc

import (
	"os"
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	home, _ := os.UserHomeDir()
	t.Setenv("DOCKET_TEST_DIR", "/opt/x")
	cases := []struct {
		cmd, prog string
		env       []string
		bad       bool
	}{
		{cmd: "claude", prog: "claude"},
		{cmd: "  /usr/local/bin/claude ", prog: "/usr/local/bin/claude"},
		{cmd: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude", prog: "claude", env: []string{"CLAUDE_CONFIG_DIR=" + home + "/.claude-alt"}},
		{cmd: "A=~/a B=${DOCKET_TEST_DIR}/b ~/bin/claude", prog: home + "/bin/claude", env: []string{"A=" + home + "/a", "B=/opt/x/b"}},
		{cmd: "", bad: true},
		{cmd: "A=1", bad: true},
		{cmd: "claude --dangerously-skip-permissions", bad: true},
	}
	for _, c := range cases {
		env, prog, err := SplitCommand(c.cmd)
		if (err != nil) != c.bad || prog != c.prog || !reflect.DeepEqual(env, c.env) {
			t.Errorf("%q: env=%q prog=%q err=%v", c.cmd, env, prog, err)
		}
	}
}
