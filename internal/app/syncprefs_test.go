package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/locales"
)

// fakeSync stands for the sync of the notes, and for the clock and the
// timers of what is shown of it: it stands as say says, and keeps what it
// was asked in did.
type fakeSync struct {
	g      *gocast
	st     notesync.Status
	did    []string
	now    time.Time
	timers []*fakeTimer
}

func (f *fakeSync) Status() notesync.Status { return f.st }
func (f *fakeSync) SetOn(on bool) {
	if on {
		f.did = append(f.did, "on")
	} else {
		f.did = append(f.did, "off")
	}
}
func (f *fakeSync) Check()    { f.did = append(f.did, "check") }
func (f *fakeSync) PutBack()  { f.did = append(f.did, "put back") }
func (f *fakeSync) TrashToo() { f.did = append(f.did, "trash too") }

// useFakeSync gives g a fakeSync, off.
func useFakeSync(t *testing.T, g *gocast) *fakeSync {
	t.Helper()
	f := &fakeSync{g: g, now: notesNow}
	oldNow, oldAfter := sysSyncNow, sysSyncAfter
	t.Cleanup(func() { sysSyncNow, sysSyncAfter = oldNow, oldAfter })
	sysSyncNow = func() time.Time { return f.now }
	sysSyncAfter = func(d time.Duration, fn func()) func() {
		tm := &fakeTimer{at: f.now.Add(d), f: fn}
		f.timers = append(f.timers, tm)
		return func() { tm.stopped = true }
	}
	g.noteSync = f
	return f
}

// say has the sync stand at state, with n notes missing, and tells the
// app.
func (f *fakeSync) say(state notesync.State, n int) {
	f.st = notesync.Status{State: state, Notes: n}
	f.g.syncChanged()
}

// advance moves the clock by d, firing the timers due in order.
func (f *fakeSync) advance(d time.Duration) {
	end := f.now.Add(d)
	for {
		var due *fakeTimer
		for _, tm := range f.timers {
			if !tm.stopped && !tm.at.After(end) && (due == nil || tm.at.Before(due.at)) {
				due = tm
			}
		}
		if due == nil {
			break
		}
		due.stopped = true
		f.now = due.at
		due.f()
	}
	f.now = end
}

// took returns what the sync was asked since the last call.
func (f *fakeSync) took() []string {
	did := f.did
	f.did = nil
	return did
}

// prefsOn is Settings on page, drawn by a tester, over a fakeSync.
func prefsOn(t *testing.T, page string) (*prefsWindow, *ui.Tester, *fakeSync) {
	t.Helper()
	l, _, _ := hotkeyPanel(t, "en")
	g := l.g
	p := makePrefs(g)
	g.prefs = p
	p.page = page
	useFakeUpdater(t, g)
	f := useFakeSync(t, g)
	tt := ui.NewTester(p.view, prefsWidth, prefsHeight)
	tt.Frame()
	return p, tt, f
}

// notesOn has the sync of the notes on.
func notesOn(p *prefsWindow) {
	p.g.settings.SyncNotes = true
	p.on(&p.g.settings.SyncNotes, true).Set(true)
}

// click clicks the element labeled s, and draws what it did.
func click(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
}

func TestSyncSwitch(t *testing.T) {
	// The switch turns the sync on and off at once and is kept; Syncing
	// shows from the click on, and no status once it is off (design.md 4.4).
	p, tt, f := prefsOn(t, pageSync)
	click(t, tt, locales.SyncNotesLabel())
	if got := f.took(); !slices.Equal(got, []string{"on"}) || !savedSettings(t, p.g).SyncNotes {
		t.Fatalf("on: asked %q, saved %v", got, savedSettings(t, p.g).SyncNotes)
	}
	if !tt.HasText(locales.SyncSyncing()) {
		t.Errorf("no status at once: %q", tt.Texts())
	}
	f.say(notesync.Synced, 0)
	f.advance(2 * time.Second)
	tt.Frame()
	if !saysSynced(tt) {
		t.Errorf("not synced: %q", tt.Texts())
	}
	click(t, tt, locales.SyncNotesLabel())
	f.say(notesync.Off, 0)
	tt.Advance(time.Second)
	if got := f.took(); !slices.Equal(got, []string{"off"}) || savedSettings(t, p.g).SyncNotes {
		t.Errorf("off: asked %q, saved %v", got, savedSettings(t, p.g).SyncNotes)
	}
	if saysSynced(tt) || tt.HasText(locales.SyncSyncing()) {
		t.Errorf("a status while off: %q", tt.Texts())
	}
}

