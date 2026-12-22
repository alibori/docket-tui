package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/zalando/go-keyring"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/refresh"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// Drives the model through every keybinding on demo data and checks each
// view renders what it should.
func TestKeysAndViews(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	syncDemo(t, st)

	var m tea.Model = New(Options{Store: st, Config: config.Config{}, Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	send := func(msg tea.Msg) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		_ = cmd
	}
	key := func(s string) {
		t.Helper()
		k := tea.KeyPressMsg{Text: s, Code: []rune(s)[0]}
		switch s {
		case "enter":
			k = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			k = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "left":
			k = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "right":
			k = tea.KeyPressMsg{Code: tea.KeyRight}
		}
		send(k)
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	expect := func(want ...string) {
		t.Helper()
		s := screen()
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Fatalf("screen missing %q:\n%s", w, s)
			}
		}
	}

	send(tea.WindowSizeMsg{Width: 140, Height: 40})
	send(m.(Model).load())

	expect("Overdue", "Due today", "No due date", "Fix login redirect loop", "synced just now")
	// Undated backlog stays in its tab; the day only counts it.
	expect("1 more without a due date: Issues (press 2)", "! "+time.Now().AddDate(0, 0, -2).Format("2 Jan")) // overdue: not by colour alone
	if strings.Contains(screen(), "Upgrade the web framework") {
		t.Fatal("undated backlog issue in today's Day view")
	}
	// Next dues: work due in the next 7 days, by date; not later, not meetings.
	expect("Next dues", "Push notification opt-in screen", "Migrate cron jobs to queue workers")
	if s := screen(); strings.Index(s, "Next dues") > strings.Index(s, "Push notification opt-in screen") ||
		strings.Index(s, "Push notification opt-in screen") > strings.Index(s, "Migrate cron jobs to queue workers") ||
		strings.Contains(s, "Accessibility audit fixes") || strings.Contains(s, "Planning") {
		t.Fatalf("Next dues wrong:\n%s", s)
	}
	expect("Calendar", "Team standup", "09:30–09:45") // today's meetings first
	key("j")
	key("j")
	key("j")
	key("enter")
	expect("Mail · needs your reply", "Received", "Read by AI", "o  browser", "esc  close")
	key("right") // the popup moves to the next item
	expect("Export invoices as CSV", "5 of 12")
	key("esc")
	expect("Overdue")
	key("G") // last, then first
	expect("12 of 12")
	key("g")
	expect("1 of 12")

	key("w")
	monday := model.StartOfWeek(time.Now())
	expect("← →  week", monday.Format("Mon 2 Jan"), monday.AddDate(0, 0, 6).Format("Mon 2 Jan"))
	key("j")
	key("enter")
	expect("esc  close")
	key("esc")

	key("m")
	day := func() time.Time { return m.(Model).cursor }
	start := day()
	expect("pgup pgdn  month", "Wed", "Export invo")
	key("right") // a day
	key("j")     // a week
	if got := day().Sub(start).Hours() / 24; got != 8 {
		t.Fatalf("month: → and ↓ moved %v days, want 8", got)
	}
	send(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if day().Month() == start.AddDate(0, 0, 8).Month() {
		t.Fatal("pgdn did not change the month")
	}
	key("enter")
	expect("← →  day")

	// The GitHub tab lists only pull requests; t goes back to the Agenda, today.
	key("3")
	expect("Review requested", "Yours", "acme/web#88")
	if strings.Contains(screen(), "Fix login redirect loop") {
		t.Fatal("jira item on the GitHub tab")
	}
	key("t")
	if mm := m.(Model); mm.tab != tabAgenda || !model.SameDay(mm.cursor, time.Now()) {
		t.Fatalf("t: tab %d, day %v", mm.tab, mm.cursor)
	}

	// Search.
	key("/")
	for _, r := range "marta" {
		key(string(r))
	}
	key("enter")
	expect("Reply to Marta", "Search: “marta”", "esc  clear search")
	if strings.Contains(screen(), "Fix login redirect loop") {
		t.Fatal("search did not hide other items")
	}
	key("esc")
	expect("Fix login redirect loop")

	key("?")
	expect("Tabs and views", "1 2 3 4", "Agenda, Issues, Code, Inbox", "refresh, except on-demand", "Symbols", "Sources")
	key("?")
	key("h")
	key("l")
	expect("← →  day")
}

// settingsModel is a model whose sources are built from its config, like
// docket's.
func settingsModel(t *testing.T) (tea.Model, string) {
	keyring.MockInit()
	t.Setenv("JIRA_API_TOKEN", "")
	st, _ := store.Open(":memory:")
	t.Cleanup(func() { st.Close() })
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Sources: []config.Source{{Name: "github", Type: "github", Values: sources.Settings{}}}}
	m := New(Options{Store: st, Config: cfg, ConfigPath: path,
		Sources: func(c config.Config) ([]sources.Instance, error) { return c.Instances() }})
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return tm, path
}

