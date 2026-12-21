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

// Config is the whole config.toml.
type Config struct {
	Theme         string   // a file in Dir()/themes, without .toml; "" = the built-in one
	Notifications string   // one of the Notify… ways; "" or anything else = off
	NotifyNewMail bool     // also for mail that isn't known to need the user
	Sources       []Source // in file order
}

// Ways to show a desktop notification.
const (
	NotifyOff      = "off"
	NotifyTerminal = "terminal" // ask the terminal, which also works over SSH
	NotifySystem   = "system"   // ask the desktop of the computer docket runs on
)

// CheckNotifications says what is wrong with the notifications setting, if
// anything.
func (c Config) CheckNotifications() error {
	switch c.Notifications {
	case "", NotifyOff, NotifyTerminal, NotifySystem:
		return nil
	}
	return fmt.Errorf("notifications = %q: write off, terminal or system", c.Notifications)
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
func (c Config) Instances() ([]sources.Instance, error) {
	var out []sources.Instance
	var errs []error
	for _, s := range c.Sources {
		in, err := s.Instance(nil)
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
func (s Source) Instance(typed map[string]string) (sources.Instance, error) {
	t, ok := sources.TypeNamed(s.Type)
	if s.Type == "claude-mail" { // built in up to 0.4
		return sources.Instance{}, errors.New("docket no longer reads mail with Claude: delete this source and use an imap source instead (see the changelog)")
	}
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
	src, err := t.New(set)
	if err != nil {
		return sources.Instance{}, err
	}
	return sources.Instance{
		Name: s.Name, Label: cmp.Or(s.Label, t.Label), Src: src, OnDemand: set.Bool("on_demand"),
		Interval:     time.Duration(set.Int("interval_minutes")) * time.Minute,
		HideStatuses: set.List("hide_statuses"), StatusOrder: set.List("status_order"),
	}, nil
}

// ---- secrets ----

// Secret is source name's secret field f: from the environment (see
// SecretFromEnv), else the OS keyring, else "". The error is only for an
// unreachable keyring.
func Secret(name string, f sources.Field) (string, error) {
	if env := SecretFromEnv(name, f); env != "" {
		return os.Getenv(env), nil
	}
	v, err := keyring.Get(keyringService(), name+"."+f.Key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

// SecretFromEnv names the variable that overrides source name's secret f,
// if one is set: $DOCKET_<NAME>_<KEY>, else f.Env. A named profile reads only
// its own $DOCKET_<PROFILE>__<NAME>_<KEY>, so that a token set for one
// profile is never used in another.
func SecretFromEnv(name string, f sources.Field) string {
	vars := []string{secretEnv(name, f.Key), f.Env}
	if profile != "" {
		// Two underscores: DOCKET_WORK_JIRA_… is the default profile's work-jira.
		vars = []string{secretEnv(profile+"__"+name, f.Key)}
	}
	for _, v := range vars {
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
	return keyring.Set(keyringService(), name+"."+key, value)
}

// DeleteSecrets removes source s's secrets from the keyring (best effort).
func DeleteSecrets(s Source) {
	t, _ := sources.TypeNamed(s.Type)
	for _, f := range t.Fields {
		if f.Kind == sources.Secret {
			if err := keyring.Delete(keyringService(), s.Name+"."+f.Key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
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
// without sources (which to add is the user's choice) and returns
// created=true.
func Load(path string) (cfg Config, created bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return cfg, true, Save(path, cfg)
	}
	var raw struct {
		Theme         string
		Notifications string
		NotifyNewMail bool                      `toml:"notify_new_mail"`
		Sources       map[string]map[string]any `toml:"sources"`
	}
	md, err := toml.DecodeFile(path, &raw)
	if err != nil {
		return cfg, false, fmt.Errorf("%s: %w", path, err)
	}
	cfg.Theme, cfg.Notifications, cfg.NotifyNewMail = raw.Theme, raw.Notifications, raw.NotifyNewMail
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
# with "s"), or come from $DOCKET_<NAME>_<KEY>, e.g. DOCKET_WORK_JIRA_API_TOKEN
# (in a profile: $DOCKET_<PROFILE>__<NAME>_<KEY>, with two underscores).
#
# theme: "" for the built-in colours, or the name of a file in the themes
# folder of docket's config folder, which all profiles share, e.g. "mine"
# for ~/.config/docket/themes/mine.toml. A theme lists only the colours it
# changes, as "#rrggbb"; the rest stay built-in. Keys: text, soft, muted,
# line, selected, accent, error, and sources (a list, given to the sources
# in order). See the README for the built-in values.
`)
	fmt.Fprintf(&b, "theme = %s\n", quote(cfg.Theme))
	b.WriteString(`#
# notifications: "off", "terminal" (your terminal shows them, also over SSH)
# or "system" (notify-send on Linux, osascript on macOS). They tell you about
# what newly needs you, with its title, while docket is open but not in front.
# notify_new_mail: true for all new mail too, not only what needs a reply.
`)
	fmt.Fprintf(&b, "notifications = %s\n", quote(cmp.Or(cfg.Notifications, NotifyOff)))
	fmt.Fprintf(&b, "notify_new_mail = %t\n", cfg.NotifyNewMail)
	for _, s := range cfg.Sources {
		t, _ := sources.TypeNamed(s.Type)
		fmt.Fprintf(&b, "\n[sources.%s]\ntype = %s\n", tableKey(s.Name), quote(s.Type))
		if s.Label != "" {
			fmt.Fprintf(&b, "label = %s\n", quote(s.Label))
		}
		known := map[string]bool{}
		for _, f := range t.Fields {
			known[f.Key] = true
			if f.Hidden {
				continue
			}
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
