package app

import (
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/icon"
	"gocast/internal/herdr"
	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/locales"
)

// Settings pages, by their sidebar IDs (design.md 4.2).
const (
	pageShortcuts = "shortcuts"
	pagePresets   = "presets"
	pageClipboard = "clipboard"
	pageGeneral   = "general"
	pageAbout     = "about"
)

// prefsBarHeight is the band across the top of Settings, under the
// traffic lights, where the sidebar's tabs start and the page's header
// is: the window's title bar, hidden, so the view's to drag by (design.md
// 4.1).
const prefsBarHeight = 52

// The measures of a page (design.md 4.3): its padding, its content from
// pageTop, under the header; its cards, their border, their rows'
// padding; the header's frost fading in and out.
const (
	pageTop         = prefsBarHeight + 6
	pagePadX        = 28
	pageBottom      = 32
	prefsCardRadius = 12
	cardBorder      = 1
	cardPadX        = 16
	cardPadY        = 12
	frostFor        = 180 * time.Millisecond
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// prefsWindow is the Settings window: an ordinary window, the only one that
// makes Gocast the active app, which hides rather than closes, back on the
// page it showed.
type prefsWindow struct {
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

	// The preset editor.
	editing       bool
	editID        string // "" for a new preset
	draft         presets.Preset
	envText       string
	envOpen       bool
	makeDefault   bool
	nameProblem   string
	nameInput     ui.Handle
	focusName     bool
	confirmDelete bool // the editor asks before deleting

	// General.
	login      bool
	autoUpdate bool // 自动检查更新 (design.md 4.5)
	// autoRelaunch: 自动重新打开以更新, which counts only with autoUpdate
	// (design.md 4.4).
	autoRelaunch bool
	searchOnly   bool // the search panel opens with its search field alone
	calculator   bool // the search panel calculates (design.md 2.3a)
	screenOff    bool // Keep Awake lets the screen turn off (design.md 2.10)
	termLook     int  // the floating terminal's look chosen: its index in settings.TerminalLooks
	fontSize     float64
	folderGone   bool    // the default folder is not there, as of the last look
	termPos      string  // the floating terminal's position chosen (settings.TerminalPositions)
	termWidth    float64 // percent of the work area
	termHeight   float64
	hideBlur     bool
	// 终端运行在 (design.md 4.4): the option chosen, its label; whether
	// Rex is installed, and reachable, as of the last look; herdr too;
	// the note after a switch, till backendTill (zero: from the next
	// frame).
	termBackend    string
	rexAvailable   bool
	rexTesting     bool           // trying to connect to it (checkRex)
	rexFail        *rex.ConnError // why it couldn't, nil when it could
	rexCheck       int            // counts checkRex: the answer of the last counts
	herdrAvailable bool
	herdrTesting   bool  // trying to connect to it (checkHerdr)
	herdrFail      error // why it couldn't, nil when it could
	herdrCheck     int   // counts checkHerdr: the answer of the last counts
	backendNote    string
	backendTill    time.Time

	// Clipboard.
	clipKeep, clipPaste bool
	clipRetention       string // the label chosen
	clipIgnoredSel      string // the bundle ID of the ignored app chosen
	clipConfirm         bool   // asking before clearing the history

	// About: the status line read out last (design.md 6).
	updateSaid string

	// What moves the window: the sidebar, but for its tabs; the page's
	// header; and over a dialog, the band across the window's top.
	sideBar, header, bar ui.Handle
	// Where each page that scrolls is scrolled to, by its ID, and how
	// much the header's frost shows: what scrolls under it, or the
	// pointer over it, brings it in (design.md 4.3).
	scrolls map[string]*ui.ScrollState
	frostOn bool
	frost   float32

	// The pictures of 出现位置: the one playing, and the one the pointer
	// is on, since when, played yet (design.md 3.7).
	play       thumbPlay
	restPos    string
	restSince  time.Time
	restPlayed bool
}

func newPrefsWindow(g *gocast) *prefsWindow {
	p := &prefsWindow{g: g, page: pageShortcuts}
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         locales.SettingsTitle(),
		Hidden:        true,
		Width:         prefsWidth,
		Height:        prefsHeight,
		DisableResize: true,
		TitleBarStyle: mygo.TitleBarHidden, // the view draws under it, the traffic lights kept
		Transparent:   true,
		Vibrancy:      mygo.VibrancySidebar,
		Content:       ui.View(p.view),
	})
	p.win.OnFocus(func() { // the default folder, gone or back meanwhile; Rex and herdr too
		p.checkDefaultFolder()
		p.checkRex()
		p.checkHerdr()
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		p.win.Invalidate()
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
	if page != "" {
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
	p.login = mygo.App.OpenAtLogin()
	p.autoUpdate = p.g.settings.AutoUpdates()
	p.autoRelaunch = p.g.settings.AutoRelaunches()
	p.searchOnly = p.g.settings.SearchOnly
	p.calculator = p.g.settings.Calculator()
	p.screenOff = p.g.settings.AwakeScreenOff
	p.showLook()
	p.termPos = p.g.settings.TermPosition()
	p.termWidth = float64(p.g.settings.TermWidth())
	p.termHeight = float64(p.g.settings.TermHeight())
	p.hideBlur = !p.g.settings.KeepTerminalOnBlur
	p.termBackend = backendLabel(p.g.settings.TermBackend())
	p.checkDefaultFolder()
	p.checkRex()
	p.checkHerdr()
	p.loadClipboard()
	if !p.win.IsVisible() {
		p.win.Center()
	}
	mygo.App.Focus()
	p.win.Show()
	p.win.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	p.win.Invalidate()
}

// showLook shows the floating terminal's look as Settings has it, and the
// font size new tabs have: the user's Ghostty config's, as it is now, till
// the user chose one (design.md 3.3b, copy.md 20).
func (p *prefsWindow) showLook() {
	p.termLook = slices.Index(settings.TerminalLooks, p.g.settings.TermLook())
	p.g.term.readConf()
	p.g.term.applyLook(p.g.term.prefs)
	p.fontSize = float64(p.g.term.fontSize())
}

// hide hides Settings, and Gocast with it, for the keyboard to go back to
// the app the user was in.
func (p *prefsWindow) hide() {
	p.stopRecording(false)
	p.endBackendNote()
	p.win.Hide()
	mygo.App.Hide()
}

func (p *prefsWindow) view() {
	c := ui.Current()
	c.SetTheme(themed())
	k := tokensFor()
	root := c.Root()
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		root.Background(style.Transparent)
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		root.Background(k.groupFill)
	}
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	if !p.isRecording() && c.Shortcut(ui.Cmd, ui.KeyW) { // recording, the recorder takes it
		p.hide()
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		p.sidebar(k)
		// TODO(mygo 1.0): .Background(k.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Background(k.surface)).Children(func() {
			scrolls := p.page != pageShortcuts
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if scrolls {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key("page-" + p.page)
				ui.ScrollView().Style(style.Grow(1)).TrackScroll(p.scrollOf(p.page)).ScrollbarInsets(style.Pad(prefsBarHeight, 0, 0, 0)).Children(func() {
					ui.Column().Style(style.Padding(pageTop, pagePadX, pageBottom, pagePadX)).Children(func() {
						switch p.page {
						case pagePresets:
							p.presetsPage(k)
						case pageClipboard:
							p.clipboardPage(k)
						case pageGeneral:
							p.generalPage(k)
						default:
							p.aboutPage(k)
						}
					})
				})
			} else {
				// The page itself does not scroll, its list does (design.md
				// 4.4).
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Padding(pageTop, pagePadX, pageBottom, pagePadX)).Children(func() {
					p.shortcutsPage(k)
				})
			}
			p.pageHeader(k, scrolls)
			// The line between the sidebar and the page, the page's
			// (design.md 4.2).
			// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(1), style.Background(k.hairline), style.ZIndex(2)).PassThrough(true)
		})
	})
	p.editor(k)
	p.clearConfirmation(k)
	if p.editing || p.clipConfirm {
		p.titleBar()
	}
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// scrollOf is where the page with the ID is scrolled to.
func (p *prefsWindow) scrollOf(page string) *ui.ScrollState {
	if p.scrolls == nil {
		p.scrolls = map[string]*ui.ScrollState{}
	}
	if p.scrolls[page] == nil {
		p.scrolls[page] = &ui.ScrollState{}
	}
	return p.scrolls[page]
}

