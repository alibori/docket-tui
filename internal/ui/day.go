package ui

import (
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

type section struct {
	title string
	items []model.Item
	empty string // shown when items is empty; default "None."
}

// daySections groups the focused day's items. Overdue and "No due date"
// only appear when the focused day is today.
func (m Model) daySections() []section {
	vis := m.visible()
	isToday := model.SameDay(m.cursor, m.now)
	if !isToday {
		return []section{{title: "Due this day", items: m.dueOn(vis, m.cursor)}}
	}
	var overdue, today, unscheduled []model.Item
	for _, it := range vis {
		switch model.BucketOf(it, m.now) {
		case model.Overdue:
			overdue = append(overdue, it)
		case model.Today:
			today = append(today, it)
		case model.Unscheduled:
			unscheduled = append(unscheduled, it)
		}
	}
	sortItems(overdue)
	sortItems(today)
	sortItems(unscheduled)
	return []section{{title: "Overdue", items: overdue}, {title: "Due today", items: today}, {title: "No due date", items: unscheduled}}
}

func (m Model) dayView(w, h int) string {
	if len(m.items) == 0 { // nothing synced yet, or nothing to do at all
		msg := []string{"", " " + m.st.title.Render("Nothing here yet."), ""}
		if len(m.srcs) == 0 {
			msg = append(msg, " "+m.st.soft.Render("Press ")+m.st.key.Render("s")+m.st.soft.Render(" to add a source."))
		}
		return strings.Join(append(msg, " "+m.st.soft.Render("Press ")+m.st.key.Render("r")+m.st.soft.Render(" to refresh, ")+
			m.st.key.Render("?")+m.st.soft.Render(" to see how each source is doing.")), "\n")
	}
	var secs []section
	for _, s := range m.daySections() {
		if len(s.items) > 0 || s.title == "Due today" || s.title == "Due this day" { // hide empty Overdue / No due date
			s.empty = "Nothing due."
			secs = append(secs, s)
		}
	}
	return m.sectionsView(secs, w, h, func(it model.Item, sel bool) []string {
		return []string{m.listLine(it, w, sel,
			cell{m.label(it.Source), 9, m.st.src(it.Source)},
			m.titleCell(it), cell{it.Status, min(23, w/5), m.st.soft}, m.dueCell(it))}
	})
}

// shortDate is "today", "tomorrow", "Fri 19" this week, else "19 Dec".
func shortDate(t, now time.Time) string {
	switch model.BucketOf(model.Item{Due: &t}, now) {
	case model.Today:
		return "today"
	case model.ThisWeek:
		if model.SameDay(t, now.AddDate(0, 0, 1)) {
			return "tomorrow"
		}
		return t.Format("Mon 2")
	}
	return t.Format("2 Jan")
}