func TestSettingsForm(t *testing.T) {
	m, path := settingsModel(t)
	typ := func(s string) {
		for _, r := range s {
			m, _ = m.Update(tea.KeyPressMsg{Text: string(r), Code: r})
		}
	}
	press := func(code rune, mod tea.KeyMod) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
		return cmd
	}
	tabTo := func(label string) {
		t.Helper()
		f := m.(Model).settings
		for range f.fields {
			if f.fields[f.focus].Label == label {
				return
			}
			press(tea.KeyTab, 0)
		}
		t.Fatalf("no field %q", label)
	}
	save := func() {
		t.Helper()
		cmd := press('s', tea.ModCtrl)
		if cmd == nil {
			t.Fatalf("save refused: %s", m.(Model).settings.err)
		}
		m, _ = m.Update(cmd())
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	// secretsHint feeds the background keyring check of an opened source
	// (skipping the cursor blink, which only sleeps).
	secretsHint := func(cmd tea.Cmd) {
		t.Helper()
		got := make(chan tea.Msg, 4)
		cmds := []tea.Cmd{cmd}
		if b, ok := cmd().(tea.BatchMsg); ok {
			cmds = b
		}
		for _, c := range cmds {
			if c != nil {
				go func() { got <- c() }()
			}
		}
		for timeout := time.After(time.Second); ; {
			select {
			case msg := <-got:
				if msg, ok := msg.(savedSecretsMsg); ok {
					m, _ = m.Update(msg)
					return
				}
			case <-timeout:
				t.Fatal("no savedSecretsMsg")
			}
		}
	}

	typ("s")
	if s := screen(); !strings.Contains(s, "Sources") || !strings.Contains(s, "GitHub") || !strings.Contains(s, "+ Add a source") {
		t.Fatalf("list:\n%s", s)
	}
	typ("a")
	if s := screen(); !strings.Contains(s, "What kind of source?") || !strings.Contains(s, "imap") {
		t.Fatalf("types:\n%s", s)
	}
	press(tea.KeyEnter, 0) // Jira, the first type
	if s := screen(); !strings.Contains(s, "New Jira source") || !strings.Contains(s, "Site URL*") {
		t.Fatalf("edit:\n%s", s)
	}
	press(tea.KeyEnd, 0)
	typ("-work") // name "jira-work"
	tabTo("Site URL")
	typ("https://acme.atlassian.net/")
	tabTo("Email")
	typ("me@acme.com")
	m, _ = m.Update(press('s', tea.ModCtrl)()) // checked in the background
	if f := m.(Model).settings; f.saving || !strings.Contains(f.err, "API token is required") {
		t.Fatalf("saved without a token: %q", f.err)
	}
	tabTo("API token")
	m, _ = m.Update(tea.PasteMsg{Content: "secret-token"}) // terminals paste as one message
	save()
	mm := m.(Model)
	if src, i := mm.cfg.Find("jira-work"); i < 0 || src.Values.Str("base_url") != "https://acme.atlassian.net/" || mm.settings.screen != scrList {
		t.Fatalf("not applied: %+v", mm.cfg)
	}
	if in, ok := mm.inst("jira-work"); !ok || in.Label != "Jira" {
		t.Errorf("not running: %+v", mm.srcs)
	}
	if tok, _ := config.Secret("jira-work", sources.Field{Key: "api_token"}); tok != "secret-token" {
		t.Errorf("keyring token = %q", tok)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "secret-token") || !strings.Contains(string(b), "[sources.jira-work]") {
		t.Errorf("config file:\n%s", b)
	}

	// Edit it again: an empty token field keeps the stored token.
	press(tea.KeyDown, 0)
	secretsHint(press(tea.KeyEnter, 0))
	if s := screen(); !strings.Contains(s, "saved (leave empty to keep it)") || strings.Contains(s, "Name*") {
		t.Fatalf("edit existing:\n%s", s)
	}
	save()
	if tok, _ := config.Secret("jira-work", sources.Field{Key: "api_token"}); tok != "secret-token" {
		t.Errorf("token lost on resave: %q", tok)
	}

	// Delete it: x asks, y deletes, and the token goes too.
	press(tea.KeyDown, 0)
	typ("x")
	if !strings.Contains(screen(), "Delete Jira (jira-work) and its saved token?") {
		t.Fatalf("no confirm:\n%s", screen())
	}
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyPressMsg{Text: "y", Code: 'y'})
	m, _ = m.Update(cmd())
	if _, i := m.(Model).cfg.Find("jira-work"); i >= 0 {
		t.Error("not deleted")
	}
	if tok, _ := config.Secret("jira-work", sources.Field{Key: "api_token"}); tok != "" {
		t.Errorf("token left in the keyring: %q", tok)
	}
}

func TestDismissUndoAndEmptyStates(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	// do feeds msg and then follows the returned commands, like the runtime.
	do := func(msg tea.Msg) {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for range 3 { // a few hops: enough for dismiss → load
			if cmd == nil || m.(Model).mode == modeFilter { // typing only schedules cursor blinks
				return
			}
			next := cmd()
			if next == nil {
				return
			}
			m, cmd = m.Update(next)
		}
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 140, Height: 40})
	do(m.(Model).load())

	if !strings.Contains(screen(), "Fix login redirect loop") {
		t.Fatal("setup: item missing")
	}
	do(tea.KeyPressMsg{Text: "j", Code: 'j'}) // past today's two meetings
	do(tea.KeyPressMsg{Text: "j", Code: 'j'})
	do(tea.KeyPressMsg{Text: "x", Code: 'x'})
	if s := screen(); strings.Contains(s, "▌● Jira    Fix login") || !strings.Contains(s, "Dismissed “Fix login redirect loop on Safari”") {
		t.Fatalf("after x:\n%s", s)
	}
	if items, _ := st.Items(); len(items) != 17 { // demo has 18
		t.Errorf("store has %d visible items, want 17", len(items))
	}
	do(tea.KeyPressMsg{Text: "u", Code: 'u'})
	if s := screen(); !strings.Contains(s, "Fix login redirect loop") || !strings.Contains(s, "Restored") {
		t.Fatalf("after u:\n%s", s)
	}
	do(tea.KeyPressMsg{Text: "u", Code: 'u'})
	if !strings.Contains(screen(), "Nothing to undo") {
		t.Error("second undo")
	}

	do(tea.KeyPressMsg{Text: "/", Code: '/'})
	for _, r := range "zzz" {
		do(tea.KeyPressMsg{Text: string(r), Code: r})
	}
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(screen(), "Nothing matches “zzz”") {
		t.Errorf("no-match message missing:\n%s", screen())
	}

	do(tea.KeyPressMsg{Text: "?", Code: '?'})
	if s := screen(); !strings.Contains(s, "Sources") || !strings.Contains(s, "Jira      synced") {
		t.Errorf("help sources:\n%s", s)
	}

	do(tea.WindowSizeMsg{Width: 50, Height: 10})
	if !strings.Contains(screen(), "at least 60×15") {
		t.Errorf("too small:\n%s", screen())
	}
}

