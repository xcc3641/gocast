package app

// updates.go keeps Gocast up to date without a window (design.md 4.5),
// with MyGo's updater itself rather than its plugin: it checks in the
// background while 「自动检查更新」 is on, 10 seconds after launch and
// then once a day, and downloads and installs a newer version at once,
// which runs once Gocast relaunches or at its next launch. Once it is
// ready, four places say so: the pill at the bottom left of the search
// panel, the first of Gocast's own rows under an empty query, the tray
// menu's line in place of 检查更新…, and the status line of Settings ›
// About, where 检查更新 checks on the page. With 自动重新打开以更新 on
// too, Gocast relaunches into it by itself once it disturbs no one: none
// of its windows, alerts or menus showing, no Keep Awake, no note unsaved,
// the Mac left alone for two minutes; the search panel then says 已更新到
// once (sayUpdated).

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

const (
	// firstCheckAfter is how long after launch the first automatic check
	// comes, and checkEvery how long after a check the next one does.
	firstCheckAfter = 10 * time.Second
	checkEvery      = 24 * time.Hour
	// upToDateFor is how long About says 已是最新版本.
	upToDateFor = 4 * time.Second

	// A version ready relaunches by itself (design.md 4.5) once the
	// keyboard and the mouse have been left alone for autoIdle, none of
	// Gocast's windows showing; it looks again every autoEvery till then
	// (afresh as the Mac wakes), and, the quit of one canceled, no sooner
	// than autoRetry later.
	autoIdle  = 2 * time.Minute
	autoEvery = 30 * time.Second
	autoRetry = 10 * time.Minute

	// relaunchedArg tells a Gocast that relaunched to update that it did:
	// it shows nothing as it opens, as at login (design.md 4.5).
	relaunchedArg = "--relaunched"
)

// foundUpdate is a newer version than the one running, which Check found,
// and how to install it.
type foundUpdate struct {
	version string
	install func(ctx context.Context) error
}

// MyGo's updater, which tests replace (helpers_test.go): whether this
// build can update itself, whether it is a development build, checking
// for a newer version, and relaunching into it.
var (
	sysUpdatesEnabled = func() bool { return mygo.Updater.Enabled() }
	sysDevBuild       = func() bool { return mygo.IsDev() || mygo.App.Version() == "" }
	sysCheckUpdate    = func(ctx context.Context) (*foundUpdate, error) {
		up, err := mygo.Updater.Check(ctx)
		if err != nil || up == nil {
			return nil, err
		}
		// Install downloads the delta or the archive, checks its signature
		// and stages the new bundle, which replaces Gocast's once it has
		// exited; installing another later stages that one instead.
		return &foundUpdate{version: up.Version, install: func(ctx context.Context) error {
			return up.Install(ctx, nil)
		}}, nil
	}
	sysRelaunch = func() { mygo.App.Relaunch(relaunchedArg) }
	// How long ago the keyboard or the mouse was last used, whether any
	// of Gocast's windows shows, and whether one of its alerts, open
	// panels or menus is open: what relaunching by itself waits on.
	sysIdleTime      = systemIdle
	sysWindowShowing = func(g *gocast) bool { return g.windowShowing() }
	sysModal         = systemModal
)

// relaunched reports whether this Gocast relaunched to update.
func relaunched() bool { return slices.Contains(os.Args[1:], relaunchedArg) }

// updatePhase is what the update service does.
type updatePhase int

const (
	updateIdle updatePhase = iota
	updateChecking
	updateDownloading
)

// updateResult is what a check the user asked for ended with, which About
// says.
type updateResult int

const (
	resultNone updateResult = iota
	resultUpToDate
	resultCheckFailed
	resultDownloadFailed
)

