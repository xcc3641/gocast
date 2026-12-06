package app

import (
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/icon"
	"gocast/locales"
)

var (
	// sysAppQuit quits Gocast; the tests stand in for it.
	sysAppQuit = func() { mygo.App.Quit() }
	// sysPanelKey reports whether the search panel's window has the
	// keyboard.
	sysPanelKey = func(l *launcher) bool { return l.win != nil && l.win.IsFocused() }
	// sysTermKey reports whether the floating terminal's window has the
	// keyboard.
	sysTermKey = func(p *termPanel) bool { return p.win != nil && p.win.IsFocused() }
	// sysPrefsKey reports whether Settings shows and has the keyboard.
	sysPrefsKey = func(p *prefsWindow) bool { return p.win != nil && p.win.IsVisible() && p.win.IsFocused() }
	// sysCloseWindow closes a window as the menu's Close does; tests
	// note it instead.
	sysCloseWindow = func(w *mygo.Window) { w.Close() }
	// sysNow is the time, as the menu's keys take it; tests move it on.
	sysNow = time.Now
)

// trayPNG is Gocast's mark, the search bar's shape, 18 DIP (36 px),
// black on transparent for macOS to tint (design.md 1.6);
// icon/make-icon.py draws it.
var trayPNG = icon.Tray

// setUpTray puts Gocast's icon in the menu bar, with its menu (copy.md 1):
// search, the floating terminal, the clipboard history (copy.md 6.1),
// Settings, updates, and quitting, each
// with its shortcut.
//
// GOCAST_TRAY=off leaves the menu bar alone: an instance run apart from
// the user's, for screenshots and checks, must not add a second icon.
func (g *gocast) setUpTray() {
	if os.Getenv("GOCAST_TRAY") == "off" {
		log.Print("tray: off")
		return
	}
	var err error
	g.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: trayPNG, IconIsTemplate: true, ToolTip: appName})
	if err != nil {
		log.Print("no tray icon: ", err)
		return
	}
	g.updateTray()
	mygo.App.OnLocaleChanged(func(string) {
		g.updateTray()
		if g.awakeOn {
			g.showTrayAwake() // its label
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { g.tray.Destroy() })
}

// updateTray builds the tray's menu again, as the shortcuts it shows
// change, the language, and once a new version is ready.
func (g *gocast) updateTray() {
	if g.tray != nil {
		g.tray.SetMenu(g.trayMenu())
	}
}

// trayMenu is the tray's menu (design.md 5): Keep Awake's lines over it
// while on, its submenu under the clipboard history while off (design.md
// 2.10).
func (g *gocast) trayMenu() *mygo.Menu {
	items := append(g.awakeTrayItems(),
		&mygo.MenuItem{Label: locales.TraySearch(), Accelerator: g.launcherKey, Click: func(*mygo.MenuItem, *mygo.Window) { g.launcher.show() }},
		&mygo.MenuItem{Label: locales.TrayTerminal(), Accelerator: g.terminalKey, Click: func(*mygo.MenuItem, *mygo.Window) { g.term.toggle() }},
		&mygo.MenuItem{Label: locales.ClipboardHistory(), Accelerator: g.clipKey, Click: func(*mygo.MenuItem, *mygo.Window) { g.launcher.openClip(false) }},
	)
	items = append(items, g.awakeTrayMenu()...)
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: locales.TraySettings(), Accelerator: "Cmd+,", Click: func(*mygo.MenuItem, *mygo.Window) { g.openSettings("") }},
		g.updateMenuItem(),
		mygo.Separator(),
	)
	// Close All Terminals, over Quit, while there is a tab (design.md 5):
	// the terminals go on after Gocast quits, and only it ends them all.
	if g.term != nil && len(g.term.tabs) > 0 {
		items = append(items, &mygo.MenuItem{Label: locales.TrayCloseAllTerminals(), Click: func(*mygo.MenuItem, *mygo.Window) { g.term.closeAll() }})
	}
	return mygo.NewMenu(append(items,
		&mygo.MenuItem{Label: locales.TrayQuit(), Accelerator: "CmdOrCtrl+Q", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	))
}

