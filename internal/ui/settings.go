package ui

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
)

// The settings form has two tabs, the list of sources and the notifications,
// and under the first one two more screens: the list of types (to add a
// source), and one source's fields.
type settingsScreen int

const (
	scrList settingsScreen = iota
	scrTypes
	scrEdit
	scrNotify
)

// The edit screen's first rows, before the type's own fields.
var (
	nameField  = sources.Field{Key: "_name", Label: "Name", Help: "How docket refers to this source: lower-case letters, digits, - or _. It keys the source's items and secrets, so it can't change later."}
	labelField = sources.Field{Key: "_label", Label: "Label", Help: "Shown next to its items and in the tabs' source column."}
)

type settingsForm struct {
	screen   settingsScreen
	sel      int  // row in the list or type screen
	deleting bool // the list asks to confirm deleting the selected source
	err      string
	saving   bool
	sign     *signInRun // a browser sign-in in progress, started from the list

	// Edit screen.
	isNew  bool
	src    config.Source
	typ    sources.Type
	fields []sources.Field
	inputs []textinput.Model
	focus  int
}

// signInRun is one browser sign-in to a source.
type signInRun struct {
	source string
	url    string // the page to open; "" until docket is ready for the answer
	cancel context.CancelFunc
}

type (
	// signInReadyMsg: run waits for the browser, which may go to url now.
	signInReadyMsg struct {
		run  *signInRun
		url  string
		wait func() (string, error)
		err  error
	}
	// signInDoneMsg is the end of run, with the token to save.
	signInDoneMsg struct {
		run   *signInRun
		token string
		err   error
	}
)

type settingsSavedMsg struct {
	cfg     config.Config
	srcs    []sources.Instance // built from cfg
	changed string             // the source that was added, edited or deleted
	err     error
}

// notifySavedMsg: how and mail are the notification settings now, unless err.
type notifySavedMsg struct {
	how  string
	mail bool // new mail too
	err  error
}

// notifyWays are the choices of the Notifications tab.
var notifyWays = []struct{ how, label, about string }{
	{config.NotifyOff, "Off", "no notifications"},
	{config.NotifyTerminal, "Terminal", "your terminal shows them, also over SSH"},
	{config.NotifySystem, "System", "this computer's desktop shows them"},
}

// notifyWay is the index in notifyWays of the current setting.
func (m Model) notifyWay() int {
	for i, w := range notifyWays {
		if w.how == m.cfg.Notifications {
			return i
		}
	}
	return 0 // unset or unknown: off
}

// savedSecretsMsg says which secret fields of source have a saved value
// (read in the background: the keyring may block or ask to be unlocked).
type savedSecretsMsg struct {
	source string
	saved  map[string]bool
}

func newSettings() *settingsForm { return &settingsForm{} }

// edit opens the edit screen for src (isNew: not in the config yet).
func (f *settingsForm) edit(src config.Source, isNew bool) tea.Cmd {
	t, _ := sources.TypeNamed(src.Type)
	f.screen, f.isNew, f.src, f.typ, f.err, f.focus = scrEdit, isNew, src, t, "", 0
	f.fields = []sources.Field{labelField}
	if isNew {
		f.fields = append([]sources.Field{nameField}, f.fields...)
	}
	for _, fd := range t.Fields {
		if !fd.Hidden {
			f.fields = append(f.fields, fd)
		}
	}
	set := t.WithDefaults(src.Values)
	f.inputs = make([]textinput.Model, len(f.fields))
	for i, fd := range f.fields {
		in := textinput.New()
		in.Prompt = ""
		in.SetWidth(64)
		in.Placeholder = fd.Placeholder
		switch fd.Key {
		case "_name":
			in.SetValue(src.Name)
		case "_label":
			in.SetValue(src.Label)
			in.Placeholder = t.Label
		default:
			in.SetValue(fd.Format(set))
		}
		if fd.Kind == sources.Secret {
			in.EchoMode = textinput.EchoPassword
		}
		f.inputs[i] = in
	}
	focus := f.inputs[0].Focus()
	var secrets []sources.Field
	for _, fd := range f.fields {
		if fd.Kind == sources.Secret {
			secrets = append(secrets, fd)
		}
	}
	if isNew || len(secrets) == 0 {
		return focus
	}
	name := src.Name
	return tea.Batch(focus, func() tea.Msg {
		saved := map[string]bool{}
		for _, fd := range secrets {
			if v, _ := config.Secret(name, fd); v != "" {
				saved[fd.Key] = true
			}
		}
		return savedSecretsMsg{source: name, saved: saved}
	})
}

