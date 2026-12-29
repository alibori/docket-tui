// Package ui is the Bubble Tea front end: the tabs (Agenda by day, week
// and month; Issues, Code, Inbox), the detail, help, filter and dismissed
// popups, and the settings form.
package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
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
	"github.com/alibori/docket-tui/internal/proc"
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
	modeMain      uiMode = iota // the tab's list, or the Agenda
	modeFilter                  // typing the text filter in the footer, over the list
	modeDetail                  // the item popup
	modeHelp                    // the ? popup
	modePicker                  // the f popup
	modeSettings                // the settings form, held in m.settings
	modeDismissed               // the U popup: dismissed items, to bring back
	modeStandup                 // the S popup: what to say at the standup
)

// Options is what main hands the UI.
type Options struct {
	Store      *store.Store  // the cache the views read and syncs write
	Config     config.Config // the config as loaded; the settings form changes a copy
	ConfigPath string        // where the settings form saves it
	// Sources builds the configured sources from a config; called at start
	// and again (in the background) after the settings form saves. The ones
	// with problems are left out and named in the error.
	Sources func(config.Config) ([]sources.Instance, error)
	Theme   config.Theme
	Profile string // shown at the start of the status bar; "" = the default one
	Version string // docket's own, shown at the end of the status bar
	Notice  string // shown in the footer until the first key press, or for flashFor if not NoticeErr
	// Ctx is cancelled when docket quits: running syncs (and the
	// programs they run) stop. Jobs counts them so main can wait for that.
	Ctx       context.Context
	Jobs      *sync.WaitGroup
	NoticeErr bool // show Notice as an error (red)
}

// Model is the whole UI state; Update returns a changed copy.
type Model struct {
	opts     Options
	cfg      config.Config
	srcs     []sources.Instance
	mode     uiMode
	settings *settingsForm          // the form while mode is modeSettings, else nil
	undo     []model.Item           // dismissed or snoozed this session, newest last
	details  map[string]detailEntry // full views fetched on open, by item id; cleared on refresh
	scroll   int                    // first line shown in the detail or help popup
	detailID string                 // the item the detail popup shows
	quitAsk  bool                   // q was pressed during a draft or another mail action: the next q quits
	tickGen  int                    // current refresh timers; ticks from older ones are ignored
	tab      tabKind                // Agenda or a source
	presetOn [tabCount][]bool       // which presets (filters.go) are on, per tab
	dark     bool                   // terminal background is dark
	focused  bool                   // the terminal said the user is looking at docket; false if it never says
	imgProto tea.ImageProtocol      // how the terminal draws pictures (Auto until it answers)
	pickSel  int                    // selected row in the f popup
	gone     []store.Hidden         // the U popup's dismissed items, last dismissed first
	goneSel  int                    // selected row in the U popup
	standup  standupState           // the S popup
	st       styles
	items    []model.Item
	picks    map[string]time.Time // ids of the items picked to work on, and when
	syncs    map[string]store.SyncState
	running  map[string]syncRun // sources syncing now

	view   viewKind
	cursor time.Time // focused day; also anchors week and month
	sel    int       // index into selectable() in day and week views
	now    time.Time

	filter textinput.Model

	// replying is the mail whose reply instructions are being typed in the
	// footer. Not a mode: it opens over the list or the detail popup, and
	// esc goes back to that.
	replying *model.Item
	labeling bool                     // the prompt asks for a label for replying's thread instead
	reply    textinput.Model          // those instructions
	drafting map[string]time.Time     // item ids a reply is being drafted for, since when
	drafts   map[string]sources.Draft // replies drafted this session, by item id
	acting   map[string]string        // item ids being changed in the mail service, and how: "marking read…"
	leaving  map[string]bool          // the ones of acting that are off the list already
	expanded bool                     // mail popup: show every message in full

	flash    string
	flashErr bool // flash is a failure (red), not a notice
	// flashSeen is the flash the clock last saw and flashAt when it first
	// did, so a notice can go after flashFor.
	flashSeen string
	flashAt   time.Time
	w, h      int
}

type (
	loadedMsg struct {
		items []model.Item
		picks map[string]time.Time
		syncs map[string]store.SyncState
		err   error
		back  bool // an item came back (act failed): stay on the selected one
	}
	syncDoneMsg struct {
		source string
		done   chan struct{} // which run ended: a stopped one may end after the next has started
		notify []model.Item  // what the sync brought that is worth a notification
	}
	refreshMsg struct{ all bool }
	clockMsg   time.Time
	tickMsg    struct {
		gen  int
		name string // the instance to refresh
	}
	flashMsg   string // a failure to show in the footer
	dismissMsg struct {
		title string
		undo  bool
		mail  bool
		until time.Time // snoozed until then; zero = dismissed
	}
	detailsMsg struct {
		id  string
		d   sources.Details
		err error
	}
	draftMsg struct {
		it   model.Item
		d    sources.Draft
		none bool // the user wrote nothing
		err  error
		kept string // the file with the reply, if it couldn't be saved
	}
	// replyFileMsg: the file the user writes a reply in is ready to edit.
	replyFileMsg struct {
		it          model.Item
		path, quote string // quote is what the file starts with
		err         error
	}
	// replyWrittenMsg: the editor closed; err is how it failed, if it did.
	replyWrittenMsg struct {
		it          model.Item
		path, quote string
		err         error
	}
	// actedMsg: a change to a message at its source (m.act) ended.
	actedMsg struct {
		it         model.Item
		done, fail string // what to say if it worked, and if not
		err        error
	}
)

