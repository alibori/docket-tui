package ui

import (
	"fmt"
	"strings"
	"time"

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
)

// kindLabel says what an item is, in words; "" for issues, where the
// source already says it.
func kindLabel(it model.Item) string {
	switch it.Kind {
	case model.KindIssue:
		return ""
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
		body = m.weekView(w, bodyH)
	default:
		body = indent(m.monthView(w, bodyH))
	}
	return m.header(w) + "\n" + body
}

// header: the picture logo's rows, if it shows; the tabs (after the text
// wordmark otherwise); the Agenda's views and date, with the active filters
// and search on the right; a rule. Keys are in the footer, not here.
func (m Model) header(w int) string {
	tabs := " "
	if !m.pictureLogo() {
		tabs += m.wordmark() + "   "
	}
	for t := range tabCount {
		count := "" // the Agenda's total would differ from what its views show
		if t != tabAgenda {
			count = m.st.muted.Render(fmt.Sprintf(" %d", m.tabCount(t)))
		}
		if t == m.tab {
			tabs += m.st.active.Render("▌") + m.st.selected.Render(tabTitles[t]) + count + "   "
		} else {
			tabs += m.st.key.Render(fmt.Sprint(int(t)+1)) + " " + m.st.soft.Render(tabTitles[t]) + count + "   "
		}
	}

	sub := " "
	if m.tab == tabAgenda {
		for i, t := range viewTitles {
			if viewKind(i) == m.view {
				sub += m.st.selected.Render(" "+t+" ") + " "
			} else {
				sub += m.st.muted.Render(" "+viewKeys[i]+" ") + m.st.soft.Render(t) + "  "
			}
		}
		sub += "  " + m.st.title.Render(m.dateRange())
	}
	var right []string
	if on := m.activePresets(); len(on) > 0 {
		right = append(right, m.st.muted.Render("Filters: ")+m.st.text.Render(strings.Join(on, ", ")))
	}
	if f := m.filter.Value(); f != "" && m.mode != modeFilter {
		right = append(right, m.st.muted.Render("Search: ")+m.st.text.Render("“"+f+"”"))
	}
	if len(right) > 0 {
		sub = spread(sub, strings.Join(right, "   ")+" ", w)
	}
	rule := lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.Repeat("─", w))
	top := ""
	if m.pictureLogo() {
		top = strings.Repeat("\n", logoRows) // blank rows the picture is drawn over
	}
	return top + spread(tabs, "", w) + "\n" + sub + "\n" + rule
}

// spread puts right at the end of a w-wide line after left. If both don't
// fit, right is cut short rather than dropped: it holds state (the active
// filters), not decoration.
func spread(left, right string, w int) string {
	if gap := w - lipgloss.Width(left) - lipgloss.Width(right); gap > 1 {
		return left + strings.Repeat(" ", gap) + right
	}
	if right == "" {
		return ansi.Truncate(left, w, "…")
	}
	return ansi.Truncate(left+"  "+right, w, "…")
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

// popupPage is how many content lines a popup shows: the body minus the
// box's border and padding.
func (m Model) popupPage() int { return max(3, m.h-2-4) }

// helpLines is the ? popup's content: the keys, then the symbols and each
// source's state (side by side when there is room).
func (m Model) helpLines() []string {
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
			row("← →", "previous / next day or week (Month: day)"),
			row("t", "Agenda, today")),
		group("Items",
			row("↑ ↓", "move (Month: week)"),
			row("pgup pgdn", "a page (Month: previous / next month)"),
			row("g G", "first / last"),
			row("enter", "details (Month: open that day)"),
			row("o", "open in the browser"),
			row("x", "dismiss, or mark mail done (here only)"),
			row("D", "mail: Claude drafts a reply (never sends)"),
			row("I", "mail: mark as read"),
			row("u", "undo the last dismiss")),
		group("In the details",
			row("← →", "previous / next item"),
			row("↑ ↓ space", "scroll"),
			row("e", "mail: expand / fold older messages")),
		group("Find",
			row("/", "search titles, statuses, sources, mail"),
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

	if m.w >= 104 {
		return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().MarginRight(5).Render(keysCol), infoCol), "\n")
	}
	// One column: the sources first, since "? see why" leads here.
	return strings.Split(infoCol+"\n\n"+keysCol, "\n")
}