func TestDetailsPopup(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	do := func(msg tea.Msg) { // follows the commands: load → peek → details
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for range 3 {
			if cmd == nil {
				return
			}
			next := cmd()
			if next == nil {
				return
			}
			m, cmd = m.Update(next)
		}
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 120, Height: 24})
	do(m.(Model).load())

	// The side panel loads the selected issue's full view by itself.
	if s := screen(); !strings.Contains(s, "Description") {
		t.Fatalf("panel without the full view:\n%s", s)
	}
	// Jira item: enter shows description and comments; the popup scrolls.
	do(tea.KeyPressMsg{Text: "j", Code: 'j'}) // past today's two meetings
	do(tea.KeyPressMsg{Text: "j", Code: 'j'})
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := screen(); !strings.Contains(s, "Description") || !strings.Contains(s, "Safari 18 get sent back") {
		t.Fatalf("details missing:\n%s", s)
	}
	if s := screen(); !strings.Contains(s, "In Progress · due "+time.Now().AddDate(0, 0, -2).Format("Mon 2 Jan")+", overdue · High priority") || strings.Contains(s, "Reporter") {
		t.Fatalf("expected the summary line on top and reference fields below the fold:\n%s", s)
	}
	for range 30 {
		do(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if s := screen(); !strings.Contains(s, "Reporter") || !strings.Contains(s, "Carol Vidal") || !strings.Contains(s, "100%") {
		t.Fatalf("after scrolling:\n%s", s)
	}
	do(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Mail item: the panel shows it (here the whole thread: demo mail isn't
	// on-demand, so the panel loads it), and x reads "done".
	do(tea.KeyPressMsg{Text: "j", Code: 'j'})
	if s := screen(); !strings.Contains(s, "Marta Puig") || !strings.Contains(s, "board") || !strings.Contains(s, "x  done") {
		t.Fatalf("mail panel:\n%s", s)
	}
	do(tea.KeyPressMsg{Text: "x", Code: 'x'})
	if !strings.Contains(screen(), "Marked “Reply to Marta about the Q1 estimate” as done") {
		t.Fatalf("done flash:\n%s", screen())
	}
}

func TestMailIntervalSetting(t *testing.T) {
	m, _ := settingsModel(t)
	key := func(s string) { m, _ = m.Update(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]}) }
	press := func(code rune, mod tea.KeyMod) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
		return cmd
	}
	// set types v in the edited source's "Check every" field and saves; it
	// returns the form error ("" when saved).
	set := func(v string) string {
		t.Helper()
		f := m.(Model).settings
		for f.fields[f.focus].Key != "interval_minutes" {
			press(tea.KeyTab, 0)
		}
		press(tea.KeyEnd, 0)
		press('u', tea.ModCtrl)
		if v != "" {
			m, _ = m.Update(tea.PasteMsg{Content: v})
		}
		cmd := press('s', tea.ModCtrl)
		if cmd == nil {
			return m.(Model).settings.err
		}
		m, _ = m.Update(cmd())
		press(tea.KeyUp, 0) // back to the mail source, last in the list
		press(tea.KeyUp, 0)
		press(tea.KeyEnter, 0)
		return ""
	}
	every := func() time.Duration { in, _ := m.(Model).inst("mail"); return in.Interval }

	key("s")
	key("a")
	for range slices.IndexFunc(sources.Types, func(t sources.Type) bool { return t.Name == "imap" }) {
		press(tea.KeyDown, 0)
	}
	press(tea.KeyEnter, 0)
	press('u', tea.ModCtrl) // the name field: "imap" becomes "mail"
	m, _ = m.Update(tea.PasteMsg{Content: "mail"})
	f := m.(Model).settings
	for f.fields[f.focus].Key != "server" {
		press(tea.KeyTab, 0)
	}
	for _, v := range []string{"imap.example.com", "ana", "app-password"} {
		m, _ = m.Update(tea.PasteMsg{Content: v})
		press(tea.KeyTab, 0)
	}

	if err := set("15"); err != "" || every() != 15*time.Minute {
		t.Fatalf("15: err=%q got %v", err, every())
	}
	gen := m.(Model).tickGen
	if gen == 0 {
		t.Error("timers not restarted after saving")
	}
	// A tick from the old timer is ignored: no new timer is chained from it.
	if _, cmd := m.Update(tickMsg{gen: gen - 1, name: "mail"}); cmd != nil {
		t.Error("stale tick acted")
	}
	if err := set(""); err != "" || every() != 5*time.Minute {
		t.Fatalf("empty: err=%q got %v, want 5m", err, every())
	}
	if err := set("0"); err != "" || every() != 0 {
		t.Fatalf("0: err=%q got %v", err, every())
	}
	for _, bad := range []string{"half an hour", "-5", "1.5"} {
		if err := set(bad); !strings.Contains(err, "whole number") {
			t.Errorf("%q: err = %q", bad, err)
		}
	}
	if every() != 0 {
		t.Error("a refused value changed the setting")
	}
}

func TestPresets(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	key := func(k string) {
		var msg tea.KeyPressMsg
		switch k {
		case "space":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			msg = tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		}
		m, _ = m.Update(msg)
	}
	titles := func() []string {
		var out []string
		for _, it := range m.(Model).visible() {
			out = append(out, it.Title)
		}
		slices.Sort(out)
		return out
	}
	// toggle turns preset row on or off in the current tab's f popup.
	toggle := func(row int) {
		key("f")
		for range row {
			key("down")
		}
		key("space")
		key("esc")
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m, _ = m.Update(m.(Model).load())

	// On by default: the Jira issue in "Done" is hidden, in the Agenda and the Jira tab.
	if slices.Contains(titles(), "Cookie banner copy") || len(titles()) != 16 {
		t.Fatalf("default: %q", titles())
	}
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Filters: Hide finished") || strings.Contains(s, "Agenda 16") || !strings.Contains(s, "Issues 6") {
		t.Errorf("header:\n%s", s)
	}
	key("f")
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Filters · Agenda") || !strings.Contains(s, "[x] Hide finished") || !strings.Contains(s, "hides done issues and Done") {
		t.Fatalf("picker:\n%s", s)
	}
	key("space") // off: everything shows
	key("esc")
	if len(titles()) != 17 {
		t.Errorf("all off: %d items", len(titles()))
	}
	toggle(0) // back on

	agenda := []struct {
		row  int
		want []string
	}{
		{1, []string{"Fix login redirect loop on Safari", "Reply to Marta about the Q1 estimate", "acme/api#412 Add rate limiting middleware", "acme/app#301 Offline sync"}},
		{2, []string{"Design review", "Export invoices as CSV", "Fix login redirect loop on Safari", "Reply to Marta about the Q1 estimate", "Team standup", "acme/app#301 Offline sync"}},
		{3, []string{"Fix login redirect loop on Safari", "acme/app#301 Offline sync", "acme/web#88 Dark mode toggle"}},
	}
	for _, c := range agenda {
		toggle(c.row)
		if got := titles(); !slices.Equal(got, c.want) {
			t.Errorf("preset %q: %q", tabPresets[tabAgenda][c.row].name, got)
		}
		toggle(c.row)
	}

	// Each tab has its own filters: turning one on in GitHub doesn't touch the Agenda.
	key("3")
	toggle(2) // CI failing
	if got := titles(); !slices.Equal(got, []string{"acme/app#301 Offline sync"}) {
		t.Errorf("GitHub CI failing: %q", got)
	}
	key("1")
	if len(titles()) != 16 {
		t.Errorf("Agenda changed by a GitHub filter: %d", len(titles()))
	}
	key("2")
	toggle(2) // High priority
	if got := titles(); !slices.Equal(got, []string{"Fix login redirect loop on Safari"}) {
		t.Errorf("Jira High priority: %q", got)
	}

	// Filters that leave nothing say so: tomorrow has nothing overdue or due today.
	key("1")
	toggle(2) // Overdue + today
	key("l")
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Nothing passes the filters. Press  f  to change them.") {
		t.Errorf("empty message:\n%s", s)
	}

	// Filters are kept for the next run, per tab.
	key("1")
	key("f")
	var save tea.Cmd
	m, save = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) // Hide finished off
	if save == nil || save() != nil {
		t.Fatal("filters not saved")
	}
	next := New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	if got := next.presetOn[tabAgenda]; !slices.Equal(got, m.(Model).presetOn[tabAgenda]) || got[0] {
		t.Errorf("Agenda filters after restart = %v, want %v", got, m.(Model).presetOn[tabAgenda])
	}
	if got := next.presetOn[tabIssues]; !slices.Equal(got, defaultPresets()[tabIssues]) {
		t.Errorf("unsaved Issues filters = %v, want the defaults", got)
	}
}

