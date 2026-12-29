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
	rightMinW = 38  // detail panel width, at least; a third of the terminal on wide ones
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
	case model.KindIssue, model.KindEvent:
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
	case modeDismissed:
		body = m.goneView(bodyH)
	case modeStandup:
		body = m.standupView(bodyH)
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
	rw := max(rightMinW, m.w/3)
	cw := m.w - rw - 1
	sep := lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top,
		block(m.mainPane(cw, h), cw, h), sep, block(m.rightPane(rw-2, h), rw, h))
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
// wordmark otherwise); on the Agenda, a blank row to set the tabs apart,
// then its views and date; a rule. The
// active filters and search go on the right of the Agenda's row, or of the
// tab row on the other tabs, which have no row of their own. Keys are in
// the footer, not here.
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
	top := ""
	if m.pictureLogo() {
		top = strings.Repeat("\n", logoRows) // blank rows the picture is drawn over
	}
	rule := lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.Repeat("─", w))
	if m.tab != tabAgenda {
		return top + spread(tabs, m.stateText(w-lipgloss.Width(tabs)), w) + "\n" + rule
	}

	sub := " "
	for i, t := range viewTitles {
		if viewKind(i) == m.view {
			sub += m.st.selected.Render(" "+t+" ") + " "
		} else {
			sub += m.st.muted.Render(" "+viewKeys[i]+" ") + m.st.soft.Render(t) + "  "
		}
	}
	sub += "  " + m.st.title.Render(m.dateRange())
	return top + spread(tabs, "", w) + "\n\n" + spread(sub, m.stateText(w-lipgloss.Width(sub)), w) + "\n" + rule
}

