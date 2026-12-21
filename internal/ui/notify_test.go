package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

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
		_, cmd := m.Update(syncDoneMsg{source: "demo", done: done, notify: []model.Item{{Title: "Review me"}}})
		var out strings.Builder
		var run func(tea.Cmd)
		run = func(c tea.Cmd) {
			if c == nil {
				return
			}
			msg := c()
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, c := range b {
					run(c)
				}
				return
			}
			fmt.Fprintf(&out, "%+v\n", msg)
		}
		run(cmd)
		return out.String()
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
