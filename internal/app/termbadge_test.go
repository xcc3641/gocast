package app

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/rex"
	"gocast/locales"
)

// cornerFake is a stream whose copy of its screen shows text under the
// badge while text is set (cornerStream); the rest of a termStream is
// not called, but what hostConn.bind calls.
type cornerFake struct {
	termStream
	cornerTracker
	scr *fakeScreen
}

type fakeScreen struct{ text bool }

func (f *fakeScreen) Corner(n int) bool { return f.text }

func newCornerFake() *cornerFake {
	f := &cornerFake{scr: &fakeScreen{}}
	f.cornerTracker.of = f.scr
	return f
}

func (*cornerFake) Bind(func(cols, rows int))           {}
func (*cornerFake) SetVisible(bool)                     {}
func (*cornerFake) ResizePixels(_, _, _, _ int) error   { return nil }
func (*cornerFake) Ended() (exited bool, c int, l bool) { return false, 0, false }

// badgePanel is a floating terminal showing, 1000×600, a tab of Rex's,
// split, its first pane focused, then one of the terminal host's, the
// first showing; their panes start no program. The bottom right pane's
// terminal is cols×rows cells of 8×16 (at scale 2), filling it, and
// tells what is under the badge with f.
func badgePanel(t *testing.T) (p *termPanel, tt *ui.Tester, f *cornerFake) {
	t.Helper()
	inLocale(t, "en")
	old := startPane
	startPane = func(*termPanel, *session) {}
	t.Cleanup(func() { startPane = old })
	p, host, rexH, _ := rexPanel(t)
	p.shown, p.scale = true, 2
	p.g.settings.PlainTipDismissed = true // no capsule over the terminals
	p.newTab(nil)
	p.split(splitRight)
	rt := p.tabs[0]
	p.tabs = append(p.tabs, newTabOf(99, &session{key: 99, host: host, id: "h"}))
	if rt.focus.host != rexH || !p.isRexTab(rt) {
		t.Fatal("the first tab is not Rex's")
	}
	p.focusPane(rt.root.a.s)
	p.activate(0)
	tt = ui.NewTester(p.view, 1000, 600)
	settle(tt)
	br := rt.bottomRight()
	if br != rt.root.b.s {
		t.Fatal("the bottom right pane is not the split's second")
	}
	f = newCornerFake()
	conn := newHostConn()
	r := br.rect
	conn.ResizePixels(int(r.W/8), int(r.H/16), 16, 32)
	conn.bind(f, func(int, int) {})
	br.conn = conn
	settle(tt)
	return p, tt, f
}

// badgeShows reports whether the frame shows the badge, at the bottom
// right of the terminal area, its text whole.
func badgeShows(t *testing.T, tt *ui.Tester) bool {
	t.Helper()
	r, ok := tt.Find(badgeText)
	if ok && (r.X+r.W > 1000-termInset-badgePadX || r.Y+r.H > 600-termInset || r.X < 1000-termInset-60 || r.Y < 600-termInset-badgeH) {
		t.Errorf("the badge at %+v, not at the bottom right", r)
	}
	var whole float32
	ui.NewTester(func() {
		c := ui.Current()
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		whole, _ = c.MeasureText(0, ui.Span{Text: badgeText, Style: style.Of(style.FontSize(badgeTextSize), style.FontWeight(500))})
	}, 100, 100)
	if ok && r.W < whole-0.01 { // within rounding
		t.Errorf("the badge's text cut short: %v wide of %v", r.W, whole)
	}
	return ok
}

// A tab of Rex's shows the badge, which no assistive technology reads:
// the tab's name says it runs in Rex, the terminal host's tab's not; the
// badge goes as the hint card takes its corner, and comes back with
// Command let go of; it shows on Rex's tabs alone; it goes as the tab
// says Rex can't be reached in place of its terminals.
func TestRexBadge(t *testing.T) {
	p, tt, _ := badgePanel(t)
	if !badgeShows(t, tt) {
		t.Fatalf("no badge over Rex's tab: %q", tt.Texts())
	}
	name := locales.TermTabDefault()
	if _, ok := tt.Access(locales.TermTabInRex(name)); !ok {
		t.Errorf("Rex's tab not called %q", locales.TermTabInRex(name))
	}
	if _, ok := tt.Access(name); !ok {
		t.Errorf("the host's tab not called %q", name)
	}
	for _, a := range tt.AccessAll() {
		if a.Name == badgeText {
			t.Errorf("the badge is read: %+v", a)
		}
	}

	cmdDown(tt, ui.Cmd)
	tt.Advance(cmdHintDelay)
	if !hintsUp(tt) || badgeShows(t, tt) {
		t.Errorf("Command held: hints %v, the badge shows %v", hintsUp(tt), badgeShows(t, tt))
	}
	cmdUp(tt, 0)
	tt.Frame()
	if !badgeShows(t, tt) {
		t.Error("Command let go of: no badge")
	}

	p.activate(1)
	tt.Frame()
	if badgeShows(t, tt) {
		t.Error("the badge over the host's tab")
	}
	p.activate(0)
	tt.Frame()
	p.rexDropped(true)
	tt.Frame()
	if !tt.HasText(locales.TermRexUnreachable()) || badgeShows(t, tt) {
		t.Errorf("Rex out of reach: the badge shows %v over %q", badgeShows(t, tt), tt.Texts())
	}
}

