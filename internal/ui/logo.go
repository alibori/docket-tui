package ui

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"strings"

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
	bigLogoFrom = 26 // terminal height from which the logo gets a row of its own
)

// sharpImages reports whether the terminal draws real pictures. With only
// half-blocks the wordmark would be a smudge, so text is used instead.
func (m Model) sharpImages() bool {
	return m.imgProto != tea.ImageProtocolAuto && m.imgProto != tea.ImageProtocolHalfBlocks
}

// pictureLogo reports whether the header shows the wordmark as a picture.
func (m Model) pictureLogo() bool { return m.sharpImages() && m.h >= bigLogoFrom }

// logoBlock is the header's top: blank rows the picture is drawn over, or
// the text wordmark (with a free row under it when there is room).
func (m Model) logoBlock() string {
	if m.pictureLogo() {
		return strings.Repeat("\n", logoRows-1)
	}
	text := " " + m.st.active.Render("D") + m.st.title.Render("ocket") + m.st.active.Render("•")
	if m.h >= bigLogoFrom {
		text += "\n"
	}
	return text
}

// headerH is how many rows the header takes (logo, tabs, sub row, rule).
func (m Model) headerH() int { return strings.Count(m.logoBlock(), "\n") + 1 + 3 }

// logoImage places the wordmark picture, or nothing when text is used or a
// popup covers the header.
func (m Model) logoImage() []tea.Image {
	if !m.pictureLogo() || m.settings != nil || m.showHelp || m.showDetail || m.picking || m.w < minW {
		return nil
	}
	img := logoDark
	if !m.dark {
		img = logoLight
	}
	return []tea.Image{{Image: img, X: 1, Y: 0, Height: logoRows}}
}