// pageName is the name of the page with the ID.
func pageName(page string) string {
	switch page {
	case pagePresets:
		return locales.PagePresets()
	case pageClipboard:
		return locales.PageClipboard()
	case pageGeneral:
		return locales.PageGeneral()
	case pageAbout:
		return locales.PageAbout()
	}
	return locales.PageShortcuts()
}

// pageHeader is the bar across the top of the page, under the traffic
// lights, which stays as the page scrolls: the page's name, and on a page
// that scrolls, the frosted edge of what scrolls under it, with a hairline
// along its bottom, fading in as the page is scrolled from its top or the
// pointer is over the bar, out as neither is (design.md 4.3). It moves the
// window, as a title bar.
func (p *prefsWindow) pageHeader(k tokens, scrolls bool) {
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	bar := ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(prefsBarHeight), style.Padding(0, pagePadX), style.Align(style.Center), style.ZIndex(2)).DragWindow().Bind(&p.header)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	p.frostOn = scrolls && (p.scrollOf(p.page).Y > 0 || bar.Hovered())
	target := float32(0)
	if p.frostOn {
		target = 1
	}
	// At once with less motion, which it is not told is no motion.
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	p.frost = bar.AnimateTo("frost", target, ui.Animation{Duration: frostFor})
	bar.Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(pageName(p.page)).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1)).Role(ui.RoleHeading)
	})
	// The frost, under the bar's name, not inside the bar: there, it
	// would frost the name too.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if p.frost > 0 {
		// TODO(mygo 1.0): .Opacity(p.frost) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(prefsBarHeight-1), style.Opacity(p.frost), style.ZIndex(1)).PassThrough(true).
			Material(glass.ScrollEdge{Hard: true, Background: k.surface})
		// TODO(mygo 1.0): .Opacity(p.frost) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(prefsBarHeight-1), style.Height(1), style.Opacity(p.frost), style.ZIndex(1), style.Background(k.hairline)).PassThrough(true)

	}
}

// titleBar is the band across the top of the window over a dialog's
// dimmed window, which moves the window as a title bar does: Settings
// hides its own (design.md 4.1). Without a dialog, the sidebar and the
// page's header do.
func (p *prefsWindow) titleBar() {
	ui.Overlay(func() {
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(prefsBarHeight)).DragWindow().AccessHidden(true).Bind(&p.bar)
	})
}

// sidebar lists the pages, under room for the traffic lights, on the
// window's sidebar material; anywhere but on its tabs, it moves the
// window (design.md 4.2).
func (p *prefsWindow) sidebar(k tokens) {
	c := ui.Current()
	pages := []struct{ id, icon, label string }{
		{pageShortcuts, "keyboard", locales.PageShortcuts()},
		{pagePresets, "apple.terminal", locales.PagePresets()},
		{pageClipboard, "doc.on.clipboard", locales.PageClipboard()},
		{pageGeneral, "gearshape", locales.PageGeneral()},
		{pageAbout, "info.circle", locales.PageAbout()},
	}
	// Not ui.Sidebar, whose items take SVG icons rather than SF Symbols;
	// as it, one stop of Tab, where Up and Down choose the page.
	move := func(d int) {
		i := slices.IndexFunc(pages, func(pg struct{ id, icon, label string }) bool { return pg.id == p.page })
		if j := i + d; j >= 0 && j < len(pages) {
			p.goTo(pages[j].id)
		}
	}
	accent := style.Palette.Accent
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	ui.Column().Style(style.Width(200), style.NoShrink(true), style.Padding(prefsBarHeight, 10, 10, 10)).DragWindow().Bind(&p.sideBar).Children(func() {
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		ui.Column().Role(ui.RoleList).Label(locales.SettingsTitle()).Focusable().HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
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
			// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
			p.win.Invalidate()
			return true
		}).Children(func() {
			// Chosen in the selection gray, as the search results and
			// the terminal's tabs, its icon in the accent (design.md 4.2).
			ui.Themed(sidebarTheme(k)).Style(style.Background(style.Transparent), style.Gap(2)).Children(func() {
				for _, pg := range pages {
					on := p.page == pg.id
					icon := k.textSecondary
					if on {
						icon = accent
					}
					id := pg.id
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					c.Key(id)
					ui.Row().Style(style.Height(32), style.Padding(0, 9), style.Radius(8), style.Gap(9), style.Align(style.Center)).Selected(on).
						Role(ui.RoleListItem).Label(pg.label).OnClick(func() { p.goTo(id) }).Children(func() {
						sfsymbols.Symbol(pg.icon).Size(16).Color(icon)
						// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(pg.label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
					})
				}
			})
		})
	})
}

func (p *prefsWindow) goTo(page string) {
	p.stopRecording(false)
	if page != p.page {
		p.endBackendNote()
	}
	p.page = page
	if page == pageShortcuts {
		p.enterShortcuts()
	}
	if page == pageGeneral {
		p.autoUpdate = p.g.settings.AutoUpdates()
		p.autoRelaunch = p.g.settings.AutoRelaunches()
	}
	if page == pageClipboard {
		p.loadClipboard()
	}
}

// --- Layout helpers (design.md 4.3) ---

// groupTitle is the title over a card (13 Semibold), and its description
// under it (12, textSecondary), in by 4, 8 over the card.
func groupTitle(k tokens, title, desc string) {
	ui.Column().Style(style.Gap(2), style.Margin(0, 4, 8, 4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		if desc != "" {
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(desc).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
		}
	})
}

// card is a block of Settings on the page's own white, set apart by a
// hairline around it: a card of rows, or what else stands in a block.
func card(k tokens) ui.Element {
	// TODO(mygo 1.0): .Background(k.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(style.Background(k.surface), style.BorderWidth(cardBorder), style.BorderColor(k.hairline), style.Radius(prefsCardRadius))
}

// group is a card of rows, rows separated by hairlines.
type group struct{ rows int }

func newGroup(k tokens, rows func(g *group)) {
	g := &group{}
	card(k).Style(style.Margin(0, 0, 20, 0)).Children(func() { rows(g) })
}

// newGroupNoted is a group with a note under it (12, textSecondary), in by
// 4, 20 over what follows.
func newGroupNoted(k tokens, note string, rows func(g *group)) {
	g := &group{}
	card(k).Children(func() { rows(g) })
	// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary), style.Margin(6, 4, 20, 4))
}

