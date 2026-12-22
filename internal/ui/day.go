package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

type section struct {
	title  string
	note   string // after the title and count
	items  []model.Item
	empty  string // shown when items is empty; default "None."
	accent bool   // heading in the accent colour: today
	alarm  bool   // heading in the error colour: overdue
	quiet  bool   // when empty, only the heading (a day of the week)
	more   string // a muted line after the items: what was left out, and where it is
}

// daySections groups the focused day's items. Today starts with what the
// user picked, which is then in no other section, then the day's meetings.
// Overdue, "Next dues" (work due in the next 7 days, by date) and "No due
// date" only appear when the focused day is today; of the undated items only
// those that need you or are under way, so hundreds of backlog issues
// don't bury the day. The rest are counted, with the tab they are in.
func (m Model) daySections() []section {
	vis := m.visible()
	if !model.SameDay(m.cursor, m.now) {
		events, due := splitEvents(m.dueOn(vis, m.cursor))
		return []section{{title: "Calendar", items: events}, {title: "Due this day", items: due, empty: "Nothing due."}}
	}
	var overdue, today, next, undated []model.Item
	left := map[tabKind]int{}
	week := model.StartOfDay(m.now).AddDate(0, 0, 8)
	for _, it := range vis {
		if _, ok := m.picks[it.ID]; ok {
			continue
		}
		switch model.BucketOf(it, m.now) {
		case model.Overdue:
			overdue = append(overdue, it)
		case model.Today:
			today = append(today, it)
		case model.ThisWeek, model.ThisMonth, model.Later:
			if it.Kind != model.KindEvent && it.Due.Before(week) {
				next = append(next, it)
			}
		case model.Unscheduled:
			if needsMe(m, it) || inProgress(m, it) {
				undated = append(undated, it)
			} else {
				left[tabOf(it)]++
			}
		}
	}
	sortItems(overdue)
	sortItems(today)
	sortItems(undated)
	slices.SortStableFunc(next, func(a, b model.Item) int { return a.Due.Compare(*b.Due) })
	events, today := splitEvents(today)
	picked, note := m.picked()
	return []section{
		{title: "Picked", note: note, items: picked},
		{title: "Calendar", items: events},
		{title: "Overdue", items: overdue, alarm: true},
		{title: "Due today", items: today, empty: "Nothing due."},
		{title: "Next dues", items: next},
		{title: "No due date", items: undated, more: leftOut(left)},
	}
}

// splitEvents separates the events of items from the rest, keeping the order.
func splitEvents(items []model.Item) (events, rest []model.Item) {
	for _, it := range items {
		if it.Kind == model.KindEvent {
			events = append(events, it)
		} else {
			rest = append(rest, it)
		}
	}
	return events, rest
}

// picked are the picked items in the order picked, and how many are from
// before today. The user chose them, so of the filters only the search and
// Hide finished apply.
func (m Model) picked() (items []model.Item, note string) {
	old := 0
	hide := m.presetOn[tabAgenda][0] // Hide finished
	for _, it := range m.items {
		at, ok := m.picks[it.ID]
		if !ok || !m.matches(it) || hide && !notFinished(m, it) {
			continue
		}
		items = append(items, it)
		if at.Before(model.StartOfDay(m.now)) {
			old++
		}
	}
	slices.SortFunc(items, func(a, b model.Item) int { return m.picks[a.ID].Compare(m.picks[b.ID]) })
	if old > 0 {
		note = fmt.Sprintf(" · %d from before today", old)
	}
	return items, note
}

// tabOf is the source tab an item is listed in.
func tabOf(it model.Item) tabKind {
	for t := tabIssues; t < tabCount; t++ {
		if inTab(t, it) {
			return t
		}
	}
	return tabAgenda
}

// leftOut says how many undated items the day left out and in which tabs:
// "12 more without a due date: Issues (press 2)".
func leftOut(n map[tabKind]int) string {
	total, where := 0, []string{}
	for t := tabIssues; t < tabCount; t++ {
		if n[t] > 0 {
			total += n[t]
			where = append(where, fmt.Sprintf("%s (press %d)", tabTitles[t], t+1))
		}
	}
	if total == 0 {
		return ""
	}
	return fmt.Sprintf("%d more without a due date: %s", total, strings.Join(where, ", "))
}

func (m Model) dayView(w, h int) string {
	if len(m.items) == 0 { // nothing synced yet, or nothing to do at all
		msg := []string{"", " " + m.st.title.Render("Nothing here yet."), ""}
		if len(m.srcs) == 0 {
			return strings.Join(append(msg, " "+m.st.soft.Render("docket shows issues, code reviews and messages from the sources you add."),
				" "+m.st.soft.Render("Press ")+m.st.key.Render("s")+m.st.soft.Render(" to add one.")), "\n")
		}
		return strings.Join(append(msg, " "+m.st.soft.Render("Press ")+m.st.key.Render("r")+m.st.soft.Render(" to refresh, ")+
			m.st.key.Render("?")+m.st.soft.Render(" to see how each source is doing.")), "\n")
	}
	var secs []section
	for _, s := range m.daySections() {
		if len(s.items) > 0 || s.empty != "" || s.more != "" { // hide empty Picked / Overdue / Next dues / No due date
			secs = append(secs, s)
		}
	}
	sw := colW(m.selectable(), status, max(12, w/4))
	return m.sectionsView(secs, w, h, func(it model.Item, sel bool) []string {
		return []string{m.listLine(it, w, sel, m.labelCell(it), m.titleCell(it), cell{it.Status, sw, m.st.soft}, m.dueCell(it))}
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
