package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/BurntSushi/toml"
)

// Theme is a themes/<name>.toml file: the colours it changes from the
// built-in theme, as "#rrggbb"; "" (or no sources) keeps the built-in one.
type Theme struct {
	Text     string   `toml:"text"`
	Soft     string   `toml:"soft"`
	Muted    string   `toml:"muted"`
	Line     string   `toml:"line"`
	Selected string   `toml:"selected"`
	Accent   string   `toml:"accent"`
	Error    string   `toml:"error"`
	Sources  []string `toml:"sources"`
}

var hexColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// LoadTheme reads dir/themes/<name>.toml; name "" is the built-in theme.
func LoadTheme(dir, name string) (Theme, error) {
	var th Theme
	if name == "" {
		return th, nil
	}
	if !validName.MatchString(name) {
		return th, fmt.Errorf("theme %q: use lower-case letters, digits, - or _", name)
	}
	path := filepath.Join(dir, "themes", name+".toml")
	md, err := toml.DecodeFile(path, &th)
	if errors.Is(err, os.ErrNotExist) {
		return Theme{}, fmt.Errorf("theme %q: no file %s", name, path)
	}
	if err != nil {
		return Theme{}, fmt.Errorf("theme %s: %w", path, err)
	}
	if u := md.Undecoded(); len(u) > 0 {
		return Theme{}, fmt.Errorf("theme %s: unknown key %s", path, u[0])
	}
	check := map[string]string{"text": th.Text, "soft": th.Soft, "muted": th.Muted,
		"line": th.Line, "selected": th.Selected, "accent": th.Accent, "error": th.Error}
	for k, c := range check {
		if c != "" && !hexColor.MatchString(c) {
			return Theme{}, fmt.Errorf("theme %s: %s = %q is not a colour like \"#4169e2\"", path, k, c)
		}
	}
	for _, c := range th.Sources {
		if !hexColor.MatchString(c) {
			return Theme{}, fmt.Errorf("theme %s: sources: %q is not a colour like \"#4169e2\"", path, c)
		}
	}
	return th, nil
}