// syncRun is one sync of a source in the background.
type syncRun struct {
	start   time.Time
	cancel  context.CancelFunc
	stopped bool          // its source was edited: the next sync may start, after this one
	done    chan struct{} // closed when it has ended and writes nothing more
}

type detailEntry struct {
	loading bool
	started time.Time          // when loading began
	cancel  context.CancelFunc // stops the loading (closing the popup stops a slow run)
	d       sources.Details
	err     error
}

type (
	// peekMsg: the selection rested on id a moment, so the side panel may
	// load its full view.
	peekMsg string
	// goneMsg carries the dismissed items for the U popup, after restored
	// (a title) was brought back, if any.
	goneMsg struct {
		items    []store.Hidden
		err      error
		restored string
	}
)

// peekDelay is how long the selection must rest on an item before the side
// panel loads its full view: holding j through a list fetches nothing.
const peekDelay = 300 * time.Millisecond

// flashFor is how long a notice covers the keys in the footer. Failures
// stay until a key is pressed: they may come while nobody is looking.
const flashFor = 10 * time.Second

// New builds the UI from opts, building the configured sources; ones with
// problems are left out and named in the footer.
func New(opts Options) Model {
	if opts.Ctx == nil {
		opts.Ctx = context.Background()
	}
	if opts.Jobs == nil {
		opts.Jobs = &sync.WaitGroup{}
	}
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "part of a title, status, source or mail"
	ri := textinput.New()
	ri.Prompt = ""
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
		running:  map[string]syncRun{},
		details:  map[string]detailEntry{},
		presetOn: loadPresets(opts.Store),
		dark:     true,
		cursor:   model.StartOfDay(now),
		now:      now,
		filter:   ti,
		reply:    ri,
		drafting: map[string]time.Time{},
		drafts:   map[string]sources.Draft{},
		acting:   map[string]string{},
		leaving:  map[string]bool{},
		flash:    opts.Notice,
		flashErr: opts.NoticeErr,
	}
}

// Init shows the cache, then starts the first refresh and the timers.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.load,                     // render from cache first
		tea.RequestBackgroundColor, // adaptive colours
		tea.RequestImageSupport,    // can the header show the logo as a picture?
		func() tea.Msg { return refreshMsg{all: false} }, // never the on-demand sources
		clock(),
		m.ticks(),
	)
}

func (m Model) load() tea.Msg {
	items, err := m.opts.Store.Items()
	picks, err2 := m.opts.Store.Picks()
	syncs, err3 := m.opts.Store.Syncs()
	return loadedMsg{items: items, picks: picks, syncs: syncs, err: cmp.Or(err, err2, err3)}
}

// clock ticks every second: dates roll over, and the slow runs (an AI's,
// up to minutes) show how long they have been going.
func clock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) })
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

// refreshOne syncs one source in the background, unless it is running. A
// stopped sync is waited for, so its items can't replace the new ones.
func (m *Model) refreshOne(in sources.Instance) tea.Cmd {
	old, ok := m.running[in.Name]
	if ok && !old.stopped {
		return nil
	}
	ctx, cancel := context.WithCancel(m.opts.Ctx)
	done := make(chan struct{})
	m.running[in.Name] = syncRun{start: time.Now(), cancel: cancel, done: done}
	st := m.opts.Store
	return m.job(func(context.Context) tea.Msg {
		defer close(done)
		defer cancel()
		if ok {
			<-old.done
		}
		res := refresh.Run(ctx, st, in) // logs and stores how it went
		return syncDoneMsg{source: in.Name, done: done, notify: res.Notify}
	})
}

// sourceChanged stops the sync of the source called name, just edited or
// deleted: it runs with the old settings. An edited source syncs again; a
// deleted one is forgotten once more, as that sync may have stored items.
func (m *Model) sourceChanged(name string) tea.Cmd {
	run, ok := m.running[name]
	if !ok {
		return nil
	}
	run.cancel()
	if _, i := m.cfg.Find(name); i < 0 {
		delete(m.running, name)
		st, keep, load := m.opts.Store, m.cfg.Names(), m.load
		return m.job(func(context.Context) tea.Msg {
			<-run.done
			if err := st.Keep(keep); err != nil {
				slog.Warn("forget deleted source", "source", name, "err", err)
			}
			return load()
		})
	}
	run.stopped = true
	m.running[name] = run
	if in, ok := m.inst(name); ok { // also an on-demand one: the user had asked for it
		return m.refreshOne(in)
	}
	return nil
}

