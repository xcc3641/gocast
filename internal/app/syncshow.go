package app

// What the app shows of the notes' sync (design.md 4.4, 11.14): how it
// stands, paced (syncPace), for Settings › Sync and the notes window, and
// what their buttons do.

import (
	"log"
	"time"

	"github.com/egoist/mygo"

	"gocast/internal/notesync"
)

// The panes of System Settings the status row opens (design.md 4.4):
// Privacy & Security › Files & Folders, and Apple Account.
const (
	filesSettingsURL   = "x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders"
	accountSettingsURL = "x-apple.systempreferences:com.apple.systempreferences.AppleIDSettings"
)

var (
	// sysSyncNow and sysSyncAfter are the clock and the timer of what is
	// shown of the sync: after runs fn after d on the main thread, unless
	// stopped. Tests hold both.
	sysSyncNow   = time.Now
	sysSyncAfter = func(d time.Duration, fn func()) (stop func()) {
		t := time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
		return func() { t.Stop() }
	}
)

// syncShow is what is shown of the sync. The zero value is a sync off.
type syncShow struct {
	pace  syncPace
	shown notesync.Status
	wait  func() // stops the timer that looks at pace again
	// trashed is how many notes Move to Trash Too moved, said in place of
	// the status for noticeFor; 0 for none. trashedStop stops its timer.
	trashed     int
	trashedStop func()
}

// syncChanged follows both syncs, on the main thread: Settings › Sync
// (statusLines), and the notes window's banner.
func (g *gocast) syncChanged() {
	g.sync.follow(g.syncStatus(), g.syncChanged)
	g.settingsShow.follow(g.settingsStatus(), g.syncChanged)
	g.followAsk()
	g.prefsChanged()
	g.notes.syncStands(g.sync.shown.State)
}

// follow has s show its sync, which stands at status; look looks again once
// more of it is to show.
func (s *syncShow) follow(status notesync.Status, look func()) {
	now := sysSyncNow()
	if s.wait != nil {
		s.wait()
		s.wait = nil
	}
	s.pace.feed(status, now)
	st, again := s.pace.at(now)
	s.shown = st
	if !again.IsZero() {
		s.wait = sysSyncAfter(again.Sub(now), func() {
			s.wait = nil
			look()
		})
	}
}

// checkSync has both syncs look again now: Settings came to the front.
func (g *gocast) checkSync() {
	if g.noteSync != nil {
		g.noteSync.Check()
	}
	if g.settingsSync != nil {
		g.settingsSync.Check()
	}
	g.syncChanged()
}

// setSync turns the sync on or off, at once, and keeps it.
func (g *gocast) setSync(on bool) {
	g.settings.SyncNotes = on
	g.saveSettings()
	g.endTrashed()
	g.cloudAsk.turnedOn = on
	g.steerSync(on, func(s noteSync) { s.SetOn(on) })
}

// retrySync is Try Again, putBackSync Put Back in iCloud, and trashSync
// Move to Trash Too, which then says how many notes it moved.
func (g *gocast) retrySync()   { g.steerSync(true, noteSync.Check) }
func (g *gocast) putBackSync() { g.steerSync(true, noteSync.PutBack) }
func (g *gocast) trashSync() {
	s := &g.sync
	g.endTrashed()
	s.trashed = s.shown.Notes
	s.trashedStop = sysSyncAfter(noticeFor, func() {
		g.endTrashed()
		g.prefsChanged()
	})
	g.steerSync(true, noteSync.TrashToo)
}

// steerSync does what the user asked of the sync; begins, it says Syncing
// at once.
func (g *gocast) steerSync(begins bool, do func(noteSync)) {
	if begins {
		g.sync.pace.begin(sysSyncNow())
	}
	if g.noteSync != nil {
		do(g.noteSync)
	}
	g.syncChanged()
}

// endTrashed puts the status back in place of how many notes were moved to
// the Trash.
func (g *gocast) endTrashed() {
	s := &g.sync
	if s.trashedStop != nil {
		s.trashedStop()
	}
	s.trashed, s.trashedStop = 0, nil
}

// openSystemSettings opens System Settings at the pane url.
func openSystemSettings(url string) {
	if err := sysOpenURL(url); err != nil {
		log.Printf("system settings: %v", err)
	}
}