func TestSourceTabs(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m, _ = m.Update(m.(Model).load())
	screen := func() string { return ansi.Strip(m.View().Content) }
	order := func(s string, parts ...string) bool {
		at := 0
		for _, p := range parts {
			i := strings.Index(s[at:], p)
			if i < 0 {
				return false
			}
			at += i + len(p)
		}
		return true
	}

	m, _ = m.Update(tea.KeyPressMsg{Text: "2", Code: '2'})
	// Source tabs have no row of views: their filters sit on the tab row.
	if l := strings.Split(screen(), "\n"); !strings.Contains(l[0], "Issues 6") || !strings.Contains(l[0], "Filters: Hide finished") || !strings.HasPrefix(l[1], "────") {
		t.Errorf("Issues header:\n%s", strings.Join(l[:3], "\n"))
	}
	// Jira: in-progress statuses first, then to-do ones; by priority inside.
	if s := screen(); !order(s, "In Progress · 1", "Fix login redirect loop", "Backlog · 2", "Accessibility audit", "To Do · 3", "Export invoices", "Push notification") {
		t.Errorf("Jira tab:\n%s", s)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if s := screen(); !order(s, "Review requested · 1", "acme/api#412", "Yours · 2", "acme/app#301", "CI ✗ · changes requested") {
		t.Errorf("GitHub tab:\n%s", s)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	// Mail: one inbox row per thread, newest first, with what needs you tagged.
	// (The list is under 100 columns next to the panel: no summary column.)
	if s := screen(); !order(s, "Unread · 4", "Marta Puig", "Q1 estimate", "! reply by ",
		"Legal", "NDA for Acme", "task by ", "Office", "Office closed on 24") {
		t.Errorf("Mail tab:\n%s", s)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // wraps to the Agenda
	if m.(Model).tab != tabAgenda {
		t.Errorf("tab = %d", m.(Model).tab)
	}
	m, _ = m.Update(tea.KeyPressMsg{Text: "4", Code: '4'})
	m, _ = m.Update(tea.KeyPressMsg{Text: "w", Code: 'w'}) // views lead back to the Agenda
	if mm := m.(Model); mm.tab != tabAgenda || mm.view != weekView {
		t.Errorf("w from Mail: tab %d view %d", mm.tab, mm.view)
	}
}

func TestJiraStatusOrder(t *testing.T) {
	it := func(status, stage string) model.Item {
		return model.Item{Source: "jira", Status: status, Stage: stage, Title: status}
	}
	items := []model.Item{
		it("Backlog", "todo"), it("Tareas por hacer", "todo"), it("Borrador", "todo"),
		it("En curso", "doing"), it("STG", "doing"), it("Weird", ""),
		it("Tareas por hacer · sprint end", "todo"), // same section as plain "Tareas por hacer"
	}
	var got []string
	for _, s := range statusSections(items, []string{"tareas por hacer", "Backlog", "STG"}) {
		got = append(got, fmt.Sprintf("%s:%d", s.title, len(s.items)))
	}
	// Doing first (STG listed, so before En curso), then todo in the given
	// order, unlisted Borrador after; unknown stage last.
	want := []string{"STG:1", "En curso:1", "Tareas por hacer:2", "Backlog:1", "Borrador:1", "Weird:1"}
	if !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
}

// Without sources (a first run) the Agenda says how to add one, and
// nothing about refreshing.
func TestNoSources(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	var m tea.Model = New(Options{Store: st, Sources: func(config.Config) ([]sources.Instance, error) { return nil, nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Press  s  to add one.") || strings.Contains(s, "to refresh,") {
		t.Errorf("first screen:\n%s", s)
	}
}

// A form with more fields than rows keeps the focused one, its help and the
// title on screen.
func TestSettingsFormScrolls(t *testing.T) {
	m, _ := settingsModel(t)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	mm := m.(Model)
	mm.mode, mm.settings = modeSettings, newSettings()
	mm.settings.edit(config.Source{Name: "x", Type: "command", Values: sources.Settings{}}, true)
	for i, f := range mm.settings.fields {
		mm.settings.setFocus(i)
		s := ansi.Strip(mm.View().Content)
		help := strings.Join(strings.Fields(f.Help)[:3], " ")
		if !strings.Contains(s, "New Command source") || !strings.Contains(s, " "+f.Label) || !strings.Contains(s, help) || !strings.Contains(s, "╰") {
			t.Errorf("focus on %s:\n%s", f.Label, s)
		}
	}
}

// A command source offers only the actions its settings have a program for.
func TestCommandSourceActions(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	script := filepath.Join(t.TempDir(), "msgs")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
case "$1" in
list) echo '[{"id":"m1","title":"Lunch?","kind":"message","status":"needs reply"}]' ;;
details) echo '{"comments":[{"author":"Ana","text":"Lunch on Friday?"}]}' ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Sources: []config.Source{{Name: "chat", Type: "command", Values: sources.Settings{
		"command": script + " list", "details_command": script + " details", "mark_read_command": script + " read"}}}}
	srcs, err := cfg.Instances()
	if err != nil {
		t.Fatal(err)
	}
	if r := refresh.Run(context.Background(), st, srcs[0]); r.Err != nil {
		t.Fatal(r.Err)
	}
	var m tea.Model = New(Options{Store: st, Config: cfg, Sources: func(config.Config) ([]sources.Instance, error) { return srcs, nil }})
	var cmd tea.Cmd
	do := func(msg tea.Msg) { m, cmd = m.Update(msg) }
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 100, Height: 30})
	do(m.(Model).load())
	do(tea.KeyPressMsg{Text: "4", Code: '4'})
	do(tea.KeyPressMsg{Text: "D", Code: 'D'})
	if s := screen(); !strings.Contains(s, "can't draft replies") {
		t.Errorf("D without a draft command:\n%s", s)
	}
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := screen(); !strings.Contains(s, "mark read") || strings.Contains(s, "draft reply") {
		t.Errorf("the footer should offer only what the source can do:\n%s", s)
	}
	do(cmd())
	if !strings.Contains(screen(), "Lunch on Friday?") {
		t.Errorf("details:\n%s", screen())
	}
	do(tea.KeyPressMsg{Text: "I", Code: 'I'})
	do(cmd())
	if items, _ := st.Items(); len(items) != 0 {
		t.Errorf("marked read, but still listed: %+v", items)
	}
}

