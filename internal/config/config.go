// Package config loads and validates ~/.config/docket/config.toml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/BurntSushi/toml"
	"github.com/zalando/go-keyring"
)

// DefaultMailInterval is how often (minutes) Claude checks mail unless set.
const DefaultMailInterval = 30

const DefaultJQL = "assignee = currentUser() AND statusCategory != Done ORDER BY priority DESC"

type Config struct {
	Jira   Jira   `toml:"jira"`
	GitHub GitHub `toml:"github"`
	Claude Claude `toml:"claude"`
}

type Jira struct {
	BaseURL string `toml:"base_url"`
	Email   string `toml:"email"`
	JQL     string `toml:"jql"`
	// HideStatuses are hidden by the "Hide finished Jira" filter (on at start).
	HideStatuses []string `toml:"hide_statuses"`
	// StatusOrder orders the Jira tab's status sections within a stage.
	StatusOrder []string `toml:"status_order"`
	// APIToken never lives in the file: it comes from JIRA_API_TOKEN or the
	// OS keyring (see JiraToken).
	APIToken string `toml:"-"`
}

// Enabled reports whether Jira is configured at all.
func (j Jira) Enabled() bool { return j.BaseURL != "" }

type GitHub struct {
	Orgs []string `toml:"orgs"`
}

type Claude struct {
	Command         string   `toml:"command"`
	AllowedTools    []string `toml:"allowed_tools"`
	IntervalMinutes int      `toml:"interval_minutes"`
	DraftTool       string   `toml:"draft_tool"`
	MarkReadTool    string   `toml:"mark_read_tool"`
}

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// Split turns Command into leading VAR=value assignments and the program,
// like a shell alias: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude".
// $VARS and a leading ~ are expanded; quoting is not supported.
func (c Claude) Split() (env []string, program string, err error) {
	for _, f := range strings.Fields(c.Command) {
		switch {
		case program == "" && envAssign.MatchString(f):
			k, v, _ := strings.Cut(f, "=")
			env = append(env, k+"="+expandPath(v))
		case program == "":
			program = expandPath(f)
		default:
			return nil, "", fmt.Errorf("Claude command %q: only NAME=value settings and one program are allowed, so remove %q", c.Command, f)
		}
	}
	if program == "" {
		return nil, "", errors.New("Claude command can't be empty: use claude, or its full path")
	}
	return env, program, nil
}

func expandPath(s string) string {
	s = os.ExpandEnv(s)
	if s == "~" || strings.HasPrefix(s, "~/") {
		home, _ := os.UserHomeDir()
		s = home + s[1:]
	}
	return s
}

// Enabled reports whether the Claude source has any tools to work with.
func (c Claude) Enabled() bool { return len(c.AllowedTools) > 0 }

// Defaults is the config used for anything the file does not set.
func Defaults() Config {
	return Config{
		Jira:   Jira{JQL: DefaultJQL, HideStatuses: []string{"Done"}, StatusOrder: []string{}},
		GitHub: GitHub{Orgs: []string{}},
		Claude: Claude{Command: "claude", AllowedTools: []string{}, IntervalMinutes: DefaultMailInterval, DraftTool: DefaultDraftTool, MarkReadTool: DefaultMarkReadTool},
	}
}