// groupDivider is the hairline between a group's rows, across the card
// (design.md 4.3).
func groupDivider(k tokens) {
	// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Height(1), style.Background(k.hairline), style.NoShrink(true))
}

// row is a row of a group: label and a description under it at the left,
// the control at the right. A description in the warning color says a
// problem, after a warning sign.
func (g *group) row(k tokens, label, desc string, descColor style.Color, control func()) {
	g.rowWith(k, label, desc, descColor, nil, control)
}

// rowOff is a row that is dimmed while off, its label, description and
// control, which takes no clicks then (MyGo's disabled state).
func (g *group) rowOff(k tokens, off bool, label, desc string, descColor style.Color, control func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Row().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Disabled(off).Children(func() {
		rowLine(k, label, desc, descColor, nil, control)
	})
}

// rowWith is a row whose label has under, as a button, under its
// description.
func (g *group) rowWith(k tokens, label, desc string, descColor style.Color, under, control func()) {
	g.rowBelow(k, label, desc, descColor, under, control, nil)
}

// rowBelow is rowWith's row with below, when there is one, under its
// label and control, rowBelowGap under them, across the row's width, as
// a paragraph too long for the label's side (design.md 4.4: herdr's
// limits).
func (g *group) rowBelow(k tokens, label, desc string, descColor style.Color, under, control, below func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if below != nil {
		ui.Column().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(rowBelowGap)).Children(func() {
			ui.Row().Style(style.MinHeight(48-2*cardPadY), style.Gap(16), style.Align(style.Center)).Children(func() {
				rowLine(k, label, desc, descColor, under, control)
			})
			below()
		})
		return
	}
	ui.Row().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Children(func() {
		rowLine(k, label, desc, descColor, under, control)
	})
}

// rowBelowGap is the gap over the paragraph across a row (rowBelow).
const rowBelowGap = 6

// rowLine is what a row shows side by side: its label, with its
// description and under under it, and its control.
func rowLine(k tokens, label, desc string, descColor style.Color, under, control func()) {
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(3)).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text))
		if desc != "" && descColor == k.warning {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				sfsymbols.Symbol("exclamationmark.triangle").Size(12).Color(k.warning)
				ui.Text(desc).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(descColor), style.Shrink(1))
			})
		} else if desc != "" {
			ui.Text(desc).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(descColor))
		}
		if under != nil {
			under()
		}
	})
	if control != nil {
		control()
	}
}

// --- Shortcuts ---

// The notices of the Shortcuts page.
const (
	noticeNone      = iota
	noticeSpotlight // Spotlight has ⌘Space: ⌥⇧Space stands in
	noticeSolved    // ⌘Space is the search panel's now
)

// noticeSolvedFor is how long "Now using ⌘Space" shows.
const noticeSolvedFor = 3 * time.Second

// spotlightNotice is the notice over the shortcuts, on the groups' fill:
// that Spotlight has ⌘Space, with a button to System Settings and one to
// keep ⌥⇧Space; then, once the user freed ⌘Space, that the search panel
// has it, for a while (design.md 4.4).
func (p *prefsWindow) spotlightNotice(k tokens) {
	c := ui.Current()
	if p.notice == noticeNone {
		return
	}
	// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
	fade := &ui.Motion{Opacity: 0}
	// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
	tr := ui.ElementTransition{Exit: fade, ExitDuration: 150 * time.Millisecond}
	if c.Preferences().ReduceMotion {
		tr = ui.ElementTransition{}
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("spotlightNotice")
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	block := card(k).Style(style.Direction(style.Horizontal), style.Padding(14), style.Gap(10), style.Margin(0, 0, 14, 0), style.NoShrink(true), style.Align(style.Start)).Transition(tr)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if p.notice == noticeSolved {
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		block.AlignItems(style.Center).Role(ui.RoleStatus).Children(func() {
			sfsymbols.Symbol("checkmark.circle.fill").Size(16).Color(k.success)
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ShortcutSpotlightSolved()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text))
		})
		return
	}
	block.Role(ui.RoleGroup).Label(locales.ShortcutSpotlightTitle()).Children(func() {
		sfsymbols.Symbol("exclamationmark.triangle.fill").Size(16).Color(k.warning)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ShortcutSpotlightTitle()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ShortcutSpotlightBody()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
			ui.Row().Style(style.Gap(8), style.Margin(8, 0, 0, 0)).Children(func() { // 10 under the text with the column's gap
				ui.PrimaryButton(locales.ShortcutSpotlightOpen()).OnClick(func() {
					if err := mygo.Shell.OpenExternal(shortcut.SpotlightURL); err != nil {
						log.Printf("system settings: %v", err)
					}
				})
				ui.Button(locales.ShortcutSpotlightKeep()).OnClick(func() {
					p.notice = noticeNone
					p.g.keepFallback()
					// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
					p.win.Invalidate()
				})
			})
		})
	})
}

// spotlightSolved says, in place of the notice, that the search panel
// has ⌘Space now, for noticeSolvedFor, if the notice showed.
func (p *prefsWindow) spotlightSolved() {
	if p.notice == noticeNone {
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		p.win.Invalidate()
		return
	}
	p.notice = noticeSolved
	p.noticeGen++
	gen := p.noticeGen
	time.AfterFunc(noticeSolvedFor, func() {
		p.win.Update(func() {
			if p.noticeGen == gen && p.notice == noticeSolved {
				p.notice = noticeNone
			}
		})
	})
	p.win.Invalidate()
}

// --- Floating Terminal: the terminal, then its presets ---

// terminalGroup is the floating terminal's own settings, over the
// presets on their page, with the note on resizing under it (design.md
// 4.4).
func (p *prefsWindow) terminalGroup(k tokens) {
	// From the least the terminal is wide on its display; the width set
	// shown no less, though kept until changed. Before the position's
	// pictures, which draw the terminal at that width in the same frame.
	lo := settings.MinTermWidth(p.g.term.workAreaWidth())
	p.termWidth = max(p.termWidth, float64(lo))
	newGroupNoted(k, locales.GeneralTerminalGroupHint(), func(g *group) {
		p.backendRow(k, g)
		p.defaultFolderRow(k, g)
		p.lookRow(k, g)
		g.row(k, locales.GeneralFontSize(), "", k.textSecondary, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(strconv.FormatFloat(p.fontSize, 'f', -1, 32)).Style(style.FontSize(13), style.Font("monospace"), style.TextColor(k.text))
				// TODO(mygo 1.0): ui.Stepper takes a signal in 1.0, not a pointer: keep p.fontSize in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Stepper(&p.fontSize, settings.MinFontSize, settings.MaxFontSize, 1).Label(locales.GeneralFontSize()).Changed() {
					// Kept, 13 too: chosen here, it is Gocast's from now on,
					// whatever Ghostty's config says (settings.Settings.FontSize).
					p.fontSize = math.Round(p.fontSize) // a step from Ghostty's 16.5
					p.g.settings.FontSize = int(p.fontSize)
					p.g.saveSettings()
					p.g.term.fontChanged()
				}
			})
		})
		p.positionRow(k, g)
		sizeHint := locales.GeneralSizeHint()
		g.row(k, locales.GeneralWidth(), sizeHint, k.textSecondary, func() {
			if p.percentSlider(k, locales.GeneralWidth(), &p.termWidth, lo, settings.MaxTerminalWidth) {
				p.g.settings.TerminalWidth = int(p.termWidth)
				p.g.saveSettings()
				p.g.term.sizeChanged()
			}
		})
		g.row(k, locales.GeneralHeight(), sizeHint, k.textSecondary, func() {
			if p.percentSlider(k, locales.GeneralHeight(), &p.termHeight, settings.MinTerminalHeight, settings.MaxTerminalHeight) {
				p.g.settings.TerminalHeight = int(p.termHeight)
				p.g.saveSettings()
				p.g.term.sizeChanged()
			}
		})
		g.row(k, locales.GeneralHideOnBlur(), locales.GeneralHideOnBlurHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.hideBlur in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.hideBlur).Label(locales.GeneralHideOnBlur()).Changed() {
				p.g.settings.KeepTerminalOnBlur = !p.hideBlur
				p.g.saveSettings()
			}
		})
	})
}