func TestLogo(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	newModel := func(h int, proto tea.ImageProtocol) tea.Model {
		var m tea.Model = New(Options{Store: st, Config: config.Config{}, Sources: func(config.Config) ([]sources.Instance, error) { return nil, nil }})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: h})
		if proto != tea.ImageProtocolAuto {
			m, _ = m.Update(tea.ImageSupportMsg{Protocol: proto, CellWidth: 10, CellHeight: 20})
		}
		return m
	}
	lines := func(m tea.Model) []string { return strings.Split(ansi.Strip(m.View().Content), "\n") }

	// Kitty, tall window: the picture over 3 blank rows, then the tabs.
	m := newModel(40, tea.ImageProtocolKitty)
	imgs := m.View().Images
	if emptyColumn(logoDark, logoDark.Bounds().Min.X) || emptyColumn(logoLight, logoLight.Bounds().Min.X) {
		t.Error("the picture keeps an empty margin on the left: the D won't line up with the tabs")
	}
	if len(imgs) != 1 || imgs[0].Image != logoDark || imgs[0].X != 1 || imgs[0].Y != 0 || imgs[0].Height != logoRows {
		t.Fatalf("images = %+v", imgs)
	}
	if l := lines(m); strings.TrimSpace(l[0]+l[1]+l[2]) != "" || !strings.Contains(l[3], "Agenda") ||
		strings.TrimSpace(l[4]) != "" || !strings.Contains(l[5], "Week") { // a blank row between the tabs and the views
		t.Errorf("rows under the picture:\n%s", strings.Join(l[:5], "\n"))
	}
	m, _ = m.Update(tea.KeyPressMsg{Text: "?", Code: '?'})
	if len(m.View().Images) != 0 {
		t.Error("the logo must not float over the help popup")
	}

	// No pictures (or half-blocks only): the text wordmark starts the tab row.
	for _, proto := range []tea.ImageProtocol{tea.ImageProtocolAuto, tea.ImageProtocolHalfBlocks} {
		m := newModel(40, proto)
		if l := lines(m); !strings.HasPrefix(l[0], " Docket•") || !strings.Contains(l[0], "Agenda") || len(m.View().Images) != 0 {
			t.Errorf("protocol %d:\n%s", proto, strings.Join(l[:3], "\n"))
		}
	}

	// Short window, even in kitty: the text wordmark on the tab row.
	m = newModel(bigLogoFrom-1, tea.ImageProtocolKitty)
	if l := lines(m); !strings.HasPrefix(l[0], " Docket•") || !strings.Contains(l[0], "Agenda") || len(m.View().Images) != 0 {
		t.Errorf("short:\n%s", strings.Join(l[:3], "\n"))
	}
	if got := len(lines(m)); got != bigLogoFrom-1 {
		t.Errorf("rendered %d lines", got)
	}
}

// D on a mail asks for instructions, drafts in the background, then shows
// the draft in the details; esc cancels; non-mail items are refused.
func TestDraftReply(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	var pending tea.Cmd
	do := func(msg tea.Msg) { m, pending = m.Update(msg) }
	k := func(s string) { do(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]}) }
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 140, Height: 40})
	do(m.(Model).load())

	k("D") // a Jira issue is selected
	if !strings.Contains(screen(), "Only messages can be answered") {
		t.Fatalf("D on Jira:\n%s", screen())
	}
	k("4")
	k("D")
	if !strings.Contains(screen(), "Reply instructions") {
		t.Fatalf("no prompt:\n%s", screen())
	}
	do(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.(Model).replying != nil || strings.Contains(screen(), "Reply instructions") {
		t.Fatal("esc did not cancel")
	}
	k("D")
	for _, r := range "say yes" {
		k(string(r))
	}
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := screen(); !strings.Contains(s, "drafting 1 reply") || !strings.Contains(s, "drafting…") {
		t.Fatalf("while drafting:\n%s", s)
	}
	// q while a reply is drafted asks first: quitting would stop the run.
	draft := pending
	if _, cmd := m.Update(tea.KeyPressMsg{Text: "q", Code: 'q'}); cmd != nil {
		t.Fatal("q quit while drafting")
	}
	m, _ = m.Update(tea.KeyPressMsg{Text: "q", Code: 'q'})
	if !strings.Contains(screen(), "Press q again") {
		t.Fatalf("no quit question:\n%s", screen())
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Text: "q", Code: 'q'}); cmd == nil {
		t.Fatal("second q did not quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("second q did not quit")
	}
	do(draft()) // the demo draft arrives
	if s := screen(); !strings.Contains(s, "Draft saved for") || !strings.Contains(s, "Your draft") ||
		!strings.Contains(s, "(say yes)") || !strings.Contains(s, "drafted") {
		t.Fatalf("after drafting:\n%s", s)
	}
}

