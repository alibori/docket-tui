package proc

import (
	"os"
	"reflect"
	"testing"
)

func TestSplitCommandLine(t *testing.T) {
	home, _ := os.UserHomeDir()
	t.Setenv("DOCKET_TEST_DIR", "/opt/x")
	cases := []struct {
		cmd, prog string
		env, args []string
		bad       bool
	}{
		{cmd: "gh", prog: "gh"},
		{cmd: "  /usr/local/bin/gh ", prog: "/usr/local/bin/gh"},
		{cmd: "GH_CONFIG_DIR=$HOME/.gh-alt gh list ~/x", prog: "gh", env: []string{"GH_CONFIG_DIR=" + home + "/.gh-alt"}, args: []string{"list", home + "/x"}},
		{cmd: "A=~/a B=${DOCKET_TEST_DIR}/b ~/bin/gh", prog: home + "/bin/gh", env: []string{"A=" + home + "/a", "B=/opt/x/b"}},
		{cmd: "", bad: true},
		{cmd: "A=1", bad: true},
	}
	for _, c := range cases {
		env, prog, args, err := SplitCommandLine(c.cmd)
		if (err != nil) != c.bad || prog != c.prog || !reflect.DeepEqual(env, c.env) || !reflect.DeepEqual(args, c.args) {
			t.Errorf("%q: env=%q prog=%q args=%q err=%v", c.cmd, env, prog, args, err)
		}
	}
}
