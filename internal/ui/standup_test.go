package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/standup"
)

// failingRecap is a source that can't tell what was finished.
type failingRecap struct{ sources.Demo }

func (failingRecap) Recap(context.Context, time.Time) ([]string, error) {
	return nil, errors.New("401 unauthorized")
}

// S writes the standup, y copies only its text, e edits it, and what the user
// wrote is still there after closing it.
func TestStandup(t *testing.T) {
	m, _, press, screen := mailUI(t, failingRecap{sources.Demo{Part: "mail"}})
	expect := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if s := screen(); !strings.Contains(s, w) {
				t.Fatalf("screen missing %q:\n%s", w, s)
			}
		}
	}
	cmd := press("S")
	expect("Asking your sources", "esc  close")
	feed(t, m, cmd)
	expect("Done since", "- Merged acme/web#85 Faster login page", "- Cookie banner copy",
		"Today", "- Fix login redirect loop on Safari (due ", "Needs attention", "- acme/app#301 Offline sync (CI ✗",
		"missing from Mail: 401 unauthorized", "y  copy", "e  edit")

	copied := press("y")
	if copied == nil {
		t.Fatal("y copied nothing")
	}
	if got := fmt.Sprint(copied()); !strings.Contains(got, "Merged acme/web#85") || strings.Contains(got, "401") {
		t.Errorf("copied %q", got)
	}

	// Bubble Tea runs the editor; here it is run by hand.
	t.Setenv("TMPDIR", t.TempDir())
	editor := filepath.Join(t.TempDir(), "ed")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\necho 'Pairing with Eve' >> \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", editor)
	edit := func() tea.Msg {
		t.Helper()
		file, ok := press("e")().(standupFileMsg)
		if !ok || file.err != nil {
			t.Fatalf("file = %+v", file)
		}
		ed, err := editorCmd(file.path)
		if err != nil {
			t.Fatal(err)
		}
		return readStandup(file.path, ed.Run())
	}
	*m, _ = (*m).Update(edit())
	expect("Pairing with Eve")
	press("esc")
	if strings.Contains(screen(), "Pairing with Eve") {
		t.Fatal("esc did not close the standup")
	}
	if cmd := press("S"); cmd != nil {
		t.Error("S wrote it anew over the user's text")
	}
	expect("Pairing with Eve")

	// The editor failed: the file stays, and its path shows.
	t.Setenv("EDITOR", "false")
	msg := edit().(standupEditedMsg)
	*m, _ = (*m).Update(msg)
	expect(msg.path)
	if _, err := os.Stat(msg.path); err != nil {
		t.Error(err)
	}

	// Closed while asking: the late answer changes nothing.
	cmd = press("r")
	press("esc")
	late := cmd()
	press("S")
	*m, _ = (*m).Update(late)
	expect("Asking your sources")
}

// On the smallest terminal the text doesn't fit: the footer has to say so.
func TestStandupScrollHint(t *testing.T) {
	m, _, press, screen := mailUI(t, nil)
	*m, _ = (*m).Update(tea.WindowSizeMsg{Width: minW, Height: minH})
	feed(t, m, press("S"))
	if s := screen(); strings.Contains(s, "Needs attention") || !strings.Contains(s, "scroll · ") {
		t.Errorf("no sign of the text below:\n%s", s)
	}
}

// Issues left out of Today are counted in the popup, but not copied.
func TestStandupTooMany(t *testing.T) {
	m, _, press, screen := mailUI(t, nil)
	press("S")
	*m, _ = (*m).Update(standupMsg{run: (*m).(Model).standup.run, report: standup.Report{Text: "Today", Doing: 75}})
	if s := screen(); !strings.Contains(s, "75 issues in progress, 5 shown: pick yours with p.") {
		t.Errorf("no count:\n%s", s)
	}
	if got := fmt.Sprint(press("y")()); got != "Today" {
		t.Errorf("copied %q", got)
	}
}
