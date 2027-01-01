// Package app is Gocast, run by the main package at the repository root:
// the search panel, the floating terminal, the clipboard history,
// Settings and the menu-bar icon.
package app

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"

	"gocast/internal/cli"
	"gocast/internal/keepawake"
	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/internal/sysact"
	"gocast/internal/termhost"
	"gocast/internal/usage"
	"gocast/locales"
)

const (
	appName    = "Gocast"
	identifier = "com.hugo.gocast"
)

// Fallbacks of the default shortcuts, taken when another app has the
// default (Raycast often has ⌘Space). Not Alt+Space, which Raycast takes
// as well (macOS would give the key to both).
var fallbackShortcuts = map[string]string{
	settings.DefaultLauncherShortcut:  settings.FallbackLauncherShortcut,
	settings.FallbackLauncherShortcut: "Cmd+Alt+Shift+Space",
	settings.DefaultTerminalShortcut:  "Ctrl+Alt+`",
}

// gocast holds the app's state. Everything here is read and changed on the
// main thread.
type gocast struct {
	dir      string // ~/Library/Application Support/com.hugo.gocast
	launcher *launcher
	term     *termPanel
	host     *termHost // where the floating terminal's programs run
	// rexHost is Rex, where they run as Settings has it (termrex.go),
	// with what Gocast keeps of its tabs there.
	rexHost  *termHost
	rexStore *rexStore
	// herdrHost is herdr, likewise (termherdr.go).
	herdrHost    *termHost
	herdrStore   *herdrStore
	prefs        *prefsWindow
	notes        *notesWindow
	noteSync     noteSync     // the notes in iCloud Drive (notesync.go)
	sync         syncShow     // what is shown of it (syncshow.go)
	settingsSync settingsSync // the settings in iCloud Drive (setlocal.go)
	settingsShow syncShow     // what is shown of it (syncstate.go)
	kept         keptPresets  // the presets deleted (presethere.go)
	setSynced    bool         // the settings synced once, if not now (presetsShared)
	cliInstall   cliInstaller // the gocast command; nil in tests (cliinstall.go)
	tray         *mygo.Tray
	clip         *clipService
	calc         *calcService
	updates      *updateService
	// termCloseAt is the last ⌘W the floating terminal took (closeKey),
	// which hiding it keeps: a ⌘W soon after, in whatever window has the
	// keyboard then, is the same gesture (pressed twice, held).
	termCloseAt time.Time

	settings settings.Settings
	// The shortcuts registered, or "": the search panel's, the floating
	// terminal's and the clipboard history's.
	launcherKey, terminalKey, clipKey string
	// spotlight: Spotlight has ⌘Space, the search panel's shortcut, which
	// would open both; ⌥⇧Space stands in until it doesn't.
	spotlight bool
	// The hotkeys of apps and presets (hotkeys.go): those registered, as
	// registered, and how each of the settings stands.
	hotkeys      map[settings.Hotkey]string
	hotkeyStates map[settings.Hotkey]hotkeyState
	// suspended: the shortcuts are let through to a recorder.
	suspended bool
	// arranger runs the window actions, remembering where each window
	// was for Restore (windowsArranger).
	arranger *sysact.Arranger

	// awake keeps the Mac awake (design.md 2.10); nil in the tests that
	// don't set one up, where Keep Awake shows nowhere. awakeOn is
	// whether it did as the app last showed it (awakeChanged); awakeNow
	// is its clock.
	awake    *keepawake.Keeper
	awakeOn  bool
	awakeNow func() time.Time
	// awakeClosed: Gocast quits, and Keep Awake's session stays written
	// down as it was (saveAwake).
	awakeClosed bool

	// quitting is set while the app quits: the panels, which hide rather
	// than close, close then, or their OnClose would cancel the quit.
	quitting bool
	// showWhenReady: another Gocast was opened before this one was ready,
	// which shows its search panel once it is (secondInstance).
	showWhenReady bool

	presets      []presets.Preset
	presetsStamp time.Time
	presetsErr   error        // presets.json could not be read: no presets for now
	presetsLost  bool         // it was then written over or taken away, which the sync is to know
	presetsHere  setsync.Here // what the presets have on this Mac alone
	usage        *usage.Store
}

