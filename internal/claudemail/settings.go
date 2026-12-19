// Package claudemail reads and answers mail by running the user's own claude
// CLI, locked down. It is the docket-claude-mail add-on; docket itself
// doesn't use it.
package claudemail

import (
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/alibori/docket-tui/internal/proc"
)

// Settings is the add-on's settings file. What it leaves out is off.
type Settings struct {
	Command      string   `toml:"command"`
	AllowedTools []string `toml:"allowed_tools"`
	DraftTool    string   `toml:"draft_tool"`
	MarkReadTool string   `toml:"mark_read_tool"`
	SignIn       string   `toml:"sign_in"`
}

// Template is the settings file `docket-claude-mail init` writes.
const Template = `# docket-claude-mail: your mail in docket, read by your own claude CLI.

# How to start Claude: a name on $PATH or a full path, optionally after
# VAR=value settings like an alias: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude".
command = "claude"

# "subscription": run only on your claude.ai subscription, and refuse an API
# key, token or cloud provider wherever it comes from, so a run never costs
# extra. "any": whatever sign-in claude has; an API key is billed per use.
# The claude.ai connectors below need a claude.ai sign-in.
sign_in = "subscription"

# The tools Claude may use to read mail: list only ones you know are
# read-only. "claude mcp list" shows your servers.
allowed_tools = ["mcp__claude_ai_Gmail__search_threads", "mcp__claude_ai_Gmail__get_thread"]

# The tool that saves a reply draft (D in docket); it never sends. "" = off.
draft_tool = "mcp__claude_ai_Gmail__create_draft"

# The tool that removes the UNREAD label (I in docket). "" = off.
mark_read_tool = "mcp__claude_ai_Gmail__unlabel_thread"
`

// Load reads the settings file and checks every value. guard is this
// program's own path and dir a folder without project files.
func Load(path, guard, dir string) (Claude, error) {
	var s Settings
	md, err := toml.DecodeFile(path, &s)
	if err != nil {
		return Claude{}, err
	}
	if extra := md.Undecoded(); len(extra) > 0 { // a typo must not silently turn a limit off
		return Claude{}, fmt.Errorf("unknown setting %q", extra[0].String())
	}
	return s.build(guard, dir)
}

func (s Settings) build(guard, dir string) (Claude, error) {
	envs, prog, err := proc.SplitCommand(cmp.Or(s.Command, "claude"))
	if err != nil {
		return Claude{}, err
	}
	if _, err := exec.LookPath(prog); err != nil {
		return Claude{}, fmt.Errorf("can't find the program %q: check the spelling, or use its full path", prog)
	}
	signIn := cmp.Or(s.SignIn, "subscription")
	if signIn != "subscription" && signIn != "any" {
		return Claude{}, fmt.Errorf("sign_in is %q: it must be subscription or any", s.SignIn)
	}
	if len(s.AllowedTools) == 0 {
		return Claude{}, errors.New("allowed_tools is empty: list the tools that read your mail")
	}
	for _, t := range s.AllowedTools {
		if err := checkReadOnlyTool(t); err != nil {
			return Claude{}, err
		}
	}
	if s.DraftTool != "" {
		if err := checkDraftTool(s.DraftTool); err != nil {
			return Claude{}, err
		}
	}
	if s.MarkReadTool != "" {
		if err := checkMarkReadTool(s.MarkReadTool); err != nil {
			return Claude{}, err
		}
	}
	if guard == "" {
		return Claude{}, errors.New("can't find this program's own path for the tool guard")
	}
	return Claude{Program: prog, Env: envs, Tools: s.AllowedTools, DraftTool: s.DraftTool, MarkReadTool: s.MarkReadTool,
		Dir: dir, Guard: guard, AnyLogin: signIn == "any"}, nil
}

// Words that mark a tool as able to change something. Matched against the
// lower-cased tool name.
var writeWords = []string{
	"send", "reply", "draft", "create", "update", "delete", "remove", "trash",
	"label", "archive", "modify", "edit", "write", "post", "forward", "mark",
	"move", "add", "set", "upload", "react", "schedule", "invite", "respond",
}

// checkReadOnlyTool is a guard, not a guarantee: it only allows MCP tools and
// rejects names that look like they write. The prompt is read-only too.
func checkReadOnlyTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") {
		return fmt.Errorf("read tools: %q is not an MCP tool (must start with mcp__)", name)
	}
	if strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("read tools: %q must be one exact tool name, no patterns", name)
	}
	// Only look at the tool part, not the server name ("mcp__<server>__<tool>").
	tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:])
	for _, w := range writeWords {
		if strings.Contains(tool, w) {
			return fmt.Errorf("read tools: %q looks like it can modify data (%q); only read-only tools are allowed", name, w)
		}
	}
	return nil
}

// checkDraftTool allows one exact MCP tool whose name says it makes drafts
// and nothing else: no send, reply, delete, update and the like.
func checkDraftTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") || strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("draft tool: %q must be one exact MCP tool name (mcp__…)", name)
	}
	tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:])
	if !strings.Contains(tool, "draft") {
		return fmt.Errorf("draft tool: %q is not a draft tool", name)
	}
	for _, w := range writeWords {
		if w != "draft" && w != "create" && strings.Contains(tool, w) {
			return fmt.Errorf("draft tool: %q looks like it can do more than create a draft (%q)", name, w)
		}
	}
	return nil
}

// checkMarkReadTool allows one exact MCP tool that removes labels. The
// guard also pins its input to one thread and the UNREAD label.
func checkMarkReadTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") || strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("mark-read tool: %q must be one exact MCP tool name (mcp__…)", name)
	}
	if tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:]); !strings.HasPrefix(tool, "unlabel") {
		return fmt.Errorf("mark-read tool: %q is not a tool that removes labels (unlabel_…)", name)
	}
	return nil
}