// updateService checks for updates and installs them. Its fields are read
// and changed on the main thread; checks and installs run on goroutines,
// which post their results back.
type updateService struct {
	g *gocast
	// post runs a function on the main thread; after runs one there in a
	// while, and returns what stops it; now is the time. Tests replace
	// them.
	post  func(func())
	after func(time.Duration, func()) (stop func())
	now   func() time.Time

	// enabled: this build can update itself (MyGo's Updater.Enabled);
	// dev: it is a development build, which About says when it can't.
	enabled, dev bool
	launched     time.Time
	stopTimer    func() // the timer of the next automatic check, or nil

	phase   updatePhase
	version string // the version downloading
	// asked: the user asked for the check under way (About's button, the
	// tray), or joined it; only then does About say what it found.
	asked     bool
	result    updateResult
	resultGen int
	// ready is the version installed, which runs once Gocast relaunches,
	// or "".
	ready       string
	relaunching bool
	// auto: the relaunch under way is one by itself (autoRelaunch);
	// autoStop stops the timer that looks whether it may, or is nil, and
	// autoGen counts the timers armed, so that one stopped as it fired
	// does nothing; autoArmed is when the last was armed; autoAfter is
	// when it may again, after the quit of one canceled.
	auto      bool
	autoStop  func()
	autoGen   int
	autoArmed time.Time
	autoAfter time.Time
	// The pill: closed with its × for this run; announced once.
	pillClosed, pillSaid bool
}

func newUpdateService(g *gocast, now time.Time) *updateService {
	u := &updateService{g: g, launched: now, now: time.Now}
	u.post = func(f func()) { g.launcher.win.Update(f) }
	u.after = func(d time.Duration, f func()) func() {
		t := time.AfterFunc(d, func() { u.post(f) })
		return func() { t.Stop() }
	}
	u.enabled = sysUpdatesEnabled()
	u.dev = !u.enabled && sysDevBuild()
	return u
}

// start arms the first automatic check, and checks again as the Mac wakes
// when the last check is a day old (design.md 4.5): the timer counts no
// time asleep.
func (u *updateService) start() {
	u.schedule()
	mygo.Power.OnResume(func() {
		u.post(func() {
			u.schedule()
			u.woke()
		})
	})
	mygo.App.OnQuitCanceled(u.quitCanceled)
}

// woke takes the Mac awake again: relaunching by itself waits autoEvery
// afresh, then looks at the idle time again, rather than going by a timer
// armed before it slept, which may fire in the first seconds of a dark
// wake (Power Nap).
func (u *updateService) woke() { u.armAuto() }

// sleptSince reports whether the Mac slept between then and now: the
// wall clock went on further than the monotonic one, which stops while
// it sleeps, by more than autoEvery (a clock set forward also counts,
// which only waits once more). Times without a monotonic reading (the
// tests') never tell.
func sleptSince(then, now time.Time) bool {
	if then.IsZero() {
		return false
	}
	return now.Round(0).Sub(then.Round(0))-now.Sub(then) > autoEvery
}

// quitCanceled takes the quit of a relaunch canceled (an app asked, the
// user kept it): the pill offers to relaunch again.
// One by itself waits again, autoRetry at least, so that it does not
// ask again and again; it is no update yet, and says nothing next launch.
func (u *updateService) quitCanceled() {
	if !u.relaunching {
		return
	}
	if u.auto {
		u.auto = false
		u.autoAfter = u.now().Add(autoRetry)
		u.g.settings.UpdatedTo = ""
		u.g.saveSettings()
	}
	u.relaunching = false
	u.changed(false)
	u.schedule()
	u.armAuto()
}

// nextCheck is when the automatic check after the one at last is due, in
// a Gocast launched at launched, at now: a day after it, and no sooner
// than 10 seconds after launch, so that relaunching does not check again.
// A last check after now (the clock was set back) counts for none.
func nextCheck(last, launched, now time.Time) time.Time {
	first := launched.Add(firstCheckAfter)
	if last.IsZero() || last.After(now) {
		return first
	}
	if next := last.Add(checkEvery); next.After(first) {
		return next
	}
	return first
}