func (g *gocast) presetsPath() string  { return filepath.Join(g.dir, "presets.json") }
func (g *gocast) usagePath() string    { return filepath.Join(g.dir, "usage.json") }
func (g *gocast) settingsPath() string { return filepath.Join(g.dir, "settings.json") }

// updaterPath is the updater plugin's updater.json, which the Gocasts
// that used the plugin kept in MyGo's PathUserData, Application Support joined with the
// app's name: ~/Library/Application Support/Gocast/updater.json. Only
// read, once (settings.MigrateUpdater).
func (g *gocast) updaterPath() string {
	return filepath.Join(filepath.Dir(g.dir), appName, "updater.json")
}

// loadPresets reads presets.json again when it changed (or the first
// time). It reports whether the presets changed.
func (g *gocast) loadPresets() bool {
	path := g.presetsPath()
	fi, err := os.Stat(path)
	if err == nil && fi.ModTime().Equal(g.presetsStamp) {
		return false
	}
	if err != nil && g.presets != nil && g.presetsErr == nil {
		return false // never there, or taken away: the next change writes it
	}
	if g.presetsErr != nil && errors.Is(err, fs.ErrNotExist) {
		g.presetsLost = true
	}
	ps, err := presets.Load(path)
	if err != nil {
		log.Printf("presets: %v", err)
	}
	g.presets, g.presetsErr = ps, err
	if g.presets == nil {
		g.presets = []presets.Preset{}
	}
	if fi, err := os.Stat(path); err == nil {
		g.presetsStamp = fi.ModTime()
	}
	return true
}

// savePresets writes the presets and tells the panels. Those no more among
// them are kept first, for Recently Deleted (deletedPresets).
func (g *gocast) savePresets(ps []presets.Preset) error {
	if err := g.keepDeleted(ps); err != nil {
		return err
	}
	if err := g.writePresets(ps); err != nil {
		return err
	}
	g.presetsLost = g.presetsLost || g.presetsErr != nil
	g.presets, g.presetsErr = ps, nil
	g.presetsChanged()
	return nil
}

// writePresets writes ps alone.
func (g *gocast) writePresets(ps []presets.Preset) error {
	if err := presets.Save(g.presetsPath(), ps); err != nil {
		return err
	}
	if fi, err := os.Stat(g.presetsPath()); err == nil {
		g.presetsStamp = fi.ModTime()
	}
	return nil
}

// presetsChanged tells the panels the presets changed, and removes the
// hotkeys of those deleted.
func (g *gocast) presetsChanged() {
	g.prunePresetHotkeys()
	g.settlePresetsHere()
	g.tellPresets()
	g.lookSettings()
}

// tellPresets has the panels show the presets as they are.
func (g *gocast) tellPresets() {
	g.forgetKept()
	g.launcher.rebuild()
	g.term.presetsChanged()
	g.launcher.redraw()
	g.prefsChanged()
}

// prefsChanged marks Settings' state changed, for its view to follow.
func (g *gocast) prefsChanged() {
	if g.prefs != nil {
		g.prefs.changed()
	}
}

// record notes that query opened the item id, which ranks it higher next
// time, and first for that query.
func (g *gocast) record(id, query string) {
	if id == "" {
		return
	}
	now := time.Now()
	g.usage.Record(id, query, now)
	if err := g.usage.Save(g.usagePath(), now); err != nil {
		log.Printf("usage: %v", err)
	}
}

func (g *gocast) saveSettings() {
	if err := g.settings.Save(g.settingsPath()); err != nil {
		log.Printf("settings: %v", err)
	}
	g.lookSettings()
}

// lookSettings tells the settings' sync that something was set here.
func (g *gocast) lookSettings() {
	if g.settingsSync != nil {
		g.settingsSync.Look()
	}
}

// errShortcutTaken is the error of a shortcut the system refused, as
// another app has it.
var errShortcutTaken = errors.New("shortcut taken")

