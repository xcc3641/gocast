package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/locales"
)

// prefs.go is the Settings window (settings-design.md 2): its shell, which
// is the sidebar and the page it shows, and what it edits. Each page is in
// a file of its own: hotkeyprefs.go, presetsprefs.go, clipprefs.go,
// syncprefs.go, generalprefs.go, aboutprefs.go; what they are made of, in
// setkit.go.

// Settings pages, by their sidebar IDs, in its order.
const (
	pageShortcuts = "shortcuts"
	pagePresets   = "presets" // the floating terminal, and its presets
	pageClipboard = "clipboard"
	pageSync      = "sync"
	pageGeneral   = "general"
	pageAbout     = "about"
)

// The Settings window's size; lower where the screen has less room
// (prefsFit).
const (
	prefsWidth  = 820
	prefsHeight = 624
)

// The shell's measures (settings-design.md 2).
const (
	prefsBarHeight = 44 // the band across the top, which moves the window
	lightsAt       = 26 // the middle of the first traffic light, from the left and the top
	lightSize      = 14 // its button

	prefsSideWidth                                               = 212
	prefsSideTop, prefsSideLeft, prefsSideRight, prefsSideBottom = 54, 16, 12, 16
	prefsSideItem, prefsSideAbout                                = 36, 52 // an item's height, and About's
	prefsSideRadius                                              = 11
	prefsSideIconCell, prefsSideIconGap                          = 18, 10
	prefsSideAppIcon                                             = 36 // the frame of the app's icon, which has a margin of its own

	pageTop, pageLeft, pageRight, pageBottom = 44, 12, 24, 20
	pageWidth                                = prefsWidth - prefsSideWidth - pageLeft - pageRight // its content's

	fadeHeight = 34 // what fades in over the top of a page scrolled
	fadeAfter  = 4  // past this
	fadeFor    = 180 * time.Millisecond
)

// prefsWindow is the Settings window: an ordinary window, the only one that
// makes Gocast the active app, which hides rather than closes, back on the
// page it showed. Its view follows the plain fields through model, which
// what changes them marks (changed); the widgets edit signals.
type prefsWindow struct {
	model
	g    *gocast
	win  *mygo.Window
	page string

	// Settings › Shortcuts: the list, its recorder, and what stands wrong
	// with Gocast's own shortcuts by row (1 the search panel's, 2 the
	// terminal's, 3 the clipboard history's), as the system refused one.
	hk      hotkeyPage
	problem [4]string
	// The notice over the shortcuts that Spotlight has ⌘Space, or that
	// ⌘Space is the search panel's now (design.md 4.4).
	notice    int
	noticeGen int

	// The preset editor, open while editing: the draft, but for its name
	// and command, which its fields edit, as the environment's text.
	editing       *ui.Signal[bool]
	editID        string // "" for a new preset
	draft         presets.Preset
	draftName     *ui.Signal[string]
	draftCommand  *ui.Signal[string]
	envText       *ui.Signal[string]
	draftMore     presetDraft // what this Mac alone has of it (presethere.go)
	envOpen       *ui.Signal[bool]
	makeDefault   *ui.Signal[bool]
	nameProblem   string
	nameInput     ui.Element
	cancelButton  ui.Element
	draftWas      draftFields // the draft as the editor opened
	drafting      bool        // till it is saved or canceled
	opened        int         // how many times it opened, for its form to be made anew
	confirmDelete bool        // the editor asks before deleting

	// What the widgets show of the settings (live), by the setting.
	lives map[any]liveSetting

	// General.
	login      *ui.Signal[bool]
	autoUpdate *ui.Signal[bool] // 自动检查更新 (design.md 4.5)
	// autoRelaunch: 自动重新打开以更新, which counts only with autoUpdate
	// (design.md 4.4).
	autoRelaunch *ui.Signal[bool]
	cli          cliRow          // the gocast command (cliinstall.go)
	termLook     *ui.Signal[int] // the floating terminal's look chosen: its index in settings.TerminalLooks
	fontSize     *ui.Signal[float64]
	folderGone   bool                // the default folder is not there, as of the last look
	termPos      *ui.Signal[string]  // the floating terminal's position chosen (settings.TerminalPositions)
	termWidth    *ui.Signal[float64] // percent of the work area
	termHeight   *ui.Signal[float64]
	// 终端运行在 (design.md 4.4): the option chosen, its label; whether
	// Rex is installed, and reachable, as of the last look; herdr too;
	// the note after a switch, for backendNoteFor.
	termBackend    *ui.Signal[string]
	rexAvailable   bool
	rexTesting     bool           // trying to connect to it (checkRex)
	rexFail        *rex.ConnError // why it couldn't, nil when it could
	rexCheck       int            // counts checkRex: the answer of the last counts
	herdrAvailable bool
	herdrTesting   bool  // trying to connect to it (checkHerdr)
	herdrFail      error // why it couldn't, nil when it could
	herdrCheck     int   // counts checkHerdr: the answer of the last counts
	backendNote    string
	backendGen     int // counts the notes: the timer of the last ends it

	// Clipboard.
	clipKeep      *ui.Signal[bool]
	clipRetention *ui.Signal[string]    // the label chosen
	clipTiles     map[string]ui.Element // the ignored apps' tiles, by bundle ID
	clipConfirm   *ui.Signal[bool]      // asking before clearing the history

	// About: the status line read out last (design.md 6).
	updateSaid string

	// Where each page that scrolls is scrolled to, by its ID (design.md
	// 4.3).
	scrolls map[string]*ui.ScrollState

	// The pictures of 出现位置: the one playing, and the one the pointer
	// is on, played yet (design.md 3.7); their elements, to paint again.
	play       thumbPlay
	restPos    string
	restPlayed bool
	restCancel func()
	pictures   []ui.Element
}

