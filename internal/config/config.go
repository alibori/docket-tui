// Package config loads and saves ~/.config/docket/config.toml: the
// configured sources, each a [sources.<name>] table, with their secrets in
// the OS keyring.
package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/zalando/go-keyring"

	"github.com/alibori/docket-tui/internal/sources"
)

// Source is one [sources.<name>] table.
type Source struct {
	Name   string // the table name: keys the source's items, sync state and secrets
	Type   string // a sources.Types name, e.g. "jira"
	Label  string // shown next to its items; "" = the type's label
	Values sources.Settings
}

type Config struct {
	Theme   string   // a file in Dir()/themes, without .toml; "" = the built-in one
	Sources []Source // in file order
}

// Defaults is the config of a first run: GitHub, which needs no settings
// when the gh CLI is logged in.
func Defaults() Config {
	return Config{Sources: []Source{{Name: "github", Type: "github", Values: sources.Settings{}}}}
}

// Find is the source called name, and its index (-1 if none).
func (c Config) Find(name string) (Source, int) {
	i := slices.IndexFunc(c.Sources, func(s Source) bool { return s.Name == name })
	if i < 0 {
		return Source{}, -1
	}
	return c.Sources[i], i
}

// Names are the sources' names, in file order.
func (c Config) Names() []string {
	out := make([]string, len(c.Sources))
	for i, s := range c.Sources {
		out[i] = s.Name
	}
	return out
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// CheckName says what is wrong with a new source name, if anything.
func (c Config) CheckName(name string) error {
	switch _, i := c.Find(name); {
	case !validName.MatchString(name):
		return errors.New("name: use lower-case letters, digits, - or _, like work-jira")
	case i >= 0:
		return fmt.Errorf("name: there is already a source called %s", name)
	}
	return nil
}

// Instances builds every source it can; the error says what is wrong with
// the others, which are left out.
func (c Config) Instances(env sources.Env) ([]sources.Instance, error) {
	var out []sources.Instance
	var errs []error
	for _, s := range c.Sources {
		in, err := s.Instance(env, nil)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
			continue
		}
		out = append(out, in)
	}
	return out, errors.Join(errs...)
}

// Instance builds this source. Secrets come from typed (form values not
// saved yet), else the environment, else the keyring.
func (s Source) Instance(env sources.Env, typed map[string]string) (sources.Instance, error) {
	t, ok := sources.TypeNamed(s.Type)
	if !ok {
		return sources.Instance{}, fmt.Errorf("unknown type %q", s.Type)
	}
	set := t.WithDefaults(s.Values)
	for _, f := range t.Fields {
		if f.Kind == sources.Secret {
			v := typed[f.Key]
			if v == "" {
				var err error
				if v, err = Secret(s.Name, f); err != nil {
					return sources.Instance{}, fmt.Errorf("%s: can't read the keyring: %w", f.Label, err)
				}
			}
			set[f.Key] = v
		}
		if f.Required && f.Format(set) == "" {
			return sources.Instance{}, fmt.Errorf("%s is required", f.Label)
		}
	}
	src, err := t.New(set, env)
	if err != nil {
		return sources.Instance{}, err
	}
	return sources.Instance{
		Name: s.Name, Label: cmp.Or(s.Label, t.Label), Src: src, OnDemand: t.OnDemand,
		Interval:     time.Duration(set.Int("interval_minutes")) * time.Minute,
		HideStatuses: set.List("hide_statuses"), StatusOrder: set.List("status_order"),
	}, nil
}

// ---- secrets ----

const keyringService = "docket"

