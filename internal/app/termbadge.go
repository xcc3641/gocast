package app

// termbadge.go is the 「Rex」 badge (design.md 4.4, copy.md 21.4): over
// a tab whose terminals run in Rex, a small capsule at the bottom right
// of the terminal area says so. It takes no pointer, and makes way for
// the text under it, and for the pointer near it.

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/rex"
	"gocast/locales"
)

// The badge's measures (design.md 4.4), in DIPs: its height, its padding
// across, from its outer edge, its outline, its text's size; Rex's icon's
// size, the padding left of it and the gap to the text; how near the
// pointer comes before it fades; its opacity at rest, and how long it
// fades.
const (
	badgeH, badgePadX, badgeStroke, badgeTextSize = 18, 7, 1, 11
	badgeIcon, badgeIconPad, badgeIconGap         = 14, 3, 3
	badgeNear                                     = 8
	badgeOpacity                                  = 0.7
	badgeFade                                     = 150 * time.Millisecond
	// badgeText is not translated (copy.md 21.4).
	badgeText = "Rex"
)

// rexBadgeShown reports whether the tab t shows the badge: one of Rex's,
// unless the hint card is in its corner, or the tab says Rex can't be
// reached (covered) in place of its terminals.
func (p *termPanel) rexBadgeShown(t *tab, hints, covered bool) bool {
	return p.isRexTab(t) && !hints && !covered
}

// rexBadgeWidth is the badge's width: its text's and its padding, and,
// with icon, Rex's icon's and the gap after it in place of the padding
// left.
func rexBadgeWidth(icon bool) float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	w, _ := c.MeasureText(0, ui.Span{Text: badgeText, Style: style.Of(style.FontSize(badgeTextSize), style.FontWeight(500))})
	w = float32(math.Ceil(float64(w))) + 2*badgePadX
	if icon {
		w += badgeIconPad + badgeIcon + badgeIconGap - badgePadX
	}
	return w
}

// rexBadgeIcon is Rex's app icon for the badge, as the system has it for
// the Rex installed, found by its bundle ID: Gocast has no image of Rex's
// own. Nil while it can't be had (Rex removed, the system not ready),
// which is asked for again as the panel shows, or a while later
// (iconCache); the badge then shows its text alone.
func (p *termPanel) rexBadgeIcon() *ui.Bitmap {
	if p.icons == nil {
		p.icons = newIconCache()
	}
	return p.icons.get("rex-badge", "", func() *ui.Bitmap {
		path := sysAppPath(rex.BundleID)
		if path == "" {
			return nil
		}
		return decodeIcon(path, badgeIcon)
	})
}

// tabLabel is what assistive technology calls the tab t, titled title:
// its title, and, for a tab of Rex's, that it runs there, which the
// badge does not say itself (copy.md 21.4).
func (p *termPanel) tabLabel(t *tab, title string) string {
	if p.isRexTab(t) {
		return locales.TermTabInRex(title)
	}
	return title
}

// rexBadge is the badge over the tab t, w wide, at the bottom right of the
// terminal area, termInset from its edges, as the hint card; Rex's icon
// before its text, in its colors, when there is one. Not read by
// assistive technology, it takes no pointer, a click going through to the
// terminal under it. It fades away as its bottom right pane shows text
// or the cursor under it, or the pointer comes within badgeNear of it,
// and back as they go; it comes and goes with its tab, without fading.
func (p *termPanel) rexBadge(k tokens, t *tab, w float32, icon *ui.Bitmap) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("rex-badge-" + strconv.Itoa(t.key))
	// Round the badge, badgeNear wider each side: where the pointer fades it.
	near := ui.Box().Style(style.Position(style.Absolute), style.Right(termInset-badgeNear), style.Bottom(termInset-badgeNear), style.Padding(badgeNear)).
		AccessHidden(true).IgnoreInput(true)
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	_, _, over := near.PointerPosition()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	ww, wh := c.Size()
	at := ui.Rect{X: ww - termInset - w, Y: wh - termInset - badgeH, W: w, H: badgeH}
	p.badgeFaded = over || p.badgeCovers(t, at)
	target := float32(badgeOpacity)
	if p.badgeFaded {
		target = 0
	}
	near.Children(func() {
		// The outline is within the padding, which is from the outer edge.
		left := float32(badgePadX)
		if icon != nil {
			left = badgeIconPad
		}
		pill := ui.Row().Style(style.Width(w), style.Height(badgeH), style.Radius(badgeH/2), style.Padding(0, badgePadX-badgeStroke, 0, left-badgeStroke), style.Gap(badgeIconGap), style.Align(style.Center), style.Justify(style.Center))
		text := k.textOnGlass
		if k.overlay.A > 0 {
			// The Ghostty look's: its surface, outlined, the gray text.
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			pill.Background(k.surface).Border(badgeStroke, k.capsuleBorder)
			text = k.textSecondary
		} else {
			// The capsules' glass and outline, without their shadow. Its
			// tint alone, over the panel's glass: the system's glass, a
			// view of its own under the window, would not fade with it.
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			pill.Background(glassFill(k, searchTint)).Border(badgeStroke, k.capsuleBorder)
		}
		// The icon fades with the rest, all of it at once.
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
		pill.Style(ui.LiveOpacity(pill.Animate("fade", target, badgeFade))).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if icon != nil {
				ui.Image(icon).Size(badgeIcon, badgeIcon).Style(style.NoShrink(true)).AccessHidden(true)
			}
			// TODO(mygo 1.0): .TextColor(text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(badgeText).Style(style.FontSize(badgeTextSize), style.FontWeight(500), style.TextColor(text), style.SingleLine(true))
		})
	})
}