// schedule arms the timer of the next automatic check, or checks now if
// it is due; none while 「自动检查更新」 is off, a check runs, Gocast
// relaunches, or this build can't update itself.
func (u *updateService) schedule() {
	if u.stopTimer != nil {
		u.stopTimer()
		u.stopTimer = nil
	}
	if !u.enabled || !u.g.settings.AutoUpdates() || u.phase != updateIdle || u.relaunching {
		return
	}
	now := u.now()
	due := nextCheck(u.g.settings.UpdatesChecked, u.launched, now)
	if !due.After(now) {
		u.check(false)
		return
	}
	u.stopTimer = u.after(due.Sub(now), u.schedule)
}

// check checks for a newer version, and installs it; asked: the user
// asked (About's button, the tray), and About says what it found. A check
// asked for while one runs joins it; none while Gocast relaunches.
func (u *updateService) check(asked bool) {
	if !u.enabled || u.relaunching {
		return // About says why; its button is dimmed
	}
	if u.phase != updateIdle {
		u.asked = u.asked || asked
		u.changed(false)
		return
	}
	if u.stopTimer != nil {
		u.stopTimer()
		u.stopTimer = nil
	}
	u.phase, u.asked, u.result = updateChecking, asked, resultNone
	u.g.settings.UpdatesChecked = u.now()
	u.g.saveSettings()
	u.changed(false)
	go func() {
		up, err := sysCheckUpdate(context.Background())
		u.post(func() { u.checked(up, err) })
	}()
}

// checked takes what the check found: a newer version, which it
// downloads, unless it is the one ready.
func (u *updateService) checked(up *foundUpdate, err error) {
	switch {
	case errors.Is(err, mygo.ErrUpdatesDisabled):
		u.enabled, u.dev = false, sysDevBuild()
		u.finish(resultNone)
	case err != nil:
		log.Printf("updates: %v", err)
		u.finish(resultCheckFailed)
	case up == nil:
		u.finish(resultUpToDate)
	case up.version == u.ready:
		u.finish(resultNone) // About says it is ready
	default:
		u.phase, u.version = updateDownloading, up.version
		u.changed(false)
		go func() {
			err := up.install(context.Background())
			u.post(func() { u.installed(up.version, err) })
		}()
	}
}

// installed takes the end of an install: the version is ready, or it
// failed and the next check tries again.
func (u *updateService) installed(version string, err error) {
	if err != nil {
		log.Printf("updates: installing %s: %v", version, err)
		u.finish(resultDownloadFailed)
		return
	}
	u.ready = version
	u.finish(resultNone)
	u.changed(true)
	u.armAuto()
}

// finish ends the check, About saying how if the user asked; 已是最新版本
// for a while.
func (u *updateService) finish(r updateResult) {
	u.phase, u.version = updateIdle, ""
	if u.asked {
		u.result = r
		u.resultGen++
		if r == resultUpToDate {
			gen := u.resultGen
			u.after(upToDateFor, func() {
				if u.resultGen == gen && u.result == resultUpToDate {
					u.result = resultNone
					u.changed(false)
				}
			})
		}
	}
	u.asked = false
	u.changed(false)
	u.schedule()
}

// autoChanged takes 「自动检查更新」 or 「自动重新打开以更新」 switched in
// Settings: on, the next check is armed, and relaunching by itself; off,
// neither is. A version ready stays ready.
func (u *updateService) autoChanged() {
	u.schedule()
	u.armAuto()
}

// autoOn reports whether a version ready relaunches by itself: both
// switches on, in a build that updates itself (design.md 4.4).
func (u *updateService) autoOn() bool {
	s := u.g.settings
	return u.enabled && s.AutoUpdates() && s.AutoRelaunches()
}

// armAuto arms the timer that looks whether Gocast may relaunch by
// itself, autoEvery from now, or when it may again; none while it can't:
// the switches off, nothing ready, relaunching.
func (u *updateService) armAuto() {
	u.stopAuto()
	if !u.autoOn() || u.ready == "" || u.relaunching {
		return
	}
	now := u.now()
	d := max(autoEvery, u.autoAfter.Sub(now))
	gen := u.autoGen
	u.autoArmed = now
	u.autoStop = u.after(d, func() {
		if gen != u.autoGen {
			return // stopped as it fired, its post waiting
		}
		u.autoStop = nil
		u.tryAuto()
	})
}

