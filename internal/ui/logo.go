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

// mustPNG decodes an embedded PNG and cuts off its empty columns on the
// left, so the D lines up with the tabs under it. The top and bottom
// padding stay: the picture's height in rows counts on them.
func mustPNG(b []byte) image.Image {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err) // embedded at build time: only a broken file can fail
	}
	r := img.Bounds()
	for r.Min.X < r.Max.X && emptyColumn(img, r.Min.X) {
		r.Min.X++
	}
	return img.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(r)
}

// emptyColumn reports whether column x of img is fully transparent.
func emptyColumn(img image.Image, x int) bool {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
			return false
		}
	}
	return true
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
// shows, then the tabs, on the Agenda a blank row and its row of views,
// and the rule.
func (m Model) headerH() int {
	n := 2
	if m.tab == tabAgenda {
		n += 2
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