// lookRow chooses what the floating terminal looks like (design.md 3.3b,
// 4.4): Ghostty or Gocast, the note under it saying what the one chosen
// is, Ghostty's whether the user's Ghostty config changed it (copy.md
// 20). Saved, and every tab of the terminal changed, at once; the font
// size shown the look's, till the user chose one.
func (p *prefsWindow) lookRow(k tokens, g *group) {
	hint := p.g.term.confHint()
	if settings.TerminalLooks[p.termLook] == settings.LookGocast {
		hint = locales.GeneralTermLookGocastHint()
	}
	g.row(k, locales.GeneralTermLook(), hint, k.textSecondary, func() {
		ui.Themed(segmentTheme()).Style(style.Background(style.Transparent), style.NoShrink(true)).Children(func() {
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep p.termLook in a *ui.Signal and pass it
			seg := ui.Segmented(&p.termLook, locales.GeneralTermLookGhostty(), locales.GeneralTermLookGocast()).
				Style(style.Height(24), style.FontSize(12), style.NoShrink(true)).Label(locales.GeneralTermLook())
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if seg.Changed() {
				p.g.settings.SetTermLook(settings.TerminalLooks[p.termLook])
				p.g.saveSettings()
				p.g.term.lookChanged()
				p.fontSize = float64(p.g.term.fontSize())
			}
		})
	})
}

// positionLabel names the floating terminal's position pos, one of
// settings.TerminalPositions (copy.md 17).
func positionLabel(pos string) string {
	switch pos {
	case settings.PositionCenter:
		return locales.GeneralPositionCenter()
	case settings.PositionBottom:
		return locales.GeneralPositionBottom()
	case settings.PositionLeft:
		return locales.GeneralPositionLeft()
	case settings.PositionRight:
		return locales.GeneralPositionRight()
	case settings.PositionPointer:
		return locales.GeneralPositionPointer()
	}
	return locales.GeneralPositionTop()
}

// positionRow chooses where the floating terminal shows (design.md 3.7):
// its name and note over a row of the six positions' pictures, a radio
// group, each named under its picture. A picture clicked, or its name, or
// the arrows, choose it: saved at once, and the terminal showing moved
// there at once. The note says how At Pointer places it, while chosen.
func (p *prefsWindow) positionRow(k tokens, g *group) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	// The note of the position chosen, as the pictures show it, in the
	// same frame; as high as the higher of the two, wrapped, for the
	// pictures under it not to move as it changes (design.md 3.7).
	hint := positionHint(p.termPos)
	lines := max(textLines(locales.GeneralPositionHint(), 12, positionRowWidth), textLines(locales.GeneralPositionPointerHint(), 12, positionRowWidth))
	hintHeight := float32(lines) * 12 * 1.4
	ui.Column().Style(style.Padding(cardPadY, cardPadX), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Gap(3)).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.GeneralPosition()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text))
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .MinHeight(hintHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(hint).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary), style.MinHeight(hintHeight))
		})
		p.positionPictures(k, hint)
	})
}

// textLines is how many lines s takes at size, wrapped at width.
func textLines(s string, size, width float32) int {
	c := ui.Current()
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	_, line := c.MeasureText(0, ui.Span{Text: "x", Style: style.FontSize(size)})
	_, h := c.MeasureText(width, ui.Span{Text: s, Style: style.FontSize(size)})
	return max(int(math.Round(float64(h/line))), 1)
}

// positionHint is the note under 出现位置 while pos is chosen: how At
// Pointer places the terminal, else on which display (copy.md 17).
func positionHint(pos string) string {
	if pos == settings.PositionPointer {
		return locales.GeneralPositionPointerHint()
	}
	return locales.GeneralPositionHint()
}

// positionRowWidth is the width of the row of pictures, in a card on a
// page of the Settings window, which does not resize: the window less the
// sidebar and the page's padding, less the card's border and the row's
// padding; about 88 for each of six (design.md 4.3).
const positionRowWidth = prefsWidth - hkContentLeft - pagePadX - 2*cardBorder - 2*cardPadX

// positionsPerRow is how many pictures a row of them holds: all of them,
// or half where a cell would be under pictureCell wide, from the row's
// width, which is fixed; not as laid out in the last frame, which the
// first frame of the page doesn't have, or has of another page's element.
func positionsPerRow(n int) int {
	if positionRowWidth/float32(n) < pictureCell {
		return (n + 1) / 2
	}
	return n
}

// positionPictures is the radio group of the positions' pictures, across
// the row in cells of equal width, in two rows of three where a cell
// would be under pictureCell wide. The arrows choose the next or the one
// before, stopping at the ends. The picture chosen plays, and one the
// pointer rests on (design.md 3.7).
func (p *prefsWindow) positionPictures(k tokens, hint string) {
	c := ui.Current()
	positions := settings.TerminalPositions
	perRow := positionsPerRow(len(positions))
	focusedAt := -1
	now, on := c.Now(), ""
	cell := func(i int, pos string) {
		name := positionLabel(pos)
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("position-" + pos)
		// TODO(mygo 1.0): ui.RadioBase takes a signal in 1.0, not a pointer: keep p.termPos in a *ui.Signal and pass it
		item := ui.RadioBase(&p.termPos, pos).Style(style.Direction(style.Vertical), style.Grow(1), style.Basis(0), style.Align(style.Center), style.Gap(nameGap), style.Cursor(style.CursorDefault)).FocusRing(false).Label(name)
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if item.Changed() {
			p.g.settings.SetTermPosition(p.termPos)
			p.g.saveSettings()
			p.g.term.positionChanged()
			p.choosePicture(pos)
		}
		if item.Focused() {
			focusedAt = i
		}
		chosen := p.termPos == pos
		item.Children(func() {
			pose := func() thumbPose { return p.play.poseOf(pos, now) }
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			if p.positionPicture(pos, chosen, item.FocusVisible(), item.Pressed(), pose) {
				on = pos
			}
			t := ui.Text(name).Style(style.FontSize(12), style.FixedLineHeight(nameLine), style.SingleLine(true)).AccessHidden(true)
			if chosen {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
				t.FontWeight(500).TextColor(k.text)
			} else {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				t.TextColor(k.textSecondary)
			}
		})
	}
	group := ui.RadioGroup(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for start := 0; start < len(positions); start += perRow {
			ui.Row().Children(func() {
				for i := start; i < min(start+perRow, len(positions)); i++ {
					cell(i, positions[i])
				}
			})
		}
	}).Style(style.Gap(pictureRowGap)).Label(locales.GeneralPosition()).Description(hint)
	p.restOn(on)
	p.playOn()
	// The group goes round from the last to the first: not here.
	switch focusedAt {
	case 0:
		// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
		group.Shortcut(0, ui.KeyLeft)
		group.Shortcut(0, ui.KeyUp)
	case len(positions) - 1:
		group.Shortcut(0, ui.KeyRight)
		group.Shortcut(0, ui.KeyDown)
	}
}