// registerShortcuts takes the shortcuts of the settings, but ⌥⇧Space for
// ⌘Space while Spotlight has it, and the fallback of a default that
// another app has, which Settings › Shortcuts then says; then the hotkeys
// of apps and presets.
func (g *gocast) registerShortcuts() {
	try := func(row int, accel string, fn func()) string {
		if err := globalShortcuts.Register(accel, fn); err != nil {
			// Carbon refuses a shortcut another app registered (Raycast's
			// ⌘Space), not Spotlight's, which the check below is for.
			log.Printf("shortcut %s: %v", accel, err)
			fb, ok := fallbackShortcuts[accel]
			if ok {
				if err = globalShortcuts.Register(fb, fn); err != nil {
					log.Printf("shortcut %s: %v", fb, err)
				}
			}
			if !ok || err != nil { // one another Mac set, say
				g.prefs.problem[row] = locales.HotkeyInUse()
				g.prefsChanged()
				return ""
			}
			g.prefs.problem[row] = locales.ShortcutTaken()
			g.prefsChanged()
			return fb
		}
		return accel
	}
	launcher := g.settings.Launcher()
	g.spotlight = launcher == settings.DefaultLauncherShortcut && shortcut.SpotlightHasCmdSpace()
	if g.spotlight {
		launcher = settings.FallbackLauncherShortcut
	}
	g.launcherKey = try(1, launcher, g.launcher.toggle)
	g.terminalKey = try(2, g.settings.Shortcut(2), g.term.toggle)
	g.clipKey = try(3, g.settings.Shortcut(3), g.launcher.toggleClip)
	g.registerHotkeys()
}

// shortcutRows are the shortcuts by their row in Settings › Shortcuts
// (1 to 3): what each is registered as, and what it does.
func (g *gocast) shortcutRows() [4]struct {
	key *string
	fn  func()
} {
	var rows [4]struct {
		key *string
		fn  func()
	}
	rows[1].key, rows[1].fn = &g.launcherKey, g.launcher.toggle
	rows[2].key, rows[2].fn = &g.terminalKey, g.term.toggle
	rows[3].key, rows[3].fn = &g.clipKey, g.launcher.toggleClip
	return rows
}

// spotlightChanged checks again whether Spotlight has ⌘Space, as the user
// may have turned it off in System Settings, and takes ⌘Space for the
// search panel when it doesn't (design.md 4.4). It reports whether
// ⌘Space is the search panel's now.
func (g *gocast) spotlightChanged() bool {
	if !g.spotlight || g.prefs.isRecording() || shortcut.SpotlightHasCmdSpace() {
		return false
	}
	g.spotlight = false
	g.suspendShortcuts()
	set := g.settings.LauncherShortcut
	if err := g.setShortcut(1, settings.DefaultLauncherShortcut); err != nil {
		g.prefs.problem[1] = locales.ShortcutTaken() // another app has it: ⌥⇧Space stays
		g.prefsChanged()
		return false
	}
	if set != g.settings.LauncherShortcut {
		// Chosen, on another Mac maybe: that it works here now changes
		// nothing of what is set, which is synced.
		g.settings.LauncherShortcut = set
		g.saveSettings()
	}
	return true
}

// keepFallback makes ⌥⇧Space the search panel's default for good, as the
// user chose it over ⌘Space, which Spotlight has (design.md 4.4).
func (g *gocast) keepFallback() {
	g.spotlight = false
	g.settings.LauncherFallback = true
	if g.settings.LauncherShortcut == settings.FallbackLauncherShortcut {
		g.settings.LauncherShortcut = ""
	}
	if g.launcherKey == settings.FallbackLauncherShortcut {
		g.saveSettings()
		return
	}
	g.suspendShortcuts()
	if err := g.setShortcut(1, settings.FallbackLauncherShortcut); err != nil {
		g.prefs.problem[1] = locales.ShortcutTaken()
		g.prefsChanged()
		g.saveSettings()
	}
}

// suspendShortcuts lets the keys of the shortcuts, and of the hotkeys of
// apps and presets, through to the app, while the user records a new one;
// resumeShortcuts takes them again.
func (g *gocast) suspendShortcuts() {
	rows := g.shortcutRows()
	for _, r := range rows[1:] {
		if *r.key != "" {
			globalShortcuts.Unregister(*r.key)
		}
	}
	g.suspendHotkeys()
}

