// Package ui is the bubbletea front end: day, week and month views.
package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/refresh"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

type viewKind int

const (
	dayView viewKind = iota
	weekView
	monthView
)

// uiMode is what the screen shows and who gets the keys: one at a time.
type uiMode int

const (
	modeMain     uiMode = iota // the tab's list, or the Agenda
	modeFilter                 // typing the text filter in the footer, over the list
	modeDetail                 // the item popup
	modeHelp                   // the ? popup
	modePicker                 // the f popup
	modeSettings               // the settings form, held in m.settings
)

type Options struct {
	Store      *store.Store
	Config     config.Config
	ConfigPath string
	// Sources builds the configured sources from a config; called at start
	// and again (in the background) after the settings form saves. The ones
	// with problems are left out and named in the error.
	Sources func(config.Config) ([]sources.Instance, error)
	Env     sources.Env // what building a source needs (the settings form checks them)
	Theme   config.Theme
	Notice  string // shown in the footer until the first key press
	// Ctx is cancelled when docket quits: running syncs (and the claude
	// process) stop. Jobs counts them so main can wait for that.
	Ctx       context.Context
	Jobs      *sync.WaitGroup
	NoticeErr bool // show Notice as an error (red)
}

type Model struct {
	opts     Options
	cfg      config.Config
	srcs     []sources.Instance
	mode     uiMode
	settings *settingsForm          // the form while mode is modeSettings, else nil
	undo     []model.Item           // dismissed this session, newest last
	details  map[string]detailEntry // full views fetched on open, by item id; cleared on refresh
	scroll   int                    // first line shown in the detail popup
	tickGen  int                    // current refresh timers; ticks from older ones are ignored
	tab      tabKind                // Agenda or a source
	presetOn [tabCount][]bool       // which presets (filters.go) are on, per tab
	dark     bool                   // terminal background is dark
	imgProto tea.ImageProtocol      // how the terminal draws pictures (Auto until it answers)
	pickSel  int                    // selected row in the f popup
	st       styles
	items    []model.Item
	syncs    map[string]store.SyncState
	running  map[string]bool

	view   viewKind
	cursor time.Time // focused day; also anchors week and month
	sel    int       // index into selectable() in day and week views
	now    time.Time

	filter textinput.Model

	// replying is the mail whose reply instructions are being typed in the
	// footer. Not a mode: it opens over the list or the detail popup, and
	// esc goes back to that.
	replying *model.Item
	reply    textinput.Model          // those instructions
	drafting map[string]bool          // item ids Claude is drafting a reply for
	drafts   map[string]sources.Draft // replies drafted this session, by item id
	marking  map[string]bool          // item ids being marked read in the mail service
	expanded bool                     // mail popup: show every message in full

	flash    string
	flashErr bool // flash is a failure (red), not a notice
	w, h     int
}

type (
	loadedMsg struct {
		items []model.Item
		syncs map[string]store.SyncState
		err   error
	}
	syncDoneMsg refresh.Result
	refreshMsg  struct{ all bool }
	clockMsg    time.Time
	tickMsg     struct {
		gen  int
		name string // the instance to refresh
	}
	flashMsg   string // a failure to show in the footer
	dismissMsg struct {
		title string
		undo  bool
		mail  bool
	}
	detailsMsg struct {
		id  string
		d   sources.Details
		err error
	}
	draftMsg struct {
		it  model.Item
		d   sources.Draft
		err error
	}
	markedMsg struct {
		it  model.Item
		err error
	}
)

type detailEntry struct {
	loading bool
	d       sources.Details
	err     error
}

