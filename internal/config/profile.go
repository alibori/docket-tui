package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// profile is the profile in use; "" is the default one, whose files and
// secrets are where they were before docket had profiles. UseProfile sets
// it once at startup, before anything reads it.
var profile string

// defaultProfile is what the profile without a name is called.
const defaultProfile = "default"

// UseProfile selects the profile that ProfileDir and the secrets belong to.
// A profile exists once it has a config.toml: an unknown name is an error
// unless create is set (Load then writes the file), so that a typo doesn't
// open an empty docket.
func UseProfile(name string, create bool) error {
	if name == "" && create {
		return errors.New("--create needs the new profile's name: docket --profile work --create")
	}
	if name == defaultProfile {
		name = ""
	}
	if name != "" && !validName.MatchString(name) { // it becomes a folder name
		return fmt.Errorf("profile %q: use lower-case letters, digits, - or _, like work", name)
	}
	_, err := os.Stat(filepath.Join(profileDir(Dir(), name), "config.toml"))
	switch {
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	case create && (err == nil || name == ""):
		return fmt.Errorf("there is already a profile called %s: leave out --create to open it", cmp.Or(name, defaultProfile))
	case !create && err != nil && name != "":
		return fmt.Errorf("no profile called %s (there is: %s). To make it, add --create", name, strings.Join(profiles(), ", "))
	}
	profile = name
	return nil
}

// Profile is the name of the profile in use, "" for the default one.
func Profile() string { return profile }

// ProfileDir is where the profile in use keeps its files under base, one
// of docket's folders: base itself for the default profile.
func ProfileDir(base string) string { return profileDir(base, profile) }

func profileDir(base, name string) string {
	if name == "" {
		return base
	}
	return filepath.Join(base, "profiles", name)
}

// profiles are the names of the existing profiles, the default one first.
func profiles() []string {
	out := []string{defaultProfile}
	files, _ := filepath.Glob(filepath.Join(Dir(), "profiles", "*", "config.toml")) // fails only on a bad pattern
	for _, f := range files {
		out = append(out, filepath.Base(filepath.Dir(f)))
	}
	return out
}

// keyringService is the keyring entry's service name: one per profile, so
// that sources of the same name in two profiles don't share a secret.
func keyringService() string {
	if profile == "" {
		return "docket"
	}
	return "docket/" + profile
}