// enter on a mail shows the thread; I marks it read and drops it.
func TestReadMailAndMarkRead(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) {
			srcs := sources.DemoInstances()
			srcs[2].OnDemand = true // like an AI command
			return srcs, nil
		}})
	do := func(msg tea.Msg) {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for range 3 {
			if cmd == nil {
				return
			}
			next := cmd()
			if next == nil {
				return
			}
			m, cmd = m.Update(next)
		}
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 140, Height: 40})
	do(m.(Model).load())
	do(tea.KeyPressMsg{Text: "4", Code: '4'})
	if !strings.Contains(screen(), "Press enter to read") {
		t.Fatalf("no enter hint:\n%s", screen())
	}
	// esc while the thread loads stops the run; enter starts it again.
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	id := m.(Model).detailID
	stop := m.(Model).details[id].cancel
	if stop == nil {
		t.Fatal("no run started")
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, ok := m.(Model).details[id]; ok {
		t.Fatal("esc left the fetch running")
	}
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := screen(); !strings.Contains(s, "Could you send me the Q1 estimate?") ||
		!strings.Contains(s, "Marta Puig <marta@example.com>") || !strings.Contains(s, "I  mark read") {
		t.Fatalf("mail view:\n%s", s)
	}
	// Read older messages fold to one line; the latest and unread stay open.
	if s := screen(); !strings.Contains(s, "4 messages") || !strings.Contains(s, "You · ") ||
		!strings.Contains(s, "Sure, by Thursday.") || strings.Contains(s, "Best") || !strings.Contains(s, "· unread") ||
		!strings.Contains(s, "Friday's board meeting") || !strings.Contains(s, "e  expand all") {
		t.Fatalf("folded thread:\n%s", s)
	}
	do(tea.KeyPressMsg{Text: "e", Code: 'e'})
	if s := screen(); !strings.Contains(s, "Best") || !strings.Contains(s, "e  fold") {
		t.Fatalf("expanded thread:\n%s", s)
	}
	// I marks it read; the popup stays open on the next mail, which waits
	// for enter, since reading it takes a slow run.
	do(tea.KeyPressMsg{Text: "I", Code: 'I'})
	if s := screen(); !strings.Contains(s, "Marked “Reply to Marta about the Q1 estimate” as read.") ||
		!strings.Contains(s, "From      Legal") || !strings.Contains(s, "Press enter to read the whole message.") {
		t.Fatalf("after I:\n%s", s)
	}
	if e, ok := m.(Model).details[m.(Model).detailID]; ok {
		t.Fatalf("next mail fetched without enter: %+v", e)
	}
	do(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s := screen(); strings.Contains(s, "Q1 estimate  ") || !strings.Contains(s, "Unread · 3") {
		t.Fatalf("list after I:\n%s", s)
	}
}

// syncDemo fills st with the demo sources' items.
func syncDemo(t *testing.T, st *store.Store) {
	t.Helper()
	for _, in := range sources.DemoInstances() {
		if r := refresh.Run(context.Background(), st, in); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
}

// Two sources of one kind share a tab, each item labelled with its source;
// the Issues tab mixes them by status.
func TestTwoSourcesOneTab(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	srcs := append(sources.DemoInstances(), sources.Instance{Name: "linear", Label: "Linear", Src: sources.Demo{Part: "issues"}})
	for _, in := range srcs {
		refresh.Run(context.Background(), st, in)
	}
	var m tea.Model = New(Options{Store: st, Config: config.Config{}, Sources: func(config.Config) ([]sources.Instance, error) { return srcs, nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	m, _ = m.Update(m.(Model).load())
	m, _ = m.Update(tea.KeyPressMsg{Text: "2", Code: '2'})
	s := ansi.Strip(m.View().Content)
	if !strings.Contains(s, "In Progress · 2") || !strings.Contains(s, "Jira     Fix login") || !strings.Contains(s, "Linear   Fix login") {
		t.Errorf("Issues tab:\n%s", s)
	}
	m, _ = m.Update(tea.KeyPressMsg{Text: "3", Code: '3'}) // one source only: no label column
	if s := ansi.Strip(m.View().Content); strings.Contains(s, "GitHub   acme") {
		t.Errorf("Code tab:\n%s", s)
	}
}

// A theme changes only the colours it sets.
func TestPaletteTheme(t *testing.T) {
	base := newPalette(true, config.Theme{})
	p := newPalette(true, config.Theme{Accent: "#00ff00", Sources: []string{"#111111"}})
	if p.accent != lipgloss.Color("#00ff00") || p.fg != base.fg || p.errC != base.errC || len(p.sources) != 1 {
		t.Errorf("accent %v fg %v error %v sources %d", p.accent, p.fg, p.errC, len(p.sources))
	}
	if p := newPalette(true, config.Theme{Error: "#0000ff"}); p.errC != lipgloss.Color("#0000ff") || p.accent != base.accent {
		t.Errorf("error %v accent %v", p.errC, p.accent)
	}
}

// On an 80×24 terminal the popups fit: the detail box keeps its border and
// its keys are in the footer; help scrolls, with the sources first.
func TestNarrowPopups(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(m.(Model).load())
	key := func(k tea.KeyPressMsg) { m, _ = m.Update(k) }
	screen := func() string { return ansi.Strip(m.View().Content) }

	if l := strings.Split(screen(), "\n"); strings.HasSuffix(strings.TrimSpace(l[len(l)-1]), "…") {
		t.Errorf("footer cut mid-hint: %q", l[len(l)-1])
	}
	key(tea.KeyPressMsg{Text: "j", Code: 'j'})
	key(tea.KeyPressMsg{Code: tea.KeyEnter})
	s := screen()
	if !strings.Contains(s, "╮") || strings.Contains(s, "…\n") || !strings.Contains(s, "esc  close") {
		t.Fatalf("detail popup:\n%s", s)
	}
	for i, l := range strings.Split(s, "\n") {
		if lipgloss.Width(l) > 80 {
			t.Errorf("line %d is %d wide", i, lipgloss.Width(l))
		}
	}
	key(tea.KeyPressMsg{Code: tea.KeyEscape})

	key(tea.KeyPressMsg{Text: "?", Code: '?'})
	if s := screen(); !strings.Contains(s, "Jira      synced") || !strings.Contains(s, "scroll ·") || strings.Contains(s, "quit") {
		t.Fatalf("help, top:\n%s", s)
	}
	for range 60 {
		key(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if s := screen(); !strings.Contains(s, "quit") || !strings.Contains(s, "100%") {
		t.Fatalf("help, scrolled:\n%s", s)
	}
}

// U lists the dismissed items; enter brings one back.
func TestDismissedPopup(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	do := func(msg tea.Msg) {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for range 4 {
			if cmd == nil {
				return
			}
			next := cmd()
			if next == nil {
				return
			}
			m, cmd = m.Update(next)
		}
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	do(tea.WindowSizeMsg{Width: 100, Height: 30})
	do(m.(Model).load())

	do(tea.KeyPressMsg{Text: "U", Code: 'U'})
	if !strings.Contains(screen(), "Nothing dismissed.") {
		t.Fatalf("empty:\n%s", screen())
	}
	do(tea.KeyPressMsg{Text: "j", Code: 'j'}) // an empty list: no row -1 to bring back
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	do(tea.KeyPressMsg{Code: tea.KeyEscape})
	do(tea.KeyPressMsg{Text: "s", Code: 's'}) // a paste on the sources list, which has no inputs
	do(tea.PasteMsg{Content: "pasted"})
	do(tea.KeyPressMsg{Code: tea.KeyEscape})
	do(tea.KeyPressMsg{Text: "j", Code: 'j'}) // past today's two meetings
	do(tea.KeyPressMsg{Text: "j", Code: 'j'})
	do(tea.KeyPressMsg{Text: "x", Code: 'x'}) // Fix login redirect loop
	do(tea.KeyPressMsg{Text: "U", Code: 'U'})
	if s := screen(); !strings.Contains(s, "Dismissed · 1") || !strings.Contains(s, "Fix login redirect loop") || !strings.Contains(s, "enter  bring back") {
		t.Fatalf("list:\n%s", s)
	}
	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := screen(); !strings.Contains(s, "Nothing dismissed.") {
		t.Fatalf("after enter:\n%s", s)
	}
	if items, _ := st.Items(); len(items) != 18 {
		t.Errorf("store has %d items, want all 18 back", len(items))
	}
}

// z hides an item until tomorrow and Z until next Monday, in the list and in
// the details; U says until when, u undoes it, and midnight brings it back.
func TestSnooze(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	do := func(msg tea.Msg) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for range 3 { // z → snoozed → load; not on to the peek's timer
			if cmd == nil {
				return
			}
			next := cmd()
			if next == nil {
				return
			}
			if _, ok := next.(tea.BatchMsg); ok {
				return
			}
			m, cmd = m.Update(next)
		}
	}
	key := func(s string) { t.Helper(); do(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]}) }
	expect := func(want ...string) {
		t.Helper()
		s := ansi.Strip(m.View().Content)
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Fatalf("screen missing %q:\n%s", w, s)
			}
		}
	}
	const title = "Fix login redirect loop on Safari"
	do(tea.WindowSizeMsg{Width: 100, Height: 30})
	do(m.(Model).load())
	tomorrow := model.StartOfDay(time.Now()).AddDate(0, 0, 1)
	monday := model.StartOfWeek(time.Now()).AddDate(0, 0, 7)

	expect(title, "z  snooze")
	key("j") // past today's two meetings
	key("j")
	key("z")
	expect("Snoozed “" + title + "” until " + tomorrow.Format("Mon 2 Jan"))
	if items, _ := st.Items(); len(items) != 17 {
		t.Fatalf("%d items after z, want 17", len(items))
	}
	key("u")
	expect("Restored “" + title + "”")

	do(tea.KeyPressMsg{Code: tea.KeyEnter})
	key("Z")
	if mm := m.(Model); mm.mode != modeDetail {
		t.Fatal("Z closed the details")
	}
	do(tea.KeyPressMsg{Code: tea.KeyEscape})
	key("U")
	expect(title, "until "+monday.Format("Mon 2 Jan"))
	do(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Past midnight the clock reads the cache again: a snooze may have ended.
	if err := st.Undismiss(m.(Model).undo[0].ID); err != nil {
		t.Fatal(err)
	}
	if n := len(m.(Model).items); n != 17 {
		t.Fatalf("%d items before midnight, want 17", n)
	}
	_, cmd := m.Update(clockMsg(tomorrow.Add(time.Second)))
	reloaded := false
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			if l, ok := c().(loadedMsg); ok {
				reloaded = len(l.items) == 18
			}
		}
	}
	if !reloaded {
		t.Error("midnight didn't bring the snoozed item back")
	}
}

// p puts an item in today's Picked section, in the order picked and only
// there, whatever the filters, until p again.
func TestPicks(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	key := func(s string) { // presses s; p also saves and reads the cache back (no side panel at this width, so its cmd is only that)
		t.Helper()
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyPressMsg{Text: s, Code: []rune(s)[0]})
		if s == "p" {
			if cmd == nil {
				t.Fatal("p did nothing")
			}
			m, _ = m.Update(cmd())
		}
	}
	section := func(i int) string {
		s := m.(Model).daySections()[i]
		var titles []string
		for _, it := range s.items {
			titles = append(titles, it.Title)
		}
		return s.title + ": " + strings.Join(titles, ", ")
	}
	selected := func() string { it, _ := m.(Model).selected(); return it.Title }
	is := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %q, want %q", what, got, want)
		}
	}
	const login, marta, office = "Fix login redirect loop on Safari", "Reply to Marta about the Q1 estimate", "Office closed on 24 December"
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m, _ = m.Update(m.(Model).load())

	key("j") // past today's two meetings, and the overdue issue
	key("j")
	key("j")
	is("selected", selected(), marta)
	key("p")
	is("top", section(0), "Picked: "+marta)
	is("overdue", section(2), "Overdue: "+login)
	is("selected after p", selected(), "Export invoices as CSV") // on to the next one, as after x
	key("k")
	key("p")
	is("top", section(0), "Picked: "+marta+", "+login)
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Picked · 2") || strings.Contains(s, "from before today") || strings.Contains(s, "Overdue") {
		t.Fatalf("day view:\n%s", s)
	}

	// A mail that asks nothing is not in the Agenda, unless picked.
	key("4")
	for selected() != office {
		key("j")
	}
	key("p")
	is("selected in the Inbox", selected(), office)
	key("1")
	key("f") // Needs me: picks stay all the same
	key("j")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	is("top", section(0), "Picked: "+marta+", "+login+", "+office)

	// In the details p stays on the item; tomorrow it is still there, and counted.
	key("g")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "p  unpick") {
		t.Fatalf("details:\n%s", s)
	}
	key("p")
	is("selected in the details", selected(), marta)
	is("top", section(0), "Picked: "+login+", "+office)
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, _ = m.Update(clockMsg(time.Now().AddDate(0, 0, 1)))
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Picked · 2 · 2 from before today") {
		t.Fatalf("tomorrow:\n%s", s)
	}
}