// makePrefs is Settings' state, without its window (a test's).
func makePrefs(g *gocast) *prefsWindow {
	p := &prefsWindow{
		g: g, page: pageShortcuts,
		editing: ui.NewSignal(false), draftName: ui.NewSignal(""), draftCommand: ui.NewSignal(""),
		envText: ui.NewSignal(""), envOpen: ui.NewSignal(false), makeDefault: ui.NewSignal(false),
		login: ui.NewSignal(false), autoUpdate: ui.NewSignal(false), autoRelaunch: ui.NewSignal(false),
		termLook: ui.NewSignal(0), fontSize: ui.NewSignal(0.0), termWidth: ui.NewSignal(0.0),
		termHeight: ui.NewSignal(0.0), termBackend: ui.NewSignal(""),
		clipKeep: ui.NewSignal(false), clipRetention: ui.NewSignal(""), clipTiles: map[string]ui.Element{},
		clipConfirm: ui.NewSignal(false),
		hk:          newHotkeyPage(), lives: map[any]liveSetting{},
	}
	p.termPos = p.live(&g.settings.TerminalPosition, func() string { return g.settings.TermPosition() })
	p.wireKeyNotes()
	return p
}

func newPrefsWindow(g *gocast) *prefsWindow {
	p := makePrefs(g)
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.SettingsTitle(),
		Hidden:               true,
		Width:                prefsWidth,
		Height:               prefsHeight,
		DisableResize:        true,
		TitleBarStyle:        mygo.TitleBarHidden, // the view draws under it, the traffic lights kept
		TrafficLightPosition: &mygo.Point{X: lightsAt - lightSize/2, Y: lightsAt - lightSize/2},
		Content:              ui.View(p.view),
	})
	p.win.OnFocus(func() { // the default folder, gone or back meanwhile; Rex and herdr too
		p.checkDefaultFolder()
		p.checkRex()
		p.checkHerdr()
		p.g.checkSync() // the sync too, as after System Settings
		p.checkCLI()
		p.changed()
	})
	p.win.OnClose(func(e *mygo.CloseEvent) {
		if g.quitting {
			return
		}
		e.PreventDefault()
		p.hide()
	})
	return p
}