func (m Model) settingsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.settings
	if f.saving {
		return m, nil
	}
	if f.sign != nil {
		switch msg.String() {
		case "esc":
			f.sign.cancel()
			f.sign = nil
		case "c":
			if f.sign.url != "" {
				return m, tea.SetClipboard(f.sign.url)
			}
		}
		return m, nil
	}
	f.err = ""
	k := msg.String()
	switch f.screen {
	case scrList:
		n := len(m.cfg.Sources) + 1 // the sources, then "Add a source"
		switch {
		case f.deleting:
			f.deleting = false
			if k == "y" {
				return m, m.deleteSource(m.cfg.Sources[f.sel])
			}
		case k == "esc":
			m.mode, m.settings = modeMain, nil
		case k == "right" || k == "2":
			f.screen, f.sel = scrNotify, m.notifyWay()
		case k == "down" || k == "j" || k == "tab":
			f.sel = (f.sel + 1) % n
		case k == "up" || k == "k" || k == "shift+tab":
			f.sel = (f.sel + n - 1) % n
		case k == "a" || (k == "enter" && f.sel == n-1):
			f.screen, f.sel = scrTypes, 0
		case k == "enter":
			return m, f.edit(m.cfg.Sources[f.sel], false)
		case k == "o" && f.sel < n-1:
			return m, m.signIn(m.cfg.Sources[f.sel].Name)
		case (k == "x" || k == "delete") && f.sel < n-1:
			f.deleting = true
		}
		return m, nil
	case scrNotify:
		n := len(notifyWays) + 1 // the ways, then "New mail too"
		onMail := f.sel == n-1
		way := notifyWays[m.notifyWay()].how // what enter saves and t tests
		if !onMail {
			way = notifyWays[f.sel].how
		}
		switch k {
		case "esc":
			m.mode, m.settings = modeMain, nil
		case "left", "1":
			f.screen, f.sel = scrList, 0
		case "down", "j", "tab":
			f.sel = (f.sel + 1) % n
		case "up", "k", "shift+tab":
			f.sel = (f.sel + n - 1) % n
		case "enter":
			mail := m.cfg.NotifyNewMail
			if onMail {
				mail = !mail
			}
			return m, m.saveNotifications(way, mail)
		case "t":
			if way == config.NotifyOff {
				f.err = "Off has nothing to test: select another one first."
				return m, nil
			}
			m.flash, m.flashErr = "Test sent. If you see none, try another option.", false
			return m, m.testNotification(way)
		}
		return m, nil
	case scrTypes:
		n := len(sources.Types)
		switch k {
		case "esc":
			f.screen, f.sel = scrList, len(m.cfg.Sources)
		case "down", "j", "tab":
			f.sel = (f.sel + 1) % n
		case "up", "k", "shift+tab":
			f.sel = (f.sel + n - 1) % n
		case "enter":
			t := sources.Types[f.sel]
			return m, f.edit(config.Source{Name: m.freeName(t.Name), Type: t.Name, Values: sources.Settings{}}, true)
		}
		return m, nil
	}
	switch k {
	case "esc":
		f.screen, f.sel = scrList, 0
		return m, nil
	case "ctrl+s":
		return m, m.saveSource()
	case "enter":
		if f.focus == len(f.inputs)-1 {
			return m, m.saveSource()
		}
		return m, f.setFocus(f.focus + 1)
	case "tab", "down":
		return m, f.setFocus(f.focus + 1)
	case "shift+tab", "up":
		return m, f.setFocus(f.focus - 1)
	}
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

// canSignIn is the source called name, if one signs in to it with the browser.
func (m Model) canSignIn(name string) (sources.SignIner, bool) {
	in, ok := m.inst(name)
	if !ok {
		return nil, false
	}
	return sources.SignInerOf(in.Src)
}

