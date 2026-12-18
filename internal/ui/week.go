package ui

import (
	"github.com/alibori/docket-tui/internal/model"
)

// weekSections are the focused week's days, Monday first, each with the
// visible items due that day. A list rather than seven columns: titles
// stay readable, and ↑ ↓ simply walk it.
func (m Model) weekSections() []section {
	vis := m.visible()
	start := model.StartOfWeek(m.cursor)
	secs := make([]section, 7)
	for i := range secs {
		day := start.AddDate(0, 0, i)
		secs[i] = section{title: day.Format("Mon 2 Jan"), items: m.dueOn(vis, day), accent: model.SameDay(day, m.now), quiet: true}
	}
	return secs
}

func (m Model) weekView(w, h int) string {
	items := m.selectable()
	sw := colW(items, status, max(12, w/4))
	out := m.sectionsView(m.weekSections(), w, h, func(it model.Item, sel bool) []string {
		return []string{m.listLine(it, w, sel, m.labelCell(it), m.titleCell(it), cell{it.Status, sw, m.st.soft})}
	})
	if len(items) == 0 && m.emptyNote() == nil {
		out = "\n " + m.st.soft.Render("Nothing due this week. Items without a due date are in the Day view.") + out
	}
	return out
}
