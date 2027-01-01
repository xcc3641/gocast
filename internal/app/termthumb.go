package app

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
)

// The pictures of the positions in Settings: each a small screen with a
// small terminal where the position puts it, placed by the floating
// terminal's own maths (design.md 3.7). In points.
const (
	thumbW, thumbH = 62, 40
	thumbRadius    = 5
	thumbGap       = 2 // termGap, scaled down
	// The least the small terminal is.
	thumbMinW, thumbMinH = 12, 8
	// At Pointer draws the line typed on under the pointer, whatever the
	// real rule would do there: the pointer's tip at thumbTipX,
	// thumbTipY, on the line thumbLineY to thumbLineY+thumbLineH, inset
	// thumbLineInset in the terminal, whose bottom is at thumbTermBottom
	// and top no higher than thumbTermTop.
	thumbTipX, thumbTipY = 31, 24
	thumbTermBottom      = 29
	thumbTermTop         = 5
	thumbLineY           = 23
	thumbLineH           = 1.5
	thumbLineInset       = 3
)

// thumbWorkArea is the picture's work area: under its menu bar, over its
// Dock, with 1 to spare.
var thumbWorkArea = mygo.Rectangle{X: 0, Y: 3, Width: thumbW, Height: 32}

// thumbRect is where the picture of pos draws the small terminal, the
// floating terminal wPct% of the work area wide and hPct% high: placed by
// placeIn as the terminal is on the screen; at the pointer, its line
// typed on under the pointer's tip, as the terminal is with an agent's
// input box.
func thumbRect(pos string, wPct, hPct float64) mygo.Rectangle {
	wa := thumbWorkArea
	w := max(int(math.Round(float64(wa.Width)*wPct/100)), thumbMinW)
	h := max(int(math.Round(float64(wa.Height)*hPct/100)), thumbMinH)
	if pos != settings.PositionPointer {
		return placeIn(pos, wa, w, h, mygo.Point{}, 0, thumbGap).rect
	}
	x := clampInside(thumbTipX-w/2, wa.X, wa.Width, w, edgeGap(wa.Width, w, thumbGap))
	top := max(thumbTermBottom-h, thumbTermTop)
	return mygo.Rectangle{X: x, Y: top, Width: w, Height: thumbTermBottom - top}
}

func uiRect(r mygo.Rectangle) ui.Rect {
	return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.Width), H: float32(r.Height)}
}

// thumbColors are the pictures' colors, light or dark.
type thumbColors struct {
	screen, bars, term, line style.Color
}

func thumbColorsOf(dark bool) thumbColors {
	if dark {
		return thumbColors{screen: style.Hex("#515156"), bars: style.Hex("#6C6C72"), term: style.Hex("#C9C9CE"), line: style.Hex("#919195")}
	}
	return thumbColors{screen: style.Hex("#D3D3D8"), bars: style.Hex("#B9B9C0"), term: style.Hex("#FFFFFF"), line: style.Hex("#D0D0D4")}
}

// positionPicture is the picture of pos in tile, its radio button, for the
// sizes of Settings, its small terminal in the pose that p.play says as
// the window paints: a drawing only, hidden from assistive technology,
// which reads the radio button around it (copy.md 17). The pointer resting
// on the tile plays it (restOn).
func (p *prefsWindow) positionPicture(tile ui.Element, pos string) {
	c := ui.Current()
	tile.OnHover(func(in bool) {
		if in {
			p.restOn(pos)
		} else if p.restPos == pos {
			p.restOn("")
		}
	})
	pic := ui.Box().Style(style.Width(thumbW), style.Height(thumbH), style.NoShrink(true)).AccessHidden(true).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			now := pt.Now()
			term := uiRect(thumbRect(pos, p.termWidth.Peek(), p.termHeight.Peek()))
			drawThumb(pt, r, thumbColorsOf(c.Theme().Dark), term, pos == settings.PositionPointer, p.play.poseOf(pos, now))
			if p.play.pos == pos && p.play.playing(now) {
				pt.AnimationFrame()
			}
		})
	p.pictures = append(p.pictures, pic)
	// Painted again as what it draws changes: the terminal's size, the
	// theme.
	ui.Effect(func() {
		p.termWidth.Get()
		p.termHeight.Get()
		c.Theme()
		pic.Repaint()
	})
}

// drawThumb draws the picture at r: the screen, its menu bar and Dock, the
// small terminal at term, and with pointer the line typed on and the
// pointer over it; the terminal, with its line, moved and faded as pose
// says, within the screen, and the pointer faded.
func drawThumb(pt *ui.Painter, r ui.Rect, col thumbColors, term ui.Rect, pointer bool, pose thumbPose) {
	s := pt.Scale()
	snap := func(v float32) float32 { return float32(math.Round(float64(v*s))) / s } // to the display's pixels
	at := func(x, y, w, h float32) ui.Rect {
		x0, y0 := snap(r.X+x), snap(r.Y+y)
		return ui.Rect{X: x0, Y: y0, W: snap(r.X+x+w) - x0, H: snap(r.Y+y+h) - y0}
	}
	screen := at(0, 0, thumbW, thumbH)
	pt.Fill(screen, col.screen, thumbRadius)
	pt.Clip(screen, thumbRadius, func() { pt.Fill(at(0, 0, thumbW, 3), col.bars, 0) }) // the menu bar
	pt.Fill(at((thumbW-22)/2, thumbH-1-3, 22, 3), col.bars, 1.5)                       // the Dock
	if pose.term > 0 {
		pt.Clip(screen, thumbRadius, func() {
			box := at(term.X+pose.dx, term.Y+pose.dy, term.W, term.H)
			pt.Shadow(box, 3, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.18*pose.term))
			pt.Fill(box, col.term.Alpha(pose.term), 3)
			line := func(y, of float32) { // of is its part of the width
				if y+thumbLineH <= term.Y+term.H-2 {
					pt.Fill(at(term.X+pose.dx+thumbLineInset, y+pose.dy, (term.W-2*thumbLineInset)*of, thumbLineH), col.line.Alpha(pose.term), thumbLineH/2)
				}
			}
			switch {
			case !pointer:
				line(term.Y+3, 0.7)
				line(term.Y+6.5, 0.45)
			case thumbLineY-term.Y >= 3+3.5: // and one over the line typed on
				line(term.Y+3, 0.45)
				fallthrough
			default:
				line(thumbLineY, 1)
			}
		})
	}
	if !pointer || pose.pointer <= 0 {
		return
	}
	// An arrow 6 wide and 9 high, its tip at thumbTip: black, with a
	// white line of 1 around it, half of a 2 wide stroke under it.
	x, y := snap(r.X+thumbTipX), snap(r.Y+thumbTipY)
	arrow := new(ui.Path).MoveTo(x, y).LineTo(x, y+8).LineTo(x+1.9, y+6.2).LineTo(x+3.1, y+9).
		LineTo(x+4.4, y+8.4).LineTo(x+3.2, y+5.7).LineTo(x+6, y+5.7).Close()
	arrow.Join(ui.MiterJoin)
	pt.StrokePath(arrow, 2, style.RGB(255, 255, 255).Alpha(pose.pointer))
	pt.FillPath(arrow, style.RGB(0, 0, 0).Alpha(pose.pointer))
}