// show shows Settings on page ("" for the one it showed last), centered,
// with Gocast the active app.
func (p *prefsWindow) show(page string) {
	if page != "" && page != p.page {
		p.leftPage(false)
		p.page = page
	}
	if p.g.loadPresets() { // edited by hand meanwhile
		p.g.presetsChanged()
	}
	p.g.refreshAppHotkeys(true)
	if !p.win.IsVisible() {
		p.g.launcher.clip.icons.shown() // the apps' icons on Shortcuts and Clipboard
	}
	if p.page == pageShortcuts {
		p.enterShortcuts()
	}
	p.login.Set(mygo.App.OpenAtLogin())
	p.autoUpdate.Set(p.g.settings.AutoUpdates())
	p.autoRelaunch.Set(p.g.settings.AutoRelaunches())
	p.showSet()
	p.termWidth.Set(float64(p.g.settings.TermWidth()))
	p.termHeight.Set(float64(p.g.settings.TermHeight()))
	p.termBackend.Set(backendLabel(p.g.settings.TermBackend()))
	p.checkDefaultFolder()
	p.checkRex()
	p.checkHerdr()
	p.enterGeneral()
	p.loadClipboard()
	if !p.win.IsVisible() {
		b := p.win.Bounds()
		at := mygo.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2}
		p.win.SetSize(prefsWidth, prefsFit(mygo.Screen.DisplayNearestPoint(at).WorkArea.Height))
		p.win.Center()
	}
	hidden := !p.win.IsVisible()
	mygo.App.Focus()
	p.win.Show()
	p.win.Focus()
	p.changed()
	if hidden {
		drawNow(p.win)
	}
}

// showSet has the widgets show the settings as they are, which another Mac may
// have set.
func (p *prefsWindow) showSet() {
	for _, l := range p.lives {
		l.show()
	}
	p.showLook()
}

// liveSetting is a setting a widget shows: its signal, and setting that again.
type liveSetting struct {
	signal any
	show   func()
}

// live is the signal of what read makes of the setting at, a field of
// gocast.settings, for a widget to show: showSet keeps it so.
func (p *prefsWindow) live[T comparable](at any, read func() T) *ui.Signal[T] {
	l, ok := p.lives[at]
	if !ok {
		s := ui.NewSignal(read())
		l = liveSetting{s, func() { s.Set(read()) }}
		p.lives[at] = l
	}
	return l.signal.(*ui.Signal[T])
}

// on is the signal of the switch of the setting at, which is on while the
// setting is when.
func (p *prefsWindow) on(at *bool, when bool) *ui.Signal[bool] {
	return p.live(at, func() bool { return *at == when })
}

// toggle is the switch of the setting at, on while that is when. Turned, the
// setting is saved, and in effect (followSettings).
func (p *prefsWindow) toggle(k tokens, at *bool, when bool, label string) ui.Element {
	on := p.on(at, when)
	return setSwitch(k, on, label).OnChange(func() {
		was := p.g.settings
		*at = on.Peek() == when
		p.g.saveSettings()
		p.g.followSettings(was)
	})
}

// showLook shows the floating terminal's look as Settings has it, and the
// font size new tabs have: the user's Ghostty config's, as it is now, till
// the user chose one (design.md 3.3b, copy.md 20).
func (p *prefsWindow) showLook() {
	p.termLook.Set(slices.Index(settings.TerminalLooks, p.g.settings.TermLook()))
	p.g.term.readConf()
	p.g.term.applyLook(p.g.term.prefs)
	p.fontSize.Set(float64(p.g.term.fontSize()))
}

// hide hides Settings, and Gocast with it, for the keyboard to go back to
// the app the user was in.
func (p *prefsWindow) hide() {
	p.stopRecording(false)
	p.endBackendNote()
	p.leftPage(true)
	p.win.Hide()
	mygo.App.Hide()
}

// prefsFit is how high the window is on a screen whose work area is room
// high: 16 clear of it where it has no room for prefsHeight.
func prefsFit(room int) int {
	if room <= 0 {
		return prefsHeight
	}
	return min(prefsHeight, room-16)
}