// badgeCovers reports whether the badge, at in the window, is over text,
// or the cursor, on the last row of the tab's bottom right pane, as its
// terminal's copy of its screen tells (cornerStream); the frame after
// one that changes it comes as it changes.
func (p *termPanel) badgeCovers(t *tab, at ui.Rect) bool {
	s := t.bottomRight()
	if s == nil || s.conn == nil {
		return false
	}
	cols, rows, cw, ch := s.conn.grid()
	scale := float32(p.scale)
	if cols <= 0 || rows <= 0 || cw <= 0 || ch <= 0 {
		return false
	}
	if scale <= 0 {
		scale = 1
	}
	// The grid from the pane's top left (no padding: termLook.gridPadding).
	n := badgeCols(s.rect, cols, rows, float32(cw)/scale, float32(ch)/scale, at)
	if n == 0 {
		return false
	}
	var wake func()
	if p.win != nil { // nil: drawn in a test
		wake = p.win.Invalidate
	}
	return s.conn.corner(n, wake)
}

// badgeCols is how many of the last columns of a pane's last row the
// badge, at b, is over: the pane at pane, its grid of cols×rows cells of
// cw×ch from its top left. 0 where the badge misses the last row.
func badgeCols(pane ui.Rect, cols, rows int, cw, ch float32, b ui.Rect) int {
	right := pane.X + float32(cols)*cw
	bottom := pane.Y + float32(rows)*ch
	if b.Y >= bottom || b.Y+b.H <= bottom-ch || b.X >= right {
		return 0
	}
	n := int(math.Ceil(float64((right - b.X) / cw)))
	return min(max(n, 0), cols)
}

// bottomRight is the tab's pane at its bottom right: the second half of
// each split down its tree.
func (t *tab) bottomRight() *session {
	n := t.root
	for n != nil && n.s == nil {
		n = n.b
	}
	if n == nil {
		return nil
	}
	return n.s
}

// --- What is under it ---

// cornerScreen is a copy of a terminal's screen, which tells whether the
// last n columns of its last row show text or the cursor (rex.Screen).
type cornerScreen interface{ Corner(n int) bool }

// cornerStream is a termStream that keeps a copy of its terminal's screen
// (rexStream): corner reports whether the last n columns of its last row
// show text or the cursor, wake called whenever that changes as the
// stream goes on.
type cornerStream interface {
	corner(n int, wake func()) bool
}

// cornerTracker follows the corner of a copy of a screen for
// cornerStream, as the stream feeds the copy (recheck).
type cornerTracker struct {
	of      cornerScreen // nil: no copy, nothing covered
	cmu     sync.Mutex
	n       int
	covered bool
	wake    func()
}

func (c *cornerTracker) corner(n int, wake func()) bool {
	if c.of == nil {
		return false
	}
	c.cmu.Lock()
	defer c.cmu.Unlock()
	c.wake = wake
	if n != c.n {
		c.n = n
		c.covered = n > 0 && c.of.Corner(n)
	}
	return c.covered
}

// recheck looks at the corner again, the copy of the screen fed, and
// wakes the view as it changed.
func (c *cornerTracker) recheck() {
	if c.of == nil {
		return
	}
	c.cmu.Lock()
	if c.n <= 0 {
		c.cmu.Unlock()
		return
	}
	v := c.of.Corner(c.n)
	changed := v != c.covered
	c.covered = v
	wake := c.wake
	c.cmu.Unlock()
	if changed && wake != nil {
		wake()
	}
}
