package app

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// herdrLogoSVG is herdr's logo as its project has it (herdrdev/herdr,
// assets/logo.svg, Apache-2.0; THIRD_PARTY_NOTICES): its light gray
// square with the sheep, used only to mark herdr where Gocast names it
// (design.md 4.4).
//
//go:embed herdrlogo/logo.svg
var herdrLogoSVG []byte

var herdrLogo = ui.MustParseSVG(herdrLogoSVG)

// herdrMarkOutline is the inner outline of herdr's mark in the Settings
// drop-down, which its light gray needs on a white menu (design.md 4.4).
var herdrMarkOutline = s.RGBA(0, 0, 0, 0.12)

// herdrMark shows herdr's logo in its own colors, whatever the row's or
// the theme's, a square side DIPs wide with its corners rounded by
// radius, centered in a frame DIPs wide, as an app's icon shows in its
// frame; outlined within its edge, 0.5 DIP, with outline. Assistive
// technology does not see it: the text beside it names herdr.
func herdrMark(frame, side, radius float32, outline bool) {
	ui.Box().Style(s.Width(frame), s.Height(frame), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).Children(func() {
		sq := ui.Box().Style(s.Width(side), s.Height(side), s.Radius(radius), s.Overflow(s.Clip))
		if outline {
			sq.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Border(r, herdrMarkOutline, 0.5, radius) })
		}
		sq.Children(func() {
			ui.Image(herdrLogo).Style(s.Width(side), s.Height(side))
		})
	})
}