// stateText is the active filters and search, in room cells if it can:
// "Filters: Hide finished, Needs me", else "Filters: 2 on". "" if none.
func (m Model) stateText(room int) string {
	on, q := m.activePresets(), m.filter.Value()
	if m.mode == modeFilter {
		q = "" // being typed in the footer
	}
	text := func(filters string) string {
		var parts []string
		if filters != "" {
			parts = append(parts, m.st.muted.Render("Filters: ")+m.st.text.Render(filters))
		}
		if q != "" {
			parts = append(parts, m.st.muted.Render("Search: ")+m.st.text.Render("“"+q+"”"))
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "   ") + " "
	}
	full := text(strings.Join(on, ", "))
	if lipgloss.Width(full)+2 <= room || len(on) == 0 {
		return full
	}
	return text(fmt.Sprintf("%d on", len(on)))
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

// rightPane shows the selected item, with its full view once loaded (see
// peek), or the focused day in month view; h lines at most.
func (m Model) rightPane(w, h int) string {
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
		lines = append([]string{""}, m.detailContent(w)...)
		_, fetched := m.details[it.ID]
		_, can := sources.DetailerOf(m.sourceOf(it))
		switch {
		case len(lines) > h:
			lines = append(lines[:h-1], m.hint("enter", "read all"))
		case can && !fetched && it.Kind != model.KindMessage: // a message says it itself
			lines = append(lines, "", m.hint("enter", "full details"))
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
			row("1 2 3 4", strings.Join(tabTitles[:], ", ")+" (or tab, shift+tab)"),
			row("d w m", "Agenda by Day, Week or Month"),
			row("← →", "previous / next day or week (Month: day)"),
			row("t", "Agenda, today")),
		group("Items",
			row("↑ ↓", "move (Month: week)"),
			row("pgup pgdn", "a page (Month: previous / next month)"),
			row("g G", "first / last (or home, end)"),
			row("enter", "details (Month: open that day)"),
			row("o", "open in the browser"),
			row("x", "dismiss, or mark mail done (here only)"),
			row("z Z", "snooze until tomorrow / next Monday"),
			row("p", "pick for today / take it back"),
			row("D", "mail: draft a reply (never sends)"),
			row("I", "mail: mark as read"),
			row("L", "mail: label the thread (Gmail)"),
			row("#", "mail: move to the trash"),
			row("u", "undo the last dismiss or snooze"),
			row("U", "dismissed and snoozed items, to bring back")),
		group("In the details",
			row("← →", "previous / next item"),
			row("↑ ↓ space", "scroll"),
			row("e", "mail: expand / fold older messages")),
		group("Find",
			row("/", "search titles, statuses, sources, mail"),
			row("esc", "clear the search"),
			row("f", "this tab's filters (Needs me, …)")),
		group("Other",
			row("r", "refresh, except on-demand sources"),
			row("R", "refresh all, on-demand sources too"),
			row("S", "standup: what you finished, and today"),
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
			sym(m.st.err.Render("! red"), "date is overdue")),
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

// goneView is the U popup: the dismissed and snoozed items, to bring one back.
func (m Model) goneView(h int) string {
	w := min(m.w-10, 90)
	lines := []string{m.st.title.Render(fmt.Sprintf("Dismissed · %d", len(m.gone))),
		m.st.muted.Render("Hidden in docket only: their sources still have them."), ""}
	if len(m.gone) == 0 {
		lines = append(lines, m.st.muted.Render("Nothing dismissed."))
	}
	var rows []string
	for i, it := range m.gone {
		until := ""
		if !it.Until.IsZero() {
			until = " until " + it.Until.Format("Mon 2 Jan")
		}
		title := fit(it.Title, w-13-lipgloss.Width(until))
		label := m.st.src(it.Source).Render(fit(m.label(it.Source), 9))
		if i == m.goneSel {
			rows = append(rows, m.st.bar.Render("▌")+m.st.marker(it.Item)+" "+label+m.st.selected.Render(title)+m.st.muted.Render(until))
		} else {
			rows = append(rows, " "+m.st.marker(it.Item)+" "+label+m.st.text.Render(title)+m.st.muted.Render(until))
		}
	}
	lines = append(lines, window(rows, m.goneSel, m.popupPage()-len(lines))...)
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, m.st.box.Render(block(strings.Join(lines, "\n"), w, len(lines))))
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
		if run, ok := m.running[name]; ok {
			state = "syncing… " + elapsed(run.start, m.now)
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
			lines = append(lines, m.st.err.PaddingLeft(2).Width(w).Render(model.Clean(s.Err, false)))
		}
	}
	return strings.Join(lines, "\n")
}

// elapsed is how long something has been running, for the slow runs
// (an AI takes up to minutes): "14s".
func elapsed(start, now time.Time) string {
	return fmt.Sprintf("%ds", max(0, int(now.Sub(start).Seconds())))
}