// stopAuto stops the timer armAuto armed, if any, even one that fired
// already, its run waiting on the main thread.
func (u *updateService) stopAuto() {
	u.autoGen++
	if u.autoStop != nil {
		u.autoStop()
		u.autoStop = nil
	}
}

// tryAuto relaunches by itself if it disturbs no one: no check or
// download under way (which would be lost), nothing of Gocast's in the
// way (disturbs), the keyboard and the mouse left alone for autoIdle;
// else it looks again later, with no deadline. The Mac slept since it
// last looked, it waits autoEvery afresh (woke), whether or not
// Power.OnResume told.
func (u *updateService) tryAuto() {
	if !u.autoOn() || u.ready == "" || u.relaunching {
		return
	}
	now := u.now()
	if sleptSince(u.autoArmed, now) {
		u.woke()
		return
	}
	if u.phase != updateIdle || now.Before(u.autoAfter) || u.disturbs() || sysIdleTime() < autoIdle {
		u.armAuto()
		return
	}
	u.autoRelaunch()
}

// disturbs reports whether relaunching now would get in the way, as Gocast
// quits: a window of Gocast's showing; one of its alerts or open panels,
// or a menu of its (the tray's), open, which quitting would close under
// the user; Keep Awake on, which ends as Gocast quits; a note not written,
// whose 「仍要退出」 alert would come unasked (design.md 4.5).
func (u *updateService) disturbs() bool {
	g := u.g
	return sysWindowShowing(g) || sysModal() || g.awakeActive() || g.notes != nil && g.notes.unsaved()
}

// autoRelaunch relaunches by itself: as relaunch, nothing said, but the
// version written down for the search panel to say 已更新到 once it runs
// (design.md 4.5).
func (u *updateService) autoRelaunch() {
	u.g.settings.UpdatedTo = u.ready
	u.g.saveSettings()
	u.auto = true
	u.relaunch()
}

// relaunch quits Gocast and opens it again, which runs the version ready:
// the pill, its row in the search panel, the tray and About do it alike.
func (u *updateService) relaunch() {
	if u.ready == "" || u.relaunching {
		return
	}
	u.stopAuto()
	if u.stopTimer != nil { // no check as it quits
		u.stopTimer()
		u.stopTimer = nil
	}
	u.relaunching = true
	u.changed(false)
	sysRelaunch()
}

// windowShowing reports whether any of Gocast's windows shows: the search
// panel (or its clipboard view), Settings, the notes, the floating
// terminal. Showing, or about to, or not quite gone, counts.
func (g *gocast) windowShowing() bool {
	visible := func(w *mygo.Window) bool { return w != nil && w.IsVisible() }
	l, p, n, t := g.launcher, g.prefs, g.notes, g.term
	return l != nil && (l.shown || visible(l.win)) ||
		p != nil && visible(p.win) ||
		n != nil && (n.shown || visible(n.win)) ||
		t != nil && (t.shown || visible(t.win))
}

// readyVersion is the version ready, which runs once Gocast relaunches, or
// "": none, or no update service (a test's panel).
func (u *updateService) readyVersion() string {
	if u == nil {
		return ""
	}
	return u.ready
}

// pill is what the search panel's pill shows: the version ready, unless
// closed; relaunching, whatever the pill showed (design.md 4.5).
func (u *updateService) pill() (version string, relaunching bool) {
	if u == nil || u.ready == "" {
		return "", false
	}
	if u.relaunching {
		return u.ready, true
	}
	if u.pillClosed {
		return "", false
	}
	return u.ready, false
}

// changed shows the state where it shows: the search panel, its Gocast
// group again when a version became ready, the tray and Settings.
func (u *updateService) changed(ready bool) {
	g := u.g
	if g.launcher != nil {
		if ready {
			g.launcher.rebuild()
		}
		g.launcher.redraw()
	}
	if ready {
		g.updateTray()
	}
	if g.prefs != nil {
		g.prefs.changed()
	}
}

