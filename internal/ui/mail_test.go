package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// writtenMail is demo mail whose replies the user writes, like imap's.
type writtenMail struct {
	sources.Demo
	saved *string
	err   error
}

func (writtenMail) Quote(context.Context, string) (string, error) { return "\n\n> Hi\n", nil }

func (w writtenMail) Draft(_ context.Context, _, text string) (sources.Draft, error) {
	if w.err != nil {
		return sources.Draft{}, w.err
	}
	*w.saved = text
	return sources.Draft{To: "marta@example.com", Body: text}, nil
}

// mailUI is the Inbox on demo items, with src as the mail source if not nil.
func mailUI(t *testing.T, src sources.Source) (m *tea.Model, st *store.Store, press func(string) tea.Cmd, screen func() string) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	syncDemo(t, st)
	srcs := sources.DemoInstances()
	if src != nil {
		srcs[2].Src = src
	}
	var ui tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return srcs, nil }})
	press = func(k string) (cmd tea.Cmd) {
		msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		ui, cmd = ui.Update(msg)
		return cmd
	}
	screen = func() string { return ansi.Strip(ui.View().Content) }
	ui, _ = ui.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	ui, _ = ui.Update(ui.(Model).load())
	return &ui, st, press, screen
}

// feed runs cmd (the first one of a batch) and hands its message to the UI.
func feed(t *testing.T, m *tea.Model, cmd tea.Cmd) (next tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing was started")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	*m, next = (*m).Update(msg)
	return next
}

// stuckMail is demo mail that can't be marked read.
type stuckMail struct{ sources.Demo }

func (stuckMail) MarkRead(context.Context, string) error { return errors.New("no connection") }

// I takes a message off the list at once, and a check that ends meanwhile
// doesn't show it again; if the server fails, it comes back, and what is
// being read stays.
func TestMarkReadAtOnce(t *testing.T) {
	m, _, press, screen := mailUI(t, stuckMail{})
	press("4")
	press("enter")
	first, _ := (*m).(Model).selected()
	before := len((*m).(Model).items)
	gone := func() bool {
		return !slices.ContainsFunc((*m).(Model).items, func(it model.Item) bool { return it.ID == first.ID })
	}
	cmd := press("I")
	next := (*m).(Model).detailID
	if !gone() || next == first.ID || !strings.Contains(screen(), "Marking “"+first.Title+"” as read…") {
		t.Fatalf("right after I:\n%s", screen())
	}
	feed(t, m, (*m).(Model).load)
	if !gone() {
		t.Error("a check brought it back")
	}
	feed(t, m, feed(t, m, cmd))
	if n := len((*m).(Model).items); n != before || !strings.Contains(screen(), "no connection") {
		t.Errorf("after failing: %d items, want %d:\n%s", n, before, screen())
	}
	if it, _ := (*m).(Model).selected(); it.ID != next || (*m).(Model).detailID != next {
		t.Errorf("the popup moved from %s to %s", next, it.ID)
	}
}

// # moves a message to the trash and drops it from the list.
func TestDeleteMail(t *testing.T) {
	m, st, press, screen := mailUI(t, nil)
	press("#")
	if s := screen(); !strings.Contains(s, "Only messages can be deleted") {
		t.Fatalf("# on an issue:\n%s", s)
	}
	press("4")
	if s := screen(); !strings.Contains(s, "#  delete") {
		t.Errorf("no hint:\n%s", s)
	}
	before, _ := st.Items()
	cmd := press("#")
	if s := screen(); !strings.Contains(s, "Deleting “") || !strings.Contains(s, "updating 1 message…") {
		t.Errorf("while deleting:\n%s", s)
	}
	if quit := press("q"); quit != nil {
		t.Error("q quit while deleting")
	}
	feed(t, m, cmd)
	if s := screen(); !strings.Contains(s, "to the trash") {
		t.Errorf("after deleting:\n%s", s)
	}
	if after, _ := st.Items(); len(after) != len(before)-1 {
		t.Errorf("%d items, had %d", len(after), len(before))
	}
}