func (g *gocast) resumeShortcuts() {
	rows := g.shortcutRows()
	for _, r := range rows[1:] {
		if *r.key != "" {
			_ = globalShortcuts.Register(*r.key, r.fn)
		}
	}
	g.resumeHotkeys()
}

// setShortcut makes accel the shortcut of the row (1 the search panel, 2
// the floating terminal, 3 the clipboard history), at once, keeping the
// old one when the system refuses it (errShortcutTaken). Call it with the
// shortcuts suspended; it resumes them.
func (g *gocast) setShortcut(row int, accel string) error {
	rows := g.shortcutRows()
	if err := globalShortcuts.Register(accel, rows[row].fn); err != nil {
		log.Printf("shortcut %s: %v", accel, err)
		g.resumeShortcuts()
		return errShortcutTaken
	}
	*rows[row].key = accel
	switch row {
	case 1:
		g.settings.LauncherShortcut = accel
		if accel == g.settings.DefaultShortcut(1) {
			g.settings.LauncherShortcut = ""
		}
	case 2:
		g.settings.TerminalShortcut = accel
		if accel == settings.DefaultTerminalShortcut {
			g.settings.TerminalShortcut = ""
		}
	case 3:
		g.settings.ClipboardShortcut = accel
		if accel == settings.DefaultClipboardShortcut {
			g.settings.ClipboardShortcut = ""
		}
	}
	for i, r := range rows[1:] {
		if i+1 != row && *r.key != "" {
			_ = globalShortcuts.Register(*r.key, r.fn)
		}
	}
	g.resumeHotkeys()
	g.saveSettings()
	g.updateTray()
	return nil
}

// startProven is how long Gocast runs before its start counts as gone well.
const startProven = 3 * time.Second

func (g *gocast) ready() {
	// Load libghostty-vt now, off the main thread: a program not packaged
	// by the CLI (go run) downloads it the first time, which the first
	// terminal would otherwise wait for with the UI stuck.
	go func() {
		if err := terminal.Load(); err != nil {
			log.Printf("terminal: %v", err)
		}
	}()
	var err error
	hostDir := termHostDir(g.dir, sysBundleID(), sysDevBuild())
	settingsErr := g.loadSettings()
	if g.settings.MigrateUpdater(g.updaterPath()) {
		g.saveSettings()
	}
	if g.usage, err = usage.Load(g.usagePath(), time.Now()); err != nil {
		log.Printf("usage: %v", err)
	}
	g.loadPresets()
	g.beginSettingsAnew(hostDir, settingsErr)
	// The clipboard history, read on a goroutine from now: the view shows
	// it at once later (design.md 2.8.8).
	g.clip = newClipService(g)
	g.calc = newCalcService(g)
	g.setUpAwake() // before the search panel, which shows Keep Awake
	g.launcher = newLauncher(g)
	g.launcher.updated = g.takeUpdated(mygo.App.Version())
	g.host = newTermHost(hostDir)
	g.rexStore = loadRexStore(filepath.Join(hostDir, rexStoreName))
	g.rexHost = newRexHost(g.rexStore, rexSessionFor(hostDir, g.dir))
	g.herdrStore = loadHerdrStore(filepath.Join(hostDir, herdrStoreName))
	g.herdrHost = newHerdrHost(g.herdrStore, herdrSessionFor(hostDir, g.dir), filepath.Join(hostDir, herdrLogName))
	g.term = newTermPanel(g)
	g.rexHost.connected = g.term.watchRex
	g.herdrHost.connected = g.term.watchHerdr
	g.term.restore()      // the tabs of the terminals that went on as Gocast quit
	g.term.restoreRex()   // and those in Rex
	g.term.restoreHerdr() // and in herdr
	g.prefs = newPrefsWindow(g)
	g.notes = newNotesWindow(g)
	g.updates = newUpdateService(g, time.Now())
	g.registerShortcuts()
	g.setUpTray()
	g.resumeAwake() // now that the panel and the tray show it
	g.setUpAppMenu()
	g.clip.start()
	g.calc.start()
	g.updates.start()
	// Up for a moment: an update's first start went well. Without a window
	// shown yet, as after a relaunch, MyGo would take a Gocast then killed
	// for one that crashed, and put the version before back.
	time.AfterFunc(startProven, func() { mygo.RunOnMain(mygo.Updater.ConfirmStart) })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { g.clip.stop() })
	g.setUpNotes(hostDir)
	g.serveCommands()
	// Back from System Settings, where the user may have freed ⌘Space.
	mygo.App.OnDidBecomeActive(func() {
		if g.spotlightChanged() {
			g.prefs.spotlightSolved()
		}
		g.prefsChanged() // Settings › Clipboard asks for the permission again
	})
	if openedByCommand() && !g.showWhenReady {
		// Opened by the gocast command, it shows nothing. What the first
		// launch says waits for the next.
		return
	}
	if !g.settings.SpotlightChecked {
		// The first launch says that Spotlight has ⌘Space, in Settings,
		// the only window it opens then; the next ones don't.
		g.settings.SpotlightChecked = true
		g.saveSettings()
		if g.spotlight {
			g.prefs.notice = noticeSpotlight
			g.prefs.show(pageShortcuts)
			return
		}
	}
	if g.showWhenReady || !mygo.App.WasOpenedAtLogin() && !relaunched() {
		// Started by the user: show what it does. Relaunched to update,
		// it shows nothing, as at login (design.md 4.5), unless the user
		// opened Gocast meanwhile.
		g.showWhenReady = false
		g.launcher.show()
	}
}