// checkForUpdates is the tray's 检查更新…: Settings › About, checking
// there (design.md 4.5, 5).
func (g *gocast) checkForUpdates() {
	g.openSettings(pageAbout)
	g.updates.check(true)
}

// setAutoUpdates switches 「自动检查更新」 and saves it.
func (g *gocast) setAutoUpdates(on bool) {
	g.settings.SetAutoUpdates(on)
	g.saveSettings()
	if g.updates != nil {
		g.updates.autoChanged()
	}
}

// setAutoRelaunch switches 「自动重新打开以更新」 and saves it.
func (g *gocast) setAutoRelaunch(on bool) {
	g.settings.SetAutoRelaunches(on)
	g.saveSettings()
	if g.updates != nil {
		g.updates.autoChanged()
	}
}

// canUpdate reports whether this build updates itself: where it can't,
// Settings dims 自动重新打开以更新 (design.md 4.4).
func (u *updateService) canUpdate() bool { return u != nil && u.enabled }

// --- 已更新到 (design.md 4.5) ---

// takeUpdated is the version the search panel says 已更新到 once: the
// one Gocast last relaunched to by itself, if it is the one running, else
// "". One that is not (the update did not take) is cleared at once,
// saying nothing.
func (g *gocast) takeUpdated(running string) string {
	v := g.settings.UpdatedTo
	if v != "" && plainVersion(v) != plainVersion(running) {
		g.settings.UpdatedTo = ""
		g.saveSettings()
		return ""
	}
	return v
}

// plainVersion is a version as the updater's and the app's compare: no
// leading v, no build metadata (+…).
func plainVersion(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	return v
}

// sayUpdated says 已更新到 in the notice capsule, as 已拷贝, fading after
// a few seconds, once the search panel shows its footer: as it shows, or
// expands from its search bar alone (filter calls it). Once: it is
// cleared from the settings as it does. A notice showing keeps it for
// later; not in the clipboard view.
func (l *launcher) sayUpdated() {
	if l.updated == "" || !l.shown || l.clip.open || l.notice != "" || l.targetHeight() <= barHeight {
		return
	}
	v := l.updated
	l.updated = ""
	l.g.settings.UpdatedTo = ""
	// filter may run as a frame builds (the field changed): the file is
	// written after it.
	if l.win != nil {
		l.win.Update(l.g.saveSettings)
	} else {
		l.g.saveSettings()
	}
	l.sayAction(actionNotice{icon: "checkmark.circle", text: locales.UpdateUpdatedPill(plainVersion(v))})
}

// --- About's status line (design.md 4.5, 关于页) ---

// The button of About, over the status line.
const (
	aboutCheck    = iota // 检查更新
	aboutCheckOff        // 检查更新, dimmed
	aboutRelaunch        // 重新打开, the primary button
)

// aboutStatus is what About shows of the updates: its button, and the
// status line under it, with an icon (an SF Symbol, or spinnerIcon), and
// the link to the changes of version, if any. say: read out as it comes.
type aboutStatus struct {
	button     int
	icon, text string
	version    string
	say        bool
}

// spinnerIcon is the status line's spinner, in place of a symbol.
const spinnerIcon = "spinner"

// about is what About shows, as the service stands. A background check
// shows as it runs, but neither 已是最新版本 nor a failure: the user did
// not ask.
func (u *updateService) about() aboutStatus {
	switch {
	case u == nil:
		return aboutStatus{button: aboutCheckOff}
	case !u.enabled && u.dev:
		return aboutStatus{button: aboutCheckOff, icon: "info.circle", text: locales.UpdateDevBuild()}
	case !u.enabled:
		return aboutStatus{button: aboutCheckOff, icon: "info.circle", text: locales.UpdateUnavailable()}
	case u.phase == updateDownloading:
		return aboutStatus{button: aboutCheckOff, icon: spinnerIcon, text: locales.UpdateDownloading(u.version), version: u.version}
	case u.ready != "":
		return aboutStatus{button: aboutRelaunch, text: locales.UpdateReady(u.ready), version: u.ready, say: true}
	case u.phase == updateChecking:
		return aboutStatus{button: aboutCheckOff, icon: spinnerIcon, text: locales.UpdateChecking(), say: true}
	case u.result == resultUpToDate:
		return aboutStatus{button: aboutCheck, icon: "checkmark.circle", text: locales.UpdateUpToDate(), say: true}
	case u.result == resultCheckFailed:
		return aboutStatus{button: aboutCheck, icon: "exclamationmark.triangle", text: locales.UpdateCheckFailed(), say: true}
	case u.result == resultDownloadFailed:
		return aboutStatus{button: aboutCheck, icon: "exclamationmark.triangle", text: locales.UpdateDownloadFailed(), say: true}
	}
	return aboutStatus{button: aboutCheck}
}