// statusBar: the position, then only what needs a look: one "synced" age
// for the sources r refreshes, on-demand sources by name, and anything
// running or failed. Each source's full state is in ?. docket's version is at
// the end, left out when there is no room: the rest matters more.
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
		run, running := m.running[in.Name]
		switch {
		case running:
			parts = append(parts, m.st.soft.Render(label+" syncing… "+elapsed(run.start, m.now)))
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
	if n := len(m.acting); n > 0 {
		parts = append(parts, m.st.soft.Render(fmt.Sprintf("updating %d %s…", n, map[bool]string{true: "message", false: "messages"}[n == 1])))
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
	if p := m.opts.Profile; p != "" {
		line = " " + m.st.soft.Render("profile "+p) + m.st.muted.Render(" · ") + m.st.text.Render(pos)
	}
	if len(parts) > 0 {
		line += "   " + strings.Join(parts, m.st.muted.Render(" · "))
	}
	if failed {
		line += "  " + m.hint("?", "see why")
	}
	if v := m.opts.Version; v != "" && lipgloss.Width(line+v)+4 <= m.w {
		return spread(line, m.st.muted.Render(v)+" ", m.w)
	}
	return ansi.Truncate(line, m.w, "…")
}

// footer holds the keys of whatever has them now: the reply or search
// prompt, a popup, or the list. It is the only place keys are listed
// (besides ?), and a message replaces it until the next key; a notice only
// for flashFor.
func (m Model) footer() string {
	switch {
	case m.replying != nil && m.labeling:
		return " " + m.st.title.Render("Label ") + m.reply.View() + "  " + m.hint("enter", "add") + "  " + m.hint("esc", "cancel")
	case m.replying != nil:
		return " " + m.st.title.Render("Reply instructions ") + m.reply.View() + "  " + m.hint("enter", "save draft") + "  " + m.hint("esc", "cancel")
	case m.mode == modeFilter:
		return " " + m.st.title.Render("Search ") + m.filter.View() + "  " + m.hint("enter", "keep") + "  " + m.hint("esc", "clear")
	case m.flash != "":
		st := m.st.soft
		if m.flashErr {
			st = m.st.err
		}
		return ansi.Truncate(" "+st.Render(model.Clean(m.flash, false)), m.w, "…")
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
	case modeDismissed:
		hints = []string{m.hint("esc", "close"), m.hint("↑ ↓", "move"), m.hint("enter", "bring back")}
	case modeStandup:
		hints = m.standupHints()
	default:
		hints = m.mainHints()
	}
	// Whole hints only: the ones that don't fit are dropped from the end
	// (they are in order of use, and ? lists them all).
	line := ""
	for _, h := range hints {
		if lipgloss.Width(line+"  "+h) > m.w {
			break
		}
		line += "  " + h
	}
	return " " + strings.TrimPrefix(line, "  ")
}

// mainHints are the list's keys, most used first (the end is cut on narrow
// terminals; ? lists them all).
func (m Model) mainHints() []string {
	hints := []string{m.hint("?", "help")}
	if m.filter.Value() != "" { // early, so that a mail's many keys don't push it out
		hints = append(hints, m.hint("esc", "clear search"))
	}
	if m.tab == tabAgenda && !m.inMonth() { // early too: it is how to leave the day or week
		hints = append(hints, m.hint("← →", strings.ToLower(viewTitles[m.view])))
	}
	if m.inMonth() {
		hints = append(hints, m.hint("enter", "open day"), m.hint("← → ↑ ↓", "move"), m.hint("pgup pgdn", "month"))
	} else {
		done := "dismiss"
		it, ok := m.selected()
		if ok && it.Kind == model.KindMessage {
			done = "done"
		}
		hints = append(hints, m.hint("enter", "details"), m.hint("o", "browser"), m.hint("x", done), m.hint("z", "snooze"))
		if ok {
			hints = append(hints, m.pickHint(it))
		}
		if ok && it.Kind == model.KindMessage {
			hints = append(hints, m.messageHints(it)...)
		}
	}
	hints = append(hints, m.hint("/", "search"), m.hint("f", "filters"))
	return append(hints, m.hint("r", "refresh"), m.hint("S", "standup"), m.hint("s", "settings"))
}

// pickHint is the pick key and what it does to it.
func (m Model) pickHint(it model.Item) string {
	if _, ok := m.picks[it.ID]; ok {
		return m.hint("p", "unpick")
	}
	return m.hint("p", "pick")
}

// messageHints are the keys for what a message's source can do with it.
func (m Model) messageHints(it model.Item) []string {
	var hints []string
	if _, ok := sources.DrafterOf(m.sourceOf(it)); ok {
		hints = append(hints, m.hint("D", "draft reply"))
	}
	if _, ok := sources.MailActorOf(m.sourceOf(it)); ok {
		hints = append(hints, m.hint("I", "mark read"))
	}
	if _, ok := sources.LabelerOf(m.sourceOf(it)); ok {
		hints = append(hints, m.hint("L", "label"))
	}
	if _, ok := sources.DeleterOf(m.sourceOf(it)); ok {
		hints = append(hints, m.hint("#", "delete"))
	}
	return hints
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
