package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/usage"
)

// fakeBundle is an app bundle in a temporary folder, with its Info.plist
// and Resources, as old as when.
func fakeBundle(t *testing.T, when time.Time) string {
	t.Helper()
	app := filepath.Join(t.TempDir(), "New.app")
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(app, "Contents", "Info.plist")
	if err := os.WriteFile(plist, []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, when, plist, res, app)
	return app
}

func touch(t *testing.T, when time.Time, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeIcons stands in for the system's icons: none while fail, else a
// PNG; calls counts the times asked.
func fakeIcons(t *testing.T) (fail *bool, calls *int) {
	t.Helper()
	fail, calls = new(bool), new(int)
	icon := testIconPNG(t, false)
	old := sysFileIcon
	sysFileIcon = func(string, int) ([]byte, error) {
		*calls++
		if *fail {
			return nil, errors.New("no icon yet")
		}
		return icon, nil
	}
	t.Cleanup(func() { sysFileIcon = old })
	return fail, calls
}

// testIconPNG is a 4 by 4 PNG, opaque, or wholly transparent with blank.
func testIconPNG(t *testing.T, blank bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if !blank {
		draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{R: 200, A: 255}), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// An app the panel first showed without an icon (being installed) gets
// one the next time the panel shows. The panel used to keep the failure
// for good: the app's row showed its initial until Gocast quit.
func TestIconAfterFailureNextShow(t *testing.T) {
	fail, calls := fakeIcons(t)
	l := testLauncher(t, usage.New(), nil)
	l.clip = newClipView(l)
	now := clipNow
	l.icons.now = func() time.Time { return now }
	app := mygo.InstalledApp{Name: "New", Path: fakeBundle(t, clipNow)}

	*fail = true
	for range 3 { // frame after frame: asked once
		if l.icon(app) != nil {
			t.Fatal("an icon while the system has none")
		}
	}
	if *calls != 1 {
		t.Fatalf("asked %d times in one showing, want 1", *calls)
	}
	*fail = false
	now = now.Add(time.Second)
	l.iconsShown()
	if l.icon(app) == nil {
		t.Fatal("no icon on the next showing")
	}
	l.iconsShown()
	l.icon(app)
	if *calls != 2 {
		t.Fatalf("asked %d times, want 2: an icon had is kept", *calls)
	}
}

// An app updated (its bundle, Info.plist or Resources changed) gets its
// icon again as the window shows; one unchanged keeps the one it had.
func TestIconRefetchedWhenBundleChanges(t *testing.T) {
	for _, changed := range []string{"", ".", "Contents/Info.plist", "Contents/Resources"} {
		_, calls := fakeIcons(t)
		c := newIconCache()
		path := fakeBundle(t, clipNow)
		get := func() { c.get(path, path, func() *ui.Bitmap { return decodeIcon(path, 20) }) }

		get()
		if changed != "" {
			touch(t, clipNow.Add(time.Hour), filepath.Join(path, changed))
		}
		get() // not checked frame by frame
		c.shown()
		get()
		want := 1
		if changed != "" {
			want = 2
		}
		if *calls != want {
			t.Errorf("%q changed: asked %d times, want %d", changed, *calls, want)
		}
	}
}

// A wholly transparent icon, as the system's icon services give before
// they are ready, is no icon: asked for again, as a failure is.
func TestBlankIconAskedAgain(t *testing.T) {
	blank, opaque := testIconPNG(t, true), testIconPNG(t, false)
	icon := blank
	old := sysFileIcon
	sysFileIcon = func(string, int) ([]byte, error) { return icon, nil }
	t.Cleanup(func() { sysFileIcon = old })
	c := newIconCache()
	path := fakeBundle(t, clipNow)
	get := func() *ui.Bitmap { return c.get(path, path, func() *ui.Bitmap { return decodeIcon(path, 20) }) }

	if get() != nil {
		t.Fatal("a blank icon kept")
	}
	icon = opaque
	c.shown()
	if get() == nil {
		t.Fatal("no icon on the next showing")
	}
}
