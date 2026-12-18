package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/alibori/docket-tui/internal/config"
	"github.com/alibori/docket-tui/internal/model"
)

// palette holds docket's colours: the built-in theme (light, dark) with a
// user theme's colours, used in both, over it. The terminal's own
// background stays as the ground; we never paint it.
type palette struct {
	fg, fgSoft, muted, line, selBg, accent, errC color.Color
	// Source colours, given to the configured sources in order.
	sources []color.Color
}

func newPalette(isDark bool, th config.Theme) palette {
	ld := lipgloss.LightDark(isDark)
	c := lipgloss.Color
	p := palette{
		fg:     ld(c("#18181b"), c("#fcfcfc")), // text
		fgSoft: ld(c("#343434"), c("#e4e4e7")), // secondary text
		muted:  ld(c("#5b5b5b"), c("#b0b0b0")), // hints, metadata
		line:   ld(c("#e4e4e7"), c("#343434")), // rules and borders
		selBg:  ld(c("#f3f3f3"), c("#1f1f21")), // selected row
		accent: c("#e93f40"),                   // active view, today
		errC:   c("#e93f40"),                   // errors, overdue dates
		sources: []color.Color{
			c("#4169e2"),                   // blue
			c("#8b5bd6"),                   // purple
			c("#e49024"),                   // orange
			ld(c("#1f8a4c"), c("#3fbf74")), // green
			ld(c("#0e7c86"), c("#2fb5c0")), // teal
			ld(c("#c2337a"), c("#e86aa6")), // pink
		},
	}
	for dst, v := range map[*color.Color]string{&p.fg: th.Text, &p.fgSoft: th.Soft, &p.muted: th.Muted,
		&p.line: th.Line, &p.selBg: th.Selected, &p.accent: th.Accent, &p.errC: th.Error} {
		if v != "" {
			*dst = c(v)
		}
	}
	if len(th.Sources) > 0 {
		p.sources = nil
		for _, v := range th.Sources {
			p.sources = append(p.sources, c(v))
		}
	}
	return p
}

type styles struct {
	t                                  palette
	srcColor                           map[string]color.Color // by source name
	text, soft, muted, title, selected lipgloss.Style
	err, active, box, today, key       lipgloss.Style
	bar                                lipgloss.Style // the selection bar ▌: text colour, so red stays for alarms
}

// newStyles builds the styles; names are the configured sources, in order,
// which get the source colours in turn.
func newStyles(isDark bool, th config.Theme, names []string) styles {
	t := newPalette(isDark, th)
	s := lipgloss.NewStyle()
	src := map[string]color.Color{}
	for i, n := range names {
		src[n] = t.sources[i%len(t.sources)]
	}
	return styles{
		t:        t,
		srcColor: src,
		text:     s.Foreground(t.fg),
		soft:     s.Foreground(t.fgSoft),
		muted:    s.Foreground(t.muted),
		title:    s.Foreground(t.fg).Bold(true),
		selected: s.Background(t.selBg).Foreground(t.fg).Bold(true),
		err:      s.Foreground(t.errC).Bold(true),
		active:   s.Foreground(t.accent).Bold(true),
		bar:      s.Foreground(t.fg).Bold(true),
		today:    s.Foreground(t.accent).Bold(true),
		key:      s.Background(t.selBg).Foreground(t.fg).Bold(true).Padding(0, 1),
		box:      s.Border(lipgloss.RoundedBorder()).BorderForeground(t.line).Padding(1, 2),
	}
}

func (s styles) src(source string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(s.srcColor[source])
}

// marker is the per-item glyph: a source-coloured dot, or ✦ for items
// inferred by Claude.
func (s styles) marker(it model.Item) string {
	if it.Inferred {
		return s.src(it.Source).Render("✦")
	}
	return s.src(it.Source).Render("●")
}
