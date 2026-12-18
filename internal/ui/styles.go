package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"docket/internal/model"
)

// palette holds docket's colours (light, dark). The terminal's own
// background stays as the ground; we never paint it.
type palette struct {
	fg, fgSoft, muted, line, selBg, accent color.Color
	// Source accents: one category accent per source.
	source map[string]color.Color
}

func newPalette(isDark bool) palette {
	ld := lipgloss.LightDark(isDark)
	c := lipgloss.Color
	return palette{
		fg:     ld(c("#18181b"), c("#fcfcfc")), // text
		fgSoft: ld(c("#343434"), c("#e4e4e7")), // secondary text
		muted:  ld(c("#5b5b5b"), c("#b0b0b0")), // hints, metadata
		line:   ld(c("#e4e4e7"), c("#343434")), // rules and borders
		selBg:  ld(c("#f3f3f3"), c("#1f1f21")), // selected row
		accent: c("#e93f40"),                   // active view, today, errors
		source: map[string]color.Color{
			model.SourceJira:   c("#4169e2"), // blue
			model.SourceGitHub: c("#8b5bd6"), // purple
			model.SourceMail:   c("#e49024"), // orange
		},
	}
}

type styles struct {
	t                                  palette
	text, soft, muted, title, selected lipgloss.Style
	err, active, inactive, box         lipgloss.Style
	today, key                         lipgloss.Style
}

func newStyles(isDark bool) styles {
	t := newPalette(isDark)
	s := lipgloss.NewStyle()
	return styles{
		t:        t,
		text:     s.Foreground(t.fg),
		soft:     s.Foreground(t.fgSoft),
		muted:    s.Foreground(t.muted),
		title:    s.Foreground(t.fg).Bold(true),
		selected: s.Background(t.selBg).Foreground(t.fg).Bold(true),
		err:      s.Foreground(t.accent).Bold(true),
		active:   s.Foreground(t.accent).Bold(true),
		inactive: s.Foreground(t.muted),
		today:    s.Foreground(t.accent).Bold(true),
		key:      s.Background(t.selBg).Foreground(t.fg).Bold(true).Padding(0, 1),
		box:      s.Border(lipgloss.RoundedBorder()).BorderForeground(t.line).Padding(1, 2),
	}
}

func (s styles) src(source string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(s.t.source[source])
}

// marker is the per-item glyph: a source-coloured dot, or ✦ for items
// inferred by Claude.
func (s styles) marker(it model.Item) string {
	if it.Inferred {
		return s.src(it.Source).Render("✦")
	}
	return s.src(it.Source).Render("●")
}