// L asks for a label; the message stays listed.
func TestLabelMail(t *testing.T) {
	m, st, press, screen := mailUI(t, nil)
	press("4")
	before, _ := st.Items()
	press("L")
	if s := screen(); !strings.Contains(s, "Label ") || !strings.Contains(s, "esc  cancel") {
		t.Fatalf("no prompt:\n%s", s)
	}
	press("esc")
	if s := screen(); strings.Contains(s, "esc  cancel") {
		t.Fatalf("esc did not cancel:\n%s", s)
	}
	press("L")
	press("W")
	press("k")
	feed(t, m, press("enter"))
	if s := screen(); !strings.Contains(s, "Labelled “Reply to Marta about the Q1 estimate” as “Wk”") {
		t.Errorf("after labelling:\n%s", s)
	}
	if after, _ := st.Items(); len(after) != len(before) {
		t.Errorf("%d items, had %d", len(after), len(before))
	}
	// A server without labels says so, and the footer doesn't offer them.
	_, _, press, screen = mailUI(t, sources.IMAP{})
	press("4")
	if s := screen(); strings.Contains(s, "L  label") {
		t.Errorf("label offered:\n%s", s)
	}
	press("L")
	if s := screen(); !strings.Contains(s, "has no labels") {
		t.Errorf("L without labels:\n%s", s)
	}
}

// D opens the editor on the quoted mail, for a source whose replies the
// user writes; what was written is saved, or kept if that fails.
func TestWriteReply(t *testing.T) {
	editor := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\n{ echo Yes; cat \"$1\"; } > \"$1.new\" && mv \"$1.new\" \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("TMPDIR", t.TempDir())

	for _, c := range []struct {
		name, editor string
		err          error
		want         string // on screen
		saved, kept  bool
	}{
		{"written", editor, nil, "Draft saved for", true, false},
		{"unchanged", "true", nil, "No reply written", false, false},
		{"not saved", editor, errors.New("server is down"), "server is down", false, true},
		{"editor fails", "false", nil, "exit status 1", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("EDITOR", c.editor)
			var saved string
			m, _, press, screen := mailUI(t, writtenMail{sources.Demo{Part: "mail"}, &saved, c.err})
			press("4")
			cmd := press("D")
			if cmd == nil || strings.Contains(screen(), "Reply instructions") {
				t.Fatalf("D did not start a reply:\n%s", screen())
			}
			file, ok := cmd().(replyFileMsg)
			if !ok || file.err != nil {
				t.Fatalf("file = %+v", file)
			}
			var open tea.Cmd
			if *m, open = (*m).Update(file); open == nil {
				t.Fatal("no editor opened")
			}
			// Bubble Tea runs the editor; here it is run by hand.
			ed, err := editorCmd(file.path)
			if err != nil {
				t.Fatal(err)
			}
			var save tea.Cmd
			*m, save = (*m).Update(replyWrittenMsg{it: file.it, path: file.path, quote: file.quote, err: ed.Run()})
			if save != nil {
				feed(t, m, save)
			}
			if s := screen(); !strings.Contains(s, c.want) || (c.kept && !strings.Contains(s, file.path)) {
				t.Errorf("want %q (kept %v) in:\n%s", c.want, c.kept, s)
			}
			if got := saved == "Yes\n\n\n> Hi\n"; got != c.saved {
				t.Errorf("saved %q", saved)
			}
			if _, err := os.Stat(file.path); (err == nil) != c.kept {
				t.Errorf("file kept: %v, want %v", err == nil, c.kept)
			}
			if n := len((*m).(Model).drafting); n != 0 {
				t.Errorf("%d still drafting", n)
			}
		})
	}
}

// A reply that wasn't saved is in a file: its whole path shows, also with the
// long temporary folders of macOS on a normal terminal.
func TestKeptReplyPathFits(t *testing.T) {
	m, st, _, screen := mailUI(t, nil)
	*m, _ = (*m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	items, err := st.Items()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(items, func(it model.Item) bool { return it.Kind == model.KindMessage })
	const path = "/var/folders/df/7tq0w1x53kz8v9_2m4n6p8r00000gn/T/docket-reply-1234567890.txt"
	var save tea.Cmd
	*m, save = (*m).Update(replyWrittenMsg{it: items[i], path: path, err: errors.New("exit status 1")})
	feed(t, m, save)
	if s := screen(); !strings.Contains(s, path) {
		t.Errorf("the path is cut:\n%s", s)
	}
}

// A mail's many keys don't push the Agenda's view keys out of the footer.
func TestViewHintWithMail(t *testing.T) {
	m, _, press, screen := mailUI(t, nil)
	*m, _ = (*m).Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press("j") // past today's two meetings and the overdue issue: the overdue mail
	press("j")
	press("j")
	if s := screen(); !strings.Contains(s, "Mail · needs your reply") || !strings.Contains(s, "← →  day") {
		t.Errorf("no view keys with a mail selected:\n%s", s)
	}
}