func (p *prefsWindow) presetsPage(k tokens) {
	c := ui.Current()
	p.terminalGroup(k)
	groupTitle(k, locales.PresetsGroup(), locales.PresetsIntro())
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(p.g.presets) == 0 {
		card(k).Style(style.Height(160), style.Justify(style.Center), style.Align(style.Center), style.Gap(6)).Children(func() {
			sfsymbols.Symbol("apple.terminal").Size(28).Color(k.textSecondary)
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.PresetsEmptyTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.text))
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.PresetsEmptyExample()).Style(style.FontSize(13), style.TextColor(k.textSecondary))
			ui.PrimaryButton(locales.PresetsAdd()).Style(style.Margin(6, 0, 0, 0)).OnClick(func() { p.edit("") })
		})
		return
	}
	card(k).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, pr := range p.g.presets {
			if i > 0 {
				groupDivider(k)
			}
			id := pr.ID
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(id)
			ui.Row().Style(style.Height(52), style.Padding(0, cardPadX), style.Gap(8), style.Align(style.Center)).Role(ui.RoleButton).
				Label(presetTitle(pr) + "，" + p.g.presetSubtitle(pr)).OnClick(func() { p.edit(id) }).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(presetTitle(pr)).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
						if pr.Default {
							// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Height(18), style.Padding(0, 6), style.Radius(9), style.Background(k.keycap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(locales.PresetDefaultBadge()).Style(style.FontSize(11), style.TextColor(k.textSecondary))
							})
						}
					})
					// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(p.g.presetSubtitle(pr)).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
				})
				sfsymbols.Symbol("chevron.right").Size(12).Color(k.textSecondary)
			})
		}
	})
	ui.Row().Style(style.Margin(12, 0, 0, 0)).Children(func() {
		ui.Button("+ " + locales.PresetsAdd()).OnClick(func() { p.edit("") })
	})
}

// edit opens the editor of the preset with the ID, or of a new one.
func (p *prefsWindow) edit(id string) {
	p.editID, p.draft = "", presets.Preset{}
	if i := presets.Find(p.g.presets, id); i >= 0 {
		p.editID, p.draft = id, p.g.presets[i]
	}
	p.envText = presets.FormatEnv(p.draft.Env)
	p.envOpen = p.envText != ""
	p.makeDefault = p.draft.Default
	p.nameProblem = ""
	p.editing, p.focusName, p.confirmDelete = true, true, false
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	p.win.Invalidate()
}

// editor is the dialog editing a preset, over Settings.
func (p *prefsWindow) editor(k tokens) {
	if !p.editing {
		return
	}
	submit := false // Enter in a single-line field saves
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep p.editing in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&p.editing, func() {
		if p.confirmDelete {
			p.deleteConfirmation(k)
			return
		}
		ui.Column().Style(style.Width(460), style.Padding(20), style.Gap(16)).Children(func() {
			ui.Form(func() {
				ui.Field(locales.PresetName(), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep p.draft.Name in a *ui.Signal and pass it
					// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
					in := ui.TextInput(&p.draft.Name).Placeholder(locales.PresetNamePlaceholder()).Bind(&p.nameInput)
					if p.focusName {
						p.focusName = false
						// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
						in.Focus()
					}
					// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
					submit = submit || in.Submitted()
				}).Error(p.nameProblem)
				ui.Field(locales.PresetFolder(), func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						// TODO(mygo 1.0): .Background(k.cardFill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Height(28), style.Grow(1), style.Shrink(1), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline), style.Justify(style.Center)).Children(func() {
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if strings.TrimSpace(p.draft.Dir) != "" {
								// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(presets.ShortPath(p.draft.Dir)).Style(style.FontSize(12), style.Font("monospace"), style.TextColor(k.text), style.SingleLine(true)).TruncateMiddle()
							} else { // the default folder, which it starts in
								// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(locales.PresetFolderDefault(presets.ShortPath(p.g.settings.TerminalDir))).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
							}
						})
						ui.Button(locales.PresetChoose()).OnClick(p.chooseFolder)
					})
				})
				ui.Field(locales.PresetCommand(), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep p.draft.Command in a *ui.Signal and pass it
					cmd := ui.TextInput(&p.draft.Command).Placeholder(locales.PresetCommandPlaceholder()).Style(style.Font("monospace"), style.FontSize(13))
					// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
					submit = submit || cmd.Submitted()
				})
				ui.Field("", func() {
					// TODO(mygo 1.0): ui.Collapsible takes a signal in 1.0, not a pointer: keep p.envOpen in a *ui.Signal and pass it
					ui.Collapsible(locales.PresetEnv(), &p.envOpen, func() {
						// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep p.envText in a *ui.Signal and pass it
						ui.TextArea(&p.envText).Lines(4, 4).Placeholder(locales.PresetEnvHint()).Label(locales.PresetEnv()).Style(style.Font("monospace"), style.FontSize(12))
					})
				})
				ui.Field("", func() {
					// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep p.makeDefault in a *ui.Signal and pass it
					ui.Checkbox(&p.makeDefault, locales.PresetMakeDefault())
				}).Description(locales.PresetDefaultHint())
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if p.editID != "" {
					// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.PresetDelete()).Style(style.FontSize(13), style.TextColor(k.danger)).Role(ui.RoleButton).
						Label(locales.PresetDelete()).OnClick(func() { p.confirmDelete = true })
				}
				ui.Spacer()
				ui.Button(locales.Cancel()).OnClick(func() { p.editing = false })
				ui.PrimaryButton(locales.Save()).KeyShortcuts(0, ui.KeyEnter).OnClick(p.save)
			})
		})
	})
	if !p.editing && p.confirmDelete { // Escape: back to the editor
		p.editing, p.confirmDelete = true, false
	}
	if submit {
		p.save()
	}
}

// deleteConfirmation asks before deleting the preset, in place of the
// editor: an alert, but with Delete in danger red, and Cancel the default,
// as for any destructive choice on the Mac.
func (p *prefsWindow) deleteConfirmation(k tokens) {
	ui.Column().Style(style.Width(300), style.Padding(20), style.Gap(8)).Role(ui.RoleAlertDialog).
		Label(locales.PresetDeleteTitle(presetTitle(p.draft))).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.PresetDeleteTitle(presetTitle(p.draft))).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.PresetDeleteMessage()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		ui.Row().Style(style.Margin(12, 0, 0, 0), style.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button(locales.Cancel()).AutoFocus().OnClick(func() { p.confirmDelete = false })
			// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Button(locales.Delete()).Style(style.TextColor(k.danger)).OnClick(p.delete)
		})
	})
}

func (p *prefsWindow) chooseFolder() {
	if dir, ok := p.pickFolder(p.g.workDir(p.draft)); ok {
		p.draft.Dir = dir
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		p.win.Invalidate()
	}
}