func TestSyncStatusButtons(t *testing.T) {
	// Each status that only the user can mend has the button that does it
	// (design.md 4.4's table).
	p, tt, f := prefsOn(t, pageSync)
	var opened []string
	old := sysOpenURL
	sysOpenURL = func(url string) error { opened = append(opened, url); return nil }
	t.Cleanup(func() { sysOpenURL = old })
	notesOn(p)
	for _, c := range []struct {
		state  notesync.State
		button string
		opens  string
		asks   string
	}{
		{notesync.NoDrive, locales.ClipOpenSettings(), accountSettingsURL, ""},
		{notesync.Full, locales.ClipOpenSettings(), accountSettingsURL, ""},
		{notesync.Missing, locales.SyncPutBack(), "", "put back"},
		{notesync.Missing, locales.SyncTrashToo(), "", "trash too"},
		{notesync.Failed, locales.NotesTryAgain(), "", "check"},
	} {
		opened = nil
		f.say(c.state, 3)
		f.advance(10 * time.Second)
		tt.Frame()
		f.took()
		click(t, tt, c.button)
		var opens, asks []string
		if c.opens != "" {
			opens = []string{c.opens}
		}
		if c.asks != "" {
			asks = []string{c.asks}
		}
		if got := f.took(); !slices.Equal(got, asks) || !slices.Equal(opened, opens) {
			t.Errorf("%v, %s: asked %q, opened %q", c.state, c.button, got, opened)
		}
	}
}

func TestSyncTrashed(t *testing.T) {
	// Move to Trash Too says how many notes it moved for 4 s, then how the
	// sync stands again (copy.md 25.2).
	p, tt, f := prefsOn(t, pageSync)
	notesOn(p)
	f.say(notesync.Missing, 12)
	tt.Frame()
	click(t, tt, locales.SyncTrashToo())
	f.say(notesync.Synced, 0)
	f.advance(noticeFor - time.Millisecond)
	tt.Frame()
	if !tt.HasText(locales.SyncTrashed(12)) {
		t.Errorf("not said: %q", tt.Texts())
	}
	f.advance(time.Millisecond)
	tt.Frame()
	if tt.HasText(locales.SyncTrashed(12)) || !saysSynced(tt) {
		t.Errorf("4 s later: %q", tt.Texts())
	}
}

func TestSyncStatusSaid(t *testing.T) {
	// A status is read out as it changes, but not Syncing and Synced by
	// turns, as notes are saved (copy.md 25.6); one that changed while
	// Settings was hidden, as it shows again.
	p, tt, f := prefsOn(t, pageSync)
	notesOn(p)
	f.say(notesync.Synced, 0)
	tt.Frame()
	tt.UseScreenReader()
	tt.Announcements()
	stand := func(state notesync.State) []string {
		f.say(state, 0)
		f.advance(10 * time.Second)
		tt.Frame()
		tt.Frame()
		return tt.Announcements()
	}
	if got := append(stand(notesync.Syncing), stand(notesync.Synced)...); len(got) != 0 {
		t.Errorf("between syncing and synced: %q", got)
	}
	if got := stand(notesync.Full); !slices.Equal(got, []string{locales.SyncFull()}) {
		t.Errorf("full: %q", got)
	}
	tt.SetWindowHidden(true)
	if got := stand(notesync.Offline); len(got) != 0 {
		t.Errorf("hidden: %q", got)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	if got := tt.Announcements(); !slices.Equal(got, []string{locales.SyncOffline()}) {
		t.Errorf("shown again: %q", got)
	}
}

// saysSynced reports whether the page has the status Synced: the text under
// the switches begins with the same word.
func saysSynced(tt *ui.Tester) bool {
	return slices.Contains(tt.Texts(), locales.SyncSynced())
}
