package ui

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"

	tea "charm.land/bubbletea/v2"
)

// The wordmark from docs/logo.svg, exported at 180 px high for light and
// dark backgrounds (transparent around the letters).
var (
	//go:embed assets/logo-light.png
	logoLightPNG []byte
	//go:embed assets/logo-dark.png
	logoDarkPNG []byte

	logoLight = mustPNG(logoLightPNG)
	logoDark  = mustPNG(logoDarkPNG)
)

func mustPNG(b []byte) image.Image {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err) // embedded at build time: only a broken file can fail
	}
	return img
}

const (
	logoRows    = 3  // the picture's height; it includes the logo's own bottom padding
	bigLogoFrom = 26 // terminal height from which the picture logo gets rows of its own
)

// sharpImages reports whether the terminal draws real pictures. With only
// half-blocks the wordmark would be a smudge, so text is used instead.
func (m Model) sharpImages() bool {
	return m.imgProto != tea.ImageProtocolAuto && m.imgProto != tea.ImageProtocolHalfBlocks
}

// pictureLogo reports whether the header shows the wordmark as a picture,
// on rows of its own; otherwise the text wordmark starts the tab row.
func (m Model) pictureLogo() bool { return m.sharpImages() && m.h >= bigLogoFrom }

// wordmark is the logo in text: "Docket•" with a red D and dot.
func (m Model) wordmark() string {
	return m.st.active.Render("D") + m.st.title.Render("ocket") + m.st.active.Render("•")
}

// headerH is how many rows the header takes: the picture's rows, if it
// shows, then the tabs, the Agenda's row of views and the rule.
func (m Model) headerH() int {
	n := 2
	if m.tab == tabAgenda {
		n++
	}
	if m.pictureLogo() {
		n += logoRows
	}
	return n
}

// logoImage places the wordmark picture, or nothing when text is used or a
// popup covers the header.
func (m Model) logoImage() []tea.Image {
	if !m.pictureLogo() || (m.mode != modeMain && m.mode != modeFilter) || m.w < minW {
		return nil
	}
	img := logoDark
	if !m.dark {
		img = logoLight
	}
	return []tea.Image{{Image: img, X: 1, Y: 0, Height: logoRows}}
}