func New(opts Options) Model {
	if opts.Ctx == nil {
		opts.Ctx = context.Background()
	}
	if opts.Jobs == nil {
		opts.Jobs = &sync.WaitGroup{}
	}
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type part of a title or status"
	ri := textinput.New()
	ri.Prompt = ""
	ri.Placeholder = "optional, e.g. accept and propose Tuesday 10:00"
	ri.CharLimit = 500
	srcs, err := opts.Sources(opts.Config)
	if err != nil {
		// Named in the footer, so it can be fixed from the settings form. A
		// notice from main (the welcome of a new config) goes first.
		slog.Warn("sources left out", "err", err)
		if opts.Notice == "" {
			opts.Notice, opts.NoticeErr = "Settings problem: "+strings.ReplaceAll(err.Error(), "\n", "; ")+". Press s to fix.", true
		}
	}
	now := time.Now()
	return Model{
		opts:     opts,
		cfg:      opts.Config,
		srcs:     srcs,
		st:       newStyles(true, opts.Theme, names(srcs)),
		syncs:    map[string]store.SyncState{},
		running:  map[string]bool{},
		details:  map[string]detailEntry{},
		presetOn: defaultPresets(),
		dark:     true,
		cursor:   model.StartOfDay(now),
		now:      now,
		filter:   ti,
		reply:    ri,
		drafting: map[string]bool{},
		drafts:   map[string]sources.Draft{},
		marking:  map[string]bool{},
		flash:    opts.Notice,
		flashErr: opts.NoticeErr,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.load,                     // render from cache first
		tea.RequestBackgroundColor, // adaptive colours
		tea.RequestImageSupport,    // can the header show the logo as a picture?
		func() tea.Msg { return refreshMsg{all: false} }, // Jira + GitHub, never Claude
		clock(),
		m.ticks(),
	)
}

func (m Model) load() tea.Msg {
	items, err := m.opts.Store.Items()
	syncs, err2 := m.opts.Store.Syncs()
	if err == nil {
		err = err2
	}
	return loadedMsg{items, syncs, err}
}

func clock() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg { return clockMsg(t) })
}

// ticks starts one timer per source that refreshes on its own interval.
func (m Model) ticks() tea.Cmd {
	var cmds []tea.Cmd
	for _, in := range m.srcs {
		cmds = append(cmds, m.tick(in))
	}
	return tea.Batch(cmds...)
}

func (m Model) tick(in sources.Instance) tea.Cmd {
	if in.Interval <= 0 {
		return nil
	}
	gen, name := m.tickGen, in.Name
	return tea.Tick(in.Interval, func(time.Time) tea.Msg { return tickMsg{gen: gen, name: name} })
}

// names are the instances' names, in order (for colours).
func names(srcs []sources.Instance) []string {
	out := make([]string, len(srcs))
	for i, in := range srcs {
		out[i] = in.Name
	}
	return out
}

// inst is the configured source called name.
func (m Model) inst(name string) (sources.Instance, bool) {
	for _, in := range m.srcs {
		if in.Name == name {
			return in, true
		}
	}
	return sources.Instance{}, false
}

// label is how source name is shown: its label, else its name.
func (m Model) label(name string) string {
	if in, ok := m.inst(name); ok && in.Label != "" {
		return in.Label
	}
	return name
}

// job runs fn in the background with the app's context, counted in Jobs so
// quitting can wait for it to stop.
func (m Model) job(fn func(ctx context.Context) tea.Msg) tea.Cmd {
	m.opts.Jobs.Add(1)
	ctx := m.opts.Ctx
	return func() tea.Msg {
		defer m.opts.Jobs.Done()
		return fn(ctx)
	}
}

// refresh starts one background sync per source not already running.
// On-demand sources only run when all is true.
func (m *Model) refresh(all bool) tea.Cmd {
	var cmds []tea.Cmd
	for _, in := range m.srcs {
		if !in.OnDemand || all {
			cmds = append(cmds, m.refreshOne(in))
		}
	}
	return tea.Batch(cmds...)
}