var fileTmpl = template.Must(template.New("config").Funcs(template.FuncMap{"q": quote, "list": list}).Parse(`# docket configuration. Edit here or press "s" in docket.
# Sources with missing settings are simply skipped.

[jira]
# Your Jira Cloud site, e.g. "https://yourcompany.atlassian.net". Empty = Jira disabled.
base_url = {{q .Jira.BaseURL}}
email = {{q .Jira.Email}}
# The API token is kept in your OS keyring, not in this file: set it with "s"
# in docket. The JIRA_API_TOKEN environment variable overrides it.
# Create one at https://id.atlassian.com/manage-profile/security/api-tokens
# Which issues to show. Default: assigned to me and not Done.
jql = {{q .Jira.JQL}}
# Statuses hidden by the "Hide finished Jira" filter, which is on when docket
# starts (press f to turn it off). Matched by exact name, ignoring case.
hide_statuses = {{list .Jira.HideStatuses}}
# Order of the Jira tab's status sections. In-progress statuses always come
# before to-do ones; within each, these come first in this order, then the
# rest alphabetically. Exact names, ignoring case.
status_order = {{list .Jira.StatusOrder}}

[github]
# Token comes from "gh auth token", falling back to $GITHUB_TOKEN.
# Only show pull requests in these orgs/users. Empty = all.
orgs = {{list .GitHub.Orgs}}

[claude]
# The claude CLI to run: a name on $PATH or a full path, optionally after
# VAR=value assignments like a shell alias, e.g.
# command = "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude"
command = {{q .Claude.Command}}
# Read-only MCP tools the claude CLI may use to read your mail.
# Empty = mail extraction disabled. Run "claude mcp list" to see your servers.
# Never list tools that send, reply, draft, label, delete or modify anything.
# Example:
# allowed_tools = [
#   "mcp__claude_ai_Gmail__search_threads",
#   "mcp__claude_ai_Gmail__get_thread",
# ]
allowed_tools = {{list .Claude.AllowedTools}}
# Minutes between automatic mail checks (default 30). 0 = only on "R".
interval_minutes = {{.Claude.IntervalMinutes}}
# The only write tool docket ever gives Claude, and only when you press "D"
# on a mail to draft a reply: it saves a Gmail draft, never sends it.
# Empty = drafting off.
draft_tool = {{q .Claude.DraftTool}}
# Removes the UNREAD label when you press "I" on a mail. docket only lets it
# run on that one thread with that one label. Empty = off.
mark_read_tool = {{q .Claude.MarkReadTool}}
`))

// quote renders s as a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func list(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = quote(x)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// Dir returns $XDG_CONFIG_HOME/docket, defaulting to ~/.config/docket.
func Dir() string { return xdg("XDG_CONFIG_HOME", ".config") }

// StateDir returns $XDG_STATE_HOME/docket, defaulting to ~/.local/state/docket.
func StateDir() string { return xdg("XDG_STATE_HOME", ".local/state") }

func xdg(env, fallback string) string {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, "docket")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback, "docket")
}

// Load reads the config at path. If the file does not exist it writes one
// with the defaults and returns created=true. It does not validate and does
// not read the Jira token: see Validate and JiraToken.
func Load(path string) (cfg Config, created bool, err error) {
	cfg = Defaults()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := Save(path, cfg); err != nil {
			return cfg, false, err
		}
		created = true
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return cfg, created, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, created, nil
}

// Save writes cfg to path (atomically, mode 0600), comments included.
// Anything you added to the file by hand is replaced.
func Save(path string, cfg Config) error {
	var buf bytes.Buffer
	if err := fileTmpl.Execute(&buf, cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path) // CreateTemp files are already 0600
}

const keyringService, keyringUser = "docket", "jira-api-token"