// Error text from outside (a Jira message, a program's stderr) reaches the
// screen without its terminal escapes.
func TestErrorTextCleaned(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = m.Update(flashMsg("HTTP 400: \x1b]0;pwned\a\x1b[2J"))
	if s := m.View().Content; strings.Contains(s, "\x1b]0;") || strings.Contains(s, "\x1b[2J") || !strings.Contains(ansi.Strip(s), "HTTP 400: ]0;pwned[2J") {
		t.Errorf("flash not cleaned:\n%q", s)
	}
}

// Left open overnight, the Day view of today moves on to the new today.
func TestMidnight(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	m := New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	day := time.Date(2026, 12, 18, 23, 59, 59, 0, time.Local)
	m.now, m.cursor = day, model.StartOfDay(day)
	next, _ := m.Update(clockMsg(day.Add(2 * time.Second)))
	if got := next.(Model).cursor; !got.Equal(model.StartOfDay(day.AddDate(0, 0, 1))) {
		t.Errorf("cursor %v, want the new day", got)
	}
	m.cursor = model.StartOfDay(day.AddDate(0, 0, -3)) // looking at another day: stays there
	next, _ = m.Update(clockMsg(day.Add(2 * time.Second)))
	if got := next.(Model).cursor; !got.Equal(m.cursor) {
		t.Errorf("cursor moved to %v", got)
	}
}

// A notice gives the footer back to the keys after flashFor; a failure
// stays until a key is pressed.
func TestNoticeExpires(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	var m tea.Model = New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	send := func(msg tea.Msg) { m, _ = m.Update(msg) }
	footer := func() string { return ansi.Strip(m.(Model).footer()) }
	start := time.Now()
	at := func(sec int) { send(clockMsg(start.Add(time.Duration(sec) * time.Second))) }
	send(tea.WindowSizeMsg{Width: 100, Height: 30})
	keysLine := footer()

	send(dismissMsg{title: "one"})
	at(0)
	at(9)
	if !strings.Contains(footer(), "one") {
		t.Errorf("notice gone too soon: %q", footer())
	}
	send(dismissMsg{title: "two"}) // a newer notice gets its own full time
	at(10)
	at(19)
	if !strings.Contains(footer(), "two") {
		t.Errorf("newer notice gone too soon: %q", footer())
	}
	at(20)
	if footer() != keysLine {
		t.Errorf("footer %q, want the keys %q", footer(), keysLine)
	}

	send(flashMsg("it failed"))
	at(21)
	at(60)
	if !strings.Contains(footer(), "it failed") {
		t.Errorf("failure gone without a key: %q", footer())
	}
	send(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if footer() != keysLine {
		t.Errorf("after a key: %q, want the keys", footer())
	}
}

// At the 60×15 minimum a six-week month still shows its last week.
func TestMonthShortTerminal(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	m := New(Options{Store: st, Config: config.Config{},
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	m.view, m.cursor = monthView, time.Date(2026, 8, 31, 0, 0, 0, 0, time.Local) // Mon 27 Jul to Sun 6 Sep
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 15})
	lines := strings.Split(ansi.Strip(next.(Model).View().Content), "\n")
	has := func(a, b string) bool {
		return slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, a) && strings.Contains(l, b) })
	}
	if !has("24", "30") || !has("31", " 6") {
		t.Errorf("last weeks missing:\n%s", strings.Join(lines, "\n"))
	}
}

