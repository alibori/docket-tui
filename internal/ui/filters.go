package ui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"docket/internal/model"
	"docket/internal/sources"
)

// preset is a predefined filter; the ones that are on must all pass.
type preset struct {
	name  string
	about string // "" = described by aboutPreset
	on    bool   // on when docket starts
	pass  func(m Model, it model.Item) bool
}

// Reusable checks.
func notFinishedJira(m Model, it model.Item) bool {
	status := strings.TrimSuffix(it.Status, sources.SprintEndNote)
	return it.Source != model.SourceJira || !slices.ContainsFunc(m.cfg.Jira.HideStatuses, func(s string) bool {
		return strings.EqualFold(s, status)
	})
}

func needsMe(_ Model, it model.Item) bool {
	switch {
	case it.Kind == model.KindNeedsReply, it.Kind == model.KindPRReview:
		return true
	case it.Kind == model.KindPRMine:
		return it.Priority >= 3 // failing CI or changes requested
	case it.Source == model.SourceJira:
		return it.Priority >= 4 // High or Highest
	}
	return false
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
		{"Hide finished Jira", "", true, notFinishedJira},
		{"Needs me", "mail to answer, review requests, your PRs that need work, High Jira", false, needsMe},
		{"Overdue + today", "only what is late or due today", false, overdueOrToday},
		{"In progress", "Jira issues in progress and your open PRs", false, inProgress},
		{"Has due date", "hide items without a due date", false, hasDue},
	},
	tabJira: {
		{"Hide finished", "", true, notFinishedJira},
		{"In progress", "only issues Jira counts as in progress", false, inProgress},
		{"High priority", "only High and Highest", false, func(_ Model, it model.Item) bool { return it.Priority >= 4 }},
		{"Has due date", "hide issues without a due date", false, hasDue},
		{"Overdue + today", "only what is late or due today", false, overdueOrToday},
	},
	tabGitHub: {
		{"Needs me", "review requests and your PRs that need work", false, needsMe},
		{"Hide drafts", "hide your draft PRs", false, func(_ Model, it model.Item) bool { return !strings.HasPrefix(it.Status, "draft") }},
		{"CI failing", "only PRs whose checks fail", false, func(_ Model, it model.Item) bool { return strings.Contains(it.Status, "CI ✗") }},
	},
	tabMail: {
		{"Needs me", "only mail Claude thinks needs a reply or a task", false, func(_ Model, it model.Item) bool { return it.Kind != model.KindFYI }},
		{"Has due date", "only mail with a deadline", false, hasDue},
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

func (m Model) aboutPreset(i int) string {
	p := tabPresets[m.tab][i]
	if p.about != "" {
		return p.about
	}
	if len(m.cfg.Jira.HideStatuses) == 0 {
		return "no statuses set (press s)"
	}
	return "hides " + strings.Join(m.cfg.Jira.HideStatuses, ", ")
}

// passes reports whether it passes the text filter and tab t's presets.
func (m Model) passes(t tabKind, it model.Item) bool {
	if !m.matches(it) || (t == tabAgenda && it.Kind == model.KindFYI) { // the Agenda is for things to do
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
	lines := []string{m.st.title.Render("Filters · " + tabTitles[m.tab]), m.st.muted.Render("Items must pass every filter that is on."), ""}
	for i, p := range tabPresets[m.tab] {
		box := m.st.muted.Render("[ ]")
		if m.presetOn[m.tab][i] {
			box = m.st.active.Render("[x]")
		}
		name := m.st.text.Render(fit(p.name, 20))
		if i == m.pickSel {
			box = m.st.active.Render("▌") + box
			name = m.st.selected.Render(fit(p.name, 20))
		} else {
			box = " " + box
		}
		lines = append(lines, box+" "+name+"  "+m.st.muted.Render(m.aboutPreset(i)))
	}
	lines = append(lines, "", m.hint("↑ ↓", "move")+"  "+m.hint("space", "turn on/off")+"  "+m.hint("esc", "close"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, m.st.box.Render(strings.Join(lines, "\n")))
}