// changelogURL is the website's page of the changes of version, in the
// language Gocast shows (design.md 4.5).
func changelogURL(version string) string {
	page := "https://gocast.yichenlab.com/changelog/"
	if strings.HasPrefix(i18n.Locale(), "zh") {
		page = "https://gocast.yichenlab.com/zh/changelog/"
	}
	return page + "#v" + version
}

// The system's link color (design.md 4.5), which keeps 4.5:1 on Settings'
// white and dark surfaces.
var (
	linkLight = style.Hex("#0068DA")
	linkDark  = style.Hex("#419CFF")
)

// The status line's measures: as high as two lines of it, which it
// keeps empty, so that nothing above it moves as it changes; at most as
// wide as aboutStatusWidth.
const (
	aboutStatusHeight = 32
	aboutStatusWidth  = 360
	aboutLine         = 16 // the line height of its 12 pt text
)

// aboutButton is About's button: 检查更新, dimmed while it can't check,
// or 重新打开 once a version is ready, in a slot 24 high.
func (p *prefsWindow) aboutButton(st func() aboutStatus) {
	u := p.g.updates
	ui.Row().Style(style.Height(24), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		ui.Show(func() bool { return st().button == aboutRelaunch }, func() {
			ui.PrimaryButton(locales.UpdateRelaunch()).OnClick(u.relaunch)
		}, func() {
			ui.Button(locales.AboutCheck()).Disabled(func() bool { return st().button == aboutCheckOff }).OnClick(func() { u.check(true) })
		})
	})
}

// statusLook is what the status line shows, a line of its own: one
// showing other words fades as it goes.
type statusLook struct{ icon, text, version string }

// aboutStatusLine is the line under About's button, 32 high whatever it
// says (design.md 4.5); 已是最新版本 fades as it goes.
func (p *prefsWindow) aboutStatusLine(k tokens, st func() aboutStatus) {
	c := ui.Current()
	ui.Watch(st, func(st, _ aboutStatus) {
		if st.say && st.text != p.updateSaid {
			c.Announce(st.text)
		}
		p.updateSaid = ""
		if st.say {
			p.updateSaid = st.text
		}
<<<<<<< v040
		line.Children(func() {
			// The icon on the middle of the first line.
			switch st.icon {
			case "":
			case spinnerIcon:
				ui.Spinner().Style(style.Width(12), style.Height(12), style.NoShrink(true), style.Margin((aboutLine-12)/2, 0, 0, 0))
			default:
				sfsymbols.Symbol(st.icon).Size(12).Color(k.textSecondary).Margin((aboutLine-12)/2, 0, 0, 0)
			}
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(st.text).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary), style.MaxLines(2), style.Shrink(1))
			if st.version != "" {
				// 「 · 」: the dot 4 from either side (the text trims the
				// spaces of " · ").
				ui.Row().Style(style.NoShrink(true), style.Gap(4), style.Margin(0, 0, 0, -2)).Children(func() {
					// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("·").Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary)).AccessHidden(true)
					ui.Link(locales.UpdateWhatsNew(), changelogURL(st.version)).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(link))
				})
=======
	})
	look := func() statusLook { v := st(); return statusLook{v.icon, v.text, v.version} }
	link := style.LightDark(linkLight, linkDark)
	ui.Box().Style(style.Height(aboutStatusHeight), style.Width(aboutStatusWidth), style.NoShrink(true), style.Margin(8, 0, 0, 0)).Children(func() {
		ui.DynamicOn(look, func(st statusLook) {
			if st.text == "" {
				return
>>>>>>> mygo1
			}
			line := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.Center), style.Align(style.Start), style.Gap(6),
				style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, ExitDuration: 150 * time.Millisecond})).Role(ui.RoleStatus)
			line.Children(func() {
				// The icon on the middle of the first line.
				switch st.icon {
				case "":
				case spinnerIcon:
					ui.Spinner().Style(style.Width(12), style.Height(12), style.NoShrink(true), style.Margin((aboutLine-12)/2, 0, 0, 0))
				default:
					sfsymbols.Symbol(st.icon).Size(12).Color(k.textSecondary).Style(style.Margin((aboutLine-12)/2, 0, 0, 0))
				}
				ui.Text(st.text).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary), style.MaxLines(2), style.Shrink(1))
				if st.version != "" {
					// 「 · 」: the dot 4 from either side (the text trims the
					// spaces of " · ").
					ui.Row().Style(style.NoShrink(true), style.Gap(4), style.Margin(0, 0, 0, -2)).Children(func() {
						ui.Text("·").Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary)).AccessHidden(true)
						ui.Link(locales.UpdateWhatsNew(), changelogURL(st.version)).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(link))
					})
				}
			})
		})
	})
}