// JiraToken returns $JIRA_API_TOKEN, else the token in the OS keyring, else "".
// The error is only for a keyring that cannot be reached.
func JiraToken() (string, error) {
	if tok := os.Getenv("JIRA_API_TOKEN"); tok != "" {
		return tok, nil
	}
	tok, err := keyring.Get(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return tok, err
}

// SetJiraToken stores the token in the OS keyring.
func SetJiraToken(tok string) error {
	return keyring.Set(keyringService, keyringUser, tok)
}

// Words that mark a tool as able to change something. Matched against the
// lower-cased tool name; any hit rejects the whole config.
var writeWords = []string{
	"send", "reply", "draft", "create", "update", "delete", "remove", "trash",
	"label", "archive", "modify", "edit", "write", "post", "forward", "mark",
	"move", "add", "set", "upload", "react", "schedule", "invite", "respond",
}

// githubName matches GitHub user/org logins (they go into a search query).
var githubName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

func (c Config) Validate() error {
	var errs []error
	if j := c.Jira; j.Enabled() {
		if !strings.HasPrefix(j.BaseURL, "https://") {
			errs = append(errs, errors.New("Jira URL must start with https://"))
		}
		if j.Email == "" || j.APIToken == "" {
			errs = append(errs, errors.New("Jira needs your email and an API token"))
		}
		if strings.TrimSpace(j.JQL) == "" {
			errs = append(errs, errors.New("jql in the [jira] section of the config file can't be empty"))
		}
	}
	for _, org := range c.GitHub.Orgs {
		if !githubName.MatchString(org) {
			errs = append(errs, fmt.Errorf("github.orgs: %q is not a GitHub org or user name", org))
		}
	}
	if _, _, err := c.Claude.Split(); err != nil {
		errs = append(errs, err)
	}
	if c.Claude.IntervalMinutes < 0 {
		errs = append(errs, errors.New("mail check interval can't be negative (0 = only when you press R)"))
	}
	for _, t := range c.Claude.AllowedTools {
		if err := checkReadOnlyTool(t); err != nil {
			errs = append(errs, err)
		}
	}
	if t := c.Claude.DraftTool; t != "" {
		if err := checkDraftTool(t); err != nil {
			errs = append(errs, err)
		}
	}
	if t := c.Claude.MarkReadTool; t != "" {
		if err := checkMarkReadTool(t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// checkReadOnlyTool is a guard, not a guarantee: it only allows MCP tools and
// rejects names that look like they write. The prompt is read-only too.
func checkReadOnlyTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") {
		return fmt.Errorf("claude.allowed_tools: %q is not an MCP tool (must start with mcp__)", name)
	}
	if strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("claude.allowed_tools: %q must be one exact tool name, no patterns", name)
	}
	// Only look at the tool part, not the server name ("mcp__<server>__<tool>").
	tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:])
	for _, w := range writeWords {
		if strings.Contains(tool, w) {
			return fmt.Errorf("claude.allowed_tools: %q looks like it can modify data (%q); only read-only tools are allowed", name, w)
		}
	}
	return nil
}

// DefaultDraftTool is the claude.ai Gmail connector's draft tool.
const DefaultDraftTool = "mcp__claude_ai_Gmail__create_draft"

// checkDraftTool allows one exact MCP tool whose name says it makes drafts
// and nothing else: no send, reply, delete, update and the like.
func checkDraftTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") || strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("claude.draft_tool: %q must be one exact MCP tool name (mcp__…)", name)
	}
	tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:])
	if !strings.Contains(tool, "draft") {
		return fmt.Errorf("claude.draft_tool: %q is not a draft tool", name)
	}
	for _, w := range writeWords {
		if w != "draft" && w != "create" && strings.Contains(tool, w) {
			return fmt.Errorf("claude.draft_tool: %q looks like it can do more than create a draft (%q)", name, w)
		}
	}
	return nil
}

// DefaultMarkReadTool is the claude.ai Gmail connector's label remover.
const DefaultMarkReadTool = "mcp__claude_ai_Gmail__unlabel_thread"

// checkMarkReadTool allows one exact MCP tool that removes labels. The
// guard also pins its input to one thread and the UNREAD label.
func checkMarkReadTool(name string) error {
	if !strings.HasPrefix(name, "mcp__") || strings.ContainsAny(name, " ,()*") {
		return fmt.Errorf("claude.mark_read_tool: %q must be one exact MCP tool name (mcp__…)", name)
	}
	if tool := strings.ToLower(name[strings.LastIndex(name, "__")+2:]); !strings.HasPrefix(tool, "unlabel") {
		return fmt.Errorf("claude.mark_read_tool: %q is not a tool that removes labels (unlabel_…)", name)
	}
	return nil
}