// pickFolder asks for a folder with the system's dialog, from start: the
// one chosen, as the user reads it (~/Work), and whether there was one.
func (p *prefsWindow) pickFolder(start string) (string, bool) {
	if !isDir(start) {
		start = presets.ExpandHome("~")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: p.win, Directory: true, DefaultPath: start, CreateDirectories: true, ButtonLabel: locales.DialogChoose()})
	if err != nil {
		log.Print(err)
		return "", false
	}
	if len(paths) == 0 {
		return "", false
	}
	return presets.ShortPath(paths[0]), true
}

// save checks the draft and saves it, or says what to fix under its
// field, the focus in the first.
func (p *prefsWindow) save() {
	d := p.draft
	d.Name = strings.TrimSpace(d.Name)
	d.Command = strings.TrimSpace(d.Command)
	d.ID = p.editID
	name := presets.Validate(d, p.g.presets)
	p.nameProblem = ""
	switch name {
	case presets.NameEmpty:
		p.nameProblem = locales.PresetNameEmpty()
	case presets.NameTaken:
		p.nameProblem = locales.PresetNameTaken(d.Name)
	}
	if p.nameProblem != "" {
		p.nameInput.Focus()
	}
	if p.nameProblem != "" {
		return
	}
	if d.ID == "" {
		d.ID = presets.NewID()
	}
	d.Env = presets.ParseEnv(p.envText)
	d.Default = p.makeDefault
	ps := slices.Clone(p.g.presets)
	if d.Default {
		for i := range ps {
			ps[i].Default = false
		}
	}
	if i := presets.Find(ps, d.ID); i >= 0 {
		ps[i] = d
	} else {
		ps = append(ps, d)
	}
	if err := p.g.savePresets(ps); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.editing = false
}

func (p *prefsWindow) delete() {
	p.confirmDelete = false
	ps := slices.Clone(p.g.presets)
	if i := presets.Find(ps, p.editID); i >= 0 {
		ps = slices.Delete(ps, i, i+1)
	}
	if err := p.g.savePresets(ps); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.editing = false
}

// --- General ---

// searchOnlyHint is the note under "Show only the search field", with the
// search panel's shortcut as registered, else as set (copy.md 4.3).
func searchOnlyHint(registered, set string) string {
	if registered == "" {
		registered = set
	}
	return locales.GeneralSearchOnlyHint(shortcut.Glyphs(registered))
}

func (p *prefsWindow) generalPage(k tokens) {
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralLogin(), locales.GeneralLoginHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.login in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.login).Label(locales.GeneralLogin()).Changed() {
				if err := mygo.App.SetOpenAtLogin(p.login); err != nil {
					log.Printf("open at login: %v", err)
					if p.g.loadPresets() { // edited by hand meanwhile
						p.g.presetsChanged()
					}
					p.login = mygo.App.OpenAtLogin()
				}
			}
		})
		// Off: checks only as asked; a version downloaded stays ready
		// (design.md 4.4, 4.5).
		g.row(k, locales.GeneralAutoUpdate(), locales.GeneralAutoUpdateHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.autoUpdate in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.autoUpdate).Label(locales.GeneralAutoUpdate()).Changed() {
				p.g.setAutoUpdates(p.autoUpdate)
			}
		})
		// Right under it, dimmed while it is off or this build can't
		// update itself: its value kept, and of no effect (design.md 4.4).
		g.rowOff(k, !p.autoUpdate || !p.g.updates.canUpdate(), locales.GeneralAutoRelaunch(), locales.GeneralAutoRelaunchHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.autoRelaunch in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.autoRelaunch).Label(locales.GeneralAutoRelaunch()).Changed() {
				p.g.setAutoRelaunch(p.autoRelaunch)
			}
		})
		// Taken as the panel next shows (design.md 4.4).
		g.row(k, locales.GeneralSearchOnly(), searchOnlyHint(p.g.launcherKey, p.g.settings.Launcher()), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.searchOnly in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.searchOnly).Label(locales.GeneralSearchOnly()).Changed() {
				p.g.settings.SearchOnly = p.searchOnly
				p.g.saveSettings()
			}
		})
		// Off: no card, no fetching; the rates kept stay (design.md 4.4).
		g.row(k, locales.GeneralCalculator(), locales.GeneralCalculatorHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.calculator in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.calculator).Label(locales.GeneralCalculator()).Changed() {
				p.g.calc.setOn(p.calculator)
			}
		})
	})
	// Keep Awake's one switch, a group of its own with no title: at once,
	// to a session running too, saying nothing (design.md 2.10).
	newGroup(k, func(g *group) {
		g.row(k, locales.AwakeScreenOff(), locales.AwakeScreenOffNote(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.screenOff in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.screenOff).Label(locales.AwakeScreenOff()).Changed() && !p.g.setAwakeScreenOff(p.screenOff) {
				p.screenOff = p.g.settings.AwakeScreenOff
			}
		})
	})
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralAppearance(), "", k.textSecondary, func() {
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.GeneralAppearanceHint()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		})
	})
}

// percentSlider is a slider of the floating terminal's size, in steps of
// settings.SizeStep, with its value at its left, as the font size's; it
// reports a new value.
func (p *prefsWindow) percentSlider(k tokens, label string, value *float64, lo, hi int) bool {
	changed := false
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.GeneralPercent(int(*value))).Style(style.FontSize(13), style.Font("monospace"), style.TextColor(k.text), style.Width(40), style.TextAlign(style.End))
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		changed = ui.Slider(value, float64(lo), float64(hi)).Step(settings.SizeStep).Style(style.Width(200)).Label(label).Changed()
	})
	if changed {
		*value = float64(settings.SnapPercent(*value, lo, hi))
	}
	return changed
}

// terminalSizeChanged shows the size the floating terminal was dragged to.
func (p *prefsWindow) terminalSizeChanged() {
	p.termWidth = float64(p.g.settings.TermWidth())
	p.termHeight = float64(p.g.settings.TermHeight())
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	p.win.Invalidate()
}

// --- About ---

// aboutPage is About: the app icon, name, tagline and version, then the
// button of updates and the status line under it, which says what the
// check found on the page (design.md 4.4, 4.5).
func (p *prefsWindow) aboutPage(k tokens) {
	st := p.g.updates.about()
	// In the room under the header (design.md 4.3).
	ui.Column().Style(style.MinHeight(prefsHeight-pageTop-pageBottom), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		// The app icon, icon.png at 64 (design.md 1.6, 4.2).
		ui.Image(appIcon()).Style(style.Width(64), style.Height(64), style.NoShrink(true))
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(appName).Style(style.FontSize(20), style.FontWeight(600), style.TextColor(k.text), style.Margin(12, 0, 0, 0))
		// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.AboutTagline()).Style(style.FontSize(13), style.TextColor(k.textSecondary))
		// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.AboutVersion(appVersion())).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.Margin(4, 0, 16, 0))
		p.aboutButton(st)
		p.aboutStatusLine(k, st)
	})
}

// iconPNG is the app icon, 1024 px; icon/make-icon.py draws it.
var iconPNG = icon.App

var appIconBitmap *ui.Bitmap

// appIcon is iconPNG as a bitmap, made once; MyGo draws it at 64 from a
// halved copy, smoothly.
func appIcon() *ui.Bitmap {
	if appIconBitmap == nil {
		appIconBitmap, _ = ui.DecodeBitmap(iconPNG)
	}
	return appIconBitmap
}

