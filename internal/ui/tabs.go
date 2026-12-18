package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
)

type tabKind int

// Tabs list items by kind, whichever source they come from.
const (
	tabAgenda tabKind = iota
	tabIssues
	tabCode
	tabInbox
	tabCount
)

var (
	tabTitles = [tabCount]string{"Agenda", "Issues", "Code", "Inbox"}
	// tabKinds are the kinds a tab lists; nil = all (Agenda).
	tabKinds = [tabCount][]string{nil, {model.KindIssue}, {model.KindReview, model.KindChange}, {model.KindMessage}}
)

// inTab reports whether it belongs to tab t.
func inTab(t tabKind, it model.Item) bool {
	return tabKinds[t] == nil || slices.Contains(tabKinds[t], it.Kind)
}

// cell is one column of a list row; w = 0 takes the remaining width, and a
// cell with w < 0 is left out.
type cell struct {
	text string
	w    int
	st   lipgloss.Style
}

// listLine renders an item row: selection bar, marker, then the cells.
func (m Model) listLine(it model.Item, w int, sel bool, cells ...cell) string {
	cells = slices.DeleteFunc(cells, func(c cell) bool { return c.w < 0 })
	fixed := 4 // bar/indent, marker, space
	for _, c := range cells {
		fixed += c.w
	}
	var plain, styled strings.Builder
	for _, c := range cells {
		cw := c.w
		if cw == 0 {
			cw = max(10, w-fixed)
		}
		plain.WriteString(fit(c.text, cw-1) + " ")
		styled.WriteString(c.st.Render(fit(c.text, cw-1)) + " ")
	}
	if sel {
		return m.st.active.Render(" ▌") + m.st.marker(it) + m.st.selected.Render(" "+plain.String())
	}
	return "  " + m.st.marker(it) + " " + styled.String()
}

// sectionsView lists sections; rows(it, sel) returns one or more lines.
// Empty sections show "None." (callers drop the ones not worth showing).
func (m Model) sectionsView(secs []section, w, h int, rows func(it model.Item, sel bool) []string) string {
	var lines []string
	selLine, idx := 0, 0
	for _, s := range secs {
		head := m.st.title
		if s.title == "Overdue" {
			head = m.st.err
		}
		lines = append(lines, "", " "+head.Render(s.title)+m.st.muted.Render(fmt.Sprintf(" · %d", len(s.items))))
		if len(s.items) == 0 {
			lines = append(lines, m.st.muted.Render("   "+cmpOr(s.empty, "None.")))
		}
		for _, it := range s.items {
			if idx == m.sel {
				selLine = len(lines)
			}
			lines = append(lines, rows(it, idx == m.sel)...)
			idx++
		}
	}
	if idx == 0 {
		lines = append(m.emptyNote(), lines...)
	}
	return strings.Join(window(lines, selLine, h), "\n")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// emptyNote explains an empty list: the text filter, the presets, or no data.
func (m Model) emptyNote() []string {
	say := func(parts ...string) []string { return []string{"", " " + strings.Join(parts, "")} }
	key := func(k string) string { return m.st.key.Render(k) }
	soft := m.st.soft.Render
	switch {
	case m.filter.Value() != "":
		return say(soft("Nothing matches “"+m.filter.Value()+"”. Press "), key("esc"), soft(" to clear the filter."))
	case m.extraPresets():
		return say(soft("Nothing passes the filters. Press "), key("f"), soft(" to change them."))
	}
	return nil
}

// sourceSections groups the current source tab's visible items.
func (m Model) sourceSections() []section {
	vis := m.visible()
	switch m.tab {
	case tabIssues:
		var order []string
		for _, in := range m.srcs {
			order = append(order, in.StatusOrder...)
		}
		return statusSections(vis, order)
	case tabCode:
		var review, mine []model.Item
		for _, it := range vis {
			if it.Kind == model.KindReview {
				review = append(review, it)
			} else {
				mine = append(mine, it)
			}
		}
		sortItems(review)
		sortItems(mine)
		return []section{{title: "Review requested", items: review, empty: "No one is waiting for your review."},
			{title: "Yours", items: mine, empty: "None of yours open."}}
	case tabInbox: // like a mail inbox: newest first
		slices.SortStableFunc(vis, func(a, b model.Item) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
		return []section{{title: "Unread", items: vis, empty: "Nothing unread."}}
	}
	return nil
}

// statusSections: one section per status, in-progress statuses first, then
// to-do ones, then the rest; within each, the statuses in order first (in
// that order), then alphabetically. Issues by priority, then due date.
func statusSections(items []model.Item, order []string) []section {
	byStatus := map[string][]model.Item{}
	stage := map[string]string{}
	for _, it := range items {
		s := strings.TrimSuffix(it.Status, sources.SprintEndNote)
		byStatus[s] = append(byStatus[s], it)
		stage[s] = it.Stage
	}
	rank := map[string]int{model.StageDoing: 0, model.StageTodo: 1}
	pos := func(status string) int { // index in order, or after all of it
		if i := slices.IndexFunc(order, func(o string) bool { return strings.EqualFold(o, status) }); i >= 0 {
			return i
		}
		return len(order)
	}
	names := make([]string, 0, len(byStatus))
	for s := range byStatus {
		names = append(names, s)
	}
	slices.SortFunc(names, func(a, b string) int {
		ra, oka := rank[stage[a]]
		rb, okb := rank[stage[b]]
		if !oka {
			ra = 2
		}
		if !okb {
			rb = 2
		}
		if ra != rb {
			return ra - rb
		}
		if pa, pb := pos(a), pos(b); pa != pb {
			return pa - pb
		}
		return strings.Compare(a, b)
	})
	secs := make([]section, 0, len(names))
	for _, s := range names {
		sortItems(byStatus[s])
		secs = append(secs, section{title: cmpOr(s, "No status"), items: byStatus[s]})
	}
	return secs
}

// sourceView renders the current source tab.
func (m Model) sourceView(w, h int) string {
	if len(m.sourceItems()) == 0 {
		return strings.Join(m.noData(), "\n")
	}
	switch m.tab {
	case tabIssues:
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			return []string{m.listLine(it, w, sel, m.srcCell(it), m.titleCell(it), cell{priorityName(it.Priority), 9, m.st.soft}, m.dueCell(it))}
		})
	case tabCode:
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			return []string{m.listLine(it, w, sel, m.srcCell(it), m.titleCell(it), cell{it.Status, min(30, w/4), m.st.soft},
				cell{ago(it.UpdatedAt, m.now), 10, m.st.muted})}
		})
	default: // messages: one row per thread, like a mail inbox
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			from, subject, summary := mailParts(it.Detail)
			sender, subj := m.st.text, m.st.soft
			if it.Status != "" { // asks something of you: stands out like unread mail
				sender, subj = m.st.title, m.st.text
			}
			return []string{m.listLine(it, w, sel, m.srcCell(it), cell{cmpOr(from, it.Title), min(20, w/5), sender},
				cell{cmpOr(subject, it.Title), min(34, w/4), subj}, cell{summary, 0, m.st.muted},
				m.mailTag(it), cell{mailDate(it.UpdatedAt, m.now), 7, m.st.muted})}
		})
	}
}

