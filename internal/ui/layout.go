package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/alibori/docket-tui/internal/model"
	"github.com/alibori/docket-tui/internal/sources"
)

const (
	rightW    = 38  // detail panel width
	rightFrom = 110 // terminal width from which the detail panel shows
	minW      = 60  // below this (or minH) nothing fits
	minH      = 15
)

var (
	viewTitles = []string{"Day", "Week", "Month"}
	viewKeys   = []string{"d", "w", "m"}
	viewUnits  = []string{"day", "week", "month"}
)

// kindLabel says what an item is, in words.
func kindLabel(it model.Item) string {
	switch it.Kind {
	case model.KindReview:
		return "review requested"
	case model.KindChange:
		return "your change"
	case model.KindMessage:
		return map[string]string{model.AskReply: "needs your reply", model.AskTask: "task", "": "unread"}[it.Status]
	}
	return it.Kind
}

func (m Model) render() string {
	if m.w == 0 {
		return "loading…"
	}
	if m.w < minW || m.h < minH {
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center,
			fmt.Sprintf("docket needs a window of at least %d×%d\n(now %d×%d)", minW, minH, m.w, m.h))
	}
	bodyH := max(1, m.h-2)
	var body string
	switch m.mode {
	case modeSettings:
		body = m.settingsView(bodyH)
	case modePicker:
		body = m.pickerView(bodyH)
	case modeHelp:
		body = m.helpView(bodyH)
	case modeDetail:
		body = m.detailView(bodyH)
	default: // main, filter
		body = m.panes(bodyH)
	}
	return block(body, m.w, bodyH) + "\n" + m.statusBar() + "\n" + m.footer()
}

// panes is the main view, plus the detail panel on wide terminals.
func (m Model) panes(h int) string {
	if m.w < rightFrom {
		return m.mainPane(m.w, h)
	}
	cw := m.w - rightW - 1
	sep := lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top,
		block(m.mainPane(cw, h), cw, h), sep, block(m.rightPane(rightW-2), rightW, h))
}

func (m Model) mainPane(w, h int) string {
	bodyH := max(1, h-m.headerH())
	var body string
	switch {
	case m.tab != tabAgenda:
		body = m.sourceView(w, bodyH)
	case m.view == dayView:
		body = m.dayView(w, bodyH)
	case m.view == weekView:
		body = indent(m.weekView(w, bodyH))
	default:
		body = indent(m.monthView(w, bodyH))
	}
	return m.header(w) + "\n" + body
}

// header: the wordmark on its own row; the tabs and active filters; the
// Agenda's views and date (or what the source tab shows); a rule.
func (m Model) header(w int) string {

	tabs := " "
	for t := range tabCount {
		count := m.st.muted.Render(fmt.Sprintf(" %d", m.tabCount(t)))
		if t == m.tab {
			tabs += m.st.active.Render("▌") + m.st.selected.Render(tabTitles[t]) + count + "   "
		} else {
			tabs += m.st.key.Render(fmt.Sprint(int(t)+1)) + " " + m.st.soft.Render(tabTitles[t]) + count + "   "
		}
	}
	var right []string
	if on := m.activePresets(); len(on) > 0 {
		right = append(right, m.st.muted.Render("Filters: ")+m.st.text.Render(strings.Join(on, ", ")))
	}
	if f := m.filter.Value(); f != "" && m.mode != modeFilter {
		right = append(right, m.st.active.Render("“"+f+"”")+" "+m.hint("esc", "clear"))
	}
	right = append(right, m.hint("f", "filters")+" ")
	tabs = spread(tabs, strings.Join(right, "  "), w)

	var sub string
	switch m.tab {
	case tabAgenda:
		sub = " "
		for i, t := range viewTitles {
			if viewKind(i) == m.view {
				sub += m.st.selected.Render(" "+t+" ") + " "
			} else {
				sub += m.st.muted.Render(" "+viewKeys[i]+" ") + m.st.soft.Render(t) + "  "
			}
		}
		sub += "  " + m.st.title.Render(m.dateRange())
		sub = spread(sub, m.hint("← →", "previous/next "+viewUnits[m.view])+"  "+m.hint("t", "today")+" ", w)
	case tabIssues:
		sub = " " + m.st.muted.Render("Your issues by status: in progress first, then highest priority.")
	case tabCode:
		sub = " " + m.st.muted.Render("Changes waiting for your review, and your own open ones.")
	case tabInbox:
		sub = " " + m.st.muted.Render("Unread messages, newest first. reply and task: it needs you.")
		sub = spread(sub, m.hint("D", "draft a reply")+" ", w)
	}
	rule := lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.Repeat("─", w))
	return m.logoBlock() + "\n" + tabs + "\n" + sub + "\n" + rule
}