// signIn starts a browser sign-in to the source called name.
func (m Model) signIn(name string) tea.Cmd {
	src, ok := m.canSignIn(name)
	if !ok {
		m.settings.err = "This source needs no browser sign-in. For Gmail, fill in a Google client ID first."
		return nil
	}
	ctx, cancel := context.WithCancel(m.opts.Ctx)
	run := &signInRun{source: name, cancel: cancel}
	m.settings.sign = run
	return m.job(func(context.Context) tea.Msg {
		url, wait, err := src.SignIn(ctx)
		return signInReadyMsg{run, url, wait, err}
	})
}

// signInReady opens the browser and waits for its answer.
func (m Model) signInReady(msg signInReadyMsg) tea.Cmd {
	f := m.settings
	if f == nil || f.sign != msg.run { // cancelled
		return nil
	}
	if msg.err != nil {
		return m.signInDone(signInDoneMsg{run: msg.run, err: msg.err})
	}
	f.sign.url = msg.url
	return tea.Batch(func() tea.Msg { return openURL(msg.url) }, m.job(func(context.Context) tea.Msg {
		token, err := msg.wait()
		return signInDoneMsg{msg.run, token, err}
	}))
}

// signInDone saves the token of a sign-in and rebuilds the sources with it.
func (m Model) signInDone(msg signInDoneMsg) tea.Cmd {
	msg.run.cancel()
	f := m.settings
	if f == nil || f.sign != msg.run { // cancelled
		return nil
	}
	f.sign = nil
	if msg.err != nil {
		f.err = msg.err.Error()
		return nil
	}
	f.saving = true
	cfg, build := m.cfg, m.opts.Sources
	return m.job(func(context.Context) tea.Msg {
		if err := config.SetSecret(msg.run.source, sources.RefreshToken, msg.token); err != nil {
			return settingsSavedMsg{err: fmt.Errorf("save the sign-in to the keyring: %w", err)}
		}
		return applied(cfg, msg.run.source, build)
	})
}

