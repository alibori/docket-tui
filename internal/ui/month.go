package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/model"
)

func (m Model) monthView(w, h int) string {
	const gap = 1
	colW := max(6, (w-1-7*gap)/7) // 1 left pad, a gap after every cell
	first := model.StartOfMonth(m.cursor)
	gridStart := model.StartOfWeek(first)
	weeks := 0
	for d := gridStart; d.Before(first.AddDate(0, 1, 0)); d = d.AddDate(0, 0, 7) {
		weeks++
	}
	// 1 row (the day number alone) on short terminals, so every week fits:
	// 6 weeks + the header need 8 rows, which the 60×15 minimum leaves.
	cellH := max(1, min(4, (h-2)/weeks))

	byDay := map[string][]model.Item{}
	for _, it := range m.visible() {
		if it.Due != nil {
			k := it.Due.In(m.cursor.Location()).Format("2006-01-02")
			byDay[k] = append(byDay[k], it)
		}
	}

	cell := lipgloss.NewStyle().Width(colW).Height(cellH).MarginRight(gap)
	var head []string
	for _, d := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		head = append(head, cell.Height(1).Render(m.st.muted.Render(d)))
	}
	rows := []string{"", lipgloss.JoinHorizontal(lipgloss.Top, head...)}

	for wk := range weeks {
		var cells []string
		for i := range 7 {
			day := gridStart.AddDate(0, 0, wk*7+i)
			num := fmt.Sprintf("%2d", day.Day())
			switch {
			case model.SameDay(day, m.cursor):
				num = m.st.bar.Render("▌") + m.st.selected.Render(fit(num, colW-1))
			case model.SameDay(day, m.now):
				num = m.st.today.Render(" " + num)
			case day.Month() != first.Month():
				num = m.st.muted.Faint(true).Render(" " + num)
			default:
				num = m.st.text.Render(" " + num)
			}
			lines := append([]string{num}, m.dayCell(byDay[day.Format("2006-01-02")], colW, cellH-1)...)
			cells = append(cells, cell.Render(strings.Join(lines, "\n")))
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
	}
	return strings.Join(rows, "\n")
}

// dayCell is what a month cell shows under the day's number, in rows
// lines of w cells: the titles due that day, most important first, or as
// many as fit and how many more.
func (m Model) dayCell(items []model.Item, w, rows int) []string {
	sortItems(items)
	line := func(it model.Item) string { return m.st.marker(it) + m.st.soft.Render(fit(it.Title, w-1)) }
	switch n := len(items); {
	case rows <= 0:
		return nil
	case n <= rows:
		var out []string
		for _, it := range items {
			out = append(out, line(it))
		}
		return out
	case rows == 1:
		return []string{m.st.muted.Render(fmt.Sprintf(" %d due", n))}
	default:
		var out []string
		for _, it := range items[:rows-1] {
			out = append(out, line(it))
		}
		return append(out, m.st.muted.Render(fmt.Sprintf(" +%d more", n-rows+1)))
	}
}
