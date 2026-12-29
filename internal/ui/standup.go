package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/standup"
)

// standupState is what the S popup shows.
type standupState struct {
	run     int                // the current run; answers of older ones are ignored
	cancel  context.CancelFunc // stops it, while loading
	loading bool
	started time.Time
	report  standup.Report
	err     error
	edited  bool // the user changed the text: S shows it again rather than writing a new one
}

type (
	standupMsg struct {
		run    int
		report standup.Report
		err    error
	}
	// standupFileMsg: the file to edit the text in is ready.
	standupFileMsg struct {
		path string
		err  error
	}
	// standupEditedMsg: the editor closed. path is the file, if it was kept.
	standupEditedMsg struct {
		text, path string
		err        error
	}
)

// openStandup shows the standup. One edited today is kept, so closing the
// popup loses nothing the user wrote.
func (m *Model) openStandup() tea.Cmd {
	m.mode, m.scroll = modeStandup, 0
	if s := m.standup; s.edited && model.SameDay(s.started, m.now) {
		return nil
	}
	return m.writeStandup()
}

// writeStandup asks the sources and writes the text anew.
func (m *Model) writeStandup() tea.Cmd {
	m.stopStandup()
	ctx, cancel := context.WithCancel(m.opts.Ctx)
	now, run, st, srcs := time.Now(), m.standup.run, m.opts.Store, m.srcs
	m.scroll = 0
	m.standup = standupState{run: run, cancel: cancel, loading: true, started: now}
	return m.job(func(context.Context) tea.Msg {
		defer cancel()
		r, err := standup.Write(ctx, st, srcs, now)
		return standupMsg{run: run, report: r, err: err}
	})
}

// stopStandup stops asking the sources: the popup closed, or starts over.
func (m *Model) stopStandup() {
	if m.standup.loading {
		m.standup.cancel()
		m.standup.loading = false
	}
	m.standup.run++
}

// standupKey handles the popup's keys.
func (m Model) standupKey(msg tea.KeyPressMsg, armed bool) (tea.Model, tea.Cmd) {
	ready := !m.standup.loading && m.standup.err == nil
	switch {
	case key.Matches(msg, keys.Quit):
		return m.quit(armed)
	case key.Matches(msg, keys.Close, keys.Standup):
		m.stopStandup()
		m.mode = modeMain
	case key.Matches(msg, keys.Down):
		m.scroll = min(m.scroll+1, max(0, len(m.standupLines())-m.popupPage()))
	case key.Matches(msg, keys.Up):
		m.scroll = max(m.scroll-1, 0)
	case key.Matches(msg, keys.Refresh):
		return m, m.writeStandup()
	case key.Matches(msg, keys.Copy) && ready:
		// Some terminals block this, and none says so.
		m.flash, m.flashErr = "Sent to the clipboard. Can't paste it? Use docket --standup.", false
		return m, tea.SetClipboard(m.standup.report.Text)
	case key.Matches(msg, keys.Edit) && ready:
		text := m.standup.report.Text
		return m, m.job(func(context.Context) tea.Msg {
			path, err := tempFile("docket-standup-*.txt", text+"\n")
			return standupFileMsg{path: path, err: err}
		})
	}
	return m, nil
}

// editStandup hands the terminal to the editor until the user closes it.
func (m *Model) editStandup(msg standupFileMsg) tea.Cmd {
	if msg.err == nil {
		cmd, err := editorCmd(msg.path)
		if err == nil {
			return tea.ExecProcess(cmd, func(err error) tea.Msg { return readStandup(msg.path, err) })
		}
		msg.err = err
	}
	if msg.path != "" {
		_ = os.Remove(msg.path) // only docket's own text is in it
	}
	m.flash, m.flashErr = "Couldn't edit the standup: "+msg.err.Error(), true
	return nil
}

// readStandup takes the text from the editor's file, which goes unless
// something failed: then it may hold the only copy.
func readStandup(path string, err error) tea.Msg {
	if err != nil {
		return standupEditedMsg{path: path, err: fmt.Errorf("the editor failed: %w", err)}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return standupEditedMsg{path: path, err: err}
	}
	_ = os.Remove(path)
	return standupEditedMsg{text: strings.TrimSpace(model.Clean(string(b), true))}
}

// standupEdited shows what the user wrote; an emptied file changes nothing.
func (m *Model) standupEdited(msg standupEditedMsg) {
	switch {
	case msg.err != nil:
		m.flash, m.flashErr = "Your text is in "+msg.path+": "+msg.err.Error(), true
	case msg.text != "" && msg.text != m.standup.report.Text:
		m.standup.report.Text, m.standup.edited = msg.text, true
	}
}

// standupLines is the popup's content. What failed is on top and apart from
// the text, which is all that is copied.
func (m Model) standupLines() []string {
	s, w := m.standup, m.detailWidth()
	wrap := func(st lipgloss.Style, text string) []string {
		var out []string
		for _, l := range strings.Split(ansi.Wrap(text, w, ""), "\n") {
			out = append(out, st.Render(l))
		}
		return out
	}
	lines := []string{m.st.title.Render("Standup"), ""}
	switch {
	case s.loading:
		return append(lines, m.st.muted.Render("Asking your sources what you finished… "+elapsed(s.started, m.now)))
	case s.err != nil:
		return append(lines, wrap(m.st.err, "Couldn't read the cache: "+s.err.Error())...)
	}
	var notes []string
	for _, f := range s.report.Failed {
		notes = append(notes, wrap(m.st.err, "Finished work is missing from "+f)...)
	}
	for _, l := range s.report.Unasked {
		notes = append(notes, wrap(m.st.muted, l+" can't tell what you finished: press e to add it.")...)
	}
	if n := s.report.DoingNote(); n != "" {
		notes = append(notes, wrap(m.st.muted, n)...)
	}
	if len(notes) > 0 {
		lines = append(append(lines, notes...), "")
	}
	return append(lines, wrap(m.st.text, s.report.Text)...)
}

func (m Model) standupView(h int) string {
	lines := m.standupLines()
	top := min(m.scroll, max(0, len(lines)-m.popupPage()))
	shown := lines[top:min(len(lines), top+m.popupPage())]
	box := m.st.box.Render(block(strings.Join(shown, "\n"), m.detailWidth(), len(shown)))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) standupHints() []string {
	hints := []string{m.hint("esc", "close")}
	if !m.standup.loading && m.standup.err == nil {
		hints = append(hints, m.hint("y", "copy"), m.hint("e", "edit"))
	}
	if n := len(m.standupLines()); n > m.popupPage() { // before r: the end is cut on narrow terminals
		hints = append(hints, m.scrollHint(n))
	}
	return append(hints, m.hint("r", "write anew"))
}