// secondInstance shows the search panel for a Gocast opened while this one
// runs, which then exits. One opened before this one is ready, as while
// it relaunches to update, gets it once it is: there is no panel yet.
func (g *gocast) secondInstance() {
	if g.launcher == nil {
		g.showWhenReady = true
		return
	}
	g.launcher.show()
}

// Run starts Gocast. When another Gocast is running, it returns at once,
// and the running one shows its search panel.
func Run() {
	// Run as the gocast command, through a link of that name: it asks the
	// Gocast that runs, prints the answer and is done (internal/cli).
	if exe, ok := cli.Invoked(); ok {
		os.Exit(runCommand(exe, os.Args[1:]))
	}
	// Started by Gocast as its terminal host, which keeps the floating
	// terminal's programs running while Gocast quits or updates: no app,
	// no window, no menu bar icon (internal/termhost).
	if len(os.Args) == 3 && os.Args[1] == termhost.Flag {
		termhost.Main(os.Args[2], appVersion())
		return
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running Gocast shows its panel (OnSecondInstance)
	}
	setUpLog()
	base, err := os.UserConfigDir() // ~/Library/Application Support
	if err != nil {
		log.Fatal(err)
	}
	// The data of the builds with the legacy bundle ID, copied over on the
	// first launch; Gocast starts without it when that fails.
	if copied, err := migrateDataDir(base, legacyIdentifier, identifier); err != nil {
		log.Printf("copy %s to %s: %v", legacyIdentifier, identifier, err)
	} else if copied {
		log.Printf("copied %s to %s", legacyIdentifier, identifier)
	}
	g := &gocast{dir: filepath.Join(base, identifier)}
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		log.Fatal(err)
	}
	restrictDataDir(g.dir)
	mygo.App.SetName(appName)
	// GOCAST_APPEARANCE=dark or light forces Gocast's appearance, whatever
	// the system's: for screenshots and checking both, the Mac left as is.
	switch os.Getenv("GOCAST_APPEARANCE") {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
	// GOCAST_ACTIONS_DRY=1 runs the system actions dry: their
	// confirmations and notices show, the Mac stays as it is.
	if os.Getenv("GOCAST_ACTIONS_DRY") == "1" {
		sysActions = sysact.DryRun(log.Printf)
		log.Print("system actions: dry run")
	}
	// No Dock icon or app switcher entry; a bundle says so from the start
	// with LSUIElement (mygo.config.ts).
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {}) // keep running without windows
	mygo.App.OnSecondInstance(func([]string, string) { g.secondInstance() })
	if openedByCommand() {
		// The user, who hasn't seen this Gocast open, opens it: from the
		// Finder, that starts no second one but tells this one.
		mygo.App.OnActivate(func(bool) { g.secondInstance() })
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { g.quitting = true })
	mygo.App.OnQuitCanceled(func() { g.quitting = false })
	mygo.App.WhenReady(g.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
