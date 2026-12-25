package app

// termbadge.go is the 「Rex」 badge (design.md 4.4, copy.md 21.4), and
// herdr's (copy.md 23.3): over a tab whose terminals run in Rex, or
// herdr, a small capsule at the bottom right of the terminal area says
// so. It takes no pointer, and makes way for the text under it, and for
// the pointer near it.

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/rex"
	"gocast/locales"
)

// The badge's measures (design.md 4.4), in DIPs: its height, its padding
// across, from its outer edge, its outline, its text's size; its icon's
// frame, the padding left of it and the gap to the text; herdr's square
// in that frame, and its corners; how near the pointer comes before it
// fades; its opacity at rest, and how long it fades.
const (
	badgeH, badgePadX, badgeStroke, badgeTextSize = 18, 7, 1, 11
	badgeIcon, badgeIconPad, badgeIconGap         = 14, 3, 3
	badgeHerdrMark, badgeHerdrRadius              = 11, 2.5
	badgeNear                                     = 8
	badgeOpacity                                  = 0.7
	badgeFade                                     = 150 * time.Millisecond
	// The badges' text, not translated (copy.md 21.4, 23.3).
	rexBadgeText   = "Rex"
	herdrBadgeText = "herdr"
)

// badgeLook is the badge a tab shows: the tab's key, the badge's text, ""
// for none, and its icon: Rex's app icon, or herdr's mark.
type badgeLook struct {
	key   int
	text  string
	rex   *ui.Bitmap
	herdr bool
}

// badgeOf is the badge the tab t shows: Rex's, or herdr's, for one of
// theirs, unless the hint card is in its corner, or the tab says its
// backend can't be reached (covered) in place of its terminals.
func (p *termPanel) badgeOf(t *tab, hints, covered bool) badgeLook {
	b := badgeLook{text: p.badgeShown(t, hints, covered)}
	switch b.text {
	case "":
		return b
	case rexBadgeText:
		b.rex = p.rexBadgeIcon()
	case herdrBadgeText:
		b.herdr = true
	}
	b.key = t.key
	return b
}

// icon draws the badge's icon, in its frame: Rex's app icon, while the
// system has it, or herdr's mark, which Gocast carries, original, without
// an outline (design.md 4.4); nil for none, the badge then its text alone.
func (b badgeLook) icon() func() {
	switch {
	case b.rex != nil:
		return func() {
			ui.Image(b.rex).Style(style.Width(badgeIcon), style.Height(badgeIcon), style.NoShrink(true)).AccessHidden(true)
		}
	case b.herdr:
		return func() { herdrMark(badgeIcon, badgeHerdrMark, badgeHerdrRadius, false) }
	}
	return nil
}

// width is the width of the badge, 0 for none.
func (b badgeLook) width() float32 {
	if b.text == "" {
		return 0
	}
	return badgeWidth(b.text, b.icon() != nil)
}

// badgeShown is the text of the badge the tab t shows (badgeOf), "" for
// none.
func (p *termPanel) badgeShown(t *tab, hints, covered bool) string {
	switch {
	case hints || covered:
		return ""
	case p.isRexTab(t):
		return rexBadgeText
	case p.isHerdrTab(t):
		return herdrBadgeText
	}
	return ""
}