// setUpAppMenu gives Gocast its application menu in place of MyGo's
// default. Gocast shows no menu bar (LSUIElement), but the menu's keys
// work all the same, in every window of Gocast's that has the keyboard,
// and before it: AppKit offers a key with Command to the menu first, and
// a window sees it only when no item has it. The default menu's Quit
// took ⌘Q, quitting Gocast where the notes window hides (design.md
// 11.2), and its View menu's zoom items, which a window of native UI does
// nothing with, took ⌘=, ⌘- and ⌘0 from the notes and the terminal.
func (g *gocast) setUpAppMenu() {
	mygo.App.SetMenu(g.appMenu())
	mygo.App.OnLocaleChanged(func(string) { mygo.App.SetMenu(g.appMenu()) })
}

// appMenu is MyGo's default menu but for Quit, which is quitKey, the
// File menu's Close (⌘W), which is closeKey, and the View menu, left
// with what a window of native UI does: the inspector of a development
// build, and full screen. Its Edit menu gives the windows copy, paste and
// undo.
func (g *gocast) appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{ID: "quit", Label: locales.TrayQuit(), Accelerator: "Cmd+Q", Click: func(*mygo.MenuItem, *mygo.Window) { g.quitKey() }},
		}},
		{Role: mygo.RoleFileMenu, Submenu: []*mygo.MenuItem{
			{ID: "close", Label: locales.AppMenuClose(), Accelerator: "Cmd+W", Click: func(_ *mygo.MenuItem, w *mygo.Window) { g.closeKey(w) }},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

// quitKey is ⌘Q, the application menu's Quit: with the search panel
// showing and having the keyboard, it does nothing, the panel staying as
// it is (design.md 2.5a: no ⌘Q, so as not to quit Gocast by a slip); with
// the notes window showing and having the keyboard, it hides it, Gocast
// staying (design.md 11.2); anywhere else Gocast quits, as with MyGo's
// menu. The tray's Quit always quits.
func (g *gocast) quitKey() {
	if l := g.launcher; l != nil && l.shown && sysPanelKey(l) {
		return
	}
	if n := g.notes; n != nil && n.shown && sysNotesKey(n) {
		n.hide()
		return
	}
	sysAppQuit()
}

// closeKey is ⌘W, the File menu's Close, which has the key before any
// window: in the floating terminal, having the keyboard, it closes the
// tab, twice quickly hides the panel (termPanel.closeKey); in any other
// window it closes it as MyGo's Close Window did, which Gocast's windows
// take as hiding (their OnClose). MyGo's took ⌘W from the terminal,
// hiding it with its tabs.
//
// Within cmdWTwice of a ⌘W the terminal took, one elsewhere does
// nothing: the terminal hid (its last tab closed, or pressed twice) and
// another window of Gocast's got the keyboard, which a second press, or
// ⌘W held (the menu can't tell a key repeating), would close. Each press
// so ignored counts as the terminal's, for holding to go on doing
// nothing. While Settings records a shortcut, ⌘W is the shortcut
// recorded, as the recorder takes every key. With no window of Gocast's
// having the keyboard (win nil: a system panel, as Settings' folder
// picker, has it) it does nothing.
func (g *gocast) closeKey(win *mygo.Window) {
	now := sysNow()
	if p := g.term; p != nil && p.shown && sysTermKey(p) {
		p.closeKey(now)
		return
	}
	if last := g.termCloseAt; !last.IsZero() {
		if d := now.Sub(last); d >= 0 && d < cmdWTwice {
			g.termCloseAt = now
			return
		}
	}
	if p := g.prefs; p != nil && p.isRecording() && sysPrefsKey(p) {
		p.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyW, PhysicalKey: ui.KeyW, Code: ui.CodeKeyW, Mods: ui.Cmd})
		return
	}
	if win != nil {
		sysCloseWindow(win)
	}
}

// updateMenuItem is the tray's line of updates (design.md 4.5, 5):
// 检查更新…, which checks in Settings › About; once a new version is
// ready, in its place, 重新打开以更新到 {版本}, which relaunches into it.
func (g *gocast) updateMenuItem() *mygo.MenuItem {
	if v := g.updates.readyVersion(); v != "" {
		return &mygo.MenuItem{Label: locales.UpdateRelaunchTo(v), Click: func(*mygo.MenuItem, *mygo.Window) { g.updates.relaunch() }}
	}
	return &mygo.MenuItem{Label: locales.TrayCheckUpdates(), Click: func(*mygo.MenuItem, *mygo.Window) { g.checkForUpdates() }}
}