// A mail without a ref has no thread to ask for: its source isn't run.
func TestNoRefNoThread(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	m := New(Options{Store: st, Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	var mail string
	for _, in := range m.srcs {
		if in.Label == "Mail" {
			mail = in.Name
		}
	}
	it := model.Item{ID: mail + ":1", Source: mail, Kind: model.KindMessage}
	if m.loadDetails(it) != nil {
		t.Error("asked for a thread without a ref")
	}
	if it.Ref = "t1"; m.loadDetails(it) == nil {
		t.Error("did not load a thread with a ref")
	}
}

// The version ends the status bar, and gives way when there is no room.
func TestStatusBarVersion(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	var m tea.Model = New(Options{Store: st, Version: "v0.5.0",
		Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	for w, shown := range map[int]bool{60: true, 18: false} {
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
		bar := ansi.Strip(m.(Model).statusBar())
		if strings.HasSuffix(bar, " v0.5.0 ") != shown || ansi.StringWidth(bar) > w {
			t.Errorf("width %d: %q", w, bar)
		}
	}
}

// A profile other than the default one is named in the status bar.
func TestStatusBarProfile(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	for profile, want := range map[string]string{"work": " profile work · no items", "": " no items"} {
		var m tea.Model = New(Options{Store: st, Profile: profile,
			Sources: func(config.Config) ([]sources.Instance, error) { return nil, nil }})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		if bar := ansi.Strip(m.(Model).statusBar()); !strings.HasPrefix(bar, want) {
			t.Errorf("profile %q: %q", profile, bar)
		}
	}
}

// heldSource is a sync that ignores being cancelled and ends only once
// released, then returns one item: the worst case for a changed source.
type heldSource struct {
	id               string
	started, release chan struct{}
}

func newHeld(id string) heldSource {
	return heldSource{id, make(chan struct{}, 9), make(chan struct{})}
}

func (h heldSource) Fetch(context.Context, time.Time) ([]model.Item, error) {
	h.started <- struct{}{}
	<-h.release
	return []model.Item{{ID: h.id, Kind: model.KindIssue, Title: h.id}}, nil
}

// changedSource is a model on the settings list whose one source, github,
// is before until a change is saved and after from then on. pump runs what
// Update returns, like the runtime, until done or the time is up.
func changedSource(t *testing.T, onDemand bool, before, after heldSource) (send func(tea.Msg), pump func(time.Duration, func() bool) bool, cur func() Model) {
	keyring.MockInit()
	st, _ := store.Open(":memory:")
	t.Cleanup(func() { st.Close() })
	src := before
	var m tea.Model = New(Options{
		Store: st, ConfigPath: filepath.Join(t.TempDir(), "config.toml"),
		Config: config.Config{Sources: []config.Source{{Name: "github", Type: "github", Values: sources.Settings{}}}},
		Sources: func(c config.Config) ([]sources.Instance, error) {
			var out []sources.Instance
			for _, s := range c.Sources {
				out = append(out, sources.Instance{Name: s.Name, Label: "GitHub", Src: src, OnDemand: onDemand})
			}
			src = after
			return out, nil
		},
	})
	msgs := make(chan tea.Msg, 100)
	run := func(cmd tea.Cmd) {
		if cmd != nil {
			go func() { msgs <- cmd() }()
		}
	}
	send = func(msg tea.Msg) {
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				run(c)
			}
			return
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		run(cmd)
	}
	pump = func(limit time.Duration, done func() bool) bool {
		for end := time.After(limit); !done(); {
			select {
			case msg := <-msgs:
				send(msg)
			case <-time.After(5 * time.Millisecond):
			case <-end:
				return false
			}
		}
		return true
	}
	send(tea.WindowSizeMsg{Width: 120, Height: 40})
	send(tea.KeyPressMsg{Text: "s", Code: 's'})
	return send, pump, func() Model { return m.(Model) }
}

// A source deleted while it syncs stays deleted when that sync ends.
func TestDeleteWhileSyncing(t *testing.T) {
	old := newHeld("old")
	send, pump, cur := changedSource(t, false, old, old)
	send(refreshMsg{})
	<-old.started
	send(tea.KeyPressMsg{Text: "x", Code: 'x'})
	send(tea.KeyPressMsg{Text: "y", Code: 'y'})
	if !pump(5*time.Second, func() bool { return len(cur().cfg.Sources) == 0 }) {
		t.Fatal("not deleted")
	}
	close(old.release)
	pump(200*time.Millisecond, func() bool { return false })
	items, _ := cur().opts.Store.Items()
	syncs, _ := cur().opts.Store.Syncs()
	if len(items) != 0 || len(syncs) != 0 || len(cur().items) != 0 {
		t.Errorf("came back: items %+v, syncs %+v, shown %+v", items, syncs, cur().items)
	}
}

// A source edited while it syncs is fetched again with its new settings,
// once the old sync has ended; the old one's end doesn't pass for the new's.
func TestEditWhileSyncing(t *testing.T) {
	for _, onDemand := range []bool{false, true} {
		t.Run(fmt.Sprintf("onDemand=%v", onDemand), func(t *testing.T) {
			old, edited := newHeld("old"), newHeld("new")
			send, pump, cur := changedSource(t, onDemand, old, edited)
			send(refreshMsg{all: true})
			<-old.started
			send(tea.KeyPressMsg{Code: tea.KeyEnter})
			send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			if !pump(5*time.Second, func() bool { return cur().settings.screen == scrList }) {
				t.Fatalf("not saved: %s", cur().settings.err)
			}
			if len(edited.started) != 0 {
				t.Error("the new sync didn't wait for the old one")
			}
			close(old.release)
			if !pump(2*time.Second, func() bool { return len(edited.started) == 1 }) {
				t.Fatal("not fetched with the new settings")
			}
			pump(100*time.Millisecond, func() bool { return false }) // the old sync reports back
			if _, ok := cur().running["github"]; !ok {
				t.Error("the old sync's end marked the new one done")
			}
			close(edited.release)
			if !pump(2*time.Second, func() bool { return len(cur().items) == 1 && cur().items[0].Title == "new" }) {
				t.Errorf("items: %+v", cur().items)
			}
		})
	}
}

// Saving an on-demand source that isn't syncing doesn't run it.
func TestEditIdleOnDemand(t *testing.T) {
	old, edited := newHeld("old"), newHeld("new")
	send, pump, cur := changedSource(t, true, old, edited)
	send(tea.KeyPressMsg{Code: tea.KeyEnter})
	send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !pump(5*time.Second, func() bool { return cur().settings.screen == scrList }) {
		t.Fatalf("not saved: %s", cur().settings.err)
	}
	pump(100*time.Millisecond, func() bool { return false })
	if len(edited.started) != 0 {
		t.Error("ran without being asked")
	}
}

// Today's meetings have their own section, by time; an earlier day's are
// over, not overdue; and no source tab lists them.
func TestCalendarInDayView(t *testing.T) {
	st, _ := store.Open(":memory:")
	defer st.Close()
	syncDemo(t, st)
	var m tea.Model = New(Options{Store: st, Config: config.Config{}, Sources: func(config.Config) ([]sources.Instance, error) { return sources.DemoInstances(), nil }})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m, _ = m.Update(m.(Model).load())

	got := map[string][]string{}
	for _, s := range m.(Model).daySections() {
		for _, it := range s.items {
			got[s.title] = append(got[s.title], it.Title)
		}
	}
	if want := []string{"Team standup", "Design review"}; !slices.Equal(got["Calendar"], want) {
		t.Errorf("Calendar = %q, want %q (all sections: %q)", got["Calendar"], want, got)
	}
	if slices.Contains(got["Overdue"], "Sprint retro") || slices.Contains(got["Due today"], "Team standup") {
		t.Errorf("a meeting outside the Calendar section: %q", got)
	}
	for _, it := range m.(Model).items {
		for tab := tabIssues; tab < tabCount; tab++ {
			if it.Kind == model.KindEvent && inTab(tab, it) {
				t.Errorf("%q is in the %s tab", it.Title, tabTitles[tab])
			}
		}
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "09:30–09:45") {
		t.Error("the standup's time isn't shown")
	}
}