// --- The pill (design.md 4.5, 新版本胶囊) ---

// The pill's measures, besides the notice capsule's (2.4): its padding,
// its button's and its ×'s.
const (
	pillPadR          = 6
	pillButtonPad     = 10
	pillButtonHeight  = 24
	pillButtonGap     = 10 // from the text to the button
	pillDismissGap    = 2  // from the button to the ×
	pillDismissSize   = 24
	pillTextIconGap   = 6
	noticeCapsulePadL = 14
)

// updatePill is the new version pill at the bottom left of the search
// panel, inset from the left and bottom from the bottom, at most maxWidth
// wide, its text cut at the end if it must: the version ready, Relaunch
// and ×; or, relaunching, a spinner and 正在重新打开…. It changes in
// place, and keeps what it showed last as it fades out.
func (l *launcher) updatePill(k tokens, inset float32, bottom, maxWidth func() float32) {
	c := ui.Current()
	u := l.g.updates
<<<<<<< v040
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("update")
	e := capsule(k, bottom).Style(style.Left(inset), style.MaxWidth(maxWidth), style.Padding(0, pillPadR, 0, noticeCapsulePadL))
	if !c.Preferences().ReduceMotion {
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		fade := &ui.Motion{Opacity: 0}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		e.Transition(ui.ElementTransition{Enter: fade, Exit: fade, Duration: 150 * time.Millisecond})
	}
	if relaunching {
		text := locales.UpdateRelaunching()
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		e.Padding(0, noticeCapsulePadL).Role(ui.RoleStatus).Label(text).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(k.textOnGlass), style.NoShrink(true)).AccessHidden(true)
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(text).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true), style.Shrink(1), style.Margin(0, 0, 0, pillTextIconGap)).AccessHidden(true)
		})
		return
	}
	text := locales.UpdateReadyPill(version)
	label := text + listSep() + locales.UpdateRelaunch() // read whole (copy.md 12.1)
	if !u.pillSaid {
		u.pillSaid = true // read the first time this run, not at every show (design.md 6)
		c.Announce(label)
	}
	e.Tooltip(text).Children(func() {
		sfsymbols.Symbol("arrow.down.circle.fill").Size(14).Color(style.Palette.Accent)
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1), style.Margin(0, 0, 0, pillTextIconGap)).AccessHidden(true)
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		b := ui.Row().Style(style.Height(pillButtonHeight), style.Radius(pillButtonHeight/2), style.Padding(0, pillButtonPad), style.Align(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, pillButtonGap), style.Background(k.keycap)).
			Role(ui.RoleButton).Label(label).OnClick(func() {
			l.input.Focus()
			u.relaunch()
		})
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(pressedFill(k))
=======
	var last pillLook
	look := l.of(func() pillLook {
		if v, r := u.pill(); v != "" {
			last = pillLook{v, r}
>>>>>>> mygo1
		}
		return last
	})
	e := capsule(k, bottom).Style(style.Left(inset), style.MaxWidth(maxWidth), style.Padding(0, pillPadR, 0, noticeCapsulePadL),
		style.When(func() bool { return look().relaunching }, style.Padding(0, noticeCapsulePadL))).
		Tooltip(func() string {
			if p := look(); !p.relaunching {
				return locales.UpdateReadyPill(p.version)
			}
			return ""
		})