// appVersion is the packaged app's version, "dev" for a build not
// packaged (go run, go build).
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "dev"
}

// backendSelect is the drop-down of Settings › Terminal's row 终端运行在,
// choosing among labels, those of backends, into p.termBackend; whether
// the user chose another. ui.Select's look, as it can't show icons: each
// option has its app's (backendIcon), 16 DIPs, 6 from its name, or, if
// one can't be had, none has (design.md 4.4).
func (p *prefsWindow) backendSelect(backends, labels []string) bool {
	c := ui.Current()
	t := c.Theme()
	icons := p.backendIcons(backends)
	// option shows the option i: its icon and its name.
	option := func(i int) {
		ui.Row().Style(style.Gap(backendIconGap), style.Align(style.Center), style.Shrink(1)).Children(func() {
			if icons != nil {
				icons[i]()
			}
			ui.Text(labels[i]).Style(style.SingleLine(true), style.Shrink(1))
		})
	}
	// TODO(mygo 1.0): ui.SelectBase takes a signal in 1.0, not a pointer: keep p.termBackend in a *ui.Signal and pass it
	sel := ui.SelectBase(&p.termBackend)
	b := sel.Trigger
	b.Padding(t.Space(1.5), t.Space(3.5)).Gap(t.Space(1.5)).Radius(t.Radius).Border(1, style.Palette.Border).TextColor(style.Palette.Text)
	switch {
	case b.Pressed():
		b.Background(style.Palette.SurfacePressed)
	case b.Hovered():
		b.Background(style.Palette.SurfaceHover)
	default:
		b.Background(style.Palette.Surface)
	}
	b.Justify(style.SpaceBetween).AlignItems(style.Center).Width(160).Label(locales.GeneralTermBackend())
	b.Children(func() {
		option(max(slices.Index(labels, p.termBackend), 0))
		// TODO(mygo 1.0): .Size(t.Space(2.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(t.Space(2.5)), style.Height(t.Space(2.5)), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			pt.StrokePath(&path, 1.5, style.Palette.TextMuted)
		})
	})
	sel.Popup(func(panel ui.Element) {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(t.Space(1), 0, 0, 0).Padding(t.Space(1)).Radius(t.Radius+2).Background(style.Palette.Background).Border(1, style.Palette.Border)
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		panel.Shadow(0, 6, 20, 0, style.RGBA(0, 0, 0, 0.18))
		for i, l := range labels {
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			item := sel.Item(l).Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius)
			switch {
			case item.Highlighted():
				item.Background(style.Palette.Accent).TextColor(style.Palette.AccentText)
			case l == p.termBackend:
				item.Background(style.Palette.Surface)
			}
			item.Children(func() { option(i) })
		}
	})
	return b.Changed()
}

// backendIcons draws the icons of backendSelect's options, those of
// backends (backendIcon): all of them, or, if one can't be had (Rex's,
// which the system gives), none, nil (design.md 4.4).
func (p *prefsWindow) backendIcons(backends []string) []func() {
	icons := make([]func(), len(backends))
	for i, b := range backends {
		if icons[i] = p.backendIcon(b); icons[i] == nil {
			return nil
		}
	}
	return icons
}

// The icons of backendSelect's options, in DIPs: their frame, the gap
// to their names, and herdr's square in the frame, its corners (design.md
// 4.4).
const (
	backendIcon, backendIconGap          = 16, 6
	backendHerdrMark, backendHerdrRadius = 13, 3
)

// backendIcon draws the icon of the option of backend in Settings ›
// Terminal's drop-down: Gocast's own, Rex's from its app, while the system
// has it, herdr's mark, which Gocast carries, outlined; nil for none.
func (p *prefsWindow) backendIcon(backend string) func() {
	var b *ui.Bitmap
	switch backend {
	case settings.BackendGocast:
		b = appIcon()
	case settings.BackendRex:
		if path := sysAppPath(rex.BundleID); path != "" {
			b = p.g.launcher.clip.fileIcon(path, backendIcon)
		}
	case settings.BackendHerdr:
		return func() { herdrMark(backendIcon, backendHerdrMark, backendHerdrRadius, true) }
	}
	if b == nil {
		return nil
	}
	return func() {
		ui.Image(b).Style(style.Width(backendIcon), style.Height(backendIcon), style.NoShrink(true)).AccessHidden(true)
	}
}

// --- Opening Settings ---

// sysShowSettings shows the Settings window on a page, making Gocast the
// active app; tests note the page instead. Set in init: show leads back
// to openSettings, an initialization cycle.
var sysShowSettings func(p *prefsWindow, page string)

func init() { sysShowSettings = (*prefsWindow).show }

// openSettings shows Settings on a page ("" for the last one shown).
func (g *gocast) openSettings(page string) { sysShowSettings(g.prefs, page) }

// editPreset shows Settings with the editor of the preset with the ID.
func (g *gocast) editPreset(id string) {
	g.prefs.show(pagePresets)
	g.prefs.edit(id)
}

// addPreset shows Settings with the editor of a new preset.
func (g *gocast) addPreset() {
	g.prefs.show(pagePresets)
	g.prefs.edit("")
}

// defaultPreset returns the default preset, or nil for a plain terminal.
func (g *gocast) defaultPreset() *presets.Preset {
	if i := presets.DefaultPreset(g.presets); i >= 0 {
		p := g.presets[i]
		return &p
	}
	return nil
}

// defaultFolderRow is the first row of the terminal's group (design.md
// 4.4): the folder new terminals start in, and Choose….
func (p *prefsWindow) defaultFolderRow(k tokens, g *group) {
	dir := p.g.settings.TerminalDir
	home := strings.TrimSpace(dir) == "" || presets.ExpandHome(dir) == presets.ExpandHome("~")
	hint, hintColor := locales.GeneralDefaultFolderHint(), k.textSecondary
	if p.folderGone {
		hint, hintColor = locales.GeneralDefaultFolderMissing(), k.warning
	}
	g.row(k, locales.GeneralDefaultFolder(), hint, hintColor, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			// A small box on the card, not a card (design.md 4.3).
			// TODO(mygo 1.0): .Background(k.cardFill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Box().Style(style.Width(240), style.Height(28), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline), style.Justify(style.Center)).
				OnClick(p.chooseDefaultFolder)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if home {
				box.Children(func() {
					// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.GeneralDefaultFolderHome()).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true))
				})
				return
			}
			box.Tooltip(presets.ExpandHome(dir)).Children(func() {
				t := ui.Text(presets.ShortPath(dir)).Style(style.FontSize(12), style.Font("monospace"), style.SingleLine(true)).TruncateMiddle()
				if p.folderGone {
					// TODO(mygo 1.0): .Strikethrough is an attribute now: put s.Strikethrough(true) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					t.TextColor(k.textSecondary).Strikethrough()
				} else {
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					t.TextColor(k.text)
				}
			})
		})
		ui.Button(locales.PresetChoose()).Label(locales.GeneralDefaultFolder()).OnClick(p.chooseDefaultFolder)
	})
}

// chooseDefaultFolder asks for the default folder, from the one it is;
// choosing the home folder sets it back.
func (p *prefsWindow) chooseDefaultFolder() {
	dir, ok := p.pickFolder(p.g.workDir(presets.Preset{}))
	if !ok {
		return
	}
	if dir == "~" {
		dir = ""
	}
	p.g.settings.TerminalDir = dir
	p.g.saveSettings()
	p.checkDefaultFolder()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	p.win.Invalidate()
}

