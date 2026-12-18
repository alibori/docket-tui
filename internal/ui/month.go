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
	cellH := max(2, min(4, (h-2)/weeks))

	// Count visible items per day and source.
	counts := map[string]map[string]int{}
	for _, it := range m.visible() {
		if it.Due == nil {
			continue
		}
		k := it.Due.In(m.cursor.Location()).Format("2006-01-02")
		if counts[k] == nil {
			counts[k] = map[string]int{}
		}
		counts[k][it.Source]++
	}

	cell := lipgloss.NewStyle().Width(colW).Height(cellH).MarginRight(gap)
	var head []string
	for _, d := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		head = append(head, cell.Height(1).Render(m.st.muted.Render(d)))
	}
	rows := []string{"", lipgloss.JoinHorizontal(lipgloss.Top, head...)}

	for w := range weeks {
		var cells []string
		for i := range 7 {
			day := gridStart.AddDate(0, 0, w*7+i)
			num := fmt.Sprintf("%2d", day.Day())
			switch {
			case model.SameDay(day, m.cursor):
				num = m.st.active.Render("▌") + m.st.selected.Render(fit(num, colW-1))
			case model.SameDay(day, m.now):
				num = m.st.today.Render(" " + num)
			case day.Month() != first.Month():
				num = m.st.muted.Faint(true).Render(" " + num)
			default:
				num = m.st.text.Render(" " + num)
			}
			var badges []string
			for _, in := range m.srcs {
				if n := counts[day.Format("2006-01-02")][in.Name]; n > 0 {
					badges = append(badges, m.st.src(in.Name).Render(fmt.Sprintf("●%d", n)))
				}
			}
			cells = append(cells, cell.Render(num+"\n "+strings.Join(badges, " ")))
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
	}
	return strings.Join(rows, "\n")
}