func (p *prefsWindow) view() {
	c := ui.Current()
	c.Root().Style(style.Background(func() style.Color { return kitOf(c.Preferences().HighContrast).setGround }))
	// Recording, the recorder takes it.
	ui.Show(p.of(func() bool { return !p.isRecording() }), func() { ui.Shortcut(ui.Cmd, ui.KeyW, p.hide) })
	kitView(setTheme, func(k tokens) {
		k = setTokens(k)
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
			p.sidebar(k)
			ui.Column().Style(style.Grow(1), style.Shrink(1)).Children(func() {
				dyn(&p.model, func() string { return p.page }, func(page string) { p.pageOf(k, page) })
				p.pageFade(k)
				bar := p.of(func() float32 {
					if p.page == pageShortcuts { // its search field stays from there
						return hkStuck
					}
					return prefsBarHeight
				})
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(bar), style.ZIndex(2)).DragWindow().AccessHidden(true)
			})
		})
		p.editor(k)
		p.clearConfirmation(k)
		ui.Show(func() bool { return p.editing.Get() || p.clipConfirm.Get() }, p.titleBar)
	})
}

// pageOf is the page with the ID: what it shows, in the column of its
// content, pageWidth wide, which scrolls.
func (p *prefsWindow) pageOf(k tokens, page string) {
	padding := style.Padding(pageTop, pageRight, pageBottom, pageLeft)
	if page == pageShortcuts {
		p.keyTaker()
	}
	view := ui.ScrollView().Style(style.Grow(1)).TrackScroll(p.scrollOf(page)).ScrollbarInsets(style.Pad(prefsBarHeight, 0, 0, 0)).Children(func() {
		content := ui.Column().Style(padding)
		if page == pageShortcuts {
			p.hk.content = content
		}
		content.Children(func() {
			switch page {
			case pageShortcuts:
				p.shortcutsPage(k)
			case pagePresets:
				p.presetsPage(k)
			case pageClipboard:
				p.clipboardPage(k)
			case pageSync:
				p.syncPage(k)
			case pageGeneral:
				p.generalPage(k)
			default:
				p.aboutPage(k)
			}
		})
	})
	if page == pageShortcuts {
		p.hk.view = view
		p.searchCover(k)
	}
}

// scrollOf is where the page with the ID is scrolled to.
func (p *prefsWindow) scrollOf(page string) *ui.ScrollState {
	if p.scrolls == nil {
		p.scrolls = map[string]*ui.ScrollState{}
	}
	if p.scrolls[page] == nil {
		p.scrolls[page] = ui.NewScrollState()
	}
	return p.scrolls[page]
}

// pageFade is what the page goes under at the top once it is scrolled past
// fadeAfter: the ground, whole for 40% of it, then less and less, coming
// and going in fadeFor; at once with less motion, which the animation is
// not told is no motion.
func (p *prefsWindow) pageFade(k tokens) {
	// One value for every page, so that it fades from one to the next too.
	shown := ui.AnimateTo(p.of(func() float32 { return b2f(p.scrollOf(p.page).Y() > fadeAfter) }), ui.Animation{Duration: fadeFor})
	fade := ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: k.setGround, At: 0}, {Color: k.setGround, At: 0.4}, {Color: alpha(k.setGround, 0), At: 1}}}
	ui.Show(func() bool { return shown.Get() > 0 }, func() {
		// Short of the bar the page scrolls by.
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(12), style.Height(fadeHeight), style.Opacity(shown.Get), style.ZIndex(1), ui.GradientFill(fade)).PassThrough(true)
	})
}

// titleBar is the band across the top of the window over a dialog's
// dimmed window, which moves the window as a title bar does: Settings
// hides its own (design.md 4.1). Without a dialog, the sidebar and the
// band over the page do.
func (p *prefsWindow) titleBar() {
	ui.Overlay(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(prefsBarHeight)).DragWindow().AccessHidden(true)
	})
}

// settingsPage is a tab of Settings' sidebar.
type settingsPage struct{ id, icon, label string }

