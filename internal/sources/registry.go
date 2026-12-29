package sources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	Hidden                        bool   // Secret only: docket fills it in, so neither the form nor the file shows it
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

// Type is a kind of source docket can run, with the settings it takes.
type Type struct {
	Name, Label, About string
	Fields             []Field
	// New builds the source from complete settings (defaults filled in,
	// secrets resolved, required ones present) or says what is wrong.
	New func(s Settings) (Source, error)
}

// Types are the source types, in the order the settings form offers them.
var Types = []Type{jiraType, githubType, bitbucketType, imapType, icsType, commandType}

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

// intervalField is how often a source quick enough to check often refreshes.
var intervalField = Field{Key: "interval_minutes", Label: "Refresh (min)", Kind: Number, Default: "5",
	Help: "Minutes between automatic refreshes, besides at start and on r. 0 = only then."}

// issueFields are the display options every issue source has.
var issueFields = []Field{
	{Key: "hide_statuses", Label: "Hide statuses", Kind: List, Default: "Done",
		Help: "Statuses the \"Hide finished\" filter hides (on when docket starts), separated by commas. Exact names, any case."},
	{Key: "status_order", Label: "Status order", Kind: List,
		Help: "Statuses to list first in the Issues tab, in this order, within in-progress and to-do. Exact names, any case."},
}

var jiraType = Type{
	Name: "jira", Label: "Jira", About: "Jira Cloud or Data Center issues matched by a JQL search",
	Fields: append([]Field{
		{Key: "base_url", Label: "Site URL", Placeholder: "https://yourcompany.atlassian.net", Required: true,
			Help: "Your Jira address."},
		{Key: "data_center", Label: "Data Center", Kind: Bool, Default: "no",
			Help: "yes for a Jira your company runs itself (Data Center or Server, 8.14 or later); no for Jira Cloud."},
		{Key: "email", Label: "Email", Placeholder: "you@company.com",
			Help: "Jira Cloud: the email you sign in to Atlassian with. Data Center: leave it empty."},
		{Key: "api_token", Label: "API token", Kind: Secret, Required: true, Env: "JIRA_API_TOKEN", Placeholder: "paste your Atlassian API token",
			Help: "Jira Cloud: a classic API token, id.atlassian.com → Security → Create API token (not \"with scopes\"). Data Center: a personal access token, your profile → Personal Access Tokens."},
		{Key: "jql", Label: "JQL", Default: DefaultJQL,
			Help: "Which issues to show. Default: assigned to me and not done."},
		intervalField,
	}, issueFields...),
	New: func(s Settings) (Source, error) {
		url := strings.TrimRight(s.Str("base_url"), "/")
		if !strings.HasPrefix(url, "https://") {
			return nil, errors.New("the site URL must start with https://")
		}
		if s.Str("jql") == "" {
			return nil, errors.New("JQL can't be empty")
		}
		dc := s.Bool("data_center")
		if !dc && s.Str("email") == "" {
			return nil, errors.New("the email is required for Jira Cloud (for a Jira your company runs, set Data Center to yes)")
		}
		return &Jira{BaseURL: url, Email: s.Str("email"), Token: s.Str("api_token"), JQL: s.Str("jql"), DataCenter: dc}, nil
	},
}

// githubName matches GitHub user/org logins (they go into a search query).
var githubName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

var githubType = Type{
	Name: "github", Label: "GitHub", About: "pull requests waiting for your review, your own, and issues assigned to you",
	Fields: []Field{
		{Key: "orgs", Label: "Orgs", Kind: List, Placeholder: "all",
			Help: "Only show pull requests and issues in these orgs or users, separated by commas. Empty = all."},
		{Key: "issues", Label: "Assigned issues", Kind: Bool, Default: "yes",
			Help: "Also show the open issues assigned to you, in the Issues tab."},
		{Key: "team_reviews", Label: "Team reviews", Kind: Bool, Default: "no",
			Help: "Also show pull requests waiting for a review from one of your teams, not only from you."},
		{Key: "token", Label: "Token", Kind: Secret, Placeholder: "from gh auth token",
			Help: "Empty = the token of `gh auth login`, or $GITHUB_TOKEN. Needs read access to your repos."},
		{Key: "api_url", Label: "API URL", Placeholder: "https://api.github.com",
			Help: "For GitHub Enterprise Server: its API address, e.g. https://github.example.com/api/v3. Empty = github.com."},
		intervalField,
	},
	New: func(s Settings) (Source, error) {
		for _, org := range s.List("orgs") {
			if !githubName.MatchString(org) {
				return nil, fmt.Errorf("%q is not a GitHub org or user name", org)
			}
		}
		g := GitHub{Orgs: s.List("orgs"), Issues: s.Bool("issues"), Teams: s.Bool("team_reviews"), BaseURL: s.Str("api_url")}
		if g.BaseURL != "" && !strings.HasPrefix(g.BaseURL, "https://") {
			return nil, errors.New("the API URL must start with https://")
		}
		if tok := s.Str("token"); tok != "" {
			g.Token = func(context.Context) (string, error) { return tok, nil }
		}
		return g, nil
	},
}

// bitbucketName matches Bitbucket workspace and repo names (they go into a
// URL path, so one can't be only dots).
var bitbucketName = regexp.MustCompile(`^[A-Za-z0-9._-]*[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

var bitbucketType = Type{
	Name: "bitbucket", Label: "Bitbucket", About: "Bitbucket Cloud pull requests waiting for your review, and your own",
	Fields: []Field{
		{Key: "email", Label: "Email", Placeholder: "you@company.com", Required: true,
			Help: "The email you sign in to Atlassian with."},
		{Key: "api_token", Label: "API token", Kind: Secret, Required: true, Placeholder: "paste your Bitbucket API token",
			Help: "id.atlassian.com → Security → Create API token with scopes → Bitbucket, with read:user, read:repository and read:pullrequest. The token of a Jira source doesn't work here."},
		{Key: "workspace", Label: "Workspace", Placeholder: "acme", Required: true,
			Help: "The first part of your repos' addresses: acme in bitbucket.org/acme/web."},
		{Key: "repos", Label: "Repos", Kind: List, Placeholder: "the last updated ones",
			Help: "Only show pull requests in these repos, separated by commas, e.g. web, api. Empty = all of yours, and reviews in the 30 last updated repos you are a member of."},
		intervalField,
	},
	New: func(s Settings) (Source, error) {
		b := Bitbucket{Email: s.Str("email"), Token: s.Str("api_token"), Workspace: s.Str("workspace")}
		if !bitbucketName.MatchString(b.Workspace) {
			return nil, fmt.Errorf("%q is not a workspace: write only its name, like acme in bitbucket.org/acme/web", b.Workspace)
		}
		for _, r := range s.List("repos") {
			r = strings.TrimPrefix(r, b.Workspace+"/")
			if !bitbucketName.MatchString(r) {
				return nil, fmt.Errorf("%q is not a repo of %s: write only its name, like web in bitbucket.org/acme/web", r, b.Workspace)
			}
			b.Repos = append(b.Repos, r)
		}
		return b, nil
	},
}
