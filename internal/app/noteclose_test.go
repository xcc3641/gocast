package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/locales"
)

// closeAt is the middle of the close button's circle (design.md 11.3), in
// the window's outline.
var closeAt = ui.Point{X: 24.5, Y: 22.5}

func TestNotesCloseButton(t *testing.T) {
	// The close button writes what is typed and hides the window, as ⌘W
	// does, whatever is open over the note and whichever window has the
	// keyboard.
	for _, c := range []struct {
		name string
		do   func(nt *notesTest)
	}{
		{"typed", func(nt *notesTest) {}},
		{"Browse Notes open", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyP) }},
		{"the actions open", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyK) }},
		{"the find bar open", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyF) }},
		{"another window's keyboard", func(nt *notesTest) { nt.tt.SetWindowActive(false) }},
		{"the smallest window", func(nt *notesTest) { nt.tt.Resize(notesMinWidth, notesMinHeight) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			nt := notesTester(t, "one\n")
			nt.typ("and more")
			c.do(nt)
			nt.frame()
			nt.tt.ClickAt(closeAt)
			nt.frame()
			if nt.shown {
				t.Fatal("still shows")
			}
			nt.fire()
			data, err := os.ReadFile(nt.store.Path(noteID(0)))
			if err != nil || !strings.HasPrefix(string(data), "one\nand more") {
				t.Errorf("written: %q, %v", data, err)
			}
			if nt.browse.open || nt.menu.open || nt.find.open {
				t.Error("something is open still")
			}
		})
	}
}

func TestNotesCloseButtonLooks(t *testing.T) {
	// Red while the window has the keyboard or the pointer is over the
	// button, which shows its ×; gray else. Said as a button, Close, with no
	// tip, as the system's (design.md 11.3).
	at := func(nt *notesTest, x, y float32) [3]uint8 {
		nt.frame()
		c := nt.tt.Image().RGBAAt(int(x*2), int(y*2))
		return [3]uint8{c.R, c.G, c.B}
	}
	near := func(a, b [3]uint8) bool { return nearly(a[0], b[0]) && nearly(a[1], b[1]) && nearly(a[2], b[2]) }
	red, grays := [3]uint8{0xFF, 0x5F, 0x57}, map[bool][3]uint8{false: {0xCF, 0xCF, 0xD4}, true: {0x55, 0x55, 0x5A}}
	for dark, gray := range grays {
		nt := notesTester(t, "one\n")
		nt.tt.SetScale(2)
		nt.tt.SetDark(dark)
		check := func(when string, side [3]uint8, cross bool) {
			t.Helper()
			nt.frame()
			if c := at(nt, closeAt.X, closeAt.Y-4); !near(c, side) {
				t.Errorf("dark %v, %s: %v, want %v", dark, when, c, side)
			}
			if c := at(nt, closeAt.X, closeAt.Y); near(c, side) == cross {
				t.Errorf("dark %v, %s: the middle %v, a cross %v", dark, when, c, cross)
			}
			closeShot(t, nt, when, dark)
		}
		nt.tt.SetWindowActive(true)
		check("front", red, false)
		nt.tt.MoveTo(closeAt)
		check("over", red, true)
		nt.tt.SetWindowActive(false)
		check("over, behind", red, true)
		nt.tt.MoveTo(ui.Point{X: 200, Y: 200})
		check("behind", gray, false)
		if e, ok := nt.tt.AccessNamed(locales.NotesFindClose()); !ok || e.Bounds.W != noteButtonSize || e.Bounds.X != 10+panelBorderWidth || e.Bounds.Y != 8+panelBorderWidth {
			t.Errorf("read as %+v, %v", e, ok)
		}
	}
}

func TestNotesStopIconBesideClose(t *testing.T) {
	// The sync stopped, its icon stands right of the close button, and does
	// not reach the title (design.md 11.14).
	nt, f, pages := stopTester(t)
	nt.tt.Resize(notesMinWidth, notesMinHeight)
	f.say(notesync.NoDrive, 0)
	nt.frame()
	click(t, nt.tt, locales.Dismiss())
	nt.frame()
	e, ok := nt.tt.AccessNamed(locales.SyncStoppedTip())
	if !ok || e.Bounds.X != 38+panelBorderWidth || e.Bounds.X+e.Bounds.W > noteTitleInset {
		t.Errorf("at %+v, %v", e.Bounds, ok)
	}
	closeShot(t, nt, "stopped", false)
	nt.tt.ClickAt(ui.Point{X: 40, Y: 22})
	if nt.frame(); !nt.shown || len(*pages) != 1 {
		t.Errorf("a click on its edge: shows %v, opened %q", nt.shown, *pages)
	}
}

func TestNotesOutline(t *testing.T) {
	// The window's outline is the same beside the page as beside the bars,
	// on displays of one and of two pixels a DIP, and takes no click from
	// the page.
	for _, scale := range []float32{1, 2} {
		nt := notesTester(t, "one\n")
		nt.testPage = &ui.TestWebView{}
		nt.tt.SetScale(scale)
		nt.redraw()
		nt.frame()
		img := nt.tt.Image()
		b := img.Bounds()
		for _, x := range []int{0, b.Max.X - 1} {
			bar, page := img.RGBAAt(x, int(30*scale)), img.RGBAAt(x, int(200*scale))
			inside := img.RGBAAt(b.Max.X/2, int(200*scale))
			if page == inside {
				t.Errorf("scale %v, x %d: no outline beside the page (%v, the bar's %v)", scale, x, page, bar)
			}
		}
		if nt.tt.WebViewAt(ui.Point{X: 2, Y: 200}) == nil {
			t.Error("the page does not have the pointer at its edge")
		}
	}
}

// closeShot writes the window's top left to GOCAST_SHOTS, where set.
func closeShot(t *testing.T, nt *notesTest, name string, dark bool) {
	dir := os.Getenv("GOCAST_SHOTS")
	if dir == "" {
		return
	}
	if dark {
		name += "-dark"
	}
	img := nt.tt.Image()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img.SubImage(image.Rect(0, 0, img.Bounds().Max.X, 200))); err != nil {
		t.Fatal(err)
	}
}