// refreshOne syncs one source in the background, unless it is running.
func (m *Model) refreshOne(in sources.Instance) tea.Cmd {
	if m.running[in.Name] {
		return nil
	}
	m.running[in.Name] = true
	st := m.opts.Store
	return m.job(func(ctx context.Context) tea.Msg { return syncDoneMsg(refresh.Run(ctx, st, in)) })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case tea.ImageSupportMsg:
		m.imgProto = msg.Protocol
		return m, nil
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		m.st = newStyles(msg.IsDark(), m.opts.Theme, names(m.srcs))
		return m, nil
	case loadedMsg:
		if msg.err != nil {
			slog.Error("load cache", "err", msg.err)
			m.flash, m.flashErr = "cache error: "+msg.err.Error(), true
		}
		m.items, m.syncs, m.now = msg.items, msg.syncs, time.Now()
		m.clampSel()
		return m, nil
	case syncDoneMsg:
		m.running[msg.Source] = false
		return m, m.load
	case refreshMsg:
		return m, m.refresh(msg.all)
	case tickMsg:
		in, ok := m.inst(msg.name)
		if msg.gen != m.tickGen || !ok { // a timer from before the settings changed
			return m, nil
		}
		return m, tea.Batch(m.refreshOne(in), m.tick(in))
	case clockMsg:
		m.now = time.Time(msg)
		return m, clock()
	case flashMsg:
		m.flash, m.flashErr = string(msg), true
		return m, nil
	case detailsMsg:
		m.details[msg.id] = detailEntry{d: msg.d, err: msg.err}
		return m, nil
	case markedMsg:
		delete(m.marking, msg.it.ID)
		if msg.err != nil {
			slog.Warn("mark read", "id", msg.it.ID, "err", msg.err)
			m.flash, m.flashErr = "Couldn't mark “"+msg.it.Title+"” as read: "+msg.err.Error(), true
			return m, nil
		}
		if it, ok := m.selected(); ok && it.ID == msg.it.ID && m.mode == modeDetail {
			m.mode = modeMain
		}
		m.flash, m.flashErr = "Marked “"+msg.it.Title+"” as read.", false
		return m, m.load
	case draftMsg:
		delete(m.drafting, msg.it.ID)
		if msg.err != nil {
			slog.Warn("draft", "id", msg.it.ID, "err", msg.err)
			m.flash, m.flashErr = "Draft for “"+msg.it.Title+"” failed: "+msg.err.Error(), true
			return m, nil
		}
		m.drafts[msg.it.ID] = msg.d
		m.flash, m.flashErr = "Draft saved for “"+msg.it.Title+"”, not sent. Read it in your mail before sending (o opens the thread).", false
		return m, nil
	case dismissMsg:
		m.flash, m.flashErr = "Dismissed “"+msg.title+"”. Press u to undo.", false
		if msg.mail {
			m.flash = "Marked “" + msg.title + "” as done. Press u to undo."
		}
		if msg.undo {
			m.flash = "Restored “" + msg.title + "”."
		}
		return m, m.load
	case settingsSavedMsg:
		if m.mode != modeSettings {
			return m, nil
		}
		m.settings.saving = false
		if msg.err != nil {
			m.settings.err = msg.err.Error()
			return m, nil
		}
		m.cfg, m.srcs = msg.cfg, msg.srcs
		m.settings.screen, m.settings.sel = scrList, 0 // back to the list, to add or edit more
		m.st = newStyles(m.dark, m.opts.Theme, names(m.srcs))
		m.flash, m.flashErr = "Settings saved.", false
		m.tickGen++ // timers start over with the new sources and intervals
		// load: a deleted source's items are gone from the cache.
		return m, tea.Batch(m.load, m.refresh(false), m.ticks())
	case savedSecretsMsg:
		if f := m.settings; m.mode == modeSettings && f.screen == scrEdit && !f.isNew && f.src.Name == msg.source {
			for i, fd := range f.fields {
				if msg.saved[fd.Key] {
					f.inputs[i].Placeholder = "saved (leave empty to keep it)"
				}
			}
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.PasteMsg: // bracketed paste arrives as one message, not as keys
		var cmd tea.Cmd
		switch {
		case m.mode == modeSettings:
			f := m.settings
			f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
		case m.replying != nil:
			m.reply, cmd = m.reply.Update(msg)
		case m.mode == modeFilter:
			m.filter, cmd = m.filter.Update(msg)
		}
		return m, cmd
	}
	return m, nil
}

