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

// While a window stays open, an icon that could not be had is asked for
// again iconRetryAfter later, not before.
func TestIconRetryAfterWhileOpen(t *testing.T) {
	fail, calls := fakeIcons(t)
	*fail = true
	c := newIconCache()
	now := clipNow
	c.now = func() time.Time { return now }
	path := fakeBundle(t, clipNow)
	get := func() *ui.Bitmap { return c.get(path, path, func() *ui.Bitmap { return decodeIcon(path, 20) }) }

	get()
	now = now.Add(iconRetryAfter - time.Millisecond)
	get()
	if *calls != 1 {
		t.Fatalf("asked %d times before iconRetryAfter, want 1", *calls)
	}
	*fail = false
	now = now.Add(time.Millisecond)
	if get() == nil || *calls != 2 {
		t.Fatalf("icon not had again after iconRetryAfter (%d calls)", *calls)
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

// deferIconChecks holds the looks at the cached icons' files shown
// starts, for the test to run each off the test's goroutine, as off the
// main thread, when it chooses: run runs the next and applies what it
// found; pending is how many wait.
func deferIconChecks(t *testing.T) (run func(), pending func() int) {
	t.Helper()
	var queue []func() func()
	old := sysIconCheck
	sysIconCheck = func(work func() func()) { queue = append(queue, work) }
	t.Cleanup(func() { sysIconCheck = old })
	run = func() {
		t.Helper()
		if len(queue) == 0 {
			t.Fatal("no look at the files under way")
		}
		work := queue[0]
		queue = queue[1:]
		done := make(chan func())
		go func() { done <- work() }()
		(<-done)()
	}
	return run, func() int { return len(queue) }
}

// The look at the files, as a window shows, is off the main thread:
// shown drops nothing itself; what the look finds applies after, an icon
// fetched again meanwhile kept. One look at a time.
func TestIconCheckOffMainThread(t *testing.T) {
	_, calls := fakeIcons(t)
	run, pending := deferIconChecks(t)
	c := newIconCache()
	path := fakeBundle(t, clipNow)
	get := func() *ui.Bitmap { return c.get(path, path, func() *ui.Bitmap { return decodeIcon(path, 20) }) }

	get()
	touch(t, clipNow.Add(time.Hour), path) // updated
	c.shown()
	c.shown() // shown again while the look is under way: no other
	if pending() != 1 {
		t.Fatalf("%d looks at the files, want 1", pending())
	}
	get()
	if *calls != 1 {
		t.Fatalf("asked %d times before the look was done, want 1", *calls)
	}
	run()
	get()
	if *calls != 2 {
		t.Fatalf("asked %d times after the look, want 2: the app changed", *calls)
	}

	// Fetched again while a look is under way: the look leaves it be.
	touch(t, clipNow.Add(2*time.Hour), path)
	c.shown()
	c.put(path, path, get())
	run()
	if _, ok := c.entries[path]; !ok {
		t.Fatal("an icon put during the look was dropped")
	}
}

// The icons of files gone, had or not, are forgotten as the window
// shows; the generic app icon, of no file, is kept, and its stamp is
// had without looking at any (stampOf("") used to look at the current
// folder's Contents).
func TestIconOfFileGoneForgotten(t *testing.T) {
	fail, _ := fakeIcons(t)
	c := newIconCache()
	dir := t.TempDir()
	had, failed := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	for _, p := range []string{had, failed} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c.get(had, had, func() *ui.Bitmap { return decodeIcon(had, 20) })
	*fail = true
	c.get(failed, failed, func() *ui.Bitmap { return decodeIcon(failed, 20) })
	*fail = false
	c.get("generic", "", func() *ui.Bitmap { return decodeIcon("x", 20) })

	c.shown()
	if len(c.entries) != 3 {
		t.Fatalf("%d icons kept with their files there, want 3", len(c.entries))
	}
	os.Remove(had)
	os.Remove(failed)
	c.shown()
	if _, ok := c.entries["generic"]; len(c.entries) != 1 || !ok {
		t.Fatalf("icons kept with their files gone: %v", c.entries)
	}

	t.Chdir(fakeBundle(t, clipNow))
	if s, gone := statIcon(""); s != (iconStamp{}) || gone {
		t.Errorf("statIcon(\"\") is %v, gone %v; want none, not gone", s, gone)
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