// Update handles one message; slow work goes out as a job (m.job).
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
		keep := m.selectedID()
		m.items, m.picks, m.syncs = msg.items, msg.picks, msg.syncs
		m.items = slices.DeleteFunc(m.items, func(it model.Item) bool { return m.leaving[it.ID] })
		m.setNow(time.Now())
		if msg.back {
			if i := slices.IndexFunc(m.selectable(), func(it model.Item) bool { return it.ID == keep }); i >= 0 {
				m.sel = i
			}
		}
		m.clampSel()
		if m.mode == modeDetail { // an item left (x, I): the popup moves on to the next
			return m, m.showDetail(false)
		}
		return m, m.peek()
	case syncDoneMsg:
		if m.running[msg.source].done == msg.done {
			delete(m.running, msg.source)
			return m, tea.Batch(m.load, m.notify(msg.source, msg.notify))
		}
		return m, m.load
	case tea.FocusMsg:
		m.focused = true
		return m, nil
	case tea.BlurMsg:
		m.focused = false
		return m, nil
	case refreshMsg:
		return m, m.refresh(msg.all)
	case tickMsg:
		in, ok := m.inst(msg.name)
		if msg.gen != m.tickGen || !ok { // a timer from before the settings changed
			return m, nil
		}
		return m, tea.Batch(m.refreshOne(in), m.tick(in))
	case clockMsg:
		old := m.now
		m.setNow(time.Time(msg))
		m.expireFlash()
		if !model.SameDay(old, m.now) { // snoozes end at midnight
			return m, tea.Batch(clock(), m.load)
		}
		return m, clock()
	case flashMsg:
		m.flash, m.flashErr = string(msg), true
		return m, nil
	case detailsMsg:
		if errors.Is(msg.err, context.Canceled) { // stopped on purpose (stopLoading, quit)
			return m, nil
		}
		m.details[msg.id] = detailEntry{d: msg.d, err: msg.err}
		return m, nil
	case peekMsg:
		if it, ok := m.selected(); ok && it.ID == string(msg) && m.mode == modeMain {
			return m, m.loadDetails(it)
		}
		return m, nil
	case goneMsg:
		if msg.err != nil {
			m.flash, m.flashErr = "Couldn't read the dismissed items: "+msg.err.Error(), true
			return m, nil
		}
		m.gone = msg.items
		m.goneSel = max(0, min(m.goneSel, len(m.gone)-1))
		if msg.restored != "" {
			m.flash, m.flashErr = "Restored “"+msg.restored+"”.", false
			return m, m.load
		}
		return m, nil
	case actedMsg:
		delete(m.acting, msg.it.ID)
		delete(m.leaving, msg.it.ID)
		if msg.err != nil {
			slog.Warn("message action", "id", msg.it.ID, "err", msg.err)
			m.flash, m.flashErr = msg.fail+": "+msg.err.Error(), true
			return m, func() tea.Msg {
				all := m.load().(loadedMsg)
				all.back = true
				return all
			}
		}
		m.flash, m.flashErr = msg.done, false
		return m, m.load
	case standupMsg:
		if msg.run == m.standup.run { // else its popup was closed, or started over
			m.standup.loading, m.standup.report, m.standup.err = false, msg.report, msg.err
		}
		return m, nil
	case standupFileMsg:
		return m, m.editStandup(msg)
	case standupEditedMsg:
		m.standupEdited(msg)
		return m, nil
	case replyFileMsg:
		return m, m.editReply(msg)
	case replyWrittenMsg:
		return m, m.saveReply(msg)
	case draftMsg:
		delete(m.drafting, msg.it.ID)
		if msg.err != nil {
			slog.Warn("draft", "id", msg.it.ID, "err", msg.err, "kept", msg.kept)
			m.flash, m.flashErr = "Draft for “"+msg.it.Title+"” failed: "+msg.err.Error(), true
			if msg.kept != "" { // the path first: it is long on macOS, and the footer cuts the end
				m.flash = "Your reply is in " + msg.kept + ": " + msg.err.Error()
			}
			return m, nil
		}
		if msg.none {
			m.flash, m.flashErr = "No reply written: nothing was saved.", false
			return m, nil
		}
		m.drafts[msg.it.ID] = msg.d
		m.flash, m.flashErr = "Draft saved for “"+msg.it.Title+"”, not sent. Read it in your mail before sending", false
		if msg.it.URL != "" {
			m.flash += " (o opens the thread)"
		}
		m.flash += "."
		return m, nil
	case dismissMsg:
		m.flash, m.flashErr = "Dismissed “"+msg.title+"”. Press u to undo.", false
		if msg.mail {
			m.flash = "Marked “" + msg.title + "” as done. Press u to undo."
		}
		if !msg.until.IsZero() {
			m.flash = "Snoozed “" + msg.title + "” until " + msg.until.Format("Mon 2 Jan") + ". Press u to undo."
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
		changed := m.sourceChanged(msg.changed)
		// load: a deleted source's items are gone from the cache.
		return m, tea.Batch(m.load, changed, m.refresh(false), m.ticks())
	case notifySavedMsg:
		if m.settings != nil {
			m.settings.saving = false
		}
		if msg.err != nil {
			slog.Warn("save notifications", "err", msg.err)
			if m.settings != nil {
				m.settings.err = msg.err.Error()
			}
			return m, nil
		}
		m.cfg.Notifications, m.cfg.NotifyNewMail = msg.how, msg.mail
		m.flash, m.flashErr = "Settings saved.", false
		return m, nil
	case tea.NotificationSupportMsg: // asked for by a test
		if !msg.Supported {
			m.flash, m.flashErr = "This terminal can't show notifications. Try System.", true
		}
		return m, nil
	case signInReadyMsg:
		return m, m.signInReady(msg)
	case signInDoneMsg:
		return m, m.signInDone(msg)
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
		before := m.selectedID()
		next, cmd := m.onKey(msg)
		if nm := next.(Model); nm.selectedID() != before {
			return nm, tea.Batch(cmd, nm.peek())
		}
		return next, cmd
	case tea.PasteMsg: // bracketed paste arrives as one message, not as keys
		var cmd tea.Cmd
		switch {
		case m.mode == modeSettings && m.settings.screen == scrEdit: // the list and type screens have no inputs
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
	m.flash, m.flashSeen = "", ""
	armed := m.quitAsk
	m.quitAsk = false
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	if m.replying != nil {
		switch msg.String() {
		case "enter":
			if m.labeling {
				return m, m.addLabel()
			}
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
			m.clampSel()
			return m, m.savePresets()
		case key.Matches(msg, keys.Quit):
			return m.quit(armed)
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
			return m.quit(armed)
		case key.Matches(msg, keys.Help, keys.Close):
			m.mode = modeMain
		case key.Matches(msg, keys.Down):
			m.scroll = min(m.scroll+1, max(0, len(m.helpLines())-m.popupPage()))
		case key.Matches(msg, keys.Up):
			m.scroll = max(m.scroll-1, 0)
		}
		return m, nil
	case modeStandup:
		return m.standupKey(msg, armed)
	case modeDismissed:
		switch {
		case key.Matches(msg, keys.Quit):
			return m.quit(armed)
		case key.Matches(msg, keys.Close, keys.Dismissed):
			m.mode = modeMain
		case key.Matches(msg, keys.Down):
			m.goneSel = max(0, min(m.goneSel+1, len(m.gone)-1))
		case key.Matches(msg, keys.Up):
			m.goneSel = max(m.goneSel-1, 0)
		case key.Matches(msg, keys.Open, keys.Undo):
			return m, m.restore()
		}
		return m, nil
	case modeDetail:
		switch {
		case key.Matches(msg, keys.Quit):
			return m.quit(armed)
		case key.Matches(msg, keys.Close):
			m.stopLoading()
			m.mode = modeMain
		case key.Matches(msg, keys.Open): // the full view, if it waits for enter
			if it, ok := m.selected(); ok {
				return m, m.loadDetails(it)
			}
		case key.Matches(msg, keys.Prev, keys.Next):
			m.sel += map[bool]int{true: -1, false: 1}[key.Matches(msg, keys.Prev)]
			m.clampSel()
			return m, m.showDetail(false)
		case key.Matches(msg, keys.Down):
			m.scroll = min(m.scroll+1, m.maxScroll())
		case key.Matches(msg, keys.Up):
			m.scroll = max(m.scroll-1, 0)
		case msg.String() == "space" || key.Matches(msg, keys.PageDown):
			m.scroll = min(m.scroll+m.popupPage(), m.maxScroll())
		case key.Matches(msg, keys.PageUp):
			m.scroll = max(m.scroll-m.popupPage(), 0)
		case key.Matches(msg, keys.Browser):
			return m, m.openSelected()
		case key.Matches(msg, keys.Dismiss):
			return m, m.dismiss(time.Time{})
		case key.Matches(msg, keys.Snooze, keys.SnoozeWeek):
			return m, m.dismiss(m.snoozeEnd(msg))
		case key.Matches(msg, keys.Pick):
			return m, m.togglePick()
		case key.Matches(msg, keys.Draft):
			return m, m.startReply()
		case key.Matches(msg, keys.MarkRead):
			return m, m.markRead()
		case key.Matches(msg, keys.Delete):
			return m, m.deleteMail()
		case key.Matches(msg, keys.Label):
			return m, m.askLabel()
		case key.Matches(msg, keys.ExpandAll):
			m.expanded, m.scroll = !m.expanded, 0
		}
		return m, nil
	}

	// modeMain
	switch {
	case key.Matches(msg, keys.Quit):
		return m.quit(armed)
	case key.Matches(msg, keys.Help):
		m.mode, m.scroll = modeHelp, 0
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
		m.tab, m.cursor, m.sel = tabAgenda, model.StartOfDay(m.now), 0
	case key.Matches(msg, keys.Up):
		m.move(-1)
	case key.Matches(msg, keys.Down):
		m.move(1)
	case key.Matches(msg, keys.PageUp):
		m.page(-1)
	case key.Matches(msg, keys.PageDown):
		m.page(1)
	case key.Matches(msg, keys.Top):
		m.sel = 0
	case key.Matches(msg, keys.Bottom):
		m.sel = len(m.selectable()) - 1
	case key.Matches(msg, keys.Open):
		if m.inMonth() {
			m.setView(dayView)
		} else {
			return m, m.showDetail(true)
		}
	case key.Matches(msg, keys.Close):
		m.filter.SetValue("")
	case key.Matches(msg, keys.Browser):
		return m, m.openSelected()
	case key.Matches(msg, keys.Dismiss):
		return m, m.dismiss(time.Time{})
	case key.Matches(msg, keys.Snooze, keys.SnoozeWeek):
		return m, m.dismiss(m.snoozeEnd(msg))
	case key.Matches(msg, keys.Pick):
		return m, m.togglePick()
	case key.Matches(msg, keys.Undo):
		return m, m.undoDismiss()
	case key.Matches(msg, keys.Dismissed):
		m.mode, m.goneSel, m.gone = modeDismissed, 0, nil
		return m, m.loadGone
	case key.Matches(msg, keys.Standup):
		return m, m.openStandup()
	case key.Matches(msg, keys.Draft):
		return m, m.startReply()
	case key.Matches(msg, keys.MarkRead):
		return m, m.markRead()
	case key.Matches(msg, keys.Delete):
		return m, m.deleteMail()
	case key.Matches(msg, keys.Label):
		return m, m.askLabel()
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

// quit quits, unless a reply is being drafted or mail marked read: that
// run would be stopped, so the first q asks for a second one.
func (m Model) quit(armed bool) (tea.Model, tea.Cmd) {
	if armed || len(m.drafting)+len(m.acting) == 0 {
		return m, tea.Quit
	}
	m.quitAsk = true
	m.flash, m.flashErr = "Still working on your mail. Press q again to stop it and quit.", true
	return m, nil
}

// stopLoading stops fetching the detail popup's item, when the popup
// closes or moves on: a slow run reading a mail needn't run on for
// nothing. enter fetches it again.
func (m *Model) stopLoading() {
	if e, ok := m.details[m.detailID]; ok && e.loading {
		e.cancel()
		delete(m.details, m.detailID)
	}
}

// selectedID is the selected item's id, or "".
func (m Model) selectedID() string {
	it, _ := m.selected()
	return it.ID
}

// peek asks to load the selected item's full view for the side panel once
// the selection rests on it; only where that is cheap (not an on-demand
// source: no slow run without enter) and the panel shows.
func (m Model) peek() tea.Cmd {
	it, ok := m.selected()
	if !ok || m.mode != modeMain || m.w < rightFrom {
		return nil
	}
	in, _ := m.inst(it.Source)
	if _, can := sources.DetailerOf(in.Src); !can || in.OnDemand {
		return nil
	}
	if _, done := m.details[it.ID]; done {
		return nil
	}
	return tea.Tick(peekDelay, func(time.Time) tea.Msg { return peekMsg(it.ID) })
}

// loadGone reads the dismissed items for the U popup.
func (m Model) loadGone() tea.Msg {
	items, err := m.opts.Store.DismissedItems()
	return goneMsg{items: items, err: err}
}

// restore brings back the dismissed item selected in the U popup.
func (m *Model) restore() tea.Cmd {
	if m.goneSel < 0 || m.goneSel >= len(m.gone) {
		return nil
	}
	it := m.gone[m.goneSel]
	m.undo = slices.DeleteFunc(m.undo, func(o model.Item) bool { return o.ID == it.ID })
	st := m.opts.Store
	return m.job(func(context.Context) tea.Msg {
		if err := st.Undismiss(it.ID); err != nil {
			return flashMsg("bring back failed: " + err.Error())
		}
		items, err := st.DismissedItems()
		return goneMsg{items: items, err: err, restored: it.Title}
	})
}

// showDetail points the detail popup at the selected item, from the top
// and folded, and loads its full view. A full view that takes an
// on-demand run (an AI reading a mail) only loads when fetch is true (the
// user pressed enter), not when the popup moves on to the next item.
func (m *Model) showDetail(fetch bool) tea.Cmd {
	it, ok := m.selected()
	if !ok {
		m.mode = modeMain
		return nil
	}
	if m.mode == modeDetail && it.ID == m.detailID {
		return nil
	}
	if m.mode == modeDetail {
		m.stopLoading()
	}
	m.mode, m.detailID, m.scroll, m.expanded = modeDetail, it.ID, 0, false
	if in, _ := m.inst(it.Source); in.OnDemand && !fetch {
		return nil
	}
	return m.loadDetails(it)
}

// setNow moves the clock to t. A cursor on today follows it past
// midnight, so docket left open overnight shows the new day.
func (m *Model) setNow(t time.Time) {
	if !model.SameDay(m.now, t) && m.cursor.Equal(model.StartOfDay(m.now)) {
		m.cursor = model.StartOfDay(t)
	}
	m.now = t
}

// expireFlash clears a notice the clock first saw flashFor ago. Going by
// its text, every place that sets a flash gets this without a timer.
func (m *Model) expireFlash() {
	switch {
	case m.flash != m.flashSeen:
		m.flashSeen, m.flashAt = m.flash, m.now
	case !m.flashErr && m.now.Sub(m.flashAt) >= flashFor:
		m.flash, m.flashSeen = "", ""
	}
}

// setView switches the Agenda view; d, w and m always lead to the Agenda.
func (m *Model) setView(v viewKind) { m.tab, m.view, m.sel = tabAgenda, v, 0 }

func (m *Model) setTab(t tabKind) { m.tab, m.sel = t, 0 }

// inMonth reports whether the Agenda's month grid is showing.
func (m Model) inMonth() bool { return m.tab == tabAgenda && m.view == monthView }

// shift moves one period back (-1) or forward (+1) in the Agenda; in the
// month grid, one day (the month follows the focused day).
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
		m.cursor = m.cursor.AddDate(0, 0, n)
	}
	m.sel = 0
}

// move changes the selection; in the month grid it moves the focused day
// by a week.
func (m *Model) move(n int) {
	if m.inMonth() {
		m.cursor = m.cursor.AddDate(0, 0, 7*n)
		return
	}
	m.sel += n
}

// page moves the selection by a screenful; in the month grid, by a month.
func (m *Model) page(n int) {
	if m.inMonth() {
		m.cursor = model.AddMonths(m.cursor, n)
		return
	}
	m.sel += n * max(1, m.h-2-m.headerH()-2) // the list's rows, about
}

func (m *Model) clampSel() {
	m.sel = max(0, min(m.sel, len(m.selectable())-1))
}

// matches reports whether it passes the text search.
func (m Model) matches(it model.Item) bool {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	// Detail holds a mail's sender and summary.
	return q == "" || strings.Contains(strings.ToLower(it.Title+" "+it.Status+" "+m.label(it.Source)+" "+it.Detail), q)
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
		for _, s := range m.weekSections() {
			out = append(out, s.items...)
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

// sortItems puts events first, by time; then the rest by priority, due date
// and title.
func sortItems(items []model.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if ae, be := a.Kind == model.KindEvent, b.Kind == model.KindEvent; ae || be {
			if ae != be {
				return ae
			}
			return a.Due.Before(*b.Due) // events always have a start
		}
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
	d, ok := sources.DetailerOf(in.Src)
	if !ok || it.Kind == model.KindMessage && it.Ref == "" { // "": no thread to read
		return nil
	}
	id, wait := strings.TrimPrefix(it.ID, it.Source+":"), 20*time.Second
	if it.Ref != "" {
		id = it.Ref
	}
	if in.OnDemand {
		wait = 4 * time.Minute // more than any program gets
	}
	stop, cancel := context.WithCancel(m.opts.Ctx)
	m.details[it.ID] = detailEntry{loading: true, started: time.Now(), cancel: cancel}
	return m.job(func(context.Context) tea.Msg {
		ctx, done := context.WithTimeout(stop, wait)
		defer done()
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

// actOn is the selected message if its source can do something with it now;
// else the footer says why not. only and cannot are the ends of "Only
// messages can be …" and "<source> …".
func (m *Model) actOn(can bool, only, cannot string) (model.Item, bool) {
	it, ok := m.selected()
	switch {
	case !ok:
	case it.Kind != model.KindMessage:
		m.flash, m.flashErr = "Only messages can be "+only+".", false
	case !can:
		m.flash, m.flashErr = m.label(it.Source)+" "+cannot+".", false
	case it.Ref == "":
		m.flash, m.flashErr = "docket doesn't know where this message is. Press R to check again, then retry.", true
	case m.acting[it.ID] != "":
	default:
		return it, true
	}
	return model.Item{}, false
}

// act changes it at its source in the background; doing, done and fail are
// what to show during and after. drop takes it off the list at once, since
// the server can take long; if it fails, it comes back.
func (m *Model) act(it model.Item, doing, done, fail string, drop bool, change func(context.Context) error) tea.Cmd {
	m.acting[it.ID] = doing
	st := m.opts.Store
	run := m.job(func(ctx context.Context) tea.Msg {
		err := change(ctx)
		if err == nil && drop {
			err = st.Remove(it.ID)
		}
		return actedMsg{it: it, done: done, fail: fail, err: err}
	})
	if !drop {
		return run
	}
	m.leaving[it.ID] = true
	m.items = slices.DeleteFunc(slices.Clone(m.items), func(o model.Item) bool { return o.ID == it.ID })
	m.clampSel()
	if m.mode == modeDetail { // it moves on to the next
		return tea.Batch(run, m.showDetail(false))
	}
	return run
}

// markRead marks the selected mail read in the mail service.
func (m *Model) markRead() tea.Cmd {
	sel, _ := m.selected()
	a, can := sources.MailActorOf(m.sourceOf(sel))
	it, ok := m.actOn(can, "marked as read", "can't mark messages read")
	if !ok {
		return nil
	}
	m.flash, m.flashErr = "Marking “"+it.Title+"” as read…", false
	return m.act(it, "marking read…", "Marked “"+it.Title+"” as read.", "Couldn't mark “"+it.Title+"” as read", true,
		func(ctx context.Context) error { return a.MarkRead(ctx, it.Ref) })
}

// deleteMail moves the selected mail to the trash. It asks nothing first:
// the mail can be taken back from there.
func (m *Model) deleteMail() tea.Cmd {
	sel, _ := m.selected()
	d, can := sources.DeleterOf(m.sourceOf(sel))
	it, ok := m.actOn(can, "deleted", "can't delete messages")
	if !ok {
		return nil
	}
	m.flash, m.flashErr = "Deleting “"+it.Title+"”…", false
	return m.act(it, "deleting…", "Moved “"+it.Title+"” to the trash. To undo, move it back in your mail.", "Couldn't delete “"+it.Title+"”", true,
		func(ctx context.Context) error { return d.Delete(ctx, it.Ref) })
}

// ask opens the footer prompt about it, for a label or reply instructions.
func (m *Model) ask(it model.Item, label bool) tea.Cmd {
	m.replying, m.labeling = &it, label
	m.reply.Placeholder = "optional, e.g. accept and propose Tuesday 10:00"
	if label {
		m.reply.Placeholder = "one you already have"
	}
	m.reply.SetValue("")
	return m.reply.Focus()
}

// askLabel asks which label to put on the selected message's thread.
func (m *Model) askLabel() tea.Cmd {
	sel, _ := m.selected()
	_, can := sources.LabelerOf(m.sourceOf(sel))
	it, ok := m.actOn(can, "labelled", "has no labels")
	if !ok {
		return nil
	}
	return m.ask(it, true)
}

// addLabel puts the label being typed on the thread; an empty one cancels.
func (m *Model) addLabel() tea.Cmd {
	it, label := *m.replying, strings.TrimSpace(m.reply.Value())
	l, _ := sources.LabelerOf(m.sourceOf(it)) // askLabel checked it
	m.replying = nil
	m.reply.Blur()
	if label == "" || l == nil {
		return nil
	}
	m.flash, m.flashErr = "Labelling “"+it.Title+"”…", false
	return m.act(it, "labelling…", "Labelled “"+it.Title+"” as “"+label+"”.", "Couldn't label “"+it.Title+"”", false,
		func(ctx context.Context) error { return l.Label(ctx, it.Ref, label) })
}

// startReply starts a reply to the selected message: in the user's editor if
// they write it, else by asking for instructions.
func (m *Model) startReply() tea.Cmd {
	it, ok := m.selected()
	_, can := sources.DrafterOf(m.sourceOf(it))
	_, busy := m.drafting[it.ID]
	switch {
	case !ok:
		return nil
	case it.Kind != model.KindMessage:
		m.flash, m.flashErr = "Only messages can be answered.", false
	case !can:
		m.flash, m.flashErr = m.label(it.Source)+" can't draft replies.", false
	case it.Ref == "":
		m.flash, m.flashErr = "This message has no thread to reply in. Press R to check again, then retry.", true
	case busy:
		m.flash, m.flashErr = "A reply to this message is already being drafted.", false
	default:
		if q, ok := sources.QuoterOf(m.sourceOf(it)); ok {
			return m.writeReply(it, q)
		}
		return m.ask(it, false)
	}
	return nil
}

// writeReply puts the message, quoted, in a file for the user's editor.
func (m *Model) writeReply(it model.Item, q sources.Quoter) tea.Cmd {
	m.drafting[it.ID] = time.Now()
	m.flash, m.flashErr = "Opening your editor…", false
	return m.job(func(ctx context.Context) tea.Msg {
		quote, err := q.Quote(ctx, it.Ref)
		if err != nil {
			return replyFileMsg{it: it, err: err}
		}
		path, err := tempFile("docket-reply-*.txt", quote)
		return replyFileMsg{it: it, path: path, quote: quote, err: err}
	})
}

// tempFile makes a file (mode 0600) holding text, for the user's editor.
func tempFile(pattern, text string) (path string, err error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return f.Name(), err
}

// editReply hands the terminal to the editor until the user closes it.
func (m *Model) editReply(msg replyFileMsg) tea.Cmd {
	var cmd *exec.Cmd
	if msg.err == nil {
		cmd, msg.err = editorCmd(msg.path)
	}
	if msg.err != nil {
		if msg.path != "" {
			_ = os.Remove(msg.path) // only the quote is in it
		}
		return func() tea.Msg { return draftMsg{it: msg.it, err: msg.err} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return replyWrittenMsg{it: msg.it, path: msg.path, quote: msg.quote, err: err}
	})
}

// editorCmd opens path in $VISUAL or $EDITOR, else vi, without a shell.
func editorCmd(path string) (*exec.Cmd, error) {
	env, program, args, err := proc.SplitCommandLine(cmp.Or(strings.TrimSpace(os.Getenv("VISUAL")), strings.TrimSpace(os.Getenv("EDITOR")), "vi"))
	if err != nil {
		return nil, fmt.Errorf("set $EDITOR to your editor: %w", err)
	}
	cmd := exec.Command(program, append(args, path)...)
	cmd.Env = append(os.Environ(), env...)
	return cmd, nil
}

// saveReply has the source save what the user wrote as a draft. The file
// goes only once that worked, so a failure never loses the text.
func (m *Model) saveReply(msg replyWrittenMsg) tea.Cmd {
	d, can := sources.DrafterOf(m.sourceOf(msg.it))
	m.flash, m.flashErr = "Saving your reply…", false
	return m.job(func(ctx context.Context) tea.Msg {
		kept := func(err error) tea.Msg {
			return draftMsg{it: msg.it, err: err, kept: msg.path}
		}
		if msg.err != nil {
			return kept(fmt.Errorf("the editor failed: %w", msg.err))
		}
		text, err := os.ReadFile(msg.path)
		if err != nil {
			return kept(err)
		}
		written := strings.TrimSpace(string(text))
		if written == "" || written == strings.TrimSpace(msg.quote) {
			_ = os.Remove(msg.path)
			return draftMsg{it: msg.it, none: true}
		}
		if !can { // removed from the settings since
			return kept(errors.New("its source is gone"))
		}
		draft, err := d.Draft(ctx, msg.it.Ref, string(text))
		if err != nil {
			return kept(err)
		}
		_ = os.Remove(msg.path)
		return draftMsg{it: msg.it, d: draft}
	})
}

// sendDraft has the source draft the reply being typed, in the background.
func (m *Model) sendDraft() tea.Cmd {
	it, instr := *m.replying, m.reply.Value()
	d, _ := sources.DrafterOf(m.sourceOf(it)) // startReply checked it
	m.replying = nil
	m.reply.Blur()
	m.drafting[it.ID] = time.Now()
	m.flash, m.flashErr = "Drafting a reply to “"+it.Title+"”…", false
	return m.job(func(ctx context.Context) tea.Msg {
		draft, err := d.Draft(ctx, it.Ref, instr)
		return draftMsg{it: it, d: draft, err: err}
	})
}

// togglePick picks the selected item to work on, or takes that back. Where
// that moves its row (the Day view), the selection goes on to the next one
// like after x, but the details stay on the item.
func (m *Model) togglePick() tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	stay, rows := it.ID, m.selectable()
	_, picked := m.picks[it.ID]
	now := time.Now()
	m.picks = maps.Clone(m.picks) // the older Model keeps its own
	if picked {
		delete(m.picks, it.ID)
		m.flash, m.flashErr = "No longer picked: “"+it.Title+"”.", false
	} else {
		if m.picks == nil {
			m.picks = map[string]time.Time{}
		}
		m.picks[it.ID] = now
		m.flash, m.flashErr = "Picked “"+it.Title+"” for today. Press p on it to take it back.", false
	}
	if m.selectedID() != it.ID && m.mode != modeDetail && m.sel+1 < len(rows) {
		stay = rows[m.sel+1].ID
	}
	if i := slices.IndexFunc(m.selectable(), func(o model.Item) bool { return o.ID == stay }); i >= 0 {
		m.sel = i
	}
	m.clampSel()
	st, load := m.opts.Store, m.load
	return m.job(func(context.Context) tea.Msg {
		var err error
		if picked {
			err = st.Unpick(it.ID)
		} else {
			err = st.Pick(it.ID, now)
		}
		if err != nil {
			return flashMsg("Couldn't save the pick of “" + it.Title + "”: " + err.Error())
		}
		return load()
	})
}

// snoozeEnd is when an item snoozed with msg's key comes back: at the start
// of tomorrow, or of next Monday.
func (m Model) snoozeEnd(msg tea.KeyPressMsg) time.Time {
	if key.Matches(msg, keys.SnoozeWeek) {
		return model.StartOfWeek(m.now).AddDate(0, 0, 7)
	}
	return model.StartOfDay(m.now).AddDate(0, 0, 1)
}

// dismiss hides the selected item locally, for good or, if until is set,
// until then; nothing changes upstream.
func (m *Model) dismiss(until time.Time) tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	m.undo = append(m.undo, it) // the detail popup stays open and moves on (loadedMsg)
	st := m.opts.Store
	// A job: x then q at once must still save the dismissal before the cache closes.
	return m.job(func(context.Context) tea.Msg {
		var err error
		if until.IsZero() {
			err = st.Dismiss(it.ID, time.Now())
		} else {
			err = st.Snooze(it.ID, time.Now(), until)
		}
		if err != nil {
			return flashMsg("Couldn't hide “" + it.Title + "”: " + err.Error())
		}
		return dismissMsg{title: it.Title, mail: it.Kind == model.KindMessage, until: until}
	})
}

func (m *Model) undoDismiss() tea.Cmd {
	if len(m.undo) == 0 {
		m.flash, m.flashErr = "Nothing to undo.", false
		return nil
	}
	it := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	st := m.opts.Store
	return m.job(func(context.Context) tea.Msg {
		if err := st.Undismiss(it.ID); err != nil {
			return flashMsg("undo failed: " + err.Error())
		}
		return dismissMsg{title: it.Title, undo: true}
	})
}

func (m Model) openSelected() tea.Cmd {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	url := it.URL
	return func() tea.Msg { return openURL(url) }
}

// openURL opens a web page in the browser; it returns a message only if
// that failed.
func openURL(url string) tea.Msg {
	// Only hand real web links to the opener: URLs from sources are untrusted.
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return flashMsg("This item has no link to open.")
	}
	cmd := exec.Command("xdg-open", url)
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", url)
	}
	if b := strings.Fields(os.Getenv("BROWSER")); len(b) > 0 { // e.g. wslview on WSL; run without a shell
		cmd = exec.Command(b[0], append(b[1:], url)...)
	}
	if err := cmd.Start(); err != nil {
		page, _, _ := strings.Cut(url, "?") // a sign-in's query stays out of the log
		slog.Error("open url", "url", page, "err", err)
		return flashMsg("open failed: " + err.Error())
	}
	go cmd.Wait()
	return nil
}

// ---- rendering ----

// View draws the screen, in the alternate screen buffer.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.Images = m.logoImage()
	v.AltScreen = true
	v.WindowTitle = "docket"
	v.ReportFocus = true // for notify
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