// checkDefaultFolder looks whether the default folder is there: as
// Settings shows, and each time it comes to the front.
func (p *prefsWindow) checkDefaultFolder() {
	dir := p.g.settings.TerminalDir
	p.folderGone = strings.TrimSpace(dir) != "" && !isDir(presets.ExpandHome(dir))
}

// --- 终端运行在 (design.md 4.4, copy.md 21) ---

// backendNoteFor is how long the note after a switch shows.
const backendNoteFor = 6 * time.Second

// backendLabel is the option of the backend b (settings.TerminalBackends)
// in 终端运行在.
func backendLabel(b string) string {
	switch b {
	case settings.BackendRex:
		return locales.GeneralTermBackendRex()
	case settings.BackendHerdr:
		return locales.GeneralTermBackendHerdr()
	}
	return locales.GeneralTermBackendGocast()
}

// checkRex looks whether Rex is installed, and, chosen, whether it can be
// reached: as Settings shows, Rex is chosen, and each time Settings comes
// to the front. It connects to Rex for real (sysRexTestConnect), off the
// main thread, for up to rexTestTimeout, the row saying so meanwhile; an
// answer after the user chose again, or Settings asked again, is let be.
func (p *prefsWindow) checkRex() {
	p.rexAvailable = rex.Available()
	p.rexCheck++
	if p.g.settings.TermBackend() != settings.BackendRex {
		p.rexTesting, p.rexFail = false, nil
		return
	}
	p.rexTesting = true
	gen := p.rexCheck
	rexTestGo(p, sysRexTestConnect, func(err error) {
		if gen != p.rexCheck {
			return
		}
		p.rexTesting, p.rexFail = false, nil
		if err != nil {
			p.rexFail = rex.AsConnError(rex.StepConnect, err)
			log.Printf("rex: Settings: %s failed (%s): %s", p.rexFail.Step, p.rexFail.Kind, firstLines(rex.Scrub(err.Error()), 2))
		}
		if p.win != nil {
			// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
			p.win.Invalidate()
		}
	})
}

// checkHerdr looks whether herdr is installed, and, chosen, whether it
// can be reached, as checkRex looks at Rex: connecting for real
// (sysHerdrTestConnect), which starts herdr where it isn't running, as a
// tab of herdr's would (it has no app the user could open).
func (p *prefsWindow) checkHerdr() {
	p.herdrAvailable = herdr.Available()
	p.herdrCheck++
	if p.g.settings.TermBackend() != settings.BackendHerdr {
		p.herdrTesting, p.herdrFail = false, nil
		return
	}
	p.herdrTesting = true
	gen := p.herdrCheck
	rexTestGo(p, func() error { return sysHerdrTestConnect(p.g) }, func(err error) {
		if gen != p.herdrCheck {
			return
		}
		p.herdrTesting, p.herdrFail = false, err
		if err != nil {
			log.Printf("herdr: Settings: %s", firstLines(err.Error(), 2))
		}
		if p.win != nil {
			// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
			p.win.Invalidate()
		}
	})
}

// rexTestGo runs Settings' test connection test off the main thread,
// then done with its answer on it; at once in a test, drawn with no
// window, unless the test holds it.
var rexTestGo = func(p *prefsWindow, test func() error, done func(error)) {
	if p.win == nil {
		done(test())
		return
	}
	go func() {
		err := test()
		p.win.Update(func() { done(err) })
	}()
}

// endBackendNote puts the usual note back under 终端运行在: the user left
// the page.
func (p *prefsWindow) endBackendNote() {
	p.backendNote, p.backendTill = "", time.Time{}
}

// backendRow chooses where the floating terminal's new tabs run, first
// in the terminal's group: only where Rex or herdr is installed, or one
// still chosen (removed since: the user must be able to switch back), or
// switched from just now; each an option where it is, or is chosen. The
// note under it says what the option chosen does; after a switch, for
// backendNoteFor, that open tabs stay where they are (way A of copy.md
// 21.2); the one chosen out of reach, a warning. herdr chosen, what it
// can't do yet goes under the row, across it (design.md 4.4, copy.md
// 23.1).
func (p *prefsWindow) backendRow(k tokens, g *group) {
	c := ui.Current()
	chosen := p.g.settings.TermBackend()
	if p.backendNote != "" {
		now := c.Now()
		if p.backendTill.IsZero() {
			p.backendTill = now.Add(backendNoteFor)
		}
		if left := p.backendTill.Sub(now); left > 0 {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(left)
		} else {
			p.endBackendNote()
		}
	}
	if !p.rexAvailable && !p.herdrAvailable && chosen == settings.BackendGocast && p.backendNote == "" {
		return
	}
	note, noteColor := locales.GeneralTermBackendGocastHint(), k.textSecondary
	var testing func()
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case chosen == settings.BackendRex && p.rexTesting:
		// Connecting, in the note's place (copy.md 21.5).
		note, testing = "", func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(k.textSecondary)).AccessHidden(true)
				// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.GeneralTermBackendConnecting()).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
			})
		}
	case chosen == settings.BackendRex && p.rexFail != nil:
		// Can't reach Rex: and why, whatever the reason (copy.md 21.5).
		note, noteColor = locales.GeneralTermBackendUnreachableReason(rexReason(p.rexFail)), k.warning
	case chosen == settings.BackendHerdr && p.herdrTesting:
		note, testing = "", func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(k.textSecondary)).AccessHidden(true)
				// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.GeneralTermBackendHerdrConnecting()).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
			})
		}
	case chosen == settings.BackendHerdr && p.herdrFail != nil:
		note, noteColor = locales.GeneralTermBackendHerdrUnreachable(herdrReason(p.herdrFail)), k.warning
	case p.backendNote != "":
		note = p.backendNote
	case chosen == settings.BackendRex:
		note = locales.GeneralTermBackendRexHint()
	case chosen == settings.BackendHerdr:
		note = locales.GeneralTermBackendHerdrHint()
	}
	var limits func()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if chosen == settings.BackendHerdr {
		limits = func() {
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.GeneralTermBackendHerdrLimits()).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
		}
	}
	g.rowBelow(k, locales.GeneralTermBackend(), note, noteColor, testing, func() {
		backends := []string{settings.BackendGocast}
		if p.rexAvailable || chosen == settings.BackendRex {
			backends = append(backends, settings.BackendRex)
		}
		if p.herdrAvailable || chosen == settings.BackendHerdr {
			backends = append(backends, settings.BackendHerdr)
		}
		labels := make([]string, len(backends))
		for i, b := range backends {
			labels[i] = backendLabel(b)
		}
		if !p.backendSelect(backends, labels) {
			return
		}
		b := backends[max(slices.Index(labels, p.termBackend), 0)]
		switch b {
		case settings.BackendRex:
			p.backendNote = locales.GeneralTermBackendToRex()
		case settings.BackendHerdr:
			p.backendNote = locales.GeneralTermBackendToHerdr()
		default:
			p.backendNote = locales.GeneralTermBackendToGocast()
		}
		if b == chosen {
			p.endBackendNote()
			return
		}
		p.backendTill = time.Time{} // from the next frame, which shows it
		p.g.settings.SetTermBackend(b)
		p.g.saveSettings()
		p.checkRex()
		p.checkHerdr()
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}, limits)
}
