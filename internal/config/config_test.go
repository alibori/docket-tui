package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestLoadCreatesExample(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docket", "config.toml")
	cfg, created, err := Load(path)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if !reflect.DeepEqual(cfg, Defaults()) || cfg.Validate() != nil {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("perm %v, want 0600", fi.Mode().Perm())
	}
	if _, created, _ := Load(path); created {
		t.Error("second load must not recreate")
	}
}

func TestAllowedTools(t *testing.T) {
	ok := []string{"mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread"}
	bad := []string{"Bash", "mcp__claude_ai_Gmail__send_message", "mcp__claude_ai_Gmail__create_draft",
		"mcp__claude_ai_Gmail__send_message", "mcp__claude_ai_Gmail__*", "mcp__x__reply"}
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

func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := Defaults()
	want.Jira = Jira{BaseURL: "https://x.atlassian.net", Email: "a@b.c", JQL: `project = "A\\B" AND x ~ "tab\there"`,
		HideStatuses: []string{"Listo", "Deployed in DEV"}, StatusOrder: []string{"Tareas por hacer", "Backlog"}}
	want.GitHub.Orgs = []string{"acme", "o\"dd"}
	want.Claude = Claude{Command: "/opt/my claude/bin/claude", AllowedTools: []string{"mcp__s__get_thread"}, IntervalMinutes: 0}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, created, err := Load(path)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, want)
	}
}

func TestJiraToken(t *testing.T) {
	keyring.MockInit()
	t.Setenv("JIRA_API_TOKEN", "")
	if tok, err := JiraToken(); tok != "" || err != nil {
		t.Fatalf("empty keyring: %q %v", tok, err)
	}
	if err := SetJiraToken("from-keyring"); err != nil {
		t.Fatal(err)
	}
	if tok, _ := JiraToken(); tok != "from-keyring" {
		t.Errorf("got %q", tok)
	}
	t.Setenv("JIRA_API_TOKEN", "from-env")
	if tok, _ := JiraToken(); tok != "from-env" {
		t.Errorf("env must win, got %q", tok)
	}
}

func TestGitHubOrgs(t *testing.T) {
	c := Defaults()
	c.GitHub.Orgs = []string{"acme", "Col-legi-de-Fisioterapeutes"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "acme corp", "acme OR x", "-acme", "a/b"} {
		c.GitHub.Orgs = []string{bad}
		if c.Validate() == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestClaudeSplit(t *testing.T) {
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
		env, prog, err := Claude{Command: c.cmd}.Split()
		if (err != nil) != c.bad || prog != c.prog || !reflect.DeepEqual(env, c.env) {
			t.Errorf("%q: env=%q prog=%q err=%v", c.cmd, env, prog, err)
		}
	}
}

func TestDraftTool(t *testing.T) {
	for name, ok := range map[string]bool{
		"":                                   true, // off
		"mcp__claude_ai_Gmail__create_draft": true,
		"mcp__claude_ai_Gmail__send_draft":   false,
		"mcp__claude_ai_Gmail__update_draft": false,
		"mcp__claude_ai_Gmail__delete_draft": false,
		"mcp__claude_ai_Gmail__send_message": false,
		"mcp__claude_ai_Gmail__reply":        false,
		"mcp__claude_ai_Gmail__*":            false,
		"create_draft":                       false,
	} {
		cfg := Defaults()
		cfg.Claude.DraftTool = name
		if err := cfg.Validate(); (err == nil) != ok {
			t.Errorf("%q: err = %v", name, err)
		}
	}
	if Defaults().Claude.DraftTool != "mcp__claude_ai_Gmail__create_draft" {
		t.Error("default draft tool")
	}
}

func TestMarkReadTool(t *testing.T) {
	for name, ok := range map[string]bool{
		"":                                      true,
		"mcp__claude_ai_Gmail__unlabel_thread":  true,
		"mcp__claude_ai_Gmail__unlabel_message": true,
		"mcp__claude_ai_Gmail__trash_thread":    false,
		"mcp__claude_ai_Gmail__label_thread":    false,
		"unlabel_thread":                        false,
	} {
		cfg := Defaults()
		cfg.Claude.MarkReadTool = name
		if err := cfg.Validate(); (err == nil) != ok {
			t.Errorf("%q: err = %v", name, err)
		}
	}
}