func (m Model) helpView(h int) string {
	lines := m.helpLines()
	top := min(m.scroll, max(0, len(lines)-m.popupPage()))
	shown := lines[top:min(len(lines), top+m.popupPage())]
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, m.st.box.Render(strings.Join(shown, "\n")))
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
		if start, ok := m.running[name]; ok {
			state = "syncing… " + elapsed(start, m.now)
		} else if s.Err != "" {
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

// elapsed is how long something has been running, for the slow runs
// (Claude takes up to minutes): "14s".
func elapsed(start, now time.Time) string {
	return fmt.Sprintf("%ds", max(0, int(now.Sub(start).Seconds())))
}

// statusBar: the position, then only what needs a look: one "synced" age
// for the sources r refreshes, on-demand sources by name, and anything
// running or failed. Each source's full state is in ?.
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
	var parts []string
	var oldest time.Time // the stalest sync of the sources r refreshes
	failed := false
	for _, in := range m.srcs {
		s, label := m.syncs[in.Name], m.label(in.Name)
		start, running := m.running[in.Name]
		switch {
		case running:
			parts = append(parts, m.st.soft.Render(label+" syncing… "+elapsed(start, m.now)))
		case s.Err != "":
			failed = true
			parts = append(parts, m.st.err.Render(label+" failed"))
		case in.OnDemand && s.Last.IsZero():
			parts = append(parts, m.st.muted.Render(label+" not checked yet (R)"))
		case in.OnDemand:
			parts = append(parts, m.st.muted.Render(label+" checked "+ago(s.Last, m.now)))
		case !s.Last.IsZero() && (oldest.IsZero() || s.Last.Before(oldest)):
			oldest = s.Last
		}
	}
	if !oldest.IsZero() {
		parts = append([]string{m.st.muted.Render("synced " + ago(oldest, m.now))}, parts...)
	}
	if n := len(m.marking); n > 0 {
		parts = append(parts, m.st.soft.Render(fmt.Sprintf("marking %d read…", n)))
	}
	if n := len(m.drafting); n > 0 {
		var first time.Time
		for _, t := range m.drafting {
			if first.IsZero() || t.Before(first) {
				first = t
			}
		}
		parts = append(parts, m.st.soft.Render(fmt.Sprintf("drafting %d %s… %s", n, map[bool]string{true: "reply", false: "replies"}[n == 1], elapsed(first, m.now))))
	}
	line := " " + m.st.text.Render(pos)
	if len(parts) > 0 {
		line += "   " + strings.Join(parts, m.st.muted.Render(" · "))
	}
	if failed {
		line += "  " + m.hint("?", "see why")
	}
	return ansi.Truncate(line, m.w, "…")
}

// footer holds the keys of whatever has them now: the reply or search
// prompt, a popup, or the list. It is the only place keys are listed
// (besides ?), and a message replaces it until the next key.
func (m Model) footer() string {
	switch {
	case m.replying != nil:
		return " " + m.st.title.Render("Reply instructions for Claude ") + m.reply.View() + "  " + m.hint("enter", "save draft") + "  " + m.hint("esc", "cancel")
	case m.mode == modeFilter:
		return " " + m.st.title.Render("Search ") + m.filter.View() + "  " + m.hint("enter", "keep") + "  " + m.hint("esc", "clear")
	case m.flash != "":
		st := m.st.soft
		if m.flashErr {
			st = m.st.err
		}
		return ansi.Truncate(" "+st.Render(m.flash), m.w, "…")
	}
	var hints []string
	switch m.mode {
	case modeHelp:
		hints = []string{m.hint("esc", "close")}
		if n := len(m.helpLines()); n > m.popupPage() {
			hints = append(hints, m.scrollHint(n))
		}
	case modePicker:
		hints = []string{m.hint("esc", "close"), m.hint("↑ ↓", "move"), m.hint("space", "turn on/off")}
	case modeSettings:
		hints = m.settingsHints()
	case modeDetail:
		hints = m.detailHints()
	default:
		hints = m.mainHints()
	}
	return ansi.Truncate(" "+strings.Join(hints, "  "), m.w, "…")
}

// mainHints are the list's keys, most used first (the end is cut on narrow
// terminals; ? lists them all).
func (m Model) mainHints() []string {
	hints := []string{m.hint("?", "help")}
	if m.inMonth() {
		hints = append(hints, m.hint("enter", "open day"), m.hint("← → ↑ ↓", "move"), m.hint("pgup pgdn", "month"))
	} else {
		done := "dismiss"
		it, ok := m.selected()
		if ok && it.Kind == model.KindMessage {
			done = "done"
		}
		hints = append(hints, m.hint("enter", "details"), m.hint("o", "browser"), m.hint("x", done))
		if ok && it.Kind == model.KindMessage {
			hints = append(hints, m.hint("D", "draft reply"), m.hint("I", "mark read"))
		}
		if m.tab == tabAgenda {
			hints = append(hints, m.hint("← →", strings.ToLower(viewTitles[m.view])))
		}
	}
	if m.filter.Value() != "" {
		hints = append(hints, m.hint("esc", "clear search"))
	}
	return append(hints, m.hint("/", "search"), m.hint("f", "filters"), m.hint("r", "refresh"), m.hint("s", "settings"))
}

// scrollHint says how far a popup of n lines is scrolled.
func (m Model) scrollHint(n int) string {
	top := min(m.scroll, max(0, n-m.popupPage()))
	return m.hint("↑ ↓", fmt.Sprintf("scroll · %d%%", 100*min(n, top+m.popupPage())/n))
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