// srcCell names an item's source, when the tab shows more than one.
func (m Model) srcCell(it model.Item) cell {
	n := 0
	for _, in := range m.srcs {
		if slices.ContainsFunc(m.items, func(o model.Item) bool { return o.Source == in.Name && inTab(m.tab, o) }) {
			n++
		}
	}
	if n < 2 {
		return cell{w: -1}
	}
	return cell{m.label(it.Source), 9, m.st.src(it.Source)}
}

// priorityName names the 1..5 priority scale (Lowest … Highest).
func priorityName(p int) string {
	if names := []string{"", "Lowest", "Low", "Medium", "High", "Highest"}; p > 0 && p < len(names) {
		return names[p]
	}
	return ""
}

// mailTag says why a mail needs you, with its deadline: "reply · Fri 19".
func (m Model) mailTag(it model.Item) cell {
	tag := map[string]string{model.AskReply: "reply", model.AskTask: "task"}[it.Status]
	st := m.st.src(it.Source)
	if m.marking[it.ID] {
		tag = "marking read…"
	} else if m.drafting[it.ID] {
		tag = "drafting…"
	} else if _, ok := m.drafts[it.ID]; ok {
		tag = "drafted"
	}
	if it.Due != nil {
		tag = strings.TrimPrefix(tag+" · "+shortDate(*it.Due, m.now), " · ")
		if model.BucketOf(it, m.now) == model.Overdue {
			st = m.st.err
		}
	}
	return cell{tag, 15, st}
}

// mailDate is Gmail's list date: the time today, else the day.
func mailDate(t, now time.Time) string {
	switch {
	case model.SameDay(t, now):
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	}
	return t.Format("1/2/06")
}

func (m Model) titleCell(it model.Item) cell {
	st := m.st.text
	if it.Inferred {
		st = m.st.muted.Italic(true)
	}
	return cell{it.Title, 0, st}
}

func (m Model) dueCell(it model.Item) cell {
	if it.Due == nil {
		return cell{"", 10, m.st.muted}
	}
	st := m.st.muted
	if model.BucketOf(it, m.now) == model.Overdue {
		st = m.st.err
	}
	return cell{shortDate(*it.Due, m.now), 10, st}
}

// mailParts splits a mail item's Detail into the sender's name (or
// address), the subject and the summary.
func mailParts(detail string) (from, subject, summary string) {
	for _, l := range strings.Split(detail, "\n") {
		switch {
		case strings.HasPrefix(l, "From: "):
			addr := strings.TrimPrefix(l, "From: ")
			from = strings.TrimSpace(strings.Split(addr, "<")[0])
			if from == "" {
				from = strings.Trim(addr, "<> ")
			}
		case strings.HasPrefix(l, "Subject: "):
			subject = strings.TrimPrefix(l, "Subject: ")
		case l != "":
			summary = l
		}
	}
	return from, subject, summary
}

// sourceItems are all items of the current tab, before filters.
func (m Model) sourceItems() []model.Item {
	var out []model.Item
	for _, it := range m.items {
		if inTab(m.tab, it) {
			out = append(out, it)
		}
	}
	return out
}

// noData explains a tab with nothing in it at all.
func (m Model) noData() []string {
	key := func(k string) string { return m.st.key.Render(k) }
	soft := m.st.soft.Render
	what := map[tabKind]string{tabIssues: "issues", tabCode: "pull or merge requests", tabInbox: "unread messages"}[m.tab]
	var names []string
	for _, in := range m.srcs {
		names = append(names, in.Label)
	}
	if len(names) == 0 {
		return []string{"", " " + soft("No sources yet. Press ") + key("s") + soft(" to add one.")}
	}
	lines := []string{"", " " + soft("No "+what+" from "+strings.Join(names, ", ")+". Press ") + key("r") + soft(" to refresh, ") +
		key("R") + soft(" to include on-demand sources.")}
	return append(lines, " "+soft("Sources that don't list "+what+" never show here; ")+key("s")+soft(" adds one that does."))
}
