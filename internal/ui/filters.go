package ui

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
	"github.com/alibori/docket-tui/internal/store"
)

// preset is a predefined filter; the ones that are on must all pass.
type preset struct {
	name  string
	about string // "" = described by aboutPreset
	on    bool   // on when docket starts
	pass  func(m Model, it model.Item) bool
}

// Reusable checks.

// notFinished hides issues that are done, or in a status their source's
// hide_statuses lists.
func notFinished(m Model, it model.Item) bool {
	if it.Kind != model.KindIssue {
		return true
	}
	in, _ := m.inst(it.Source)
	status := strings.TrimSuffix(it.Status, sources.SprintEndNote)
	return it.Stage != model.StageDone && !slices.ContainsFunc(in.HideStatuses, func(s string) bool {
		return strings.EqualFold(s, status)
	})
}

func needsMe(_ Model, it model.Item) bool {
	switch it.Kind {
	case model.KindReview:
		return true
	case model.KindMessage:
		return it.Status == model.AskReply
	case model.KindChange:
		return it.Priority >= 3 // failing checks or changes requested
	}
	return it.Priority >= 4 // High or Highest
}

func overdueOrToday(m Model, it model.Item) bool {
	b := model.BucketOf(it, m.now)
	return b == model.Overdue || b == model.Today
}

func hasDue(_ Model, it model.Item) bool     { return it.Due != nil }
func inProgress(_ Model, it model.Item) bool { return it.Stage == model.StageDoing }

// tabPresets are the filters each tab offers in the f popup.
var tabPresets = [tabCount][]preset{
	tabAgenda: {
		{"Hide finished", "", true, notFinished},
		{"Needs me", "messages to answer, review requests, your changes that need work, High issues", false, needsMe},
		{"Overdue + today", "only what is late or due today", false, overdueOrToday},
		{"In progress", "issues in progress and your open changes", false, inProgress},
		{"Has due date", "hide items without a due date", false, hasDue},
	},
	tabIssues: {
		{"Hide finished", "", true, notFinished},
		{"In progress", "only issues their tracker counts as in progress", false, inProgress},
		{"High priority", "only High and Highest", false, func(_ Model, it model.Item) bool { return it.Priority >= 4 }},
		{"Has due date", "hide issues without a due date", false, hasDue},
		{"Overdue + today", "only what is late or due today", false, overdueOrToday},
	},
	tabCode: {
		{"Needs me", "review requests and your changes that need work", false, needsMe},
		{"Hide drafts", "hide your drafts", false, func(_ Model, it model.Item) bool { return !strings.HasPrefix(it.Status, sources.StatusDraft) }},
		{"CI failing", "only changes whose checks fail", false, func(_ Model, it model.Item) bool { return strings.Contains(it.Status, sources.StatusCIFailing) }},
	},
	tabInbox: {
		{"Needs me", "only messages that ask for a reply or a task", false, func(_ Model, it model.Item) bool { return it.Status != "" }},
		{"Has due date", "only messages with a deadline", false, hasDue},
		{"Overdue + today", "only what is late or due today", false, overdueOrToday},
	},
}

// defaultPresets is which presets are on at start, per tab.
func defaultPresets() [tabCount][]bool {
	var on [tabCount][]bool
	for t, ps := range tabPresets {
		for _, p := range ps {
			on[t] = append(on[t], p.on)
		}
	}
	return on
}

// presetsKey is where tab t's presets are saved: the names of the ones on.
func presetsKey(t tabKind) string { return "presets." + tabTitles[t] }

// loadPresets is which presets are on, per tab: as last saved, else the
// defaults. Read once at start, before the screen shows.
func loadPresets(st *store.Store) [tabCount][]bool {
	on := defaultPresets()
	for t, ps := range tabPresets {
		v, ok, err := st.Pref(presetsKey(tabKind(t)))
		if err != nil {
			slog.Warn("load filters", "tab", tabTitles[t], "err", err)
		}
		if !ok {
			continue
		}
		names := strings.Split(v, ",")
		for i, p := range ps {
			on[t][i] = slices.Contains(names, p.name)
		}
	}
	return on
}

// savePresets saves the current tab's presets for the next run.
func (m Model) savePresets() tea.Cmd {
	key, on, st := presetsKey(m.tab), strings.Join(m.activePresets(), ","), m.opts.Store
	return m.job(func(context.Context) tea.Msg {
		if err := st.SetPref(key, on); err != nil {
			return flashMsg("Couldn't save the filters for next time: " + err.Error())
		}
		return nil
	})
}

func (m Model) aboutPreset(i int) string {
	p := tabPresets[m.tab][i]
	if p.about != "" {
		return p.about
	}
	var hidden []string
	for _, in := range m.srcs {
		for _, s := range in.HideStatuses {
			if !slices.Contains(hidden, s) {
				hidden = append(hidden, s)
			}
		}
	}
	if len(hidden) == 0 {
		return "hides done issues"
	}
	return "hides done issues and " + strings.Join(hidden, ", ")
}

// passes reports whether it passes the text filter and tab t's presets.
func (m Model) passes(t tabKind, it model.Item) bool {
	if !m.matches(it) || (t == tabAgenda && it.Kind == model.KindMessage && it.Status == "") { // the Agenda is for things to do
		return false
	}
	for i, p := range tabPresets[t] {
		if m.presetOn[t][i] && !p.pass(m, it) {
			return false
		}
	}
	return true
}

// activePresets are the names of the current tab's presets that are on.
func (m Model) activePresets() []string {
	var names []string
	for i, p := range tabPresets[m.tab] {
		if m.presetOn[m.tab][i] {
			names = append(names, p.name)
		}
	}
	return names
}

// extraPresets reports whether any preset beyond the defaults is on.
func (m Model) extraPresets() bool {
	for i, p := range tabPresets[m.tab] {
		if m.presetOn[m.tab][i] && !p.on {
			return true
		}
	}
	return false
}

// pickerView is the f popup: a checklist of the current tab's presets.
func (m Model) pickerView(h int) string {
	lines := []string{m.st.title.Render("Filters · " + tabTitles[m.tab]), m.st.muted.Render("Items must pass every filter that is on. Kept for next time."), ""}
	for i, p := range tabPresets[m.tab] {
		box := m.st.muted.Render("[ ]")
		if m.presetOn[m.tab][i] {
			box = m.st.title.Render("[x]")
		}
		name := m.st.text.Render(fit(p.name, 20))
		if i == m.pickSel {
			box = m.st.bar.Render("▌") + box
			name = m.st.selected.Render(fit(p.name, 20))
		} else {
			box = " " + box
		}
		lines = append(lines, box+" "+name+"  "+m.st.muted.Render(m.aboutPreset(i)))
	}
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, m.st.box.Render(strings.Join(lines, "\n")))
}