// badgeWidth is the width of the badge that says text: its text's and its
// padding, and, with icon, its icon's and the gap after it in place of
// the padding left.
func badgeWidth(text string, icon bool) float32 {
	w := ui.ShapeText(text, style.Of(style.FontSize(badgeTextSize), style.FontWeight(500)), 0).Width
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
// its title, and, for a tab of Rex's or herdr's, that it runs there,
// which the badge does not say itself (copy.md 21.4, 23.3).
func (p *termPanel) tabLabel(t *tab, title string) string {
	switch {
	case p.isRexTab(t):
		return locales.TermTabInRex(title)
	case p.isHerdrTab(t):
		return locales.TermTabInHerdr(title)
	}
	return title
}

// badge is the badge b over the tab showing, at the bottom right of the
// terminal area, termInset from its edges, as the hint card, its icon, if
// any, before its text, in its colors. Not read by
// assistive technology, it takes no pointer, a click going through to the
// terminal under it. It fades away as its bottom right pane shows text
// or the cursor under it, or the pointer comes within badgeNear of it
// (badgeHover), and back as they go; it comes and goes with its tab,
// without fading.
func (p *termPanel) badge(k tokens, b badgeLook) {
	size := ui.Current().Size()
	icon, w := b.icon(), b.width()
	opacity := ui.AnimateTo(p.of(func() float32 {
		sz := size.Get()
		at := ui.Rect{X: sz.Width - termInset - w, Y: sz.Height - termInset - badgeH, W: w, H: badgeH}
		t := p.currentTab()
		p.badgeFaded = p.nearBadge[0] || p.nearBadge[1] || t != nil && p.badgeCovers(t, at)
		if p.badgeFaded {
			return 0
		}
		return badgeOpacity
	}), ui.Animation{Duration: badgeFade, Ease: ui.EaseOut})
	// The outline is within the padding, which is from the outer edge.
	left := float32(badgePadX)
	if icon != nil {
		left = badgeIconPad
	}
	// The icon fades with the rest, all of it at once.
	pill := ui.Row().Style(style.Position(style.Absolute), style.Right(termInset), style.Bottom(termInset),
		style.Width(w), style.Height(badgeH), style.Radius(badgeH/2), style.Padding(0, badgePadX-badgeStroke, 0, left-badgeStroke),
		style.Gap(badgeIconGap), style.Align(style.Center), style.Justify(style.Center), style.Opacity(opacity.Get),
		style.BorderWidth(badgeStroke), style.BorderColor(k.capsuleBorder)).
		AccessHidden(true).IgnoreInput(true)
	color := k.textOnGlass
	if k.overlay.IsSet() && k.overlay.A > 0 {
		// The Ghostty look's: its surface, outlined, the gray text.
		pill.Style(style.Background(k.surface))
		color = k.textSecondary
	} else {
		// The capsules' glass and outline, without their shadow. Its
		// tint alone, over the panel's glass: the system's glass, a
		// view of its own under the window, would not fade with it.
		pill.Style(style.Background(glassFill(k, searchTint)))
	}
	pill.Children(func() {
		if icon != nil {
			icon()
		}
		ui.Text(b.text).Style(style.FontSize(badgeTextSize), style.FontWeight(500), style.TextColor(color), style.SingleLine(true))
	})
}

// badgeHover follows the pointer round the badge, badgeNear wider each
// side, where it fades it (badge), at no cost to what is under it: a box
// that takes no press, inside what does. It is made in the terminal of the
// pane s, over which the pointer then stays, where s is the tab's pane
// under the badge; and, s nil, under the terminals, in their area, for the
// room round them: which tells the two apart in nearBadge. inset is how
// far from the right and the bottom of what it is in the surroundings
// end.
func (p *termPanel) badgeHover(which int, s *session, inset func() (right, bottom float32)) {
	b := ui.NewMemo(p.of(func() badgeLook {
		t := p.currentTab()
		if t == nil || s != nil && t.bottomRight() != s {
			return badgeLook{}
		}
		return p.badgeOf(t, false, false)
	}))
	near := func(in bool) {
		if p.nearBadge[which] != in {
			p.nearBadge[which] = in
			p.changed()
		}
	}
	ui.Show(func() bool { return b.Get().text != "" }, func() {
		ui.OnCleanup(func() { p.nearBadge[which] = false })
		ui.Box().Style(style.Position(style.Absolute), style.Height(badgeH+2*badgeNear), style.Width(func() float32 { return b.Get().width() + 2*badgeNear }),
			style.Dynamic(func() style.Attr {
				p.tracked()
				right, bottom := inset()
				return style.Of(style.Right(right), style.Bottom(bottom))
			})).AccessHidden(true).OnHover(near)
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
		wake = func() { p.update(func() {}) }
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
// (rexStream, herdrStream): corner reports whether the last n columns of its last row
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
