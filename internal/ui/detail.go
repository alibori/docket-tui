package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"docket/internal/model"
	"docket/internal/sources"
)

// jiraPriorities names the 1..5 Jira priorities; other sources' numbers are
// only used for sorting, so they are not shown.
var jiraPriorities = []string{"", "Lowest", "Low", "Medium", "High", "Highest"}

// detailLines describes an item in w columns; used by the right panel and
// the detail popup. Empty fields are left out.
func (m Model) detailLines(it model.Item, w int) []string {
	var fields []string
	field := func(k, v string) {
		if v != "" {
			fields = append(fields, m.st.muted.Render(fit(k, 10))+m.st.text.Render(ansiFit(v, w-10)))
		}
	}
	wrap := func(st lipgloss.Style, s string) []string {
		return strings.Split(st.Width(w).Render(s), "\n")
	}

	field("Status", it.Status)
	if it.Due != nil {
		due := it.Due.Format("Mon 2 Jan 2006")
		if model.BucketOf(it, m.now) == model.Overdue {
			fields = append(fields, m.st.muted.Render(fit("Due", 10))+m.st.err.Render(due+" · overdue"))
		} else {
			field("Due", due)
		}
	}
	if it.Source == model.SourceJira && it.Priority > 0 && it.Priority < len(jiraPriorities) {
		field("Priority", jiraPriorities[it.Priority])
	}
	if it.Source == model.SourceMail {
		field("Received", ago(it.UpdatedAt, m.now))
	} else if !it.UpdatedAt.IsZero() {
		field("Updated", ago(it.UpdatedAt, m.now))
	}
	field("Link", it.URL)

	lines := []string{m.st.marker(it) + " " + m.st.src(it.Source).Render(sourceLabels[it.Source]) + m.st.muted.Render(" · "+kindLabels[it.Kind]), ""}
	lines = append(lines, wrap(m.st.title, it.Title)...)
	lines = append(lines, "")
	lines = append(lines, fields...)
	if it.Detail != "" { // e.g. who sent the email and what it asks
		lines = append(lines, "")
		for _, para := range strings.Split(it.Detail, "\n") {
			lines = append(lines, wrap(m.st.soft, para)...)
		}
	}
	lines = append(lines, m.draftLines(it, w)...)
	if it.Inferred {
		lines = append(lines, "")
		lines = append(lines, wrap(m.st.muted.Italic(true), "✦ Read by Claude from your mail. Check the original email before acting on it.")...)
	}
	return lines
}

// draftLines shows the reply Claude drafted for it, if any.
func (m Model) draftLines(it model.Item, w int) []string {
	d, ok := m.drafts[it.ID]
	if !ok {
		if m.drafting[it.ID] {
			return []string{"", m.st.muted.Render("Claude is drafting a reply…")}
		}
		return nil
	}
	lines := []string{"", m.st.title.Render("Your draft") + m.st.muted.Render(" · saved in Gmail, not sent")}
	if d.To != "" {
		lines = append(lines, m.st.muted.Render(fit("To", 10))+m.st.text.Render(ansiFit(d.To, w-10)))
	}
	for _, para := range strings.Split(d.Body, "\n") {
		lines = append(lines, strings.Split(m.st.soft.Width(w).Render(para), "\n")...)
	}
	return lines
}

// mailContent is the email thread as Gmail returned it, oldest first. Like
// Gmail, read older messages fold to one line ("Sender · date  text…");
// the latest and unread ones stay open, and e opens them all.
func (m Model) mailContent(it model.Item, d sources.Details, w int) []string {
	wrap := func(st lipgloss.Style, s string) []string { return strings.Split(st.Width(w).Render(s), "\n") }
	subject := it.Title
	for _, f := range d.Fields {
		if f[0] == "Subject" {
			subject = f[1]
		}
	}
	lines := []string{m.st.marker(it) + " " + m.st.src(it.Source).Render("Mail") + m.st.muted.Render(" · "+kindLabels[it.Kind]), ""}
	lines = append(lines, wrap(m.st.title, subject)...)
	if n := len(d.Comments); n > 1 {
		lines = append(lines, m.st.muted.Render(fmt.Sprintf("%d messages", n)))
	}
	if d.Body != "" { // a thread docket couldn't take apart: shown as it came
		lines = append(lines, "")
		for _, para := range strings.Split(d.Body, "\n") {
			lines = append(lines, wrap(m.st.soft, para)...)
		}
	}
	rule := m.st.muted.Render(strings.Repeat("─", w))
	folded := false // the previous message was folded: no rule between folded ones
	for i, c := range d.Comments {
		fold := !m.expanded && !c.Unread && i < len(d.Comments)-1
		who := c.Author
		if name := strings.TrimSpace(strings.Split(who, "<")[0]); fold && name != "" {
			who = name // a folded row only needs the name
		}
		head := m.st.text.Bold(true).Render(who)
		if !c.When.IsZero() {
			head += m.st.muted.Render(" · " + c.When.Local().Format("Mon 2 Jan 15:04"))
		}
		if c.Unread {
			head += m.st.src(model.SourceMail).Render(" · unread")
		}
		if fold {
			if !folded {
				lines = append(lines, "", rule)
			}
			lines = append(lines, head+m.st.muted.Render(ansiFit("  "+firstText(c.Text), w-lipgloss.Width(head))))
			folded = true
			continue
		}
		lines = append(lines, "", rule, head)
		for _, para := range strings.Split(c.Text, "\n") {
			lines = append(lines, wrap(m.st.soft, para)...)
		}
		folded = false
	}
	return append(lines, m.draftLines(it, w)...)
}