// spread puts right at the end of a w-wide line after left, if it fits.
func spread(left, right string, w int) string {
	if gap := w - lipgloss.Width(left) - lipgloss.Width(right); gap > 1 {
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

// tabCount is how many items tab t shows with its filters.
func (m Model) tabCount(t tabKind) int {
	n := 0
	for _, it := range m.items {
		if inTab(t, it) && m.passes(t, it) {
			n++
		}
	}
	return n
}

// rightPane shows the selected item, or the focused day in month view.
func (m Model) rightPane(w int) string {
	var lines []string
	switch it, ok := m.selected(); {
	case m.inMonth():
		lines = append(lines, "", m.st.title.Render(m.cursor.Format("Monday 2 January")), "")
		due := m.dueOn(m.visible(), m.cursor)
		if len(due) == 0 {
			lines = append(lines, m.st.muted.Render("Nothing due."))
		}
		for _, it := range due {
			lines = append(lines, m.st.marker(it)+" "+m.st.text.Render(fit(it.Title, w-2)))
		}
	case ok:
		lines = append([]string{""}, m.detailLines(it, w)...)
		if _, ok := m.sourceOf(it).(sources.Detailer); ok && (it.Kind != model.KindMessage || it.Ref != "") {
			lines = append(lines, "", m.hint("enter", map[bool]string{true: "read the message", false: "full details"}[it.Kind == model.KindMessage]))
		}
	default:
		lines = []string{"", m.st.muted.Render("Nothing selected.")}
	}
	for i, l := range lines {
		lines[i] = " " + l
	}
	return strings.Join(lines, "\n")
}

func (m Model) helpView(h int) string {
	row := func(k, desc string) string {
		return m.st.key.Render(fit(k, 7)) + " " + m.st.soft.Render(desc)
	}
	group := func(title string, rows ...string) string {
		return m.st.title.Render(title) + "\n" + strings.Join(rows, "\n")
	}
	keysCol := strings.Join([]string{
		group("Tabs and views",
			row("1 2 3 4", strings.Join(tabTitles[:], ", ")+" (or tab)"),
			row("d w m", "Agenda by Day, Week or Month"),
			row("← →", "previous / next day, week or month"),
			row("t", "back to today")),
		group("Items",
			row("↑ ↓", "move (in Month: change day)"),
			row("enter", "details (in Month: open that day)"),
			row("o", "open in the browser"),
			row("x", "dismiss, or mark mail done (here only)"),
			row("D", "mail: Claude drafts a reply (never sends)"),
			row("I", "mail: mark as read"),
			row("u", "undo the last dismiss")),
		group("Find",
			row("/", "filter by text"),
			row("f", "this tab's filters (Needs me, …)")),
		group("Other",
			row("r", "refresh, except on-demand sources"),
			row("R", "refresh all, on-demand sources too"),
			row("s", "settings"),
			row("q", "quit")),
	}, "\n\n")

	sym := func(mark, desc string) string { return mark + " " + m.st.soft.Render(desc) }
	var dots, labels []string
	for _, in := range m.srcs {
		dots = append(dots, m.st.src(in.Name).Render("●"))
		labels = append(labels, in.Label)
	}
	infoCol := strings.Join([]string{
		group("Symbols",
			sym(strings.Join(dots, " "), strings.Join(labels, ", ")),
			sym(m.st.soft.Render("✦"), "read by AI, not from an API:"),
			"  "+m.st.soft.Render("check it before acting"),
			sym(m.st.err.Render("red"), "date is overdue")),
		group("Sources", m.sourcesBlock(36)),
	}, "\n\n")

	var body string
	if m.w >= 104 {
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().MarginRight(5).Render(keysCol), infoCol)
	} else {
		body = keysCol + "\n\n" + infoCol
	}
	box := m.st.box.Render(body + "\n\n" + m.hint("esc", "close"))
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// sourcesBlock lists every source with its last sync and full error.
func (m Model) sourcesBlock(w int) string {
	if len(m.srcs) == 0 {
		return m.st.muted.Render("None connected: press s.")
	}
	var lines []string
	for _, in := range m.srcs {
		name := in.Name
		s := m.syncs[name]
		state := "synced " + ago(s.Last, m.now)
		switch {
		case m.running[name]:
			state = "syncing…"
		case s.Err != "":
			state = "failed"
		}
		line := m.st.src(name).Render(fit(in.Label, 10)) + m.st.soft.Render(state)
		switch every := int(in.Interval.Minutes()); {
		case in.OnDemand && every > 0:
			line += m.st.muted.Render(fmt.Sprintf(" · every %d min and on R", every))
		case in.OnDemand:
			line += m.st.muted.Render(" · on R only")
		case every > 0:
			line += m.st.muted.Render(fmt.Sprintf(" · every %d min", every))
		}
		lines = append(lines, line)
		if s.Err != "" {
			lines = append(lines, m.st.err.PaddingLeft(2).Width(w).Render(s.Err))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) statusBar() string {
	var pos string
	switch n := len(m.selectable()); {
	case m.inMonth():
		pos = fmt.Sprintf("%d due on %s", len(m.dueOn(m.visible(), m.cursor)), m.cursor.Format("Mon 2 Jan"))
	case n > 0:
		pos = fmt.Sprintf("%d of %d", m.sel+1, n)
	default:
		pos = "no items"
	}
	parts := []string{}
	failed := false
	for _, in := range m.srcs {
		name := in.Name
		s := m.syncs[name]
		switch {
		case m.running[name]:
			parts = append(parts, m.st.soft.Render(name+" syncing…"))
		case s.Err != "":
			failed = true
			parts = append(parts, m.st.err.Render(name+" failed"))
		default:
			parts = append(parts, m.st.muted.Render(name+" "+ago(s.Last, m.now)))
		}
	}
	line := " " + m.st.text.Render(pos)
	if len(parts) > 0 {
		line += m.st.muted.Render("   synced: ") + strings.Join(parts, m.st.muted.Render(" · "))
	}
	if n := len(m.marking); n > 0 {
		line += m.st.muted.Render(" · ") + m.st.soft.Render(fmt.Sprintf("marking %d read…", n))
	}
	if n := len(m.drafting); n > 0 {
		line += m.st.muted.Render(" · ") + m.st.soft.Render(fmt.Sprintf("drafting %d %s…", n, map[bool]string{true: "reply", false: "replies"}[n == 1]))
	}
	if failed {
		line += "  " + m.hint("?", "see why")
	}
	return ansi.Truncate(line, m.w, "…")
}

func (m Model) footer() string {
	switch {
	case m.replying != nil:
		return " " + m.st.title.Render("Reply instructions for Claude ") + m.reply.View() + "  " + m.hint("enter", "save draft") + "  " + m.hint("esc", "cancel")
	case m.mode == modeFilter:
		return " " + m.st.title.Render("Filter ") + m.filter.View() + "  " + m.hint("enter", "apply") + "  " + m.hint("esc", "clear")
	case m.flash != "":
		st := m.st.soft
		if m.flashErr {
			st = m.st.err
		}
		return ansi.Truncate(" "+st.Render(m.flash), m.w, "…")
	}
	done, mail := "dismiss", false
	if it, ok := m.selected(); ok && it.Kind == model.KindMessage {
		done, mail = "done", true
	}
	hints := []string{m.hint("?", "help"), m.hint("enter", "details"), m.hint("o", "browser"), m.hint("x", done)}
	if mail {
		hints = append(hints, m.hint("D", "draft reply"), m.hint("I", "mark read"))
	}
	hints = append(hints, m.hint("/ f", "filter"), m.hint("r", "refresh"), m.hint("s", "settings"))
	return ansi.Truncate(" "+strings.Join(hints, "  "), m.w, "…")
}

// hint is a key chip followed by what it does.
func (m Model) hint(k, desc string) string {
	return m.st.key.Render(k) + " " + m.st.muted.Render(desc)
}

// block fits s into exactly w×h cells: lines are truncated or padded and
// missing lines are added.
func block(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i, l := range lines {
		lines[i] = fit(l, w)
	}
	return strings.Join(lines, "\n")
}

func (m Model) dateRange() string {
	c := m.cursor
	switch m.view {
	case weekView:
		start := model.StartOfWeek(c)
		end := start.AddDate(0, 0, 6)
		if start.Month() == end.Month() {
			return fmt.Sprintf("%d – %s", start.Day(), end.Format("2 Jan 2006"))
		}
		return start.Format("2 Jan") + " – " + end.Format("2 Jan 2006")
	case monthView:
		return c.Format("January 2006")
	}
	return c.Format("Mon 2 Jan 2006")
}

// indent shifts every line of s one cell right.
func indent(s string) string { return " " + strings.ReplaceAll(s, "\n", "\n ") }