<<<<<<< v040
		x := ui.Box().Style(style.Width(pillDismissSize), style.Height(pillDismissSize), style.Radius(pillDismissSize/2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, pillDismissGap)).Role(ui.RoleButton).Label(locales.Dismiss()).Tooltip(locales.Dismiss()).
			OnClick(func() {
				u.pillClosed = true
=======
	if !ui.Untrack(c.Preferences).ReduceMotion {
		e.Style(fadeInOut(150*time.Millisecond, 0))
	}
	e.Children(func() {
		ui.DynamicOn(look, func(p pillLook) {
			if p.relaunching {
				text := locales.UpdateRelaunching()
				ui.Row().Style(style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Role(ui.RoleStatus).Label(text).Children(func() {
					ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(k.textOnGlass), style.NoShrink(true)).AccessHidden(true)
					ui.Text(text).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true), style.Shrink(1), style.Margin(0, 0, 0, pillTextIconGap)).AccessHidden(true)
				})
				return
			}
			text := locales.UpdateReadyPill(p.version)
			label := text + listSep() + locales.UpdateRelaunch() // read whole (copy.md 12.1)
			if !u.pillSaid {
				u.pillSaid = true // read the first time this run, not at every show (design.md 6)
				c.Announce(label)
			}
			sfsymbols.Symbol("arrow.down.circle.fill").Size(14).Color(style.Palette.Accent)
			ui.Text(text).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1), style.Margin(0, 0, 0, pillTextIconGap)).AccessHidden(true)
			ui.Row().Style(style.Height(pillButtonHeight), style.Radius(pillButtonHeight/2), style.Padding(0, pillButtonPad), style.Align(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, pillButtonGap), style.Background(k.keycap),
				style.Pressed(style.Background(pressedFill(k)))).
				Role(ui.RoleButton).Label(label).OnClick(func() {
>>>>>>> mygo1
				l.input.Focus()
				u.relaunch()
			}).Children(func() {
				ui.Text(locales.UpdateRelaunch()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true))
			})
			ui.Box().Style(style.Width(pillDismissSize), style.Height(pillDismissSize), style.Radius(pillDismissSize/2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Margin(0, 0, 0, pillDismissGap),
				style.Pressed(style.Background(k.selection))).Role(ui.RoleButton).Label(locales.Dismiss()).Tooltip(locales.Dismiss()).
				OnClick(func() {
					u.pillClosed = true
					l.input.Focus()
					l.redraw()
				}).Children(func() {
				sfsymbols.Symbol("xmark").Size(10).Weight(sfsymbols.Semibold).Color(k.textOnGlass)
			})
		})
	})
}

// pillLook is what the new version pill shows: the version ready, and
// whether Gocast relaunches.
type pillLook struct {
	version     string
	relaunching bool
}

// pressedFill is the pill's Relaunch button pressed: the selection gray
// with 0.04 more black (white in dark mode) over it (design.md 4.5): the
// selection's own color, black or white, so the two make one fill.
func pressedFill(k tokens) style.Color {
	fill := func(s style.Color) style.Color {
		a := float32(s.A) / 255
		return s.Alpha((a + 0.04*(1-a)) / a)
	}
	if l, d, ok := k.selection.Pair(); ok {
		return style.LightDark(fill(l), fill(d))
	}
	return fill(k.selection)
}
