package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
)

// The automatic check is due 10 seconds after launch, then a day after
// the last one, which a relaunch remembers (design.md 4.5).
func TestNextCheck(t *testing.T) {
	launched := updateNow
	for _, c := range []struct {
		name      string
		last, now time.Time
		want      time.Time
	}{
		{"never checked", time.Time{}, launched, launched.Add(10 * time.Second)},
		{"a day ago", launched.Add(-25 * time.Hour), launched, launched.Add(10 * time.Second)},
		{"an hour ago", launched.Add(-time.Hour), launched, launched.Add(23 * time.Hour)},
		{"as the app ran", launched.Add(time.Minute), launched.Add(time.Hour), launched.Add(24*time.Hour + time.Minute)},
		{"the clock set back", launched.Add(time.Hour), launched, launched.Add(10 * time.Second)},
	} {
		if got := nextCheck(c.last, launched, c.now); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// updateGocast is a Gocast with no window, its settings in a temporary
// directory, its update service a fake's.
func updateGocast(t *testing.T) (*gocast, *fakeUpdater) {
	t.Helper()
	inLocale(t, "en")
	g := &gocast{dir: t.TempDir()}
	return g, useFakeUpdater(t, g)
}

// savedSettings reads back what Gocast saved.
func savedSettings(t *testing.T, g *gocast) settings.Settings {
	t.Helper()
	s, err := settings.Load(g.settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpdateSchedule(t *testing.T) {
	g, f := updateGocast(t)
	g.settings.SetAutoRelaunches(false) // the checks' timers alone
	u := f.u
	u.schedule()
	if want := updateNow.Add(firstCheckAfter); !f.nextTimer().Equal(want) {
		t.Fatalf("first check at %v, want %v", f.nextTimer(), want)
	}
	f.advance(9 * time.Second)
	if f.checks != 0 {
		t.Fatal("checked before 10 seconds")
	}
	f.advance(time.Second)
	f.settle()
	if f.checks != 1 || !savedSettings(t, g).UpdatesChecked.Equal(f.now) {
		t.Fatalf("10 seconds: %d checks, last %v", f.checks, savedSettings(t, g).UpdatesChecked)
	}
	// Nothing new: nothing said, the next check a day later.
	if u.about() != (aboutStatus{button: aboutCheck}) || u.ready != "" {
		t.Errorf("up to date, unasked: %+v", u.about())
	}
	if want := f.now.Add(checkEvery); !f.nextTimer().Equal(want) {
		t.Errorf("next check at %v, want %v", f.nextTimer(), want)
	}

	// A day later, a new version: downloaded and installed at once.
	f.found = "0.2.0"
	f.advance(checkEvery)
	if u.phase != updateChecking {
		t.Fatalf("a day later: phase %v", u.phase)
	}
	f.next()
	if f.checks != 2 || u.phase != updateDownloading || u.about().text != "Downloading 0.2.0…" {
		t.Errorf("downloading: %+v", u.about())
	}
	f.next()
	if u.ready != "0.2.0" || !slices.Equal(f.installs, []string{"0.2.0"}) || u.about().button != aboutRelaunch {
		t.Errorf("installed: %q, %q, %+v", u.ready, f.installs, u.about())
	}
	// It goes on checking: the same version again is not downloaded again,
	// a newer one is, and takes its place.
	f.advance(checkEvery)
	f.settle()
	if f.checks != 3 || len(f.installs) != 1 || u.ready != "0.2.0" {
		t.Errorf("same again: %d checks, %q", f.checks, f.installs)
	}
	f.found = "0.2.1"
	f.advance(checkEvery)
	f.settle()
	if u.ready != "0.2.1" || !slices.Equal(f.installs, []string{"0.2.0", "0.2.1"}) {
		t.Errorf("newer: %q, %q", u.ready, f.installs)
	}

	// Asleep, the timer counted nothing: waking a day after the last
	// check, it checks.
	checks := f.checks
	f.now = f.now.Add(25 * time.Hour)
	u.schedule()
	f.settle()
	if f.checks != checks+1 {
		t.Errorf("woken a day later: %d checks", f.checks-checks)
	}
	// Woken sooner, it waits for the day.
	f.now = f.now.Add(time.Hour)
	u.schedule()
	if f.checks != checks+1 || !f.nextTimer().Equal(f.now.Add(23*time.Hour)) {
		t.Errorf("woken an hour later: %d checks, next %v", f.checks-checks, f.nextTimer())
	}
}

// Relaunched (or launched again) within a day of the last check, Gocast
// waits for the day; failures are not said and wait for the next check.
func TestUpdateScheduleRemembers(t *testing.T) {
	g, f := updateGocast(t)
	g.settings.UpdatesChecked = updateNow.Add(-2 * time.Hour)
	f.checkErr = errors.New("offline")
	f.u.schedule()
	if want := updateNow.Add(22 * time.Hour); !f.nextTimer().Equal(want) {
		t.Fatalf("next check at %v, want %v", f.nextTimer(), want)
	}
	f.advance(22 * time.Hour)
	f.settle()
	if f.checks != 1 || f.u.about() != (aboutStatus{button: aboutCheck}) {
		t.Errorf("failed unasked: %d checks, %+v", f.checks, f.u.about())
	}
	f.checkErr, f.found, f.installErr = nil, "0.2.0", errors.New("offline")
	f.advance(checkEvery)
	f.settle()
	if f.checks != 2 || f.u.ready != "" || f.u.about() != (aboutStatus{button: aboutCheck}) {
		t.Errorf("download failed unasked: %q, %+v", f.u.ready, f.u.about())
	}
}

// Off, 自动检查更新 checks only as asked, and downloads what it finds;
// the version ready stays ready as it is switched (design.md 4.5).
func TestUpdateAutoOff(t *testing.T) {
	g, f := updateGocast(t)
	g.settings.SetAutoRelaunches(false) // the checks' timers alone
	g.setAutoUpdates(false)
	if savedSettings(t, g).AutoUpdates() {
		t.Fatal("off: not saved")
	}
	f.u.schedule()
	f.advance(48 * time.Hour)
	if f.checks != 0 || len(f.timers) != 0 {
		t.Fatalf("off: %d checks, %d timers", f.checks, len(f.timers))
	}
	f.found = "0.2.0"
	f.u.check(true)
	f.settle()
	if f.checks != 1 || f.u.ready != "0.2.0" {
		t.Fatalf("asked: %d checks, ready %q", f.checks, f.u.ready)
	}
	if len(f.timers) != 0 {
		t.Error("asked, off: the next check armed")
	}

	// On: armed a day after the check asked for.
	g.setAutoUpdates(true)
	if !savedSettings(t, g).AutoUpdates() || !f.nextTimer().Equal(f.now.Add(checkEvery)) {
		t.Errorf("on: saved %v, next %v", savedSettings(t, g).AutoUpdates(), f.nextTimer())
	}
	g.setAutoUpdates(false)
	if f.nextTimer() != (time.Time{}) || f.u.readyVersion() != "0.2.0" {
		t.Errorf("off again: next %v, ready %q", f.nextTimer(), f.u.readyVersion())
	}
}

// A check asked for while one runs joins it: About says what it found.
// 已是最新版本 goes after 4 seconds; a failure stays until the next
// check begins.
func TestUpdateAsked(t *testing.T) {
	_, f := updateGocast(t)
	u := f.u
	u.schedule()
	f.advance(firstCheckAfter) // the background check, under way
	if u.about().text != "Checking…" || u.about().button != aboutCheckOff {
		t.Fatalf("checking: %+v", u.about())
	}
	u.check(true)
	f.settle()
	if f.checks != 1 {
		t.Fatalf("joined: %d checks", f.checks)
	}
	if st := u.about(); st.text != "You’re up to date" || st.icon != "checkmark.circle" || st.button != aboutCheck {
		t.Errorf("up to date: %+v", st)
	}
	f.advance(upToDateFor - time.Millisecond)
	if u.about().text == "" {
		t.Error("up to date: gone before 4 seconds")
	}
	f.advance(time.Millisecond)
	if u.about().text != "" {
		t.Errorf("up to date after 4 seconds: %+v", u.about())
	}

	f.checkErr = errors.New("offline")
	u.check(true)
	f.settle()
	if st := u.about(); st.text != "Couldn’t check for updates. Gocast will try again later." || st.icon != "exclamationmark.triangle" || st.button != aboutCheck {
		t.Errorf("failed: %+v", st)
	}
	f.advance(time.Minute)
	if u.about().text == "" {
		t.Error("failed: gone")
	}
	f.checkErr, f.found, f.installErr = nil, "0.2.0", errors.New("offline")
	u.check(true)
	if u.about().text != "Checking…" {
		t.Errorf("checking again: %+v", u.about())
	}
	f.settle()
	if st := u.about(); st.text != "Couldn’t finish downloading. Gocast will try again later." || u.ready != "" {
		t.Errorf("download failed: %+v", st)
	}
	f.installErr = nil
	u.check(true)
	f.settle()
	if st := u.about(); st != (aboutStatus{button: aboutRelaunch, text: "0.2.0 is ready", version: "0.2.0", say: true}) {
		t.Errorf("ready: %+v", st)
	}
}

// A build that can't update itself checks nothing, and About says why;
// so does one whose check says updates are off.
func TestUpdateUnavailable(t *testing.T) {
	_, f := updateGocast(t)
	f.u.enabled, f.u.dev = false, true
	f.u.schedule()
	f.u.check(true)
	f.advance(48 * time.Hour)
	if f.checks != 0 {
		t.Errorf("dev build: %d checks", f.checks)
	}
	if st := f.u.about(); st.text != "Development builds don’t update themselves." || st.button != aboutCheckOff {
		t.Errorf("dev build: %+v", st)
	}
	f.u.dev = false
	if st := f.u.about(); st.text != "Gocast can’t update itself here. If you installed it another way, update it there." || st.icon != "info.circle" {
		t.Errorf("can't: %+v", st)
	}

	_, f = updateGocast(t)
	f.checkErr = mygo.ErrUpdatesDisabled
	f.u.check(true)
	f.settle()
	if f.u.enabled || f.u.about().button != aboutCheckOff || len(f.timers) != 0 {
		t.Errorf("disabled as checked: %+v, %d timers", f.u.about(), len(f.timers))
	}
}

// Relaunch relaunches once; the quit canceled, it can again.
func TestUpdateRelaunch(t *testing.T) {
	_, f := updateGocast(t)
	f.u.relaunch()
	if f.relaunches != 0 {
		t.Fatal("relaunched with nothing ready")
	}
	f.ready("0.2.0")
	if v, relaunching := f.u.pill(); v != "0.2.0" || relaunching {
		t.Errorf("pill: %q, %v", v, relaunching)
	}
	f.u.relaunch()
	f.u.relaunch()
	if v, relaunching := f.u.pill(); f.relaunches != 1 || v != "0.2.0" || !relaunching {
		t.Errorf("relaunching: %d, %q, %v", f.relaunches, v, relaunching)
	}
	f.u.quitCanceled()
	f.u.relaunch()
	if f.relaunches != 2 {
		t.Errorf("after a quit canceled: %d", f.relaunches)
	}
}

// updatePrefs is Settings on page, over updatePanel's Gocast without a
// version ready.
func updatePrefs(t *testing.T, locale, page string) (*prefsWindow, *ui.Tester, *fakeUpdater) {
	t.Helper()
	p, tt, _ := hotkeyPrefs(t, locale)
	f := useFakeUpdater(t, p.g)
	// General's terminal sizes: of a work area as a shown panel's, not the
	// screen's.
	p.g.term = &termPanel{g: p.g, shown: true, wa: mygo.Rectangle{Width: 1512, Height: 944}}
	p.page = page
	p.autoUpdate.Set(p.g.settings.AutoUpdates())
	p.autoRelaunch.Set(p.g.settings.AutoRelaunches())
	p.changed()
	tt.Frame()
	return p, tt, f
}

// The switch 「自动检查更新」 in General is settings.json's, and arms or
// stops the checks.
func TestAutoUpdateSwitch(t *testing.T) {
	p, tt, f := updatePrefs(t, "en", pageGeneral)
	f.u.schedule()
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Check for updates automatically")
	if !ok || !p.autoUpdate.Peek() {
		t.Fatalf("switch: %+v, %v", sw, ok)
	}
	tt.ClickAt(sw.Bounds.Center())
	tt.Frame()
	if p.g.settings.AutoUpdates() || savedSettings(t, p.g).AutoUpdates() || f.nextTimer() != (time.Time{}) {
		t.Errorf("off: %v, next %v", p.g.settings.AutoUpdates(), f.nextTimer())
	}
	tt.ClickAt(sw.Bounds.Center())
	tt.Frame()
	if !savedSettings(t, p.g).AutoUpdates() || f.nextTimer() == (time.Time{}) {
		t.Errorf("on again: next %v", f.nextTimer())
	}
}

// A version ready relaunches by itself, once, when no window of Gocast's
// shows and the Mac has been left alone for two minutes, waiting as long
// as it takes; the version is written down for 已更新到 (design.md 4.5).
func TestAutoRelaunch(t *testing.T) {
	g, f := updateGocast(t)
	f.idle = time.Hour
	f.advance(time.Hour)
	if f.relaunches != 0 || f.nextTimer() != (time.Time{}) {
		t.Fatalf("nothing ready: %d relaunches, next %v", f.relaunches, f.nextTimer())
	}

	f.ready("0.2.0")
	f.showing = true
	f.advance(3 * time.Hour)
	if f.relaunches != 0 {
		t.Fatal("relaunched over a window showing")
	}
	f.showing, f.idle = false, autoIdle-time.Second
	f.advance(3 * time.Hour)
	if f.relaunches != 0 {
		t.Fatal("relaunched with the Mac in use")
	}
	f.idle = autoIdle
	f.advance(autoEvery)
	if f.relaunches != 1 || savedSettings(t, g).UpdatedTo != "0.2.0" {
		t.Fatalf("left alone: %d relaunches, updatedTo %q", f.relaunches, savedSettings(t, g).UpdatedTo)
	}
	if _, relaunching := f.u.pill(); !relaunching {
		t.Error("not relaunching")
	}
	f.advance(time.Hour)
	if f.relaunches != 1 {
		t.Errorf("relaunched again as it quits: %d", f.relaunches)
	}

	// The quit canceled (an app or an unsaved note asked): no update after
	// all, and it waits again, ten minutes at least, rather than asking
	// again at once.
	f.u.quitCanceled()
	if savedSettings(t, g).UpdatedTo != "" {
		t.Error("canceled: updatedTo kept")
	}
	f.advance(autoRetry - time.Second)
	if f.relaunches != 1 {
		t.Fatalf("canceled: relaunched again after %v", autoRetry-time.Second)
	}
	f.advance(autoEvery)
	if f.relaunches != 2 {
		t.Errorf("canceled: %d relaunches after %v", f.relaunches, autoRetry)
	}
}

// GOCAST_UPDATE_IDLE shortens how long the Mac must be left alone before
// Gocast relaunches by itself, never lengthens it, and lets no window
// showing be closed; what is no time changes nothing.
func TestAutoRelaunchSooner(t *testing.T) {
	for env, want := range map[string]time.Duration{"5s": 5 * time.Second, "1h": autoIdle, "0s": autoIdle, "-5s": autoIdle, "soon": autoIdle} {
		t.Setenv("GOCAST_UPDATE_IDLE", env)
		_, f := updateGocast(t)
		f.ready("0.2.0")
		f.idle = want - time.Second
		f.advance(time.Hour)
		if f.relaunches != 0 {
			t.Errorf("%s: relaunched after %v alone", env, f.idle)
		}
		f.idle, f.showing = want, true
		f.advance(time.Hour)
		if f.relaunches != 0 {
			t.Errorf("%s: relaunched over a window showing", env)
		}
		f.showing = false
		f.advance(min(want, autoEvery))
		if f.relaunches != 1 {
			t.Errorf("%s: %d relaunches after %v alone", env, f.relaunches, want)
		}
	}
}

// Relaunching by itself waits for a check or download to end, and is
// never done with either switch off or in a build that can't update
// itself; switched on while a version is ready, it is armed (design.md
// 4.4, 4.5). Relaunch, chosen, writes no version down.
func TestAutoRelaunchOff(t *testing.T) {
	g, f := updateGocast(t)
	f.idle = time.Hour
	g.setAutoRelaunch(false)
	if savedSettings(t, g).AutoRelaunches() {
		t.Fatal("off: not saved")
	}
	f.ready("0.2.0")
	f.advance(23 * time.Hour)
	if f.relaunches != 0 {
		t.Fatal("relaunched, switched off")
	}
	g.setAutoUpdates(false)
	g.setAutoRelaunch(true)
	f.advance(23 * time.Hour)
	if f.relaunches != 0 || len(f.timers) != 0 {
		t.Fatalf("relaunched, checks off: %d, %d timers", f.relaunches, len(f.timers))
	}
	f.u.enabled = false
	g.setAutoUpdates(true)
	f.advance(time.Hour)
	if f.relaunches != 0 {
		t.Fatal("relaunched, can't update")
	}

	f.u.enabled = true
	f.found = "0.2.1"
	f.u.check(false) // under way
	f.advance(autoEvery)
	if f.relaunches != 0 {
		t.Fatal("relaunched, checking")
	}
	f.settle()
	f.u.autoChanged() // switched on, as in Settings
	f.advance(autoEvery)
	if f.relaunches != 1 || savedSettings(t, g).UpdatedTo != "0.2.1" {
		t.Errorf("on: %d relaunches, updatedTo %q", f.relaunches, savedSettings(t, g).UpdatedTo)
	}

	g, f = updateGocast(t)
	f.ready("0.2.0")
	f.u.relaunch()
	if f.relaunches != 1 || savedSettings(t, g).UpdatedTo != "" {
		t.Errorf("chosen: %d relaunches, updatedTo %q", f.relaunches, savedSettings(t, g).UpdatedTo)
	}
}

// Relaunching by itself waits, the Mac left alone, while quitting would
// get in the way: an alert or a menu of Gocast's open, a note not written
// (whose alert would come unasked) (design.md 4.5).
func TestAutoRelaunchWaits(t *testing.T) {
	for _, c := range []struct {
		name       string
		busy, free func(g *gocast, f *fakeUpdater)
	}{
		{"alert or menu", func(_ *gocast, f *fakeUpdater) { f.modal = true }, func(_ *gocast, f *fakeUpdater) { f.modal = false }},
		{"unsaved note", func(g *gocast, _ *fakeUpdater) {
			g.notes = newNotesState(g, filepath.Join(g.dir, "Notes"))
			g.notes.cur = &noteDoc{text: "half", ver: 2, saved: 1}
		}, func(g *gocast, _ *fakeUpdater) { g.notes.cur.saved = g.notes.cur.ver }},
	} {
		g, f := updateGocast(t)
		f.idle = time.Hour
		c.busy(g, f)
		f.ready("0.2.0")
		f.advance(3 * time.Hour)
		if f.relaunches != 0 {
			t.Fatalf("%s: relaunched", c.name)
		}
		c.free(g, f)
		f.advance(autoEvery)
		if f.relaunches != 1 {
			t.Errorf("%s: %d relaunches once over", c.name, f.relaunches)
		}
	}
}

// The Mac awake again, relaunching by itself waits a look afresh, rather
// than going by one from before it slept, as Power.OnResume tells; a timer
// stopped as it fired does nothing; relaunching, no check runs, and the
// quit canceled, the checks are armed again (design.md 4.5).
func TestAutoRelaunchTimers(t *testing.T) {
	_, f := updateGocast(t)
	f.idle = time.Hour
	f.ready("0.2.0")

	// A timer stopped after it fired, its run waiting on the main thread.
	var fired func()
	after := f.u.after
	f.u.after = func(d time.Duration, fn func()) func() {
		fired = fn
		return after(d, func() {})
	}
	f.u.armAuto()
	f.u.after = after
	f.u.armAuto() // as woke, autoChanged or a canceled quit do
	fired()
	if f.relaunches != 0 {
		t.Fatal("a stopped timer relaunched")
	}

	f.advance(autoEvery - 10*time.Second) // the next look in 10 seconds
	f.u.woke()
	f.advance(autoEvery - time.Second)
	if f.relaunches != 0 {
		t.Fatal("relaunched within a look of waking")
	}
	f.advance(time.Second)
	if f.relaunches != 1 {
		t.Fatalf("%d relaunches a look after waking", f.relaunches)
	}

	if !f.nextTimer().IsZero() { // the next check's too
		t.Errorf("relaunching: a timer at %v", f.nextTimer())
	}
	checks := f.checks
	f.u.check(true)
	f.u.schedule()
	if !f.nextTimer().IsZero() {
		t.Errorf("relaunching: a timer at %v", f.nextTimer())
	}
	f.advance(48 * time.Hour)
	if f.checks != checks || f.u.phase != updateIdle {
		t.Errorf("relaunching: checked")
	}
	f.u.quitCanceled() // the check two days late, at once
	if f.u.phase != updateChecking {
		t.Error("canceled: no check")
	}
	f.settle()
}

// The Mac slept between two looks when the wall clock went on further
// than the monotonic one; times without the monotonic reading never tell.
func TestSleptSince(t *testing.T) {
	now := time.Now()
	if sleptSince(now, now.Add(time.Hour)) {
		t.Error("monotonic: slept")
	}
	if sleptSince(time.Time{}, now) || sleptSince(updateNow, updateNow.Add(time.Hour)) {
		t.Error("no reading: slept")
	}
}

// 自动重新打开以更新 is settings.json's, and dimmed, its value kept,
// while 自动检查更新 is off (design.md 4.4).
func TestAutoRelaunchSwitch(t *testing.T) {
	p, tt, _ := updatePrefs(t, "en", pageGeneral)
	click := func() {
		t.Helper()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, "Relaunch automatically to update")
		if !ok {
			t.Fatal("no switch")
		}
		tt.ClickAt(sw.Bounds.Center())
		tt.Frame()
	}
	click()
	if p.autoRelaunch.Peek() || savedSettings(t, p.g).AutoRelaunches() {
		t.Fatal("off: not saved")
	}
	p.g.setAutoUpdates(false)
	p.autoUpdate.Set(false)
	tt.Frame()
	click()
	if p.autoRelaunch.Peek() || p.g.settings.AutoRelaunches() {
		t.Error("dimmed: switched")
	}
	p.g.setAutoUpdates(true)
	p.autoUpdate.Set(true)
	tt.Frame()
	click()
	if !p.autoRelaunch.Peek() || !savedSettings(t, p.g).AutoRelaunches() {
		t.Error("on again: not saved")
	}
}

// The version relaunched to by itself is said once, the first time the
// search panel shows more than its search bar, not in the clipboard
// view; one that did not take is cleared, saying nothing (design.md 4.5).
func TestUpdatedPill(t *testing.T) {
	l, tt := panelTester(t)
	g := l.g
	g.dir = t.TempDir()
	g.settings.UpdatedTo = "0.4.0"
	if v := g.takeUpdated("0.3.9"); v != "" || savedSettings(t, g).UpdatedTo != "" || g.settings.UpdatedTo != "" {
		t.Fatalf("did not take: %q", v)
	}
	g.settings.UpdatedTo = "v0.4.0"
	if v := g.takeUpdated("0.4.0+3a1f"); v != "v0.4.0" {
		t.Fatalf("v0.4.0 is 0.4.0+3a1f: %q", v)
	}
	g.settings.UpdatedTo = "0.4.0"
	g.saveSettings()
	l.updated = g.takeUpdated("0.4.0")
	if l.updated != "0.4.0" {
		t.Fatalf("took: %q", l.updated)
	}

	l.enterClip(pasteTarget{}, false)
	tt.Frame()
	if l.notice != "" || l.updated == "" {
		t.Fatalf("clipboard view: %q", l.notice)
	}
	l.leave(clipNow)
	g.settings.SearchOnly = true
	l.enterSearch(clipNow)
	tt.Frame()
	if l.notice != "" {
		t.Fatalf("search bar alone: %q", l.notice)
	}
	l.notice = "Shortcut removed" // a notice showing keeps it for later
	l.move(1)                     // Down: the suggestions
	tt.Frame()
	if l.notice != "Shortcut removed" || l.updated == "" {
		t.Fatalf("over a notice: %q", l.notice)
	}
	l.leave(clipNow)
	l.enterSearch(clipNow.Add(time.Hour))
	l.move(1)
	tt.Frame()
	if l.notice != "Updated to 0.4.0" || savedSettings(t, g).UpdatedTo != "" {
		t.Fatalf("expanded: %q, saved %q", l.notice, savedSettings(t, g).UpdatedTo)
	}
	if !slices.Contains(tt.Announcements(), "Updated to 0.4.0") {
		t.Errorf("not read out: %q", tt.Announcements())
	}
	l.leave(clipNow)
	l.enterSearch(clipNow.Add(time.Hour))
	tt.Frame()
	if l.notice != "" {
		t.Errorf("again: %q", l.notice)
	}
}

// The time between two checks goes by the clock on the wall: the one Go adds
// to time.Now stands still while the Mac sleeps, and a laptop closed most of
// the day was days late.
func TestUpdateCheckCountsTimeAsleep(t *testing.T) {
	g, f := updateGocast(t)
	f.now = time.Now()
	f.u.check(false)
	f.settle()
	if s := g.settings.UpdatesChecked.String(); strings.Contains(s, " m=") {
		t.Errorf("the check's time has the clock that stops asleep: %s", s)
	}
	if s := nextCheck(time.Now(), time.Now(), time.Now().Add(time.Hour)).String(); strings.Contains(s, " m=") {
		t.Errorf("the next check's time has the clock that stops asleep: %s", s)
	}
	// Set back since Gocast launched, the clock does not put it off.
	now := time.Now()
	if due := nextCheck(now.Add(time.Hour), now.Add(time.Hour), now); due.After(now) {
		t.Errorf("the clock set back: due only at %v, now %v", due, now)
	}
}