func (m Model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.flash = ""
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	if m.replying != nil {
		switch msg.String() {
		case "enter":
			return m, m.sendDraft()
		case "esc":
			m.replying = nil
			m.reply.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.reply, cmd = m.reply.Update(msg)
		return m, cmd
	}

	switch m.mode {
	case modeSettings:
		return m.settingsKey(msg)
	case modePicker:
		switch {
		case key.Matches(msg, keys.Close, keys.Presets):
			m.mode = modeMain
		case key.Matches(msg, keys.Down):
			m.pickSel = min(m.pickSel+1, len(tabPresets[m.tab])-1)
		case key.Matches(msg, keys.Up):
			m.pickSel = max(m.pickSel-1, 0)
		case msg.String() == "space", key.Matches(msg, keys.Open):
			m.presetOn[m.tab][m.pickSel] = !m.presetOn[m.tab][m.pickSel]
			m.sel = 0
		case key.Matches(msg, keys.Quit):
			return m, tea.Quit
		}
		m.clampSel()
		return m, nil
	case modeFilter:
		switch msg.String() {
		case "enter":
			m.mode = modeMain
			m.filter.Blur()
		case "esc":
			m.mode = modeMain
			m.filter.Blur()
			m.filter.SetValue("")
		default:
			var cmd tea.Cmd
			m.filter, cmd = m.filter.Update(msg)
			m.sel = 0
			return m, cmd
		}
		m.clampSel()
		return m, nil
	case modeHelp:
		switch {
		case key.Matches(msg, keys.Quit):
			return m, tea.Quit
		case key.Matches(msg, keys.Help, keys.Close):
			m.mode = modeMain
		}
		return m, nil
	case modeDetail:
		switch {
		case key.Matches(msg, keys.Quit):
			return m, tea.Quit
		case key.Matches(msg, keys.Close, keys.Open):
			m.mode = modeMain
		case key.Matches(msg, keys.Down):
			m.scroll = min(m.scroll+1, m.maxScroll())
		case key.Matches(msg, keys.Up):
			m.scroll = max(m.scroll-1, 0)
		case msg.String() == "space" || msg.String() == "pgdown":
			m.scroll = min(m.scroll+m.detailPage(), m.maxScroll())
		case msg.String() == "pgup":
			m.scroll = max(m.scroll-m.detailPage(), 0)
		case key.Matches(msg, keys.Browser):
			return m, m.openSelected()
		case key.Matches(msg, keys.Dismiss):
			return m, m.dismiss()
		case key.Matches(msg, keys.Draft):
			return m, m.startReply()
		case key.Matches(msg, keys.MarkRead):
			return m, m.markRead()
		case key.Matches(msg, keys.ExpandAll):
			m.expanded, m.scroll = !m.expanded, 0
		}
		return m, nil
	}

	// modeMain
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Help):
		m.mode = modeHelp
	case key.Matches(msg, keys.Settings):
		m.mode, m.settings = modeSettings, newSettings()
		return m, nil
	case key.Matches(msg, keys.Day):
		m.setView(dayView)
	case key.Matches(msg, keys.Week):
		m.setView(weekView)
	case key.Matches(msg, keys.Month):
		m.setView(monthView)
	case key.Matches(msg, keys.Prev):
		m.shift(-1)
	case key.Matches(msg, keys.Next):
		m.shift(1)
	case key.Matches(msg, keys.Today):
		m.cursor, m.sel = model.StartOfDay(m.now), 0
	case key.Matches(msg, keys.Up):
		m.move(-1)
	case key.Matches(msg, keys.Down):
		m.move(1)
	case key.Matches(msg, keys.Open):
		if m.inMonth() {
			m.setView(dayView)
		} else if it, ok := m.selected(); ok {
			m.mode, m.scroll, m.expanded = modeDetail, 0, false
			return m, m.loadDetails(it)
		}
	case key.Matches(msg, keys.Close):
		m.filter.SetValue("")
	case key.Matches(msg, keys.Browser):
		return m, m.openSelected()
	case key.Matches(msg, keys.Dismiss):
		return m, m.dismiss()
	case key.Matches(msg, keys.Undo):
		return m, m.undoDismiss()
	case key.Matches(msg, keys.Draft):
		return m, m.startReply()
	case key.Matches(msg, keys.MarkRead):
		return m, m.markRead()
	case key.Matches(msg, keys.Refresh):
		m.details = map[string]detailEntry{}
		return m, m.refresh(false)
	case key.Matches(msg, keys.RefreshAll):
		m.details = map[string]detailEntry{}
		return m, m.refresh(true)
	case key.Matches(msg, keys.Presets):
		m.mode, m.pickSel = modePicker, 0
		return m, nil
	case key.Matches(msg, keys.NextTab):
		m.setTab((m.tab + 1) % tabCount)
	case key.Matches(msg, keys.PrevTab):
		m.setTab((m.tab + tabCount - 1) % tabCount)
	case key.Matches(msg, keys.Filter):
		m.mode = modeFilter
		return m, m.filter.Focus()
	case key.Matches(msg, keys.Toggle):
		m.setTab(tabKind(msg.String()[0] - '1'))
	}
	m.clampSel()
	return m, nil
}

