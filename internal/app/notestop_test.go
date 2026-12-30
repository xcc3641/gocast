package app

import (
	"os"
	"slices"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/locales"
)

// stopTester is the notes window over a fakeSync, and the pages of
// Settings it opened.
func stopTester(t *testing.T) (*notesTest, *fakeSync, *[]string) {
	t.Helper()
	nt := notesTester(t, "one\n")
	nt.g.notes = nt.notesWindow
	f := useFakeSync(t, nt.g)
	pages := &[]string{}
	old := sysShowSettings
	sysShowSettings = func(_ *prefsWindow, page string) { *pages = append(*pages, page) }
	t.Cleanup(func() { sysShowSettings = old })
	return nt, f, pages
}

// stopShows reports what of a stop shows: the banner, the icon.
func (nt *notesTest) stopShows() (banner, icon bool) {
	nt.frame()
	_, icon = nt.tt.AccessNamed(locales.SyncStoppedTip())
	return nt.tt.HasText(locales.SyncBanner()), icon
}

func TestNotesSyncStopped(t *testing.T) {
	// A sync stopped shows its banner once, then an icon as long as it is
	// stopped; both open Settings › Notes, and go as it recovers
	// (design.md 11.14).
	nt, f, pages := stopTester(t)
	nt.tt.UseScreenReader()
	check := func(when string, banner, icon bool) {
		t.Helper()
		if b, i := nt.stopShows(); b != banner || i != icon {
			t.Errorf("%s: banner %v, icon %v", when, b, i)
		}
	}
	f.say(notesync.Offline, 0)
	check("offline", false, false)
	f.say(notesync.NoDrive, 0)
	check("stopped", true, false)
	if got := nt.tt.Announcements(); !slices.Equal(got, []string{locales.SyncBanner()}) {
		t.Errorf("said %q", got)
	}
	click(t, nt.tt, locales.Dismiss())
	check("closed", false, true)
	click(t, nt.tt, locales.SyncStoppedTip())
	if !slices.Equal(*pages, []string{pageNotes}) {
		t.Errorf("the icon opened %q", *pages)
	}

	// Looked at again for long, and still stopped: not a new stop.
	f.say(notesync.Syncing, 0)
	f.advance(5 * time.Second)
	check("looking again", false, false)
	f.say(notesync.NoDrive, 0)
	f.advance(5 * time.Second)
	check("still stopped", false, true)

	// Nor after Gocast is opened again, or offline in between.
	nt.stop = noteStop{}
	nt.redraw()
	f.say(notesync.Offline, 0)
	check("offline", false, false)
	f.say(notesync.NoDrive, 0)
	check("opened again", false, true)
	if got := savedSettings(t, nt.g).SyncStopClosed; got != "noDrive" {
		t.Errorf("kept %q", got)
	}
	f.say(notesync.Full, 0)
	check("another reason", true, false)

	f.say(notesync.Synced, 0)
	check("synced", false, false)
	f.say(notesync.NoDrive, 0)
	check("stopped again", true, false)
	*pages = nil
	click(t, nt.tt, locales.SyncSeeWhy())
	check("after See Why", false, true)
	if !slices.Equal(*pages, []string{pageNotes}) {
		t.Errorf("See Why opened %q", *pages)
	}
}

func TestNotesSyncStoppedSaveFailed(t *testing.T) {
	// The banner of a note not saved goes first, the sync's after it
	// (design.md 11.14).
	nt, f, _ := stopTester(t)
	dir := nt.store.Dir()
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o644); err != nil { // the folder a file
		t.Fatal(err)
	}
	nt.typ("more")
	nt.fire()
	f.say(notesync.Full, 0)
	if b, i := nt.stopShows(); b || i || !nt.tt.HasText(locales.NotesSaveFailed()) {
		t.Fatalf("banner %v, icon %v: %q", b, i, nt.tt.Texts())
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	click(t, nt.tt, locales.NotesTryAgain())
	if b, _ := nt.stopShows(); !b {
		t.Errorf("not after it: %q", nt.tt.Texts())
	}
}