// firstText is a message's first line of real text, past the "To:" line.
func firstText(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "To: ") {
			return l
		}
	}
	return ""
}

// detailContent is everything the popup can show for the selected item:
// the basics plus, for sources that have it, the fetched full view.
func (m Model) detailContent(w int) []string {
	it, ok := m.selected()
	if !ok {
		return nil
	}
	e, fetched := m.details[it.ID]
	switch {
	case !fetched:
		return m.detailLines(it, w)
	case e.loading && it.Source == model.SourceMail:
		return append(m.detailLines(it, w), "", m.st.muted.Render("Claude is fetching the email from Gmail (10–60 s)…"))
	case e.loading:
		return append(m.detailLines(it, w), "", m.st.muted.Render("Loading description and comments…"))
	case e.err != nil && it.Source == model.SourceMail:
		return append(m.detailLines(it, w), "", m.st.err.Width(w).Render("Couldn't load the email: "+e.err.Error()))
	case e.err != nil:
		return append(m.detailLines(it, w), "", m.st.err.Width(w).Render("Couldn't load the description and comments: "+e.err.Error()))
	case it.Source == model.SourceMail:
		return m.mailContent(it, e.d, w)
	}

	// Full view: what you came to read first, reference fields last.
	wrap := func(st lipgloss.Style, s string) []string { return strings.Split(st.Width(w).Render(s), "\n") }
	lines := []string{m.st.marker(it) + " " + m.st.src(it.Source).Render(sourceLabels[it.Source]) + m.st.muted.Render(" · "+kindLabels[it.Kind]), ""}
	lines = append(lines, wrap(m.st.title, it.Title)...)
	var facts []string
	if it.Status != "" {
		facts = append(facts, m.st.text.Render(it.Status))
	}
	if it.Due != nil {
		if model.BucketOf(it, m.now) == model.Overdue {
			facts = append(facts, m.st.err.Render("due "+it.Due.Format("Mon 2 Jan")+", overdue"))
		} else {
			facts = append(facts, m.st.text.Render("due "+it.Due.Format("Mon 2 Jan")))
		}
	}
	if it.Priority > 0 && it.Priority < len(jiraPriorities) {
		facts = append(facts, m.st.text.Render(jiraPriorities[it.Priority]+" priority"))
	}
	if len(facts) > 0 {
		lines = append(lines, strings.Join(facts, m.st.muted.Render(" · ")))
	}
	lines = append(lines, "", m.st.title.Render("Description"))
	if e.d.Body == "" {
		lines = append(lines, m.st.muted.Render("No description."))
	}
	for _, para := range strings.Split(e.d.Body, "\n") {
		lines = append(lines, wrap(m.st.soft, para)...)
	}
	head := "Comments"
	if e.d.Total > len(e.d.Comments) {
		head = fmt.Sprintf("Comments · last %d of %d", len(e.d.Comments), e.d.Total)
	}
	lines = append(lines, "", m.st.title.Render(head))
	if len(e.d.Comments) == 0 {
		lines = append(lines, m.st.muted.Render("No comments."))
	}
	for _, c := range e.d.Comments {
		lines = append(lines, "", m.st.text.Render(c.Author)+m.st.muted.Render(" · "+ago(c.When, m.now)))
		for _, para := range strings.Split(c.Text, "\n") {
			lines = append(lines, wrap(m.st.soft.PaddingLeft(2), para)...)
		}
	}
	lines = append(lines, "", m.st.title.Render("Details"))
	fields := slices.Concat(e.d.Fields, [][2]string{{"Updated", ago(it.UpdatedAt, m.now)}, {"Link", it.URL}})
	for _, f := range fields {
		if f[1] != "" {
			lines = append(lines, m.st.muted.Render(fit(f[0], 10))+m.st.text.Render(ansiFit(f[1], w-10)))
		}
	}
	return lines
}

// Popup geometry: content width, and how many content lines fit.
func (m Model) detailWidth() int { return min(m.w-10, 100) }
func (m Model) detailPage() int  { return max(3, m.h-2-8) } // body minus border, padding, hint line

func (m Model) maxScroll() int {
	return max(0, len(m.detailContent(m.detailWidth()))-m.detailPage())
}

func (m Model) detailView(h int) string {
	it, ok := m.selected()
	if !ok {
		return ""
	}
	w, page := m.detailWidth(), m.detailPage()
	lines := m.detailContent(w)
	top := min(m.scroll, max(0, len(lines)-page))
	shown := lines[top:min(len(lines), top+page)]

	hints := m.hint("o", "open in browser") + "  " + m.hint("x", "dismiss") + "  " + m.hint("esc", "close")
	if it.Source == model.SourceMail {
		hints = m.hint("o", "open in browser") + "  " + m.hint("D", "draft reply") + "  " + m.hint("I", "mark read") + "  " + m.hint("x", "done") + "  " + m.hint("esc", "close")
		if e := m.details[it.ID]; len(e.d.Comments) > 1 && !e.loading {
			hints += "  " + m.hint("e", map[bool]string{false: "expand all", true: "fold"}[m.expanded])
		}
	}
	if len(lines) > page {
		hints += "  " + m.hint("↑ ↓", fmt.Sprintf("scroll · %d%%", 100*(top+len(shown))/len(lines)))
	}
	box := m.st.box.Render(block(strings.Join(shown, "\n"), w, len(shown)) + "\n\n" + hints)
	return lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, box)
}

// ansiFit truncates s to w cells without padding.
func ansiFit(s string, w int) string { return strings.TrimRight(fit(s, w), " ") }