// setView switches the Agenda view; d, w and m always lead to the Agenda.
func (m *Model) setView(v viewKind) { m.tab, m.view, m.sel = tabAgenda, v, 0 }

func (m *Model) setTab(t tabKind) { m.tab, m.sel = t, 0 }

// inMonth reports whether the Agenda's month grid is showing.
func (m Model) inMonth() bool { return m.tab == tabAgenda && m.view == monthView }

// shift moves one period back (-1) or forward (+1) in the Agenda.
func (m *Model) shift(n int) {
	if m.tab != tabAgenda {
		return
	}
	switch m.view {
	case dayView:
		m.cursor = m.cursor.AddDate(0, 0, n)
	case weekView:
		m.cursor = m.cursor.AddDate(0, 0, 7*n)
	case monthView:
		m.cursor = model.AddMonths(m.cursor, n)
	}
	m.sel = 0
}

// move changes the selection; in the month view it moves the focused day.
func (m *Model) move(n int) {
	if m.inMonth() {
		m.cursor = m.cursor.AddDate(0, 0, n)
		return
	}
	m.sel += n
}

func (m *Model) clampSel() {
	m.sel = max(0, min(m.sel, len(m.selectable())-1))
}

// matches reports whether it passes the text filter.
func (m Model) matches(it model.Item) bool {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	return q == "" || strings.Contains(strings.ToLower(it.Title+" "+it.Status), q)
}

// visible are the current tab's items that pass its filters.
func (m Model) visible() []model.Item {
	var out []model.Item
	for _, it := range m.items {
		if inTab(m.tab, it) && m.passes(m.tab, it) {
			out = append(out, it)
		}
	}
	return out
}

// selectable is the flat, ordered list the selection index points into.
func (m Model) selectable() []model.Item {
	var out []model.Item
	switch {
	case m.tab != tabAgenda:
		for _, s := range m.sourceSections() {
			out = append(out, s.items...)
		}
	case m.view == dayView:
		for _, s := range m.daySections() {
			out = append(out, s.items...)
		}
	case m.view == weekView:
		for _, col := range m.weekColumns() {
			out = append(out, col...)
		}
	}
	return out
}

func (m Model) selected() (model.Item, bool) {
	items := m.selectable()
	if m.sel < 0 || m.sel >= len(items) {
		return model.Item{}, false
	}
	return items[m.sel], true
}

// dueOn returns the visible items due on day, most important first.
func (m Model) dueOn(items []model.Item, day time.Time) []model.Item {
	var out []model.Item
	for _, it := range items {
		if it.Due != nil && model.SameDay(day, *it.Due) {
			out = append(out, it)
		}
	}
	sortItems(out)
	return out
}

func sortItems(items []model.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if (a.Due == nil) != (b.Due == nil) {
			return a.Due != nil
		}
		if a.Due != nil && !a.Due.Equal(*b.Due) {
			return a.Due.Before(*b.Due)
		}
		return a.Title < b.Title
	})
}

// loadDetails fetches the full view of it once, if its source can.
func (m *Model) loadDetails(it model.Item) tea.Cmd {
	if _, done := m.details[it.ID]; done {
		return nil
	}
	in, _ := m.inst(it.Source)
	d, ok := in.Src.(sources.Detailer)
	if !ok {
		return nil
	}
	id, wait := strings.TrimPrefix(it.ID, it.Source+":"), 20*time.Second
	if it.Ref != "" {
		id = it.Ref
	}
	if in.OnDemand {
		wait = 4 * time.Minute // e.g. a Claude run, which stops itself at 3
	}
	m.details[it.ID] = detailEntry{loading: true}
	return m.job(func(ctx context.Context) tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		full, err := d.Details(ctx, id)
		if err != nil {
			slog.Warn("details", "id", it.ID, "err", err)
		}
		return detailsMsg{id: it.ID, d: full, err: err}
	})
}

// sourceOf is the source that made it, or nil.
func (m Model) sourceOf(it model.Item) sources.Source {
	in, _ := m.inst(it.Source)
	return in.Src
}