// freeName is base, or base-2, base-3… if a source already has that name.
func (m Model) freeName(base string) string {
	name := base
	for i := 2; ; i++ {
		if _, at := m.cfg.Find(name); at < 0 {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
}

func (f *settingsForm) setFocus(i int) tea.Cmd {
	f.inputs[f.focus].Blur()
	f.focus = (i + len(f.inputs)) % len(f.inputs)
	return f.inputs[f.focus].Focus()
}

// saveSource checks the edited source by building it, then stores its new
// secrets in the keyring and rewrites config.toml, all in the background:
// building reads the keyring and looks up programs.
func (m Model) saveSource() tea.Cmd {
	f := m.settings
	src := f.src
	src.Values = sources.Settings{}
	for k, v := range f.src.Values { // keys the form doesn't show stay
		src.Values[k] = v
	}
	secrets := map[string]string{}
	for i, fd := range f.fields {
		typed := strings.TrimSpace(f.inputs[i].Value())
		switch {
		case fd.Key == "_name":
			src.Name = typed
		case fd.Key == "_label":
			src.Label = typed
		case fd.Kind == sources.Secret:
			if typed != "" {
				secrets[fd.Key] = typed
			}
		default:
			v, err := fd.Parse(typed)
			if err != nil {
				f.err = err.Error()
				return nil
			}
			src.Values[fd.Key] = v
		}
	}
	if f.isNew {
		if err := m.cfg.CheckName(src.Name); err != nil {
			f.err = err.Error()
			return nil
		}
	}
	cfg := m.cfg
	cfg.Sources = append([]config.Source(nil), m.cfg.Sources...)
	if _, i := cfg.Find(src.Name); i >= 0 {
		cfg.Sources[i] = src
	} else {
		cfg.Sources = append(cfg.Sources, src)
	}
	f.saving = true
	path, build := m.opts.ConfigPath, m.opts.Sources
	// A job, so quitting waits for the keyring and config.toml to agree.
	return m.job(func(context.Context) tea.Msg {
		if _, err := src.Instance(secrets); err != nil {
			return settingsSavedMsg{err: err}
		}
		for k, v := range secrets {
			if err := config.SetSecret(src.Name, k, v); err != nil {
				return settingsSavedMsg{err: fmt.Errorf("save %s to the keyring: %w", k, err)}
			}
		}
		if err := config.Save(path, cfg); err != nil {
			return settingsSavedMsg{err: err}
		}
		return applied(cfg, src.Name, build)
	})
}

// applied is the message for a saved cfg, with its sources built; changed
// is the source that differs.
func applied(cfg config.Config, changed string, build func(config.Config) ([]sources.Instance, error)) settingsSavedMsg {
	srcs, err := build(cfg)
	if err != nil {
		slog.Warn("sources left out", "err", err)
	}
	return settingsSavedMsg{cfg: cfg, srcs: srcs, changed: changed}
}

// saveNotifications rewrites config.toml with the notification settings: how
// to show them, and whether new mail counts. The sources stay as they are, so
// nothing syncs again.
func (m Model) saveNotifications(how string, mail bool) tea.Cmd {
	cfg, path := m.cfg, m.opts.ConfigPath
	cfg.Notifications, cfg.NotifyNewMail = how, mail
	m.settings.saving = true
	return m.job(func(context.Context) tea.Msg {
		return notifySavedMsg{how: how, mail: mail, err: config.Save(path, cfg)}
	})
}

// deleteSource removes src from the config, its secrets from the keyring
// and its items, sync state and dismissals from the cache.
func (m Model) deleteSource(src config.Source) tea.Cmd {
	cfg := m.cfg
	cfg.Sources = nil
	for _, s := range m.cfg.Sources {
		if s.Name != src.Name {
			cfg.Sources = append(cfg.Sources, s)
		}
	}
	m.settings.saving = true
	path, build, st := m.opts.ConfigPath, m.opts.Sources, m.opts.Store
	return m.job(func(context.Context) tea.Msg {
		config.DeleteSecrets(src)
		if err := config.Save(path, cfg); err != nil {
			return settingsSavedMsg{err: err}
		}
		if err := st.Keep(cfg.Names()); err != nil {
			slog.Warn("forget deleted source", "source", src.Name, "err", err)
		}
		return applied(cfg, src.Name, build)
	})
}

func (m Model) settingsView(h int) string {
	f := m.settings
	const textW = 80
	var lines []string
	switch {
	case f.sign != nil:
		lines = []string{m.st.title.Render("Sign in to " + m.label(f.sign.source)), "", m.st.soft.Render("Waiting for your browser…")}
		if f.sign.url != "" {
			lines = append(lines, "",
				m.st.muted.Render("No page? Open ")+m.st.soft.Underline(true).Hyperlink(f.sign.url).Render("this link")+m.st.muted.Render(" or press c to copy it."),
				m.st.muted.Render("If the page shows an error, press esc."))
		}
	case f.screen == scrList:
		lines = []string{m.settingsTabs(), m.st.muted.Render("Saved in " + tildePath(m.opts.ConfigPath) + "."), ""}
		for i, s := range m.cfg.Sources {
			t, _ := sources.TypeNamed(s.Type)
			name := s.Name // only when it says more than the type
			if name == s.Type {
				name = ""
			}
			row := fit(cmp.Or(s.Label, t.Label), 18) + m.st.muted.Render(fit(s.Type, 14)+name)
			lines = append(lines, m.settingsRow(i == f.sel, m.st.src(s.Name).Render("● ")+row))
		}
		lines = append(lines, m.settingsRow(f.sel == len(m.cfg.Sources), m.st.soft.Render("+ Add a source")))
		if f.deleting { // a question, so in the box, not the footer
			s := m.cfg.Sources[f.sel]
			t, _ := sources.TypeNamed(s.Type)
			lines = append(lines, "", m.st.err.Render("Delete "+cmp.Or(s.Label, t.Label)+" ("+s.Name+") and its saved token? ")+m.hint("y", "delete")+"  "+m.hint("any key", "keep"))
		}
	case f.screen == scrNotify:
		lines = []string{m.settingsTabs(), m.st.muted.Render("For what newly needs you, while docket isn't in front."), ""}
		for i, w := range notifyWays {
			mark := "  "
			if i == m.notifyWay() {
				mark = "✓ "
			}
			lines = append(lines, m.settingsRow(i == f.sel, mark+fit(w.label, 11)+m.st.muted.Render(w.about)))
		}
		box := "[ ] "
		if m.cfg.NotifyNewMail {
			box = "[x] "
		}
		lines = append(lines, "", m.settingsRow(f.sel == len(notifyWays), box+"New mail too  "+m.st.muted.Render("not only what needs a reply")))
	case f.screen == scrTypes:
		lines = []string{m.st.title.Render("Add a source"), m.st.muted.Render("What kind of source?"), ""}
		for i, t := range sources.Types {
			lines = append(lines, m.settingsRow(i == f.sel, fit(t.Label, 10)+m.st.muted.Render(fit(t.Name, 13)+t.About)))
		}
	default:
		title := cmp.Or(f.src.Label, f.typ.Label)
		if f.isNew {
			title = "New " + f.typ.Label + " source"
		}
		lines = []string{m.st.title.Render(title), m.st.muted.Render(f.typ.Name + ": " + f.typ.About), ""}
		for i, in := range f.inputs {
			label := m.st.muted
			if i == f.focus {
				label = m.st.title
			}
			req := " "
			if f.fields[i].Required {
				req = "*"
			}
			lines = append(lines, label.Render(fmt.Sprintf("%-18s", f.fields[i].Label+req))+in.View())
		}
		fd := f.fields[f.focus]
		lines = append(lines, "", m.st.soft.Width(textW).Render(fd.Help))
		if fd.Kind == sources.Secret {
			if v := config.SecretFromEnv(f.src.Name, fd); v != "" {
				lines = append(lines, m.st.err.Render(v+" is set in your environment and is used instead."))
			}
		}
	}
	switch {
	case f.saving:
		lines = append(lines, "", m.st.soft.Render("Saving…"))
	case f.err != "":
		lines = append(lines, "", m.st.err.Width(textW).Render(model.Clean(f.err, false)))
	}
	lines = strings.Split(strings.Join(lines, "\n"), "\n") // a wrapped help text is several
	if over := len(lines) - (h - 4); f.screen == scrEdit && over > 0 {
		// Too many fields for the window (its border and padding take 4
		// rows): show those around the focused one.
		const first = 3 // after the title, what the type is, and a blank row
		n := max(1, len(f.inputs)-over)
		top := min(max(0, f.focus-n/2), len(f.inputs)-n)
		lines = slices.Concat(lines[:first], lines[first+top:first+top+n], lines[first+len(f.inputs):])
	}
	box := m.st.box.Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// settingsHints are the settings screen's keys, for the footer.
func (m Model) settingsHints() []string {
	switch f := m.settings; {
	case f.sign != nil:
		return []string{m.hint("esc", "cancel"), m.hint("c", "copy the link")}
	case f.screen == scrList && f.deleting:
		return nil
	case f.screen == scrList:
		hints := []string{m.hint("esc", "close"), m.hint("enter", "edit"), m.hint("a", "add"), m.hint("x", "delete"), m.hint("→", "notifications")}
		if f.sel < len(m.cfg.Sources) {
			if _, ok := m.canSignIn(m.cfg.Sources[f.sel].Name); ok {
				hints = append(hints, m.hint("o", "sign in"))
			}
		}
		return hints
	case f.screen == scrNotify:
		return []string{m.hint("esc", "close"), m.hint("enter", "choose, or turn on/off"), m.hint("t", "test"), m.hint("←", "sources")}
	case f.screen == scrTypes:
		return []string{m.hint("esc", "back"), m.hint("enter", "choose")}
	}
	return []string{m.hint("esc", "back"), m.hint("tab", "next field"), m.hint("ctrl+u", "clear field"), m.hint("ctrl+s", "save")}
}

// settingsTabs is the form's tab row, drawn like the main one.
func (m Model) settingsTabs() string {
	on := 0
	if m.settings.screen == scrNotify {
		on = 1
	}
	var tabs []string
	for i, t := range []string{"Sources", "Notifications"} {
		if i == on {
			tabs = append(tabs, m.st.active.Render("▌")+m.st.selected.Render(t))
		} else {
			tabs = append(tabs, m.st.key.Render(fmt.Sprint(i+1))+" "+m.st.soft.Render(t))
		}
	}
	return strings.Join(tabs, "   ")
}

// settingsRow marks the selected row of a settings list.
func (m Model) settingsRow(sel bool, text string) string {
	if sel {
		return m.st.bar.Render("▌") + text
	}
	return " " + text
}

// tildePath shows a path under $HOME as ~/….
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}
