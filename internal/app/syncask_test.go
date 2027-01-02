package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/locales"
)

// fakeAsk stands in for what Allow Access… asks of the system: forgets
// fails with *err, and reopened is how often Gocast opened again.
func fakeAsk(t *testing.T) (reopened *int, err *error, again *bool) {
	t.Helper()
	reopened, err, again = new(int), new(error), new(bool)
	oldForget, oldOpen, oldAgain := sysForgetICloud, sysReopenToAsk, sysReopenedToAsk
	t.Cleanup(func() { sysForgetICloud, sysReopenToAsk, sysReopenedToAsk = oldForget, oldOpen, oldAgain })
	sysForgetICloud = func(done func(error)) { done(*err) }
	sysReopenToAsk = func() { *reopened++ }
	sysReopenedToAsk = func() bool { return *again }
	return reopened, err, again
}

// Refused, Allow Access… opens Gocast again for the system to ask, and
// System Settings is offered only where the system can't be made to.
func TestAskICloudAgain(t *testing.T) {
	p, tt, f := prefsOn(t, pageSync)
	reopened, err, _ := fakeAsk(t)
	var opened []string
	old := sysOpenURL
	sysOpenURL = func(url string) error { opened = append(opened, url); return nil }
	t.Cleanup(func() { sysOpenURL = old })
	notesOn(p)
	f.say(notesync.NoPermission, 0)
	f.advance(10 * time.Second)
	tt.Frame()
	click(t, tt, locales.SyncAllow())
	if *reopened != 1 {
		t.Fatalf("opened again %d times", *reopened)
	}

	*err = errors.New("no such bundle")
	click(t, tt, locales.SyncAllow())
	tt.Frame()
	click(t, tt, locales.ClipOpenSettings())
	if *reopened != 1 || !tt.HasText(locales.SyncNoPermission()) || !slices.Equal(opened, []string{filesSettingsURL}) {
		t.Fatalf("opened again %d times, %q, opened %q", *reopened, tt.Texts(), opened)
	}
}

// Opened again by Allow Access…: the user's no leaves the button there, and
// goes on doing so as the sync looks again; refused with no one asked, it
// gives way to System Settings.
func TestAskICloudReopened(t *testing.T) {
	for _, c := range []struct {
		name  string
		takes time.Duration
		want  string
	}{
		{"the user says no", 3 * time.Second, locales.SyncAllow()},
		{"no one is asked", 10 * time.Millisecond, locales.ClipOpenSettings()},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, tt, f := prefsOn(t, pageSync)
			_, _, again := fakeAsk(t)
			*again = true
			notesOn(p)
			for _, takes := range []time.Duration{c.takes, 10 * time.Millisecond} {
				f.say(notesync.Asking, 0)
				f.advance(takes)
				f.say(notesync.NoPermission, 0)
				f.advance(10 * time.Second)
				tt.Frame()
				if !tt.HasText(c.want) {
					t.Errorf("no %q: %q", c.want, tt.Texts())
				}
			}
		})
	}
}
