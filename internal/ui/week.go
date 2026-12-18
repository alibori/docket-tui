package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/model"
)

// weekColumns returns the visible items due on each day, Monday first.
func (m Model) weekColumns() [7][]model.Item {
	vis := m.visible()
	start := model.StartOfWeek(m.cursor)
	var cols [7][]model.Item
	for i := range cols {
		cols[i] = m.dueOn(vis, start.AddDate(0, 0, i))
	}
	return cols
}

func (m Model) weekView(w, h int) string {
	const gap = 1
	colW := max(8, (w-1-7*gap)/7) // 1 left pad, a gap after every column
	start := model.StartOfWeek(m.cursor)
	cardsFit := max(1, (h-4)/2) // blank + header + rule + "+N more", 2 lines per card
	empty := true

	cols := m.weekColumns()
	rendered := make([]string, 7)
	idx := 0
	for i, items := range cols {
		day := start.AddDate(0, 0, i)
		head := m.st.title
		if model.SameDay(day, m.now) {
			head = m.st.today
		}
		lines := []string{
			head.Render(fit(day.Format("Mon 2"), colW)),
			lipgloss.NewStyle().Foreground(m.st.t.line).Render(strings.Repeat("─", colW)),
		}

		// Scroll the column so a selected card in it stays visible.
		first, selInCol := 0, m.sel-idx
		if len(items) > cardsFit && selInCol >= 0 && selInCol < len(items) {
			first = max(0, min(selInCol-cardsFit/2, len(items)-cardsFit))
		}
		for j := first; j < len(items) && j < first+cardsFit; j++ {
			lines = append(lines, m.card(items[j], colW, idx+j == m.sel)...)
		}
		if hidden := len(items) - min(len(items), cardsFit); hidden > 0 {
			lines = append(lines, m.st.muted.Render(fmt.Sprintf("+%d more", hidden)))
		}
		idx += len(items)
		empty = empty && len(items) == 0
		rendered[i] = lipgloss.NewStyle().Width(colW).MarginRight(gap).Render(strings.Join(lines, "\n"))
	}
	out := "\n" + lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
	if empty {
		out += "\n" + m.st.soft.Render("Nothing due this week. Items without a due date are in the Day view.")
	}
	return out
}

// card is the title over two lines; the status is in the detail panel.
func (m Model) card(it model.Item, w int, sel bool) []string {
	tw := w - 3 // bar, marker, space
	l1, l2 := it.Title, ""
	if wrapped := strings.Split(lipgloss.NewStyle().Width(tw).Render(it.Title), "\n"); len(wrapped) > 1 {
		for i := range wrapped {
			wrapped[i] = strings.TrimSpace(wrapped[i]) // Width pads lines
		}
		l1, l2 = wrapped[0], strings.Join(wrapped[1:], " ")
	}
	if sel {
		return []string{
			m.st.active.Render("▌") + m.st.marker(it) + m.st.selected.Render(fit(" "+l1, w-2)),
			m.st.active.Render("▌") + m.st.selected.Render(fit("  "+l2, w-1)),
		}
	}
	title := m.st.text
	if it.Inferred {
		title = m.st.muted.Italic(true)
	}
	return []string{
		" " + m.st.marker(it) + title.Render(fit(" "+l1, w-2)),
		title.Render(fit("   "+l2, w)),
	}
}
