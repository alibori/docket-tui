package sources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// FieldKind says how a setting is typed in the form and stored.
type FieldKind int

const (
	Text   FieldKind = iota
	Secret           // kept in the OS keyring, never in the config file
	List             // comma-separated in the form, an array in the file
	Number           // a whole number, 0 or more
	Bool             // yes or no in the form, true or false in the file
)

// Field is one setting of a source type.
type Field struct {
	Key, Label, Help, Placeholder string
	Kind                          FieldKind
	Default                       string // as typed in the form; "" = none
	Required                      bool
	Env                           string // Secret only: a variable that overrides it
}

// Settings are one source's values by field key: string, []string, int or bool
// (as set by the form), or what the config file decoded ([]any, int64).
type Settings map[string]any

// Str is the text setting key, trimmed; "" if unset.
func (s Settings) Str(key string) string {
	v, _ := s[key].(string)
	return strings.TrimSpace(v)
}

// List is the list setting key; nil if unset.
func (s Settings) List(key string) []string {
	var out []string
	switch v := s[key].(type) {
	case []string:
		out = v
	case []any:
		for _, x := range v {
			if x, ok := x.(string); ok {
				out = append(out, x)
			}
		}
	}
	return out
}

// Int is the number setting key; 0 if unset.
func (s Settings) Int(key string) int {
	switch v := s[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// Bool is the yes/no setting key; false if unset.
func (s Settings) Bool(key string) bool {
	v, _ := s[key].(bool)
	return v
}

// Parse turns what was typed in the form into a setting value.
func (f Field) Parse(typed string) (any, error) {
	typed = strings.TrimSpace(typed)
	switch f.Kind {
	case List:
		out := []string{}
		for _, x := range strings.Split(typed, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
		return out, nil
	case Number:
		if typed == "" {
			typed = f.Default
		}
		n, err := strconv.Atoi(typed)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s: write a whole number, like %s", f.Label, cmp.Or(f.Default, "10"))
		}
		return n, nil
	case Bool:
		switch strings.ToLower(cmp.Or(typed, f.Default)) {
		case "yes", "y", "true":
			return true, nil
		case "no", "n", "false", "":
			return false, nil
		}
		return nil, fmt.Errorf("%s: write yes or no", f.Label)
	}
	return typed, nil
}

// Format shows a setting value as it is typed in the form.
func (f Field) Format(s Settings) string {
	switch f.Kind {
	case List:
		return strings.Join(s.List(f.Key), ", ")
	case Number:
		if _, ok := s[f.Key]; !ok {
			return f.Default
		}
		return strconv.Itoa(s.Int(f.Key))
	case Bool:
		if s.Bool(f.Key) {
			return "yes"
		}
		return "no"
	}
	return s.Str(f.Key)
}

// Env is what building a source may need from the running program.
type Env struct {
	Exe      string // docket's own binary, run as the Claude tool guard
	StateDir string // a working directory without project files
}

// Type is a kind of source docket can run, with the settings it takes.
type Type struct {
	Name, Label, About string
	Fields             []Field
	// OnDemand types refresh only on R and their interval (slow or costly).
	// Others may offer it as a Bool field called on_demand.
	OnDemand bool
	// New builds the source from complete settings (defaults filled in,
	// secrets resolved, required ones present) or says what is wrong.
	New func(s Settings, env Env) (Source, error)
}

// Types are the source types, in the order the settings form offers them.
var Types = []Type{jiraType, githubType, imapType, claudeMailType, commandType}

// TypeNamed is the type called name.
func TypeNamed(name string) (Type, bool) {
	for _, t := range Types {
		if t.Name == name {
			return t, true
		}
	}
	return Type{}, false
}

// WithDefaults is s with the fields' defaults for what it doesn't set.
func (t Type) WithDefaults(s Settings) Settings {
	out := Settings{}
	for k, v := range s {
		out[k] = v
	}
	for _, f := range t.Fields {
		if _, ok := out[f.Key]; !ok && f.Default != "" && f.Kind != Secret {
			v, err := f.Parse(f.Default)
			if err == nil {
				out[f.Key] = v
			}
		}
	}
	return out
}

// ---- built-in types ----

// DefaultJQL shows issues assigned to me that are not done.
const DefaultJQL = "assignee = currentUser() AND statusCategory != Done ORDER BY priority DESC"

// issueFields are the display options every issue source has.
var issueFields = []Field{
	{Key: "hide_statuses", Label: "Hide statuses", Kind: List, Default: "Done",
		Help: "Statuses the \"Hide finished\" filter hides (on when docket starts), separated by commas. Exact names, any case."},
	{Key: "status_order", Label: "Status order", Kind: List,
		Help: "Statuses to list first in the Issues tab, in this order, within in-progress and to-do. Exact names, any case."},
}

var jiraType = Type{
	Name: "jira", Label: "Jira", About: "Jira Cloud issues matched by a JQL search",
	Fields: append([]Field{
		{Key: "base_url", Label: "Site URL", Placeholder: "https://yourcompany.atlassian.net", Required: true,
			Help: "Your Jira Cloud address."},
		{Key: "email", Label: "Email", Placeholder: "you@company.com", Required: true,
			Help: "The email you sign in to Atlassian with."},
		{Key: "api_token", Label: "API token", Kind: Secret, Required: true, Env: "JIRA_API_TOKEN", Placeholder: "paste your Atlassian API token",
			Help: "A classic API token: id.atlassian.com → Security → Create API token (not \"with scopes\")."},
		{Key: "jql", Label: "JQL", Default: DefaultJQL,
			Help: "Which issues to show. Default: assigned to me and not done."},
	}, issueFields...),
	New: func(s Settings, _ Env) (Source, error) {
		url := strings.TrimRight(s.Str("base_url"), "/")
		if !strings.HasPrefix(url, "https://") {
			return nil, errors.New("the site URL must start with https://")
		}
		if s.Str("jql") == "" {
			return nil, errors.New("JQL can't be empty")
		}
		return &Jira{BaseURL: url, Email: s.Str("email"), Token: s.Str("api_token"), JQL: s.Str("jql")}, nil
	},
}

// githubName matches GitHub user/org logins (they go into a search query).
var githubName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

var githubType = Type{
	Name: "github", Label: "GitHub", About: "pull requests waiting for your review, and your own",
	Fields: []Field{
		{Key: "orgs", Label: "Orgs", Kind: List, Placeholder: "all",
			Help: "Only show pull requests in these orgs or users, separated by commas. Empty = all."},
		{Key: "token", Label: "Token", Kind: Secret, Placeholder: "from gh auth token",
			Help: "Empty = the token of `gh auth login`, or $GITHUB_TOKEN. Needs read access to your repos."},
		{Key: "api_url", Label: "API URL", Placeholder: "https://api.github.com",
			Help: "For GitHub Enterprise Server: its API address, e.g. https://github.example.com/api/v3. Empty = github.com."},
	},
	New: func(s Settings, _ Env) (Source, error) {
		for _, org := range s.List("orgs") {
			if !githubName.MatchString(org) {
				return nil, fmt.Errorf("%q is not a GitHub org or user name", org)
			}
		}
		g := GitHub{Orgs: s.List("orgs"), BaseURL: s.Str("api_url")}
		if g.BaseURL != "" && !strings.HasPrefix(g.BaseURL, "https://") {
			return nil, errors.New("the API URL must start with https://")
		}
		if tok := s.Str("token"); tok != "" {
			g.Token = func(context.Context) (string, error) { return tok, nil }
		}
		return g, nil
	},
}

// DefaultMailInterval is how often (minutes) Claude checks mail unless set.
const DefaultMailInterval = 30

// Default draft and mark-read tools: the claude.ai Gmail connector's.
const (
	DefaultDraftTool    = "mcp__claude_ai_Gmail__create_draft"
	DefaultMarkReadTool = "mcp__claude_ai_Gmail__unlabel_thread"
)

var claudeMailType = Type{
	Name: "claude-mail", Label: "Mail", OnDemand: true,
	About: "your unread mail, read by the claude CLI through a mail connector",
	Fields: []Field{
		{Key: "command", Label: "Claude command", Default: "claude", Required: true,
			Help: "How to start Claude: a name on $PATH or a full path, optionally after VAR=value settings like an alias, e.g. CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude. Shell aliases themselves don't work here."},
		{Key: "allowed_tools", Label: "Read tools", Kind: List, Required: true,
			Placeholder: "mcp__claude_ai_Gmail__search_threads, mcp__claude_ai_Gmail__get_thread",
			Help:        "Read-only MCP tools Claude may use to read your mail, separated by commas; include the one that fetches a whole thread (…get_thread) to read mail in docket. `claude mcp list` shows your servers. Tools that send, reply, draft, label or delete are refused."},
		{Key: "interval_minutes", Label: "Check every (min)", Kind: Number, Default: strconv.Itoa(DefaultMailInterval),
			Help: "Minutes between automatic mail checks. 0 = only when you press R."},
		{Key: "draft_tool", Label: "Draft tool", Default: DefaultDraftTool,
			Help: "The tool that saves a reply draft when you press D (never sends). Empty = drafting off."},
		{Key: "mark_read_tool", Label: "Mark-read tool", Default: DefaultMarkReadTool,
			Help: "The tool that removes the UNREAD label when you press I; docket lets it touch only that thread and label. Empty = off."},
	},
	New: func(s Settings, env Env) (Source, error) {
		envs, prog, err := SplitCommand(s.Str("command"))
		if err != nil {
			return nil, err
		}
		if _, err := exec.LookPath(prog); err != nil {
			return nil, fmt.Errorf("can't find the program %q: check the spelling, or use its full path", prog)
		}
		for _, t := range s.List("allowed_tools") {
			if err := checkReadOnlyTool(t); err != nil {
				return nil, err
			}
		}
		if t := s.Str("draft_tool"); t != "" {
			if err := checkDraftTool(t); err != nil {
				return nil, err
			}
		}
		if t := s.Str("mark_read_tool"); t != "" {
			if err := checkMarkReadTool(t); err != nil {
				return nil, err
			}
		}
		if env.Exe == "" {
			return nil, errors.New("can't find docket's own binary for the tool guard")
		}
		return Claude{Program: prog, Env: envs, Tools: s.List("allowed_tools"), DraftTool: s.Str("draft_tool"),
			MarkReadTool: s.Str("mark_read_tool"), Dir: env.StateDir, Guard: env.Exe}, nil
	},
}

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// SplitCommand turns a command line into leading VAR=value assignments and
// the program, like a shell alias: "CLAUDE_CONFIG_DIR=$HOME/.claude-alt claude".
// $VARS and a leading ~ are expanded; quoting is not supported, and nothing
// may follow the program.
func SplitCommand(command string) (env []string, program string, err error) {
	env, program, _, err = splitCommandLine(command, false)
	return env, program, err
}

// splitCommandLine is SplitCommand, plus the arguments after the program
// when withArgs (expanded the same way).
func splitCommandLine(command string, withArgs bool) (env []string, program string, args []string, err error) {
	for _, f := range strings.Fields(command) {
		switch {
		case program == "" && envAssign.MatchString(f):
			k, v, _ := strings.Cut(f, "=")
			env = append(env, k+"="+expandPath(v))
		case program == "":
			program = expandPath(f)
		case withArgs:
			args = append(args, expandPath(f))
		default:
			return nil, "", nil, fmt.Errorf("command %q: only NAME=value settings and one program are allowed, so remove %q", command, f)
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
