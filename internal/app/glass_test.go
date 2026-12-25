package app

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// glassTester shows body in a window whose surface draws the system's
// glass, as macOS 26's does.
func glassTester(t *testing.T, body func()) *ui.Tester {
	t.Helper()
	show := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Current().Root().Style(s.Background(s.Transparent))
		ui.Show(show.Get, body)
	}, 100, 100)
	tt.SetNativeGlass(true) // asked for as an element is made
	show.Set(true)
	tt.Frame()
	return tt
}

func nearly(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }

// The tint and the border stay over the system's glass: MyGo's own hole
// for it, cut after them, would leave the bare glass.
func TestPanelGlassKeepsTintAndBorder(t *testing.T) {
	g := panelGlass{fallback: s.RGB(10, 20, 30), tint: s.RGBA(255, 255, 255, 0.6)}
	tt := glassTester(t, func() {
		ui.Box().Style(s.Width(80), s.Height(80), s.Margin(10), s.BorderWidth(4), s.BorderColor(s.RGB(255, 0, 0))).Material(g).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.Background(s.RGB(0, 0, 255)))
		})
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(8), s.Height(8)).Material(g).
			Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 4, H: 8}, s.RGB(0, 255, 0), 0) })
	})
	check := func(what string, x, y int, want color.RGBA) {
		t.Helper()
		if c := tt.Image().RGBAAt(x, y); !nearly(c.R, want.R) || !nearly(c.G, want.G) || !nearly(c.B, want.B) || !nearly(c.A, want.A) {
			t.Errorf("%s: %v, want %v", what, c, want)
		}
	}
	tint := color.RGBA{153, 153, 153, 153}
	check("tint", 60, 60, tint)
	check("border", 12, 50, color.RGBA{255, 0, 0, 255})
	check("content", 20, 20, color.RGBA{0, 0, 255, 255})
	check("its own drawing", 2, 4, color.RGBA{0, 255, 0, 255})
	check("the tint beside it", 6, 4, tint)

	// Reduce Transparency: opaque, and glass again once it is off.
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	check("opaque", 60, 60, color.RGBA{10, 20, 30, 255})
	tt.SetPreferences(ui.Preferences{})
	check("tint again", 60, 60, tint)
	check("border again", 12, 50, color.RGBA{255, 0, 0, 255})
}

// Glass shown with Reduce Transparency on is asked for as it goes off.
func TestPanelGlassAfterReduceTransparency(t *testing.T) {
	show, tint := ui.NewSignal(false), ui.NewSignal(s.RGBA(255, 255, 255, 0.6))
	tt := ui.NewTester(func() {
		ui.Current().Root().Style(s.Background(s.Transparent))
		ui.Show(show.Get, func() {
			ui.Box().Style(s.Width(80), s.Height(80)).MaterialFunc(func() ui.Material {
				return panelGlass{fallback: s.RGB(10, 20, 30), tint: tint.Get()}
			})
		})
	}, 100, 100)
	tt.SetNativeGlass(true)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	show.Set(true)
	tt.Frame()
	if c := tt.Image().RGBAAt(40, 40); c != (color.RGBA{10, 20, 30, 255}) {
		t.Errorf("reduced: %v", c)
	}
	tt.SetPreferences(ui.Preferences{})
	if c := tt.Image().RGBAAt(40, 40); !nearly(c.A, 153) || !nearly(c.R, 153) {
		t.Errorf("glass: %v", c)
	}
	// Its material changed: attached once.
	tint.Set(s.RGBA(0, 0, 0, 0.4))
	tt.Frame()
	if c := tt.Image().RGBAAt(40, 40); !nearly(c.A, 102) || c.R > 2 {
		t.Errorf("another tint: %v", c)
	}
}

// The search panel, its capsule and the Cmd-K menu keep their tint over
// the system's glass.
func TestPanelTintOverGlass(t *testing.T) {
	l, tt, _ := hotkeyPanel(t, "en")
	tt.SetNativeGlass(true)
	l.shown = false
	l.changed()
	tt.Frame()
	l.enterSearch(clipNow) // made anew, as it shows
	l.changed()
	tt.Frame()
	tt.Frame()
	want := glassOf(kitOf(false), searchTint).tint.A
	at := func(what string, x, y int) {
		t.Helper()
		if c := tt.Image().RGBAAt(x, y); c.A < want-2 {
			t.Errorf("%s shows bare glass: %v, tint %v", what, c, want)
		}
	}
	at("the panel", marginX+windowWidth/2-marginX, marginTop+8)
	tt.Key(ui.Cmd, ui.KeyK)
	for range 30 {
		tt.Advance(16e6)
	}
	r, ok := tt.Find("Open")
	if !ok {
		t.Fatal("no menu")
	}
	at("the menu", int(r.X), int(r.Y)-3)
}
