package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"docket/internal/model"
	"docket/internal/sources"
)

type tabKind int

const (
	tabAgenda tabKind = iota
	tabJira
	tabGitHub
	tabMail
	tabCount
)

var (
	tabTitles = [tabCount]string{"Agenda", "Jira", "GitHub", "Mail"}
	// tabSource is the source a tab lists; "" = all (Agenda).
	tabSource = [tabCount]string{"", model.SourceJira, model.SourceGitHub, model.SourceMail}
)

// cell is one column of a list row; w = 0 takes the remaining width.
type cell struct {
	text string
	w    int
	st   lipgloss.Style
}

// listLine renders an item row: selection bar, marker, then the cells.
func (m Model) listLine(it model.Item, w int, sel bool, cells ...cell) string {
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
	case tabJira:
		return jiraSections(vis, m.cfg.Jira.StatusOrder)
	case tabGitHub:
		var review, mine []model.Item
		for _, it := range vis {
			if it.Kind == model.KindPRReview {
				review = append(review, it)
			} else {
				mine = append(mine, it)
			}
		}
		sortItems(review)
		sortItems(mine)
		return []section{{title: "Review requested", items: review, empty: "No one is waiting for your review."},
			{title: "Your pull requests", items: mine, empty: "No open pull requests."}}
	case tabMail: // like an inbox: newest first
		slices.SortStableFunc(vis, func(a, b model.Item) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
		return []section{{title: "Unread", items: vis, empty: "No unread mail."}}
	}
	return nil
}

// jiraSections: one section per status, in-progress statuses first, then
// to-do ones, then the rest; within each, the statuses in order first (in
// that order), then alphabetically. Issues by priority, then due date.
func jiraSections(items []model.Item, order []string) []section {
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
	case tabJira:
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			prio := ""
			if it.Priority > 0 && it.Priority < len(jiraPriorities) {
				prio = jiraPriorities[it.Priority]
			}
			return []string{m.listLine(it, w, sel, m.titleCell(it), cell{prio, 9, m.st.soft}, m.dueCell(it))}
		})
	case tabGitHub:
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			return []string{m.listLine(it, w, sel, m.titleCell(it), cell{it.Status, min(30, w/4), m.st.soft},
				cell{ago(it.UpdatedAt, m.now), 10, m.st.muted})}
		})
	default: // mail: one row per thread, like Gmail
		return m.sectionsView(m.sourceSections(), w, h, func(it model.Item, sel bool) []string {
			from, subject, summary := mailParts(it.Detail)
			sender, subj := m.st.text, m.st.soft
			if it.Kind != model.KindFYI { // needs you: stands out like unread in Gmail
				sender, subj = m.st.title, m.st.text
			}
			return []string{m.listLine(it, w, sel, cell{from, min(20, w/5), sender},
				cell{cmpOr(subject, it.Title), min(34, w/4), subj}, cell{summary, 0, m.st.muted},
				m.mailTag(it), cell{mailDate(it.UpdatedAt, m.now), 7, m.st.muted})}
		})
	}
}

// mailTag says why a mail needs you, with its deadline: "reply · Fri 19".
func (m Model) mailTag(it model.Item) cell {
	tag := map[string]string{model.KindNeedsReply: "reply", model.KindTask: "task"}[it.Kind]
	st := m.st.src(model.SourceMail)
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

// sourceItems are all items of the current tab's source, before filters.
func (m Model) sourceItems() []model.Item {
	var out []model.Item
	for _, it := range m.items {
		if it.Source == tabSource[m.tab] {
			out = append(out, it)
		}
	}
	return out
}

// noData explains a source tab with nothing in it at all.
func (m Model) noData() []string {
	key := func(k string) string { return m.st.key.Render(k) }
	soft := m.st.soft.Render
	switch m.tab {
	case tabJira:
		if !m.cfg.Jira.Enabled() {
			return []string{"", " " + soft("Jira isn't connected. Press ") + key("s") + soft(" to add your Jira URL, email and token.")}
		}
		return []string{"", " " + soft("No issues match your JQL. Press ") + key("r") + soft(" to refresh.")}
	case tabGitHub:
		return []string{"", " " + soft("No open pull requests and no review requests. ") + key("r") + soft(" refreshes.")}
	}
	every := m.cfg.Claude.IntervalMinutes
	when := fmt.Sprintf("Claude checks your unread mail every %d minutes; ", every)
	if every <= 0 {
		when = "Claude checks your unread mail when you press R; "
	}
	return []string{"", " " + soft("No unread mail in your inbox."), " " + soft(when) + key("R") + soft(" checks now.")}
}