// sidebar lists the pages, under the window's title and room for the
// traffic lights, About at the bottom; anywhere but on them, it moves the
// window (settings-design.md 2).
func (p *prefsWindow) sidebar(k tokens) {
	pages := []settingsPage{
		{pageShortcuts, "keyboard", locales.PageShortcuts()},
		{pagePresets, "apple.terminal", locales.PagePresets()},
		{pageClipboard, "doc.on.clipboard", locales.PageClipboard()},
		{pageSync, "arrow.triangle.2.circlepath.icloud", locales.PageSync()},
		{pageGeneral, "gearshape", locales.PageGeneral()},
		{pageAbout, "", locales.PageAbout()},
	}
	if !syncShips {
		pages = slices.DeleteFunc(pages, func(pg settingsPage) bool { return pg.id == pageSync })
	}
	// Not ui.Sidebar, whose items take SVG icons rather than SF Symbols;
	// as it, one stop of Tab, where Up and Down choose the page.
	move := func(d int) {
		i := slices.IndexFunc(pages, func(pg settingsPage) bool { return pg.id == p.page })
		if j := i + d; j >= 0 && j < len(pages) {
			p.goTo(pages[j].id)
		}
	}
	item := func(pg settingsPage, height float32, on func() bool) ui.Element {
		off := func() bool { return !on() }
		return ui.Row().Style(style.Height(height), style.NoShrink(true), style.Padding(0, 10), style.Radius(prefsSideRadius), style.Gap(prefsSideIconGap), style.Align(style.Center),
			style.When(on, raised(k)),
			style.When(off, style.Hover(style.Background(k.setFill)), style.Pressed(style.Background(k.setFill2)))).
			AccessSelected(on).Role(ui.RoleListItem).Label(pg.label).OnClick(func() { p.goTo(pg.id) })
	}
	ui.Column().Style(style.Width(prefsSideWidth), style.NoShrink(true), style.Padding(prefsSideTop, prefsSideRight, prefsSideBottom, prefsSideLeft)).DragWindow().Children(func() {
		ui.Text(locales.SettingsTitle()).Style(style.FontSize(24), style.FixedLineHeight(30), style.FontWeight(700), style.TextColor(k.text), style.SingleLine(true), style.Margin(0, 0, 16, 10), style.NoShrink(true)).Role(ui.RoleHeading)
		ui.Column().Style(style.Grow(1), style.Gap(2), style.Radius(prefsSideRadius)).Role(ui.RoleList).Label(locales.SettingsTitle()).Focusable().OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 {
				return false
			}
			switch ev.Key {
			case ui.KeyUp:
				move(-1)
			case ui.KeyDown:
				move(1)
			default:
				return false
			}
			return true
		}).Children(func() {
			for _, pg := range pages {
				on := p.of(func() bool { return p.page == pg.id })
				if pg.id == pageAbout {
					ui.Spacer()
					item(pg, prefsSideAbout, on).Children(func() { sideAboutItem(k) })
					continue
				}
				item(pg, prefsSideItem, on).Children(func() {
					ui.Box().Style(style.Width(prefsSideIconCell), style.Height(prefsSideIconCell), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).AccessHidden(true).Children(func() {
						liveSymbol(pg.icon, 16, func() style.Color {
							if on() {
								return k.text
							}
							return k.setText2
						})
					})
					ui.Text(pg.label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				})
			}
		})
	})
}

// sideAboutItem is what About's item shows: the app's icon, outlined in
// the dark, where its black goes into the ground; its name and version.
func sideAboutItem(k tokens) {
	ringedIcon(k, prefsSideAppIcon)
	ui.Column().Style(style.Shrink(1)).Children(func() {
		ui.Text(appName).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text), style.SingleLine(true))
		ui.Text(locales.AboutVersion(appVersion())).Style(style.FontSize(11.5), style.TextColor(k.setText2), style.SingleLine(true))
	})
}

func (p *prefsWindow) goTo(page string) {
	p.stopRecording(false)
	if page != p.page {
		p.endBackendNote()
		p.leftPage(false)
	}
	p.page = page
	if page == pageShortcuts {
		p.enterShortcuts()
	}
	if page == pageGeneral {
		p.autoUpdate.Set(p.g.settings.AutoUpdates())
		p.autoRelaunch.Set(p.g.settings.AutoRelaunches())
		p.enterGeneral()
	}
	if page == pageClipboard {
		p.loadClipboard()
	}
	p.changed()
}

// sysShowSettings shows the Settings window on a page, making Gocast the
// active app; tests note the page instead. Set in init: show leads back
// to openSettings, an initialization cycle.
var sysShowSettings func(p *prefsWindow, page string)

func init() { sysShowSettings = (*prefsWindow).show }

// openSettings shows Settings on a page ("" for the last one shown).
func (g *gocast) openSettings(page string) { sysShowSettings(g.prefs, page) }
