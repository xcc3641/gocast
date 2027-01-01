package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/locales"
)

// fakeAsk is the system's question of iCloud Drive: answer answers it.
func fakeAsk(t *testing.T) (times *int, answer func(asked bool, err error)) {
	t.Helper()
	times = new(int)
	var done func(bool, error)
	old := sysAskICloud
	sysAskICloud = func(f func(bool, error)) { *times++; done = f }
	t.Cleanup(func() { sysAskICloud = old })
	return times, func(asked bool, err error) { f := done; done = nil; f(asked, err) }
}

// Refused, the button has the system ask again; the user's no leaves it
// there, and only where no one was asked is System Settings what is left.
func TestAskICloudAgain(t *testing.T) {
	p, tt, f := prefsOn(t, pageSync)
	times, answer := fakeAsk(t)
	var opened []string
	old := sysOpenURL
	sysOpenURL = func(url string) error { opened = append(opened, url); return nil }
	t.Cleanup(func() { sysOpenURL = old })
	no := errors.New("no")
	notesOn(p)
	f.say(notesync.NoPermission, 0)
	f.advance(10 * time.Second)
	tt.Frame()
	if *times != 0 {
		t.Fatal("asks by itself, the switch on for long")
	}

	click(t, tt, locales.SyncAllow())
	if *times != 1 || !tt.HasText(locales.SyncAsking()) || tt.HasText(locales.SyncAllow()) {
		t.Fatalf("asked %d times: %q", *times, tt.Texts())
	}
	answer(true, no)
	tt.Frame()
	if !tt.HasText(locales.SyncRefused()) || !tt.HasText(locales.SyncAllow()) {
		t.Fatalf("a no: %q", tt.Texts())
	}

	click(t, tt, locales.SyncAllow())
	answer(false, no)
	tt.Frame()
	click(t, tt, locales.ClipOpenSettings())
	if !tt.HasText(locales.SyncNoPermission()) || !slices.Equal(opened, []string{filesSettingsURL}) {
		t.Fatalf("no one asked: %q, opened %q", tt.Texts(), opened)
	}

	f.took()
	p.g.askICloud()
	answer(true, nil)
	tt.Frame()
	if got := f.took(); !slices.Equal(got, []string{"check"}) || !tt.HasText(locales.SyncSyncing()) {
		t.Errorf("a yes: %q, %q", got, tt.Texts())
	}
	f.say(notesync.Synced, 0)
	f.advance(2 * time.Second)
	tt.Frame()
	if !saysSynced(tt) {
		t.Errorf("not synced: %q", tt.Texts())
	}
}

// A switch turned on with an old no asks by itself, once; with the user's
// own of just now it does not.
func TestAskICloudTurnedOn(t *testing.T) {
	_, tt, f := prefsOn(t, pageSync)
	times, answer := fakeAsk(t)
	click(t, tt, locales.SyncNotesLabel())
	f.say(notesync.NoPermission, 0)
	if *times != 1 {
		t.Fatalf("an old no: asked %d times", *times)
	}
	answer(true, errors.New("no"))
	f.advance(10 * time.Second)
	if *times != 1 {
		t.Fatalf("asked %d times after the no", *times)
	}

	click(t, tt, locales.SyncNotesLabel()) // off
	f.say(notesync.Off, 0)
	click(t, tt, locales.SyncNotesLabel())
	f.say(notesync.Asking, 0)
	f.advance(3 * time.Second)
	f.say(notesync.NoPermission, 0)
	f.advance(10 * time.Second)
	if *times != 1 {
		t.Error("asks again after the user's no")
	}
}
