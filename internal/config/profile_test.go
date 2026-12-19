package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/alibori/docket-tui/internal/sources"
)

func TestUseProfile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Cleanup(func() { profile = "" })
	use := func(name string, create bool, wantErr string) {
		t.Helper()
		err := UseProfile(name, create)
		if (err == nil) != (wantErr == "") || err != nil && !strings.Contains(err.Error(), wantErr) {
			t.Errorf("UseProfile(%q, %v) = %v, want %q", name, create, err, wantErr)
		}
	}
	use("", false, "") // needs no config file: the first run writes it
	use("work", true, "")
	path := filepath.Join(ProfileDir(Dir()), "config.toml")
	if want := filepath.Join(dir, "docket", "profiles", "work", "config.toml"); path != want {
		t.Errorf("path %s, want %s", path, want)
	}
	if _, created, err := Load(path); !created || err != nil {
		t.Fatalf("created=%v err=%v", created, err)
	}
	use("work", false, "")
	use("work", true, "already a profile called work")
	use("wrok", false, "there is: default, work")
	use("../x", true, "lower-case")
	use("", true, "--create needs")
	use("default", true, "already a profile called default")
	use("default", false, "")
	if got := ProfileDir(Dir()); got != Dir() || Profile() != "" {
		t.Errorf("default profile: %q in %s", Profile(), got)
	}
}

// Sources of the same name in two profiles have their own secrets.
func TestProfileSecrets(t *testing.T) {
	keyring.MockInit()
	t.Setenv("JIRA_API_TOKEN", "")
	t.Cleanup(func() { profile = "" })
	f := sources.Field{Key: "api_token"}
	for _, p := range []string{"", "work"} {
		profile = p
		if err := SetSecret("jira", "api_token", "token-"+p); err != nil {
			t.Fatal(err)
		}
	}
	DeleteSecrets(Source{Name: "jira", Type: "jira"})
	if v, _ := Secret("jira", f); v != "" {
		t.Errorf("work: not deleted: %q", v)
	}
	profile = ""
	if v, _ := Secret("jira", f); v != "token-" {
		t.Errorf("default: %q", v)
	}
}

// A named profile ignores the default profile's token variables.
func TestProfileSecretEnv(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(func() { profile = "" })
	f := sources.Field{Key: "api_token", Env: "JIRA_API_TOKEN"}
	t.Setenv("JIRA_API_TOKEN", "shared")
	t.Setenv("DOCKET_JIRA_API_TOKEN", "default")
	t.Setenv("DOCKET_WORK_JIRA_API_TOKEN", "default's work-jira")
	t.Setenv("DOCKET_WORK__JIRA_API_TOKEN", "")
	profile = "work"
	if v, err := Secret("jira", f); v != "" || err != nil || SecretFromEnv("jira", f) != "" {
		t.Errorf("crossed over: %q %v", v, err)
	}
	t.Setenv("DOCKET_WORK__JIRA_API_TOKEN", "work")
	if v, _ := Secret("jira", f); v != "work" {
		t.Errorf("own variable: %q", v)
	}
	profile = ""
	if v, _ := Secret("jira", f); v != "default" {
		t.Errorf("default profile: %q", v)
	}
}
