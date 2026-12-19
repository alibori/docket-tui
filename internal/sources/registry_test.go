package sources

import (
	"os"
	"reflect"
	"testing"
)

func TestReadOnlyTools(t *testing.T) {
	ok := []string{"mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread"}
	bad := []string{"Bash", "mcp__claude_ai_Gmail__send_message", "mcp__claude_ai_Gmail__create_draft",
		"mcp__claude_ai_Gmail__*", "mcp__x__reply"}
	for _, n := range ok {
		if err := checkReadOnlyTool(n); err != nil {
			t.Errorf("%s rejected: %v", n, err)
		}
	}
	for _, n := range bad {
		if checkReadOnlyTool(n) == nil {
			t.Errorf("%s accepted", n)
		}
	}
}

func TestDraftTool(t *testing.T) {
	for name, ok := range map[string]bool{
		"mcp__claude_ai_Gmail__create_draft": true,
		"mcp__claude_ai_Gmail__send_draft":   false,
		"mcp__claude_ai_Gmail__update_draft": false,
		"mcp__claude_ai_Gmail__delete_draft": false,
		"mcp__claude_ai_Gmail__send_message": false,
		"mcp__claude_ai_Gmail__reply":        false,
		"mcp__claude_ai_Gmail__*":            false,
		"create_draft":                       false,
	} {
		if err := checkDraftTool(name); (err == nil) != ok {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}

func TestMarkReadTool(t *testing.T) {
	for name, ok := range map[string]bool{
		"mcp__claude_ai_Gmail__unlabel_thread":  true,
		"mcp__claude_ai_Gmail__unlabel_message": true,
		"mcp__claude_ai_Gmail__trash_thread":    false,
		"mcp__claude_ai_Gmail__label_thread":    false,
		"unlabel_thread":                        false,
	} {
		if err := checkMarkReadTool(name); (err == nil) != ok {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}

// The claude-mail type refuses write tools wherever they are configured.
func TestClaudeMailType(t *testing.T) {
	base := Settings{"command": "sh", "allowed_tools": []string{"mcp__s__get_thread"}}
	env := Env{Exe: "/bin/docket", StateDir: "/tmp"}
	s := claudeMailType.WithDefaults(base)
	src, err := claudeMailType.New(s, env)
	if err != nil {
		t.Fatal(err)
	}
	if c := src.(Claude); c.DraftTool != DefaultDraftTool || c.Guard != "/bin/docket" || s.Int("interval_minutes") != DefaultMailInterval {
		t.Errorf("built %+v", c)
	}
	for key, v := range map[string]any{
		"allowed_tools":  []string{"mcp__s__send_message"},
		"draft_tool":     "mcp__s__send_draft",
		"mark_read_tool": "mcp__s__trash_thread",
		"command":        "no-such-program-docket",
	} {
		bad := claudeMailType.WithDefaults(base)
		bad[key] = v
		if _, err := claudeMailType.New(bad, env); err == nil {
			t.Errorf("%s = %v accepted", key, v)
		}
	}
	if _, err := claudeMailType.New(s, Env{}); err == nil {
		t.Error("built without the guard binary")
	}
}

func TestGitHubType(t *testing.T) {
	if _, err := githubType.New(Settings{"orgs": []any{"acme", "Col-legi-de-Fisios"}}, Env{}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "acme corp", "acme OR x", "-acme", "a/b"} {
		if _, err := githubType.New(Settings{"orgs": []string{bad}}, Env{}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := githubType.New(Settings{"api_url": "http://ghe"}, Env{}); err == nil {
		t.Error("http API URL accepted")
	}
}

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

func TestFieldParseFormat(t *testing.T) {
	list := Field{Key: "l", Kind: List}
	if v, _ := list.Parse(" a, ,b "); !reflect.DeepEqual(v, []string{"a", "b"}) {
		t.Errorf("list = %v", v)
	}
	num := Field{Key: "n", Label: "Every", Kind: Number, Default: "30"}
	if v, _ := num.Parse(""); v != 30 {
		t.Errorf("empty number = %v", v)
	}
	for _, bad := range []string{"-1", "1.5", "soon"} {
		if _, err := num.Parse(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	yes := Field{Key: "b", Label: "Only", Kind: Bool, Default: "no"}
	for typed, want := range map[string]bool{"": false, "no": false, "Yes": true, "true": true} {
		v, err := yes.Parse(typed)
		if v != want || err != nil || yes.Format(Settings{"b": v}) != map[bool]string{true: "yes", false: "no"}[want] {
			t.Errorf("bool %q = %v, %v", typed, v, err)
		}
	}
	if _, err := yes.Parse("maybe"); err == nil {
		t.Error("bool: maybe accepted")
	}
	if got := list.Format(Settings{"l": []any{"x", "y"}}); got != "x, y" {
		t.Errorf("format = %q", got)
	}
}
