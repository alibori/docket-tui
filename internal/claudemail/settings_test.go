package claudemail

import (
	"os"
	"path/filepath"
	"strings"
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

// The settings refuse write tools wherever they are, typos and unknown
// sign-ins; the file init writes is valid.
func TestSettings(t *testing.T) {
	good := Settings{Command: "sh", AllowedTools: []string{"mcp__s__get_thread"}}
	c, err := good.build("/bin/guard", "/tmp")
	if err != nil || c.AnyLogin || c.DraftTool != "" || c.MarkReadTool != "" || c.Guard != "/bin/guard" {
		t.Fatalf("built %+v, %v", c, err)
	}
	for name, change := range map[string]func(*Settings){
		"read tool":  func(s *Settings) { s.AllowedTools = []string{"mcp__s__send_message"} },
		"no tools":   func(s *Settings) { s.AllowedTools = nil },
		"draft tool": func(s *Settings) { s.DraftTool = "mcp__s__send_draft" },
		"mark read":  func(s *Settings) { s.MarkReadTool = "mcp__s__trash_thread" },
		"command":    func(s *Settings) { s.Command = "no-such-program-docket" },
		"sign in":    func(s *Settings) { s.SignIn = "api" },
	} {
		s := good
		change(&s)
		if _, err := s.build("/bin/guard", "/tmp"); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := good.build("", "/tmp"); err == nil {
		t.Error("built without the guard binary")
	}

	path := filepath.Join(t.TempDir(), "claude-mail.toml")
	for body, ok := range map[string]bool{
		strings.Replace(Template, `command = "claude"`, `command = "sh"`, 1):       true,
		"command = \"sh\"\nallowed_tools = [\"mcp__s__get\"]\nsign_in = \"any\"\n": true,
		"command = \"sh\"\nallowed_tool = [\"mcp__s__get\"]\n":                     false,
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path, "/bin/guard", "/tmp"); (err == nil) != ok {
			t.Errorf("%s: %v", body, err)
		}
	}
}