// Secret is source name's secret field f: $DOCKET_<NAME>_<KEY>, else f.Env,
// else the OS keyring, else "". The error is only for an unreachable keyring.
func Secret(name string, f sources.Field) (string, error) {
	if v := os.Getenv(secretEnv(name, f.Key)); v != "" {
		return v, nil
	}
	if f.Env != "" {
		if v := os.Getenv(f.Env); v != "" {
			return v, nil
		}
	}
	v, err := keyring.Get(keyringService, name+"."+f.Key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

// SecretFromEnv names the variable that overrides source name's secret f,
// if one is set.
func SecretFromEnv(name string, f sources.Field) string {
	for _, v := range []string{secretEnv(name, f.Key), f.Env} {
		if v != "" && os.Getenv(v) != "" {
			return v
		}
	}
	return ""
}

func secretEnv(name, key string) string {
	return "DOCKET_" + strings.ToUpper(strings.NewReplacer("-", "_").Replace(name+"_"+key))
}

// SetSecret stores source name's secret key in the OS keyring.
func SetSecret(name, key, value string) error {
	return keyring.Set(keyringService, name+"."+key, value)
}

// DeleteSecrets removes source s's secrets from the keyring (best effort).
func DeleteSecrets(s Source) {
	t, _ := sources.TypeNamed(s.Type)
	for _, f := range t.Fields {
		if f.Kind == sources.Secret {
			if err := keyring.Delete(keyringService, s.Name+"."+f.Key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
				slog.Warn("keyring delete", "source", s.Name, "key", f.Key, "err", err)
			}
		}
	}
}

// ---- files ----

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
// with the defaults and returns created=true. A file from before named
// sources ([jira], [github], [claude]) is converted: the old one is kept as
// path + ".bak" and the Jira token moves to its new keyring entry.
func Load(path string) (cfg Config, created bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		cfg = Defaults()
		return cfg, true, Save(path, cfg)
	}
	var raw struct {
		Theme                string
		Sources              map[string]map[string]any `toml:"sources"`
		Jira, GitHub, Claude map[string]any
	}
	md, err := toml.DecodeFile(path, &raw)
	if err != nil {
		return cfg, false, fmt.Errorf("%s: %w", path, err)
	}
	if raw.Sources == nil && (raw.Jira != nil || raw.GitHub != nil || raw.Claude != nil) {
		cfg = migrate(raw.Jira, raw.GitHub, raw.Claude)
		return cfg, false, saveMigrated(path, cfg)
	}
	cfg.Theme = raw.Theme
	for _, k := range md.Keys() { // file order, which md.Keys keeps
		if len(k) != 2 || k[0] != "sources" || slices.ContainsFunc(cfg.Sources, func(s Source) bool { return s.Name == k[1] }) {
			continue
		}
		vals := raw.Sources[k[1]]
		s := Source{Name: k[1], Values: sources.Settings{}}
		s.Type, _ = vals["type"].(string)
		s.Label, _ = vals["label"].(string)
		for key, v := range vals {
			if key != "type" && key != "label" {
				s.Values[key] = v
			}
		}
		cfg.Sources = append(cfg.Sources, s)
	}
	return cfg, false, nil
}

// migrate converts the settings of docket before named sources.
func migrate(jira, github, claude map[string]any) Config {
	var cfg Config
	pick := func(from map[string]any, keys ...string) sources.Settings {
		s := sources.Settings{}
		for _, k := range keys {
			if v, ok := from[k]; ok {
				s[k] = v
			}
		}
		return s
	}
	if url, _ := jira["base_url"].(string); url != "" {
		cfg.Sources = append(cfg.Sources, Source{Name: "jira", Type: "jira",
			Values: pick(jira, "base_url", "email", "jql", "hide_statuses", "status_order")})
	}
	cfg.Sources = append(cfg.Sources, Source{Name: "github", Type: "github", Values: pick(github, "orgs")}) // it was always on
	if tools, _ := claude["allowed_tools"].([]any); len(tools) > 0 {
		cfg.Sources = append(cfg.Sources, Source{Name: "mail", Type: "claude-mail",
			Values: pick(claude, "command", "allowed_tools", "interval_minutes", "draft_tool", "mark_read_tool")})
	}
	return cfg
}

func saveMigrated(path string, cfg Config) error {
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
		return err
	}
	if _, i := cfg.Find("jira"); i >= 0 { // the token's old keyring entry
		tok, err := keyring.Get(keyringService, "jira-api-token")
		if err == nil && tok != "" {
			if err := SetSecret("jira", "api_token", tok); err != nil {
				return fmt.Errorf("move the Jira token in the keyring: %w", err)
			}
		}
	}
	slog.Info("config: converted to named sources", "backup", path+".bak")
	return Save(path, cfg)
}

