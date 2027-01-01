package app

// The notes window's close button (design.md 11.3): the red one of the
// system's three, drawn here as the window has no title bar. The window
// stays as the user goes elsewhere, and the pointer needs a way to put it
// away.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

const (
	noteCloseLeft  = 10  // to what takes the click, noteButtonSize wide
	noteCloseDot   = 12  // the circle's width
	noteCloseCross = 6   // the ×'s
	noteCloseLine  = 1.2 // and its lines'
)

// The button's colors, the same in both appearances but for the gray it is
// in while another window has the keyboard.
var (
	closeRed        = s.Hex("#FF5F57")
	closeRim        = s.RGBA(0, 0, 0, 0.16)
	closeDown       = s.RGBA(0, 0, 0, 0.18)
	closeCross      = s.RGBA(77, 0, 0, 0.75)
	closeGray       = s.Hex("#CFCFD4")
	closeGrayOnDark = s.Hex("#55555A")
)

// closeLook is how the button is drawn: in red, with its × and pressed.
type closeLook struct{ red, cross, down bool }

// closeLookOf is the look with the window active or not, the pointer over
// the button or not, and the button down or not.
func closeLookOf(active, over, down bool) closeLook {
	return closeLook{red: active || over || down, cross: over || down, down: down}
}

// closeDot draws the button, which does what ⌘W does.
func (n *notesWindow) closeDot() {
	c := ui.Current()
	active, over, down := c.WindowActive(), ui.NewSignal(false), ui.NewSignal(false)
	ui.Box().Style(s.Position(s.Absolute), s.Left(noteCloseLeft), s.Top((notesBarHeight-noteButtonSize)/2), s.Width(noteButtonSize), s.Height(noteButtonSize),
		s.Align(s.Center), s.Justify(s.Center)).
		Role(ui.RoleButton).Label(locales.NotesFindClose).OnHover(over.Set).OnPress(down.Set).
		OnClick(func() {
			over.Set(false) // hidden, it hears of no pointer leaving it
			n.command(ui.KeyW, ui.Cmd)
		}).
		Children(func() {
			look := func() closeLook { return closeLookOf(active.Get(), over.Get(), down.Get()) }
			ui.Box().Style(s.Width(noteCloseDot), s.Height(noteCloseDot), s.Radius(noteCloseDot/2), s.BorderWidth(0.5),
				s.Background(func() s.Color {
					switch {
					case look().red:
						return closeRed
					case c.Theme().Dark:
						return closeGrayOnDark
					}
					return closeGray
				}),
				s.BorderColor(func() s.Color {
					if look().red {
						return closeRim
					}
					return s.Transparent
				})).Children(func() {
				// As the button is pressed, and the ×.
				ui.Box().Style(s.Width(noteCloseDot), s.Height(noteCloseDot), s.Radius(noteCloseDot/2), s.Margin(-0.5), s.Align(s.Center), s.Justify(s.Center),
					s.Background(func() s.Color {
						if look().down {
							return closeDown
						}
						return s.Transparent
					})).Children(func() {
					ui.Box().Style(s.Width(noteCloseCross), s.Height(noteCloseCross), s.Opacity(func() float32 {
						if look().cross {
							return 1
						}
						return 0
					})).Draw(func(p *ui.Painter, r ui.Rect) {
						const in = noteCloseLine / 2
						cross := new(ui.Path).MoveTo(r.X+in, r.Y+in).LineTo(r.X+r.W-in, r.Y+r.H-in).MoveTo(r.X+r.W-in, r.Y+in).LineTo(r.X+in, r.Y+r.H-in)
						p.StrokePath(cross, noteCloseLine, closeCross)
					})
				})
			})
		})
}