// A click on the badge goes to the pane under it, which it focuses; the
// pointer near it fades it, and away brings it back.
func TestRexBadgePointer(t *testing.T) {
	p, tt, _ := badgePanel(t)
	rt := p.tabs[0]
	r, ok := tt.Find(badgeText)
	if !ok {
		t.Fatal("no badge")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if rt.focus != rt.bottomRight() {
		t.Error("a click on the badge did not reach the pane under it")
	}
	tt.Move(r.X-badgeNear-20, r.Y-badgeNear-20)
	tt.Frame()
	if p.badgeFaded {
		t.Error("faded with the pointer away")
	}
	tt.Move(r.X-badgeNear+2, r.Y-badgeNear+2)
	tt.Frame()
	if !p.badgeFaded {
		t.Error("the pointer within 8 of it: not faded")
	}
	tt.Move(r.X-badgeNear-20, r.Y-badgeNear-20)
	tt.Frame()
	if p.badgeFaded {
		t.Error("the pointer gone: still faded")
	}
}

// Text under the badge on the last row of the bottom right pane fades it
// away, the view woken as the text comes and goes; no text, it comes
// back.
func TestRexBadgeOverText(t *testing.T) {
	p, tt, f := badgePanel(t)
	if p.badgeFaded {
		t.Fatal("faded over nothing")
	}
	woken := 0
	f.cornerTracker.wake = func() { woken++ }
	f.scr.text = true
	f.recheck()
	f.recheck()
	if woken != 1 {
		t.Errorf("woken %d times as text came, want 1", woken)
	}
	tt.Frame()
	if !p.badgeFaded {
		t.Error("over text: not faded")
	}
	f.cornerTracker.wake = func() { woken++ } // a test's frame has no window to wake
	f.scr.text = false
	f.recheck()
	tt.Frame()
	if p.badgeFaded || woken != 2 {
		t.Errorf("the text gone: faded %v, woken %d times", p.badgeFaded, woken)
	}
	tt.Advance(badgeFade)
	if !badgeShows(t, tt) {
		t.Error("no badge back")
	}
}

// With Rex installed, the system's icon of it shows before the badge's
// text, in its colors, the badge wider by it, and fades with the badge;
// with no icon to be had, the badge is its text alone, as wide as before.
func TestRexBadgeIcon(t *testing.T) {
	var textW float32
	ui.NewTester(func() { textW = rexBadgeWidth(false) }, 100, 100)
	// red reports whether the frame shows the icon (red) where it goes
	// in the badge, w wide.
	red := func(tt *ui.Tester, w float32) bool {
		img := tt.Image()
		z := float32(img.Bounds().Dx()) / 1000
		x, y := 1000-termInset-w+badgeIconPad+badgeIcon/2, float32(600-termInset-badgeH/2)
		px := img.RGBAAt(int(x*z), int(y*z))
		return int(px.R) > int(px.G)+80
	}

	_, tt, _ := badgePanel(t)
	if red(tt, textW+badgeIconPad+badgeIcon+badgeIconGap-badgePadX) || red(tt, textW) || !badgeShows(t, tt) {
		t.Error("an icon, or no badge, with none to be had")
	}

	fakeAppPaths[rex.BundleID] = "/Applications/Rex.app"
	t.Cleanup(func() { delete(fakeAppPaths, rex.BundleID) })
	var asked string
	icon := testIconPNG(t, false)
	old := sysFileIcon
	sysFileIcon = func(path string, _ int) ([]byte, error) { asked = path; return icon, nil }
	t.Cleanup(func() { sysFileIcon = old })
	p, tt, f := badgePanel(t)
	var w float32
	ui.NewTester(func() { w = rexBadgeWidth(true) }, 100, 100)
	if w != textW+13 { // 3, 14 and 3 in place of 7
		t.Errorf("the badge %v wide with the icon, %v without: want 13 more", w, textW)
	}
	if asked != "/Applications/Rex.app" || !red(tt, w) || !badgeShows(t, tt) {
		t.Errorf("Rex's icon (of %q) not in the badge", asked)
	}
	f.scr.text = true
	f.recheck()
	tt.Frame()
	tt.Advance(badgeFade)
	if !p.badgeFaded || red(tt, w) {
		t.Error("the icon stays as the badge fades")
	}
}

// The badge is over as many of the last columns of the last row as it
// overlaps, a cell in part too; over none where it misses the last row,
// as under a capsule's room, or the grid ends left of it.
func TestBadgeCols(t *testing.T) {
	pane := ui.Rect{X: 10, Y: 60, W: 650, H: 400} // 80×24 of 8×16: to x 650, y 444
	b := func(x, y float32) ui.Rect { return ui.Rect{X: x, Y: y, W: 34, H: badgeH} }
	for _, c := range []struct {
		name string
		at   ui.Rect
		want int
	}{
		{"over the last row", b(620, 430), 4},
		{"over part of a cell", b(617, 430), 5},
		{"over its top", b(620, 411), 4},
		{"under the grid", b(620, 444), 0},
		{"over the row before", b(620, 410), 0},
		{"right of the grid", b(650, 430), 0},
		{"wider than the grid", ui.Rect{X: 0, Y: 430, W: 700, H: badgeH}, 80},
	} {
		if got := badgeCols(pane, 80, 24, 8, 16, c.at); got != c.want {
			t.Errorf("%s: %d columns, want %d", c.name, got, c.want)
		}
	}
}