// Save writes cfg to path (atomically, mode 0600), with comments that
// explain every setting. Anything you added to the file by hand other than
// settings, such as comments, is replaced.
func Save(path string, cfg Config) error {
	var b bytes.Buffer
	b.WriteString(`# docket configuration. Edit here or press "s" in docket.
#
# Each [sources.<name>] table is one source; <name> is yours to choose (it
# keys the source's items, so keep it once chosen). Several of one type are
# fine, e.g. [sources.work-jira] and [sources.client-jira]. Types:
`)
	for _, t := range sources.Types {
		fmt.Fprintf(&b, "#   %-12s %s\n", t.Name, t.About)
	}
	b.WriteString(`#
# Tokens are never written here: they are kept in your OS keyring (set them
# with "s"), or come from $DOCKET_<NAME>_<KEY>, e.g. DOCKET_WORK_JIRA_API_TOKEN.
#
# theme: "" for the built-in colours, or the name of a file in the themes
# folder next to this one, e.g. "mine" for themes/mine.toml. A theme lists
# only the colours it changes, as "#rrggbb"; the rest stay built-in. Keys:
# text, soft, muted, line, selected, accent, error, and sources (a list,
# given to the sources in order). See the README for the built-in values.
`)
	fmt.Fprintf(&b, "theme = %s\n", quote(cfg.Theme))
	for _, s := range cfg.Sources {
		t, _ := sources.TypeNamed(s.Type)
		fmt.Fprintf(&b, "\n[sources.%s]\ntype = %s\n", tableKey(s.Name), quote(s.Type))
		if s.Label != "" {
			fmt.Fprintf(&b, "label = %s\n", quote(s.Label))
		}
		known := map[string]bool{}
		for _, f := range t.Fields {
			known[f.Key] = true
			comment(&b, f.Help)
			if f.Kind == sources.Secret {
				fmt.Fprintf(&b, "# %s: kept in your OS keyring, not here.\n", f.Key)
				continue
			}
			v, ok := s.Values[f.Key]
			if !ok {
				v, _ = f.Parse(f.Default)
			}
			fmt.Fprintf(&b, "%s = %s\n", f.Key, value(v))
		}
		var extra []string // keys the type doesn't know: kept as they were
		for k := range s.Values {
			if !known[k] {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		for _, k := range extra {
			fmt.Fprintf(&b, "%s = %s\n", k, value(s.Values[k]))
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(b.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path) // CreateTemp files are already 0600
}

// comment writes text as # lines of at most 76 columns.
func comment(b *bytes.Buffer, text string) {
	line := "#"
	for _, w := range strings.Fields(text) {
		if len(line)+1+len(w) > 76 && line != "#" {
			b.WriteString(line + "\n")
			line = "#"
		}
		line += " " + w
	}
	if line != "#" {
		b.WriteString(line + "\n")
	}
}

// value renders a setting as TOML.
func value(v any) string {
	switch v := v.(type) {
	case string:
		return quote(v)
	case []string:
		return list(v)
	case []any:
		var xs []string
		for _, x := range v {
			xs = append(xs, fmt.Sprint(x))
		}
		return list(xs)
	case int, int64, float64, bool:
		return fmt.Sprint(v)
	case nil:
		return `""`
	}
	return quote(fmt.Sprint(v))
}

// bareKey matches what TOML allows as a key without quotes.
var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// tableKey renders a source name as a TOML key: bare if it can be, else
// quoted, so a name written by hand ("my jira") still saves as valid TOML.
func tableKey(name string) string {
	if bareKey.MatchString(name) {
		return name
	}
	return quote(name)
}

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
