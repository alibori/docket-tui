package ui

import (
	"fmt"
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

// sent prints the messages cmd ends in.
func sent(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	msg := cmd()
	b, ok := msg.(tea.BatchMsg)
	if !ok {
		return fmt.Sprintf("%+v\n", msg)
	}
	out := ""
	for _, c := range b {
		out += sent(c)
	}
	return out
}

// A sync that brings something notifies, unless notifications are off or
// the user is looking at docket.
func TestNotifyAfterSync(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// after is what the end of a sync sends, once msgs have arrived.
	after := func(how string, msgs ...tea.Msg) string {
		var m tea.Model = New(Options{Store: st, Config: config.Config{Notifications: how},
			Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
		for _, msg := range msgs {
			m, _ = m.Update(msg)
		}
		done := make(chan struct{})
		m.(Model).running["demo"] = syncRun{done: done}
		_, cmd := m.Update(syncDoneMsg{source: "demo", done: done, notify: []model.Item{{Kind: model.KindReview, Title: "Review me"}}})
		return sent(cmd)
	}
	const popup = "Body:Review me"
	if got := after(config.NotifyTerminal); !strings.Contains(got, popup) {
		t.Errorf("focus unknown: no notification in %s", got)
	}
	if got := after(config.NotifyTerminal, tea.FocusMsg{}, tea.BlurMsg{}); !strings.Contains(got, popup) {
		t.Errorf("in the background: no notification in %s", got)
	}
	if got := after(config.NotifyTerminal, tea.FocusMsg{}); strings.Contains(got, popup) {
		t.Error("notified while the user was looking")
	}
	for _, how := range []string{"", config.NotifyOff, "loud"} {
		if got := after(how); strings.Contains(got, popup) {
			t.Errorf("notified with notifications = %q", how)
		}
	}
}

// New mail notifies only if the user asked for that, unless it needs a reply.
func TestNotifyNewMail(t *testing.T) {
	items := []model.Item{{Kind: model.KindMessage, Title: "Newsletter"}, {Kind: model.KindMessage, Status: model.AskReply, Title: "Reply to Marta"}}
	for on, want := range map[bool]string{false: "Body:Reply to Marta", true: "Body:Newsletter · Reply to Marta"} {
		m := Model{cfg: config.Config{Notifications: config.NotifyTerminal, NotifyNewMail: on}}
		if got := sent(m.notify("mail", items)); !strings.Contains(got, want) {
			t.Errorf("new mail %v: %q, want %q", on, got, want)
		}
		if got := sent(m.notify("mail", items[:1])); (got != "") != on {
			t.Errorf("new mail %v: a newsletter alone sent %q", on, got)
		}
	}
	if items[0].Title != "Newsletter" {
		t.Error("notify changed the caller's items")
	}
}

func TestNotifyText(t *testing.T) {
	items := []model.Item{{Title: "A"}, {Title: "B"}, {Title: "C"}, {Title: "D"}, {Title: "E"}}
	for n, want := range map[int]string{1: "Work|A", 2: "Work: 2 new|A · B", 5: "Work: 5 new|A · B · C · 2 more"} {
		if title, body := notifyText("Work", items[:n]); title+"|"+body != want {
			t.Errorf("%d items: %q, want %q", n, title+"|"+body, want)
		}
	}
}

// Titles come from outside: they stay plain arguments, never options,
// markup or AppleScript.
func TestNotifyArgs(t *testing.T) {
	linux := notifyArgs("linux", "-t", `<b>a\n & b</b>`)
	if want := []string{"notify-send", "--app-name=docket", "--", "-t", `&lt;b&gt;a\\n &amp; b&lt;/b&gt;`}; !slices.Equal(linux, want) {
		t.Errorf("linux: %q", linux)
	}
	mac := notifyArgs("darwin", "Mail", `" & do shell script "x`)
	if len(mac) < 3 || mac[0] != "osascript" || !slices.Equal(mac[len(mac)-3:], []string{"--", "Mail", `" & do shell script "x`}) {
		t.Errorf("macOS: %q", mac)
	}
}

// The settings form's Notifications tab saves a choice at once, keeps the
// rest of the config, and can send a test.
func TestNotificationSettings(t *testing.T) {
	m, path := settingsModel(t)
	var cmd tea.Cmd
	press := func(k tea.KeyPressMsg) { m, cmd = m.Update(k) }
	typ := func(s string) { press(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]}) }
	screen := func() string { return ansi.Strip(m.View().Content) }
	expect := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if s := screen(); !strings.Contains(s, w) {
				t.Fatalf("screen missing %q:\n%s", w, s)
			}
		}
	}
	sourcesBefore := len(m.(Model).cfg.Names())

	typ("s")
	expect("Sources", "2  Notifications", "+ Add a source")
	press(tea.KeyPressMsg{Code: tea.KeyRight})
	expect("1  Sources", "✓ Off", "Terminal", "System")
	press(tea.KeyPressMsg{Code: tea.KeyLeft})
	expect("+ Add a source")
	typ("2")
	expect("✓ Off")
	typ("t")
	if cmd != nil {
		t.Error("a test was sent with notifications off")
	}
	expect("nothing to test")

	press(tea.KeyPressMsg{Code: tea.KeyDown}) // Terminal
	m, _ = m.Update(tea.FocusMsg{})
	typ("t")
	if got := sent(cmd); !strings.Contains(got, "Title:docket") || strings.Contains(got, "OnlyWhenUnfocused:true") {
		t.Errorf("test notification while in front: %s", got)
	}
	m, _ = m.Update(tea.NotificationSupportMsg{Supported: false})
	expect("terminal can't show notifications")

	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter saved nothing")
	}
	m, _ = m.Update(cmd())
	expect("✓ Terminal")
	got, _, err := config.Load(path)
	if err != nil || got.Notifications != config.NotifyTerminal || len(got.Sources) != sourcesBefore {
		t.Errorf("saved %+v, %v", got, err)
	}
	if m.(Model).cfg.Notifications != config.NotifyTerminal {
		t.Error("the choice waits for a restart")
	}

	// The switch under the choices keeps the choice, and t tests with it.
	expect("[ ] New mail too")
	press(tea.KeyPressMsg{Code: tea.KeyDown}) // System
	press(tea.KeyPressMsg{Code: tea.KeyDown}) // New mail too
	typ("t")
	if got := sent(cmd); !strings.Contains(got, "Title:docket") {
		t.Errorf("test notification from the switch: %q", got)
	}
	for _, on := range []bool{true, false} {
		press(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("enter on the switch saved nothing")
		}
		m, _ = m.Update(cmd())
		expect("✓ Terminal", map[bool]string{true: "[x] New mail too", false: "[ ] New mail too"}[on])
		if got, _, err := config.Load(path); err != nil || got.NotifyNewMail != on || got.Notifications != config.NotifyTerminal {
			t.Errorf("saved %+v, %v; want new mail %v", got, err, on)
		}
	}
	press(tea.KeyPressMsg{Code: tea.KeyUp})
	press(tea.KeyPressMsg{Code: tea.KeyUp}) // Terminal

	// A failed save says so and keeps the old value.
	mm := m.(Model)
	mm.opts.ConfigPath = filepath.Join(path, "not-a-folder", "config.toml")
	m = mm
	press(tea.KeyPressMsg{Code: tea.KeyDown}) // System
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = m.Update(cmd())
	expect("✓ Terminal", "not a directory")
}