// markRead marks the selected mail read in Gmail, then drops it from the
// list (the next check would anyway).
func (m *Model) markRead() tea.Cmd {
	it, ok := m.selected()
	a, can := m.sourceOf(it).(sources.MailActor)
	switch {
	case !ok:
		return nil
	case it.Kind != model.KindMessage:
		m.flash, m.flashErr = "Only messages can be marked as read.", false
		return nil
	case !can:
		m.flash, m.flashErr = m.label(it.Source)+" can't mark messages read.", false
		return nil
	case it.Ref == "":
		m.flash, m.flashErr = "This message has no thread to mark. Press R to check again, then retry.", true
		return nil
	case m.marking[it.ID]:
		return nil
	}
	m.marking[it.ID] = true
	m.flash, m.flashErr = "Marking “"+it.Title+"” as read…", false
	st := m.opts.Store
	return m.job(func(ctx context.Context) tea.Msg {
		err := a.MarkRead(ctx, it.Ref)
		if err == nil {
			err = st.Remove(it.ID)
		}
		return markedMsg{it: it, err: err}
	})
}

// startReply asks for instructions for a reply to the selected message.
func (m *Model) startReply() tea.Cmd {
	it, ok := m.selected()
	_, can := m.sourceOf(it).(sources.Drafter)
	switch {
	case !ok:
		return nil
	case it.Kind != model.KindMessage:
		m.flash, m.flashErr = "Only messages can be answered.", false
	case !can:
		m.flash, m.flashErr = m.label(it.Source)+" can't draft replies.", false
	case it.Ref == "":
		m.flash, m.flashErr = "This message has no thread to reply in. Press R to check again, then retry.", true
	case m.drafting[it.ID]:
		m.flash, m.flashErr = "A reply to this message is already being drafted.", false
	default:
		m.replying = &it
		m.reply.SetValue("")
		return m.reply.Focus()
	}
	return nil
}

// sendDraft starts the background Claude run for the reply being typed.
func (m *Model) sendDraft() tea.Cmd {
	it, instr := *m.replying, m.reply.Value()
	d, _ := m.sourceOf(it).(sources.Drafter) // startReply checked it
	m.replying = nil
	m.reply.Blur()
	m.drafting[it.ID] = true
	m.flash, m.flashErr = "Claude is drafting a reply to “"+it.Title+"”…", false
	return m.job(func(ctx context.Context) tea.Msg {
		draft, err := d.Draft(ctx, it.Ref, instr)
		return draftMsg{it: it, d: draft, err: err}
	})
}

// dismiss hides the selected item locally; nothing changes upstream.
func (m *Model) dismiss() tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	m.undo = append(m.undo, it)
	if m.mode == modeDetail {
		m.mode = modeMain
	}
	st := m.opts.Store
	return func() tea.Msg {
		if err := st.Dismiss(it.ID, time.Now()); err != nil {
			return flashMsg("dismiss failed: " + err.Error())
		}
		return dismissMsg{title: it.Title, mail: it.Kind == model.KindMessage}
	}
}

func (m *Model) undoDismiss() tea.Cmd {
	if len(m.undo) == 0 {
		m.flash, m.flashErr = "Nothing to undo.", false
		return nil
	}
	it := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	st := m.opts.Store
	return func() tea.Msg {
		if err := st.Undismiss(it.ID); err != nil {
			return flashMsg("undo failed: " + err.Error())
		}
		return dismissMsg{title: it.Title, undo: true}
	}
}

func (m Model) openSelected() tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	url := it.URL
	return func() tea.Msg {
		// Only hand real web links to the opener: URLs from Claude are untrusted.
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return flashMsg("This item has no link to open.")
		}
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		cmd := exec.Command(opener, url)
		if err := cmd.Start(); err != nil {
			slog.Error("open url", "url", url, "err", err)
			return flashMsg("open failed: " + err.Error())
		}
		go cmd.Wait()
		return nil
	}
}

// ---- rendering ----

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.Images = m.logoImage()
	v.AltScreen = true
	v.WindowTitle = "docket"
	return v
}

func ago(t, now time.Time) string {
	if t.IsZero() {
		return "not yet"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// fit truncates s to w cells and pads it with spaces to exactly w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// window returns at most h lines of lines, scrolled so line sel is visible.
func window(lines []string, sel, h int) []string {
	if len(lines) <= h {
		return lines
	}
	start := max(0, min(sel-h/2, len(lines)-h))
	return lines[start : start+h]
}
