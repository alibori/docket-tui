package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/alibori/docket-tui/internal/sources"
)

func TestLoadCreatesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docket", "config.toml")
	cfg, created, err := Load(path)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if len(cfg.Sources) != 1 || cfg.Sources[0].Name != "github" || cfg.Sources[0].Type != "github" {
		t.Errorf("defaults: %+v", cfg)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("perm %v, want 0600", fi.Mode().Perm())
	}
	again, created, err := Load(path)
	if created || err != nil || len(again.Sources) != 1 || again.Sources[0].Name != "github" {
		t.Errorf("second load: %+v created=%v err=%v", again, created, err)
	}
}

// Sources keep their order, labels, lists, numbers and keys the type
// doesn't know; secrets never reach the file.
func TestSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := Config{Sources: []Source{
		{Name: "work-jira", Type: "jira", Label: "Work", Values: sources.Settings{
			"base_url": "https://x.atlassian.net", "email": "a@b.c", "jql": `project = "A\\B" AND x ~ "tab\there"`,
			"hide_statuses": []string{"Listo", "Deployed in DEV"}, "status_order": []string{}, "api_token": "never-written"}},
		{Name: "github", Type: "github", Values: sources.Settings{"orgs": []string{"acme", "o\"dd"}}},
		{Name: "mail", Type: "claude-mail", Values: sources.Settings{"command": "/opt/my claude/bin/claude",
			"allowed_tools": []string{"mcp__s__get_thread"}, "interval_minutes": 0, "someday": "kept"}},
	}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "never-written") {
		t.Fatal("a secret reached the file")
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got.Sources {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "work-jira,github,mail" {
		t.Fatalf("order: %v", names)
	}
	j, m := got.Sources[0], got.Sources[2]
	if j.Label != "Work" || j.Type != "jira" || j.Values.Str("jql") != want.Sources[0].Values.Str("jql") ||
		!reflect.DeepEqual(j.Values.List("hide_statuses"), []string{"Listo", "Deployed in DEV"}) || j.Values["api_token"] != nil {
		t.Errorf("jira: %+v", j)
	}
	if m.Values.Int("interval_minutes") != 0 || m.Values.Str("someday") != "kept" || m.Values.Str("draft_tool") != sources.DefaultDraftTool {
		t.Errorf("mail: %+v", m)
	}
	if !reflect.DeepEqual(got.Sources[1].Values.List("orgs"), []string{"acme", "o\"dd"}) {
		t.Errorf("github: %+v", got.Sources[1])
	}
}

// A config from before named sources becomes named sources, keeps a copy,
// and the Jira token moves to its new keyring entry.
func TestMigrateOldConfig(t *testing.T) {
	keyring.MockInit()
	keyring.Set("docket", "jira-api-token", "tok")
	path := filepath.Join(t.TempDir(), "config.toml")
	old := `[jira]
base_url = "https://x.atlassian.net"
email = "a@b.c"
jql = "project = X"
hide_statuses = ["Done", "Ready"]
status_order = []

[github]
orgs = ["acme"]

[claude]
command = "claude"
allowed_tools = ["mcp__claude_ai_Gmail__search_threads"]
interval_minutes = 15
draft_tool = ""
mark_read_tool = "mcp__claude_ai_Gmail__unlabel_thread"
`
	os.WriteFile(path, []byte(old), 0o600)
	cfg, created, err := Load(path)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if len(cfg.Sources) != 3 {
		t.Fatalf("sources: %+v", cfg.Sources)
	}
	j, g, m := cfg.Sources[0], cfg.Sources[1], cfg.Sources[2]
	if j.Name != "jira" || j.Values.Str("jql") != "project = X" || !reflect.DeepEqual(j.Values.List("hide_statuses"), []string{"Done", "Ready"}) {
		t.Errorf("jira: %+v", j)
	}
	if g.Name != "github" || !reflect.DeepEqual(g.Values.List("orgs"), []string{"acme"}) {
		t.Errorf("github: %+v", g)
	}
	if m.Name != "mail" || m.Type != "claude-mail" || m.Values.Int("interval_minutes") != 15 || m.Values.Str("draft_tool") != "" {
		t.Errorf("mail: %+v", m)
	}
	if b, _ := os.ReadFile(path + ".bak"); string(b) != old {
		t.Error("no backup of the old file")
	}
	if tok, _ := Secret("jira", sources.Field{Key: "api_token"}); tok != "tok" {
		t.Errorf("token not moved: %q", tok)
	}
	// Loading again reads the new file as it is.
	if again, _, _ := Load(path); len(again.Sources) != 3 || again.Sources[2].Values.Str("draft_tool") != "" {
		t.Errorf("reload: %+v", again)
	}
}

func TestSecrets(t *testing.T) {
	keyring.MockInit()
	f := sources.Field{Key: "api_token", Env: "JIRA_API_TOKEN"}
	t.Setenv("JIRA_API_TOKEN", "")
	t.Setenv("DOCKET_WORK_JIRA_API_TOKEN", "")
	if v, err := Secret("work-jira", f); v != "" || err != nil {
		t.Fatalf("empty keyring: %q %v", v, err)
	}
	SetSecret("work-jira", "api_token", "from-keyring")
	if v, _ := Secret("work-jira", f); v != "from-keyring" {
		t.Errorf("keyring: %q", v)
	}
	t.Setenv("JIRA_API_TOKEN", "from-type-env")
	if v, _ := Secret("work-jira", f); v != "from-type-env" || SecretFromEnv("work-jira", f) != "JIRA_API_TOKEN" {
		t.Errorf("type env: %q", v)
	}
	t.Setenv("DOCKET_WORK_JIRA_API_TOKEN", "from-own-env")
	if v, _ := Secret("work-jira", f); v != "from-own-env" || SecretFromEnv("work-jira", f) != "DOCKET_WORK_JIRA_API_TOKEN" {
		t.Errorf("own env: %q", v)
	}
	DeleteSecrets(Source{Name: "work-jira", Type: "jira"})
	t.Setenv("JIRA_API_TOKEN", "")
	t.Setenv("DOCKET_WORK_JIRA_API_TOKEN", "")
	if v, _ := Secret("work-jira", f); v != "" {
		t.Errorf("not deleted: %q", v)
	}
}

// Instances builds what it can and names what it can't.
func TestInstances(t *testing.T) {
	keyring.MockInit()
	t.Setenv("JIRA_API_TOKEN", "")
	SetSecret("ok-jira", "api_token", "tok")
	SetSecret("http", "api_token", "tok")
	cfg := Config{Sources: []Source{
		{Name: "ok-jira", Type: "jira", Values: sources.Settings{"base_url": "https://x.atlassian.net/", "email": "a@b.c", "status_order": []any{"To Do"}}},
		{Name: "no-token", Type: "jira", Values: sources.Settings{"base_url": "https://x.atlassian.net", "email": "a@b.c"}},
		{Name: "http", Type: "jira", Values: sources.Settings{"base_url": "http://x", "email": "a@b.c", "api_token": "in the file: ignored"}},
		{Name: "gh", Type: "github", Label: "Mine", Values: sources.Settings{"orgs": []any{"acme OR x"}}},
		{Name: "what", Type: "linear"},
	}}
	got, err := cfg.Instances(sources.Env{})
	if len(got) != 1 || got[0].Name != "ok-jira" || got[0].Label != "Jira" ||
		!reflect.DeepEqual(got[0].HideStatuses, []string{"Done"}) || !reflect.DeepEqual(got[0].StatusOrder, []string{"To Do"}) {
		t.Errorf("built: %+v", got)
	}
	for _, want := range []string{"no-token: API token is required", "http: ", "https://", "gh: ", "not a GitHub org", `what: unknown type "linear"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v lacks %q", err, want)
		}
	}
	if j, ok := got[0].Src.(*sources.Jira); !ok || j.BaseURL != "https://x.atlassian.net" || j.JQL != sources.DefaultJQL || j.Token != "tok" {
		t.Errorf("jira source: %+v", got[0].Src)
	}
}

func TestCheckName(t *testing.T) {
	cfg := Config{Sources: []Source{{Name: "jira"}}}
	for name, ok := range map[string]bool{"work-jira": true, "a_1": true, "jira": false, "Work": false, "": false, "a b": false, "-x": false} {
		if err := cfg.CheckName(name); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestThemeRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, Config{Theme: "mine", Sources: Defaults().Sources}); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil || got.Theme != "mine" || len(got.Sources) != 1 {
		t.Errorf("got %+v err=%v", got, err)
	}
}

func TestLoadTheme(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, "themes", name+".toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("ok", "accent = \"#00ff00\"\nsources = [\"#111\", \"#222222\"]\n")
	write("typo", "acent = \"#00ff00\"\n")
	write("bad", "accent = \"red\"\n")
	write("badsrc", "sources = [\"#111\", \"\"]\n")

	if th, err := LoadTheme(dir, ""); err != nil || !reflect.DeepEqual(th, Theme{}) {
		t.Errorf("built-in: %+v %v", th, err)
	}
	th, err := LoadTheme(dir, "ok")
	if err != nil || th.Accent != "#00ff00" || th.Text != "" || len(th.Sources) != 2 {
		t.Errorf("ok: %+v %v", th, err)
	}
	for _, name := range []string{"typo", "bad", "badsrc", "missing", "../ok"} {
		if _, err := LoadTheme(dir, name); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A source name written by hand that isn't a bare TOML key ("my jira")
// still saves as a file docket can read back.
func TestSaveQuotesOddNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := Config{Sources: []Source{{Name: "my jira", Type: "github", Values: sources.Settings{}}}}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil || len(got.Sources) != 1 || got.Sources[0].Name != "my jira" {
		t.Fatalf("reload: %+v, %v", got.Sources, err)
	}
}
