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
	pageNotes     = "notes"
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
	envOpen       *ui.Signal[bool]
	makeDefault   *ui.Signal[bool]
	nameProblem   string
	nameInput     ui.Element
	confirmDelete bool // the editor asks before deleting

	// Notes: 用 iCloud 同步笔记 (syncprefs.go).
	syncNotes *ui.Signal[bool]

	// General.
	login      *ui.Signal[bool]
	autoUpdate *ui.Signal[bool] // 自动检查更新 (design.md 4.5)
	// autoRelaunch: 自动重新打开以更新, which counts only with autoUpdate
	// (design.md 4.4).
	autoRelaunch *ui.Signal[bool]
	searchOnly   *ui.Signal[bool] // the search panel opens with its search field alone
	calculator   *ui.Signal[bool] // the search panel calculates (design.md 2.3a)
	cli          cliRow           // the gocast command (cliinstall.go)
	screenOff    *ui.Signal[bool] // Keep Awake lets the screen turn off (design.md 2.10)
	termLook     *ui.Signal[int]  // the floating terminal's look chosen: its index in settings.TerminalLooks
	fontSize     *ui.Signal[float64]
	folderGone   bool                // the default folder is not there, as of the last look
	termPos      *ui.Signal[string]  // the floating terminal's position chosen (settings.TerminalPositions)
	termWidth    *ui.Signal[float64] // percent of the work area
	termHeight   *ui.Signal[float64]
	hideBlur     *ui.Signal[bool]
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
	clipKeep, clipPaste *ui.Signal[bool]
	clipRetention       *ui.Signal[string] // the label chosen
	clipIgnoredSel      string             // the bundle ID of the ignored app chosen
	clipConfirm         *ui.Signal[bool]   // asking before clearing the history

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
	return &prefsWindow{
		g: g, page: pageShortcuts,
		editing: ui.NewSignal(false), draftName: ui.NewSignal(""), draftCommand: ui.NewSignal(""),
		envText: ui.NewSignal(""), envOpen: ui.NewSignal(false), makeDefault: ui.NewSignal(false),
		syncNotes: ui.NewSignal(false),
		login:     ui.NewSignal(false), autoUpdate: ui.NewSignal(false), autoRelaunch: ui.NewSignal(false), searchOnly: ui.NewSignal(false),
		calculator: ui.NewSignal(false), screenOff: ui.NewSignal(false), termLook: ui.NewSignal(0),
		fontSize: ui.NewSignal(0.0), termPos: ui.NewSignal(""), termWidth: ui.NewSignal(0.0),
		termHeight: ui.NewSignal(0.0), hideBlur: ui.NewSignal(false), termBackend: ui.NewSignal(""),
		clipKeep: ui.NewSignal(false), clipPaste: ui.NewSignal(false), clipRetention: ui.NewSignal(""),
		clipConfirm: ui.NewSignal(false),
		hk:          newHotkeyPage(),
	}
}

func newPrefsWindow(g *gocast) *prefsWindow {
	p := makePrefs(g)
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
	p.syncNotes.Set(p.g.settings.SyncNotes)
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

// showSet shows what another Mac may have set, as Settings has it.
func (p *prefsWindow) showSet() {
	p.searchOnly.Set(p.g.settings.SearchOnly)
	p.calculator.Set(p.g.settings.Calculator())
	p.screenOff.Set(p.g.settings.AwakeScreenOff)
	p.showLook()
	p.termPos.Set(p.g.settings.TermPosition())
	p.hideBlur.Set(!p.g.settings.KeepTerminalOnBlur)
	p.clipPaste.Set(p.g.settings.PasteOnReturn())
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
	p.win.Hide()
	mygo.App.Hide()
}

func (p *prefsWindow) view() {
	c := ui.Current()
	vibrancy := c.Vibrancy()
	c.Root().Style(style.Background(func() style.Color {
		if vibrancy.Get() {
			return style.Transparent
		}
		return kitOf(c.Preferences().HighContrast).groupFill
	}))
	// Recording, the recorder takes it.
	ui.Show(p.of(func() bool { return !p.isRecording() }), func() { ui.Shortcut(ui.Cmd, ui.KeyW, p.hide) })
	kitView(themed, func(k tokens) {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
			p.sidebar(k)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Background(k.surface)).Children(func() {
				dyn(&p.model, func() string { return p.page }, func(page string) {
					if page != pageShortcuts {
						ui.ScrollView().Style(style.Grow(1)).TrackScroll(p.scrollOf(page)).ScrollbarInsets(style.Pad(prefsBarHeight, 0, 0, 0)).Children(func() {
							ui.Column().Style(style.Padding(pageTop, pagePadX, pageBottom, pagePadX)).Children(func() {
								switch page {
								case pagePresets:
									p.presetsPage(k)
								case pageClipboard:
									p.clipboardPage(k)
								case pageNotes:
									p.notesPage(k)
								case pageGeneral:
									p.generalPage(k)
								default:
									p.aboutPage(k)
								}
							})
						})
					} else {
						// The page itself does not scroll, its list does
						// (design.md 4.4).
						ui.Column().Style(style.Grow(1), style.Shrink(1), style.Padding(pageTop, pagePadX, pageBottom, pagePadX)).Children(func() {
							p.shortcutsPage(k)
						})
					}
				})
				p.pageHeader(k)
				// The line between the sidebar and the page, the page's
				// (design.md 4.2).
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(1), style.Background(k.hairline), style.ZIndex(2)).PassThrough(true)
			})
		})
		p.editor(k)
		p.clearConfirmation(k)
		ui.Show(func() bool { return p.editing.Get() || p.clipConfirm.Get() }, p.titleBar)
	})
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

// pageName is the name of the page with the ID.
func pageName(page string) string {
	switch page {
	case pagePresets:
		return locales.PagePresets()
	case pageClipboard:
		return locales.PageClipboard()
	case pageNotes:
		return locales.PageNotes()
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
func (p *prefsWindow) pageHeader(k tokens) {
	hovered := ui.NewSignal(false)
	ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(prefsBarHeight), style.Padding(0, pagePadX), style.Align(style.Center), style.ZIndex(2)).
		DragWindow().OnHover(hovered.Set).Children(func() {
		ui.Text(p.of(func() string { return pageName(p.page) })).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1)).Role(ui.RoleHeading)
	})
	// One value for every page, so that it fades from one to the next too.
	// At once with less motion, which it is not told is no motion.
	frost := ui.AnimateTo(p.of(func() float32 {
		return b2f(p.page != pageShortcuts && (p.scrollOf(p.page).Y() > 0 || hovered.Get()))
	}), ui.Animation{Duration: frostFor})
	// The frost, under the bar's name, not inside the bar: there, it
	// would frost the name too.
	ui.Show(func() bool { return frost.Get() > 0 }, func() {
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(prefsBarHeight-1), style.Opacity(frost.Get), style.ZIndex(1)).PassThrough(true).
			Material(glass.ScrollEdge{Hard: true, Background: k.surface})
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(prefsBarHeight-1), style.Height(1), style.Opacity(frost.Get), style.ZIndex(1), style.Background(k.hairline)).PassThrough(true)
	})
}

// titleBar is the band across the top of the window over a dialog's
// dimmed window, which moves the window as a title bar does: Settings
// hides its own (design.md 4.1). Without a dialog, the sidebar and the
// page's header do.
func (p *prefsWindow) titleBar() {
	ui.Overlay(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Height(prefsBarHeight)).DragWindow().AccessHidden(true)
	})
}

// settingsPage is a tab of Settings' sidebar.
type settingsPage struct{ id, icon, label string }

// sidebar lists the pages, under room for the traffic lights, on the
// window's sidebar material; anywhere but on its tabs, it moves the
// window (design.md 4.2).
func (p *prefsWindow) sidebar(k tokens) {
	c := ui.Current()
	pages := []settingsPage{
		{pageShortcuts, "keyboard", locales.PageShortcuts()},
		{pagePresets, "apple.terminal", locales.PagePresets()},
		{pageClipboard, "doc.on.clipboard", locales.PageClipboard()},
		{pageNotes, "note.text", locales.PageNotes()},
		{pageGeneral, "gearshape", locales.PageGeneral()},
		{pageAbout, "info.circle", locales.PageAbout()},
	}
	if !syncShips {
		pages = slices.DeleteFunc(pages, func(pg settingsPage) bool { return pg.id == pageNotes })
	}
	// Not ui.Sidebar, whose items take SVG icons rather than SF Symbols;
	// as it, one stop of Tab, where Up and Down choose the page.
	move := func(d int) {
		i := slices.IndexFunc(pages, func(pg settingsPage) bool { return pg.id == p.page })
		if j := i + d; j >= 0 && j < len(pages) {
			p.goTo(pages[j].id)
		}
	}
	ui.Column().Style(style.Width(200), style.NoShrink(true), style.Padding(prefsBarHeight, 10, 10, 10)).DragWindow().Children(func() {
		ui.Column().Role(ui.RoleList).Label(locales.SettingsTitle()).Focusable().OnKey(func(ev ui.KeyEvent) bool {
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
			// Chosen in the selection gray, as the search results and
			// the terminal's tabs, its icon in the accent (design.md 4.2).
			// The accent is the window's: the list's theme has the
			// selection gray for it.
			accent := ui.NewMemo(func() style.Color { return c.Theme().Accent })
			ui.Untrack(accent.Get)
			ui.Themed(sidebarTheme(k)).Style(style.Background(style.Transparent), style.Gap(2)).Children(func() {
				for _, pg := range pages {
					on := p.of(func() bool { return p.page == pg.id })
					ui.Row().Style(style.Height(32), style.Padding(0, 9), style.Radius(8), style.Gap(9), style.Align(style.Center)).Selected(on).
						Role(ui.RoleListItem).Label(pg.label).OnClick(func() { p.goTo(pg.id) }).Children(func() {
						liveSymbol(pg.icon, 16, func() style.Color {
							if on() {
								return accent.Get()
							}
							return k.textSecondary
						})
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
		p.autoUpdate.Set(p.g.settings.AutoUpdates())
		p.autoRelaunch.Set(p.g.settings.AutoRelaunches())
		p.enterGeneral()
	}
	if page == pageClipboard {
		p.loadClipboard()
	}
	p.changed()
}

// --- Layout helpers (design.md 4.3) ---

// groupTitle is the title over a card (13 Semibold), and its description
// under it (12, textSecondary), in by 4, 8 over the card.
func groupTitle(k tokens, title, desc string) {
	ui.Column().Style(style.Gap(2), style.Margin(0, 4, 8, 4)).Children(func() {
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		if desc != "" {
			ui.Text(desc).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
		}
	})
}

// card is a block of Settings on the page's own white, set apart by a
// hairline around it: a card of rows, or what else stands in a block.
func card(k tokens) ui.Element {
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
	ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary), style.Margin(6, 4, 20, 4))
}

// groupDivider is the hairline between a group's rows, across the card
// (design.md 4.3).
func groupDivider(k tokens) {
	ui.Box().Style(style.Height(1), style.Background(k.hairline), style.NoShrink(true))
}

// rowNote is the description under a row's label: in the warning color,
// after a warning sign, it says a problem.
type rowNote struct {
	text string
	warn bool
}

// row is a row of a group: label and a description under it at the left,
// the control at the right.
func (g *group) row(k tokens, label, desc string, control func()) {
	g.rowWith(k, label, func() rowNote { return rowNote{text: desc} }, nil, control)
}

// rowOff is a row that is dimmed while off, its label, description and
// control, which takes no clicks then (MyGo's disabled state).
func (g *group) rowOff(k tokens, off func() bool, label, desc string, control func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Row().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Disabled(off).Children(func() {
		rowLine(k, label, func() rowNote { return rowNote{text: desc} }, nil, control)
	})
}

// rowWith is a row whose description follows desc, and whose label has
// under, as a button, under its description.
func (g *group) rowWith(k tokens, label string, desc func() rowNote, under, control func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Row().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Children(func() {
		rowLine(k, label, desc, under, control)
	})
}

// rowBelow is rowWith's row with what below shows, while it shows
// anything, under its label and control, rowBelowGap under them, across
// the row's width, as a paragraph too long for the label's side
// (design.md 4.4: herdr's limits).
func (g *group) rowBelow(k tokens, label string, desc func() rowNote, under, control, below func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Column().Style(style.MinHeight(48), style.Padding(cardPadY, cardPadX), style.Gap(rowBelowGap)).Children(func() {
		ui.Row().Style(style.MinHeight(48-2*cardPadY), style.Gap(16), style.Align(style.Center)).Children(func() {
			rowLine(k, label, desc, under, control)
		})
		below()
	})
}

// rowBelowGap is the gap over the paragraph across a row (rowBelow).
const rowBelowGap = 6

// rowParaGap is the gap between the paragraphs of a description.
const rowParaGap = 6

// rowLine is what a row shows side by side: its label, with its
// description and under under it, and its control.
func rowLine(k tokens, label string, desc func() rowNote, under, control func()) {
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(3)).Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text))
		ui.DynamicOn(desc, func(n rowNote) {
			switch {
			case n.text == "":
			case n.warn:
				ui.Row().Style(style.Gap(4), style.Align(style.Start)).Children(func() {
					// In the middle of the first line, where the text wraps.
					ui.Box().Style(style.Height(12*1.4), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
						sfsymbols.Symbol("exclamationmark.triangle").Size(12).Color(k.warning)
					})
					ui.Text(n.text).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.warning), style.Shrink(1))
				})
			default:
				// Of two paragraphs, the second one stands apart.
				ui.Column().Style(style.Gap(rowParaGap)).Children(func() {
					for para := range strings.SplitSeq(n.text, "\n") {
						ui.Text(para).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
					}
				})
			}
		})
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
// has it, for a while (design.md 4.4). It fades as it goes.
func (p *prefsWindow) spotlightNotice(k tokens) {
	dyn(&p.model, func() int { return p.notice }, func(notice int) {
		if notice == noticeNone {
			return
		}
		block := card(k).Style(style.Direction(style.Horizontal), style.Padding(14), style.Gap(10), style.Margin(0, 0, 14, 0), style.NoShrink(true), style.Align(style.Start),
			style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, ExitDuration: 150 * time.Millisecond}))
		if notice == noticeSolved {
			block.Style(style.Align(style.Center)).Role(ui.RoleStatus).Children(func() {
				sfsymbols.Symbol("checkmark.circle.fill").Size(16).Color(k.success)
				ui.Text(locales.ShortcutSpotlightSolved()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text))
			})
			return
		}
		block.Role(ui.RoleGroup).Label(locales.ShortcutSpotlightTitle()).Children(func() {
			sfsymbols.Symbol("exclamationmark.triangle.fill").Size(16).Color(k.warning)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
				ui.Text(locales.ShortcutSpotlightTitle()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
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
						p.changed()
					})
				})
			})
		})
	})
}

// spotlightSolved says, in place of the notice, that the search panel
// has ⌘Space now, for noticeSolvedFor, if the notice showed.
func (p *prefsWindow) spotlightSolved() {
	if p.notice == noticeNone {
		p.changed()
		return
	}
	p.notice = noticeSolved
	p.noticeGen++
	gen := p.noticeGen
	time.AfterFunc(noticeSolvedFor, func() {
		p.win.Update(func() {
			if p.noticeGen == gen && p.notice == noticeSolved {
				p.notice = noticeNone
				p.changed()
			}
		})
	})
	p.changed()
}

// --- Floating Terminal: the terminal, then its presets ---

// terminalGroup is the floating terminal's own settings, over the
// presets on their page, with the note on resizing under it (design.md
// 4.4).
func (p *prefsWindow) terminalGroup(k tokens) {
	// From the least the terminal is wide on its display: the width set
	// shown no less, though kept until changed, whichever of them changes.
	lo := p.of(func() int { return settings.MinTermWidth(p.g.term.workAreaWidth()) })
	ui.Watch(func() [2]float64 { return [2]float64{p.termWidth.Get(), float64(lo())} }, func(w, _ [2]float64) {
		if w[0] < w[1] {
			p.termWidth.Set(w[1])
		}
	})
	newGroupNoted(k, locales.GeneralTerminalGroupHint(), func(g *group) {
		p.backendRow(k)
		p.defaultFolderRow(k, g)
		p.lookRow(k, g)
		g.row(k, locales.GeneralFontSize(), "", func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(func() string { return strconv.FormatFloat(p.fontSize.Get(), 'f', -1, 32) }).
					Style(style.FontSize(13), style.Font("monospace"), style.TextColor(k.text))
				ui.Stepper(p.fontSize, settings.MinFontSize, settings.MaxFontSize, 1).Label(locales.GeneralFontSize()).OnChange(func() {
					// Kept, 13 too: chosen here, it is Gocast's from now on,
					// whatever Ghostty's config says (settings.Settings.FontSize).
					size := math.Round(p.fontSize.Peek()) // a step from Ghostty's 16.5
					p.fontSize.Set(size)
					p.g.settings.FontSize = int(size)
					p.g.saveSettings()
					p.g.term.fontChanged()
				})
			})
		})
		p.positionRow(k, g)
		sizeHint := locales.GeneralSizeHint()
		g.row(k, locales.GeneralWidth(), sizeHint, func() {
			dyn(&p.model, lo, func(lo int) {
				p.percentSlider(k, locales.GeneralWidth(), p.termWidth, lo, settings.MaxTerminalWidth, func(v int) {
					p.g.settings.TerminalWidth = v
					p.g.saveSettings()
					p.g.term.sizeChanged()
				})
			})
		})
		g.row(k, locales.GeneralHeight(), sizeHint, func() {
			p.percentSlider(k, locales.GeneralHeight(), p.termHeight, settings.MinTerminalHeight, settings.MaxTerminalHeight, func(v int) {
				p.g.settings.TerminalHeight = v
				p.g.saveSettings()
				p.g.term.sizeChanged()
			})
		})
		g.row(k, locales.GeneralHideOnBlur(), locales.GeneralHideOnBlurHint(), func() {
			ui.Switch(p.hideBlur, "").Label(locales.GeneralHideOnBlur()).OnChange(func() {
				p.g.settings.KeepTerminalOnBlur = !p.hideBlur.Peek()
				p.g.saveSettings()
			})
		})
	})
}

// lookRow chooses what the floating terminal looks like (design.md 3.3b,
// 4.4): Ghostty or Gocast, the note under it saying what the one chosen
// is, Ghostty's whether the user's Ghostty config changed it (copy.md
// 20). Saved, and every tab of the terminal changed, at once; the font
// size shown the look's, till the user chose one.
func (p *prefsWindow) lookRow(k tokens, g *group) {
	hint := p.of(func() rowNote {
		if i := p.termLook.Get(); i >= 0 && settings.TerminalLooks[i] == settings.LookGocast {
			return rowNote{text: locales.GeneralTermLookGocastHint()}
		}
		return rowNote{text: p.g.term.confHint()}
	})
	g.rowWith(k, locales.GeneralTermLook(), hint, nil, func() {
		ui.Themed(segmentTheme()).Style(style.Background(style.Transparent), style.NoShrink(true)).Children(func() {
			ui.Segmented(p.termLook, locales.GeneralTermLookGhostty(), locales.GeneralTermLookGocast()).
				Style(style.Height(24), style.FontSize(12), style.NoShrink(true)).Label(locales.GeneralTermLook()).OnChange(func() {
				p.g.settings.SetTermLook(settings.TerminalLooks[p.termLook.Peek()])
				p.g.saveSettings()
				p.g.term.lookChanged()
				p.fontSize.Set(float64(p.g.term.fontSize()))
				p.changed()
			})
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
	// The note of the position chosen, as the pictures show it; as high
	// as the higher of the two, wrapped, for the pictures under it not to
	// move as it changes (design.md 3.7).
	hint := func() string { return positionHint(p.termPos.Get()) }
	lines := max(textLines(locales.GeneralPositionHint(), 12, positionRowWidth), textLines(locales.GeneralPositionPointerHint(), 12, positionRowWidth))
	hintHeight := float32(lines) * 12 * 1.4
	ui.Column().Style(style.Padding(cardPadY, cardPadX), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Gap(3)).Children(func() {
			ui.Text(locales.GeneralPosition()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text))
			ui.Text(hint).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary), style.MinHeight(hintHeight))
		})
		p.positionPictures(k, hint)
	})
}

// textLines is how many lines s takes at size, wrapped at width.
func textLines(s string, size, width float32) int {
	return max(len(ui.ShapeText(s, style.FontSize(size), width).Lines), 1)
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
// width, which is fixed.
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
func (p *prefsWindow) positionPictures(k tokens, hint func() string) {
	positions := settings.TerminalPositions
	perRow := positionsPerRow(len(positions))
	p.pictures = p.pictures[:0]
	cell := func(i int, pos string) {
		name := positionLabel(pos)
		chosen := func() bool { return p.termPos.Get() == pos }
		item := ui.RadioBase(p.termPos, pos).Style(style.Direction(style.Vertical), style.Grow(1), style.Basis(0), style.Align(style.Center), style.Gap(nameGap), style.Cursor(style.CursorDefault)).
			FocusRing(false).Label(name)
		item.OnChange(func() {
			p.g.settings.SetTermPosition(pos)
			p.g.saveSettings()
			p.g.term.positionChanged()
			p.choosePicture(pos)
		})
		// The group goes round from the last to the first: not here.
		item.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 {
				return false
			}
			switch ev.Key {
			case ui.KeyLeft, ui.KeyUp:
				return i == 0
			case ui.KeyRight, ui.KeyDown:
				return i == len(positions)-1
			}
			return false
		})
		item.Children(func() {
			p.positionPicture(item, pos, chosen)
			ui.Text(name).Style(style.FontSize(12), style.FixedLineHeight(nameLine), style.SingleLine(true), style.TextColor(k.textSecondary),
				style.When(chosen, style.FontWeight(500), style.TextColor(k.text))).AccessHidden(true)
		})
	}
	ui.RadioGroup(func() {
		for start := 0; start < len(positions); start += perRow {
			ui.Row().Children(func() {
				for i := start; i < min(start+perRow, len(positions)); i++ {
					cell(i, positions[i])
				}
			})
		}
	}).Style(style.Gap(pictureRowGap)).Label(locales.GeneralPosition()).Description(hint)
}

func (p *prefsWindow) presetsPage(k tokens) {
	p.terminalGroup(k)
	groupTitle(k, locales.PresetsGroup(), locales.PresetsIntro())
	lines := p.of(func() []presetLine {
		out := make([]presetLine, len(p.g.presets))
		for i, pr := range p.g.presets {
			out[i] = presetLine{id: pr.ID, title: presetTitle(pr), subtitle: p.g.presetSubtitle(pr), def: pr.Default}
		}
		return out
	})
	ui.Show(func() bool { return len(lines()) == 0 }, func() {
		card(k).Style(style.Height(160), style.Justify(style.Center), style.Align(style.Center), style.Gap(6)).Children(func() {
			sfsymbols.Symbol("apple.terminal").Size(28).Color(k.textSecondary)
			ui.Text(locales.PresetsEmptyTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.text))
			ui.Text(locales.PresetsEmptyExample()).Style(style.FontSize(13), style.TextColor(k.textSecondary))
			ui.PrimaryButton(locales.PresetsAdd()).Style(style.Margin(6, 0, 0, 0)).OnClick(func() { p.edit("") })
		})
	}, func() {
		card(k).Children(func() {
			ui.For(lines, func(l presetLine) string { return l.id }, func(l presetLine) {
				ui.Show(func() bool { return len(lines()) > 0 && lines()[0].id != l.id }, func() { groupDivider(k) })
				ui.Row().Style(style.Height(52), style.Padding(0, cardPadX), style.Gap(8), style.Align(style.Center)).Role(ui.RoleButton).
					Label(l.title + "，" + l.subtitle).OnClick(func() { p.edit(l.id) }).Children(func() {
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(l.title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
							if l.def {
								ui.Box().Style(style.Height(18), style.Padding(0, 6), style.Radius(9), style.Background(k.keycap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									ui.Text(locales.PresetDefaultBadge()).Style(style.FontSize(11), style.TextColor(k.textSecondary))
								})
							}
						})
						ui.Text(l.subtitle).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
					})
					sfsymbols.Symbol("chevron.right").Size(12).Color(k.textSecondary)
				})
			})
		})
		ui.Row().Style(style.Margin(12, 0, 0, 0)).Children(func() {
			ui.Button("+ " + locales.PresetsAdd()).OnClick(func() { p.edit("") })
		})
	})
}

// presetLine is a row of the presets' card.
type presetLine struct {
	id, title, subtitle string
	def                 bool
}

// edit opens the editor of the preset with the ID, or of a new one.
func (p *prefsWindow) edit(id string) {
	p.editID, p.draft = "", presets.Preset{}
	if i := presets.Find(p.g.presets, id); i >= 0 {
		p.editID, p.draft = id, p.g.presets[i]
	}
	p.draftName.Set(p.draft.Name)
	p.draftCommand.Set(p.draft.Command)
	p.envText.Set(presets.FormatEnv(p.draft.Env))
	p.envOpen.Set(p.envText.Peek() != "")
	p.makeDefault.Set(p.draft.Default)
	p.nameProblem = ""
	p.confirmDelete = false
	p.editing.Set(true)
	p.changed()
}

// modalLook is the look of Settings' dialogs, as its alerts': 10 round,
// borderless, over a deeper shadow.
func modalLook(panel ui.Element) {
	panel.Style(style.Radius(10), style.BorderWidth(0), style.MinWidth(0), style.Padding(20), style.Gap(12),
		style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.3)}))
}

// editor is the dialog editing a preset, over Settings.
func (p *prefsWindow) editor(k tokens) {
	// Escape on the question: back to the editor.
	ui.Watch(p.editing.Get, func(on, _ bool) {
		if !on && p.confirmDelete {
			p.confirmDelete = false
			p.editing.Set(true)
			p.changed()
		}
	})
	ui.Dialog(p.editing, func(panel ui.Element) {
		modalLook(panel)
		dyn(&p.model, func() bool { return p.confirmDelete }, func(confirm bool) {
			if confirm {
				p.deleteConfirmation(k)
				return
			}
			p.editorForm(k)
		})
	})
}

// editorForm is the editor's fields, over its buttons.
func (p *prefsWindow) editorForm(k tokens) {
	ui.Column().Style(style.Width(460), style.Padding(20), style.Gap(16)).Children(func() {
		ui.Form(func() {
			ui.Field(locales.PresetName(), func() {
				// Enter in a single-line field saves.
				ui.TextInput(p.draftName).Placeholder(locales.PresetNamePlaceholder()).OnSubmit(p.save).Ref(&p.nameInput).AutoFocus().Style(style.CaretColor(style.Palette.Accent))
			}).Error(p.of(func() string { return p.nameProblem }))
			ui.Field(locales.PresetFolder(), func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Height(28), style.Grow(1), style.Shrink(1), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline),
						style.Justify(style.Center)).Children(func() {
						dyn(&p.model, func() string { return p.draft.Dir }, func(dir string) {
							if strings.TrimSpace(dir) != "" {
								ui.Text(presets.ShortPath(dir)).Style(style.FontSize(12), style.Font("monospace"), style.TextColor(k.text), style.SingleLine(true)).TruncateMiddle()
							} else { // the default folder, which it starts in
								ui.Text(locales.PresetFolderDefault(presets.ShortPath(p.g.settings.TerminalDir))).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
							}
						})
					})
					ui.Button(locales.PresetChoose()).OnClick(p.chooseFolder)
				})
			})
			ui.Field(locales.PresetCommand(), func() {
				ui.TextInput(p.draftCommand).Placeholder(locales.PresetCommandPlaceholder()).OnSubmit(p.save).Style(style.Font("monospace"), style.FontSize(13), style.CaretColor(style.Palette.Accent))
			})
			ui.Field("", func() {
				ui.Collapsible(locales.PresetEnv(), p.envOpen, func() {
					ui.TextArea(p.envText).Lines(4, 4).Placeholder(locales.PresetEnvHint()).Label(locales.PresetEnv()).Style(style.Font("monospace"), style.FontSize(12), style.CaretColor(style.Palette.Accent))
				})
			})
			ui.Field("", func() {
				ui.Checkbox(p.makeDefault, locales.PresetMakeDefault())
			}).Description(locales.PresetDefaultHint())
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			if p.editID != "" {
				ui.Text(locales.PresetDelete()).Style(style.FontSize(13), style.TextColor(k.danger)).Role(ui.RoleButton).
					Label(locales.PresetDelete()).OnClick(func() {
					p.confirmDelete = true
					p.changed()
				})
			}
			ui.Spacer()
			ui.Button(locales.Cancel()).OnClick(func() { p.editing.Set(false) })
			ui.PrimaryButton(locales.Save()).KeyShortcuts(0, ui.KeyEnter).OnClick(p.save)
		})
	})
}

// deleteConfirmation asks before deleting the preset, in place of the
// editor: an alert, but with Delete in danger red, and Cancel the default,
// as for any destructive choice on the Mac.
func (p *prefsWindow) deleteConfirmation(k tokens) {
	title := locales.PresetDeleteTitle(presetTitle(p.draft))
	ui.Column().Style(style.Width(300), style.Padding(20), style.Gap(8)).Role(ui.RoleAlertDialog).Label(title).Children(func() {
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		ui.Text(locales.PresetDeleteMessage()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		ui.Row().Style(style.Margin(12, 0, 0, 0), style.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button(locales.Cancel()).AutoFocus().OnClick(func() {
				p.confirmDelete = false
				p.changed()
			})
			ui.Button(locales.Delete()).Style(style.TextColor(k.danger)).OnClick(p.delete)
		})
	})
}

func (p *prefsWindow) chooseFolder() {
	if dir, ok := p.pickFolder(p.g.workDir(p.draft)); ok {
		p.draft.Dir = dir
		p.changed()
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
	d.Name = strings.TrimSpace(p.draftName.Peek())
	d.Command = strings.TrimSpace(p.draftCommand.Peek())
	d.ID = p.editID
	name := presets.Validate(d, p.g.presets)
	p.nameProblem = ""
	switch name {
	case presets.NameEmpty:
		p.nameProblem = locales.PresetNameEmpty()
	case presets.NameTaken:
		p.nameProblem = locales.PresetNameTaken(d.Name)
	}
	p.changed()
	if p.nameProblem != "" {
		p.nameInput.Focus()
		return
	}
	if d.ID == "" {
		d.ID = presets.NewID()
	}
	d.Env = presets.ParseEnv(p.envText.Peek())
	d.Default = p.makeDefault.Peek()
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
	p.editing.Set(false)
}

func (p *prefsWindow) delete() {
	p.confirmDelete = false
	p.changed()
	ps := slices.Clone(p.g.presets)
	if i := presets.Find(ps, p.editID); i >= 0 {
		ps = slices.Delete(ps, i, i+1)
	}
	if err := p.g.savePresets(ps); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.editing.Set(false)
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
		g.row(k, locales.GeneralLogin(), locales.GeneralLoginHint(), func() {
			ui.Switch(p.login, "").Label(locales.GeneralLogin()).OnChange(func() {
				if err := mygo.App.SetOpenAtLogin(p.login.Peek()); err != nil {
					log.Printf("open at login: %v", err)
					if p.g.loadPresets() { // edited by hand meanwhile
						p.g.presetsChanged()
					}
					p.login.Set(mygo.App.OpenAtLogin())
				}
			})
		})
		// Off: checks only as asked; a version downloaded stays ready
		// (design.md 4.4, 4.5).
		g.row(k, locales.GeneralAutoUpdate(), locales.GeneralAutoUpdateHint(), func() {
			ui.Switch(p.autoUpdate, "").Label(locales.GeneralAutoUpdate()).OnChange(func() {
				p.g.setAutoUpdates(p.autoUpdate.Peek())
			})
		})
		// Right under it, dimmed while it is off or this build can't
		// update itself: its value kept, and of no effect (design.md 4.4).
		off := p.of(func() bool { return !p.autoUpdate.Get() || !p.g.updates.canUpdate() })
		g.rowOff(k, off, locales.GeneralAutoRelaunch(), locales.GeneralAutoRelaunchHint(), func() {
			ui.Switch(p.autoRelaunch, "").Label(locales.GeneralAutoRelaunch()).OnChange(func() {
				p.g.setAutoRelaunch(p.autoRelaunch.Peek())
			})
		})
		// Taken as the panel next shows (design.md 4.4).
		hint := p.of(func() rowNote { return rowNote{text: searchOnlyHint(p.g.launcherKey, p.g.settings.Launcher())} })
		g.rowWith(k, locales.GeneralSearchOnly(), hint, nil, func() {
			ui.Switch(p.searchOnly, "").Label(locales.GeneralSearchOnly()).OnChange(func() {
				p.g.settings.SearchOnly = p.searchOnly.Peek()
				p.g.saveSettings()
			})
		})
		// Off: no card, no fetching; the rates kept stay (design.md 4.4).
		g.row(k, locales.GeneralCalculator(), locales.GeneralCalculatorHint(), func() {
			ui.Switch(p.calculator, "").Label(locales.GeneralCalculator()).OnChange(func() {
				p.g.calc.setOn(p.calculator.Peek())
			})
		})
	})
	// Keep Awake's one switch, a group of its own with no title: at once,
	// to a session running too, saying nothing (design.md 2.10).
	newGroup(k, func(g *group) {
		g.row(k, locales.AwakeScreenOff(), locales.AwakeScreenOffNote(), func() {
			ui.Switch(p.screenOff, "").Label(locales.AwakeScreenOff()).OnChange(func() {
				if !p.g.setAwakeScreenOff(p.screenOff.Peek()) {
					p.screenOff.Set(p.g.settings.AwakeScreenOff)
				}
			})
		})
	})
	p.cliGroup(k)
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralAppearance(), "", func() {
			ui.Text(locales.GeneralAppearanceHint()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		})
	})
}

// percentSlider is a slider of the floating terminal's size, in steps of
// settings.SizeStep, with its value at its left, as the font size's;
// changed gets a new value, which the slider shows snapped. Not
// ui.StepSlider, which draws a tick at each step.
func (p *prefsWindow) percentSlider(k tokens, label string, value *ui.Signal[float64], lo, hi int, changed func(int)) {
	at := ui.NewSignal(value.Peek()) // the knob, while dragged between steps
	ui.Watch(value.Get, func(v, _ float64) { at.Set(v) })
	set := func(to float64) {
		v := settings.SnapPercent(to, lo, hi)
		at.Set(float64(v))
		if float64(v) != value.Peek() {
			value.Set(float64(v))
			changed(v)
		}
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(func() string { return locales.GeneralPercent(int(value.Get())) }).
			Style(style.FontSize(13), style.Font("monospace"), style.TextColor(k.text), style.Width(40), style.TextAlign(style.End))
		ui.Slider(at, float64(lo), float64(hi)).Style(style.Width(200)).Label(label).Step(settings.SizeStep).
			OnChange(func() { set(at.Peek()) }).
			OnKey(func(ev ui.KeyEvent) bool { // by a step, or a tenth of them all
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft, ui.KeyDown:
					set(value.Peek() - settings.SizeStep)
				case ui.KeyRight, ui.KeyUp:
					set(value.Peek() + settings.SizeStep)
				case ui.KeyPageDown:
					set(value.Peek() - max(settings.SizeStep, float64(hi-lo)/10))
				case ui.KeyPageUp:
					set(value.Peek() + max(settings.SizeStep, float64(hi-lo)/10))
				default:
					return false
				}
				return true
			})
	})
}

// terminalSizeChanged shows the size the floating terminal was dragged to.
func (p *prefsWindow) terminalSizeChanged() {
	p.termWidth.Set(float64(p.g.settings.TermWidth()))
	p.termHeight.Set(float64(p.g.settings.TermHeight()))
}

// --- About ---

// aboutPage is About: the app icon, name, tagline and version, then the
// button of updates and the status line under it, which says what the
// check found on the page (design.md 4.4, 4.5).
func (p *prefsWindow) aboutPage(k tokens) {
	st := p.of(p.g.updates.about)
	// In the room under the header (design.md 4.3).
	ui.Column().Style(style.MinHeight(prefsHeight-pageTop-pageBottom), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		// The app icon, icon.png at 64 (design.md 1.6, 4.2).
		ui.Image(appIcon()).Style(style.Width(64), style.Height(64), style.NoShrink(true))
		ui.Text(appName).Style(style.FontSize(20), style.FontWeight(600), style.TextColor(k.text), style.Margin(12, 0, 0, 0))
		ui.Text(locales.AboutTagline()).Style(style.FontSize(13), style.TextColor(k.textSecondary))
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
// choosing among backendOptions, by their labels, into p.termBackend.
// ui.Select's look, as it can't show icons: each option has its app's
// (backendIcon), 16 DIPs, 6 from its name, or, if one can't be had, none
// has (design.md 4.4).
func (p *prefsWindow) backendSelect() ui.Element {
	// option shows an option: its icon and its name.
	option := func(label string, icon func()) {
		ui.Row().Style(style.Gap(backendIconGap), style.Align(style.Center), style.Shrink(1)).Children(func() {
			if icon != nil {
				icon()
			}
			ui.Text(label).Style(style.SingleLine(true), style.Shrink(1))
		})
	}
	// iconOf is the icon of the option i of backends, nil for none.
	iconOf := func(backends []string, i int) func() {
		if icons := p.backendIcons(backends); icons != nil {
			return icons[i]
		}
		return nil
	}
	sel := ui.SelectBase(p.termBackend)
	hovered := ui.NewSignal(false) // the options open, it is as at rest
	sel.Trigger.Style(style.Padding(6, 14), style.Gap(6), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.TextColor(style.Palette.Text), style.Background(style.Palette.Surface),
		style.When(func() bool { return hovered.Get() && !sel.Open() }, style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Width(160)).
		OnHover(hovered.Set).Label(locales.GeneralTermBackend()).Value(p.termBackend).Children(func() {
		type shown struct {
			backend string
			icon    bool
		}
		dyn(&p.model, func() shown {
			backends := p.backendOptions()
			i := max(slices.Index(backendLabels(backends), p.termBackend.Get()), 0)
			return shown{backends[i], iconOf(backends, i) != nil}
		}, func(s shown) {
			var icon func()
			if s.icon {
				icon = p.backendIcon(s.backend)
			}
			option(backendLabel(s.backend), icon)
		})
		ui.Box().Style(style.Width(10), style.Height(10), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			pt.StrokePath(&path, 1.5, style.Palette.TextMuted)
		})
	})
	sel.Popup(func(panel ui.Element) { // 4 under the button, as MyGo places it
		panel.Style(style.Padding(4), style.Radius(8), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, 0.18)}))
		backends := ui.Untrack(p.backendOptions)
		for i, label := range backendLabels(backends) {
			sel.Item(label).Label(label).FocusRing(false).Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Padding(6, 10), style.Radius(6),
				style.When(func() bool { return p.termBackend.Get() == label }, style.Background(style.Palette.Surface)), // under the highlight
				style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).
				Children(func() { option(label, iconOf(backends, i)) })
		}
	})
	return sel.Trigger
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

// folderLook is what the default folder's row shows.
type folderLook struct {
	dir        string
	home, gone bool
}

// defaultFolderRow is the first row of the terminal's group (design.md
// 4.4): the folder new terminals start in, and Choose….
func (p *prefsWindow) defaultFolderRow(k tokens, g *group) {
	look := p.of(func() folderLook {
		dir := p.g.settings.TerminalDir
		home := strings.TrimSpace(dir) == "" || presets.ExpandHome(dir) == presets.ExpandHome("~")
		return folderLook{dir, home, p.folderGone}
	})
	hint := func() rowNote {
		if look().gone {
			return rowNote{text: locales.GeneralDefaultFolderMissing(), warn: true}
		}
		return rowNote{text: locales.GeneralDefaultFolderHint()}
	}
	g.rowWith(k, locales.GeneralDefaultFolder(), hint, nil, func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			// A small box on the card, not a card (design.md 4.3).
			ui.DynamicOn(look, func(f folderLook) {
				box := ui.Box().Style(style.Width(240), style.Height(28), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline), style.Justify(style.Center)).
					OnClick(p.chooseDefaultFolder)
				if f.home {
					box.Children(func() {
						ui.Text(locales.GeneralDefaultFolderHome()).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true))
					})
					return
				}
				box.Tooltip(presets.ExpandHome(f.dir)).Children(func() {
					t := ui.Text(presets.ShortPath(f.dir)).Style(style.FontSize(12), style.Font("monospace"), style.SingleLine(true), style.TextColor(k.text)).TruncateMiddle()
					if f.gone {
						t.Style(style.TextColor(k.textSecondary), style.Strikethrough(true))
					}
				})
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
	p.changed()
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

// backendLabels are the options of backends.
func backendLabels(backends []string) []string {
	labels := make([]string, len(backends))
	for i, b := range backends {
		labels[i] = backendLabel(b)
	}
	return labels
}

// backendOptions are the backends 终端运行在 offers: Gocast, and Rex and
// herdr where they are installed, or chosen.
func (p *prefsWindow) backendOptions() []string {
	chosen := p.g.settings.TermBackend()
	backends := []string{settings.BackendGocast}
	if p.rexAvailable || chosen == settings.BackendRex {
		backends = append(backends, settings.BackendRex)
	}
	if p.herdrAvailable || chosen == settings.BackendHerdr {
		backends = append(backends, settings.BackendHerdr)
	}
	return backends
}

// checkRex looks whether Rex is installed, and, chosen, whether it can be
// reached: as Settings shows, Rex is chosen, and each time Settings comes
// to the front. It connects to Rex for real (sysRexTestConnect), off the
// main thread, for up to rexTestTimeout, the row saying so meanwhile; an
// answer after the user chose again, or Settings asked again, is let be.
func (p *prefsWindow) checkRex() {
	p.rexAvailable = rex.Available()
	p.rexCheck++
	defer p.changed()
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
		p.changed()
	})
}

// checkHerdr looks whether herdr is installed, and, chosen, whether it
// can be reached, as checkRex looks at Rex: connecting for real
// (sysHerdrTestConnect), which starts herdr where it isn't running, as a
// tab of herdr's would (it has no app the user could open).
func (p *prefsWindow) checkHerdr() {
	p.herdrAvailable = herdr.Available()
	p.herdrCheck++
	defer p.changed()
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
		p.changed()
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
	p.backendNote = ""
	p.backendGen++
	p.changed()
}

// backendLook is what 终端运行在 shows: whether it shows, its note, or,
// connecting, what it says in the note's place, and whether herdr's
// limits stand under it.
type backendLook struct {
	shown   bool
	testing string
	note    rowNote
	limits  bool
}

// backendOf is what 终端运行在 shows as Settings stands.
func (p *prefsWindow) backendOf() backendLook {
	chosen := p.g.settings.TermBackend()
	if !p.rexAvailable && !p.herdrAvailable && chosen == settings.BackendGocast && p.backendNote == "" {
		return backendLook{}
	}
	look := backendLook{shown: true, note: rowNote{text: locales.GeneralTermBackendGocastHint()}, limits: chosen == settings.BackendHerdr}
	switch {
	case chosen == settings.BackendRex && p.rexTesting:
		// Connecting, in the note's place (copy.md 21.5).
		look.note, look.testing = rowNote{}, locales.GeneralTermBackendConnecting()
	case chosen == settings.BackendRex && p.rexFail != nil:
		// Can't reach Rex: and why, whatever the reason (copy.md 21.5).
		look.note = rowNote{text: locales.GeneralTermBackendUnreachableReason(rexReason(p.rexFail)), warn: true}
	case chosen == settings.BackendHerdr && p.herdrTesting:
		look.note, look.testing = rowNote{}, locales.GeneralTermBackendHerdrConnecting()
	case chosen == settings.BackendHerdr && p.herdrFail != nil:
		look.note = rowNote{text: locales.GeneralTermBackendHerdrUnreachable(herdrReason(p.herdrFail)), warn: true}
	case p.backendNote != "":
		look.note.text = p.backendNote
	case chosen == settings.BackendRex:
		look.note.text = locales.GeneralTermBackendRexHint()
	case chosen == settings.BackendHerdr:
		look.note.text = locales.GeneralTermBackendHerdrHint()
	}
	return look
}

// backendRow chooses where the floating terminal's new tabs run, first
// in the terminal's group, a divider under it: only where Rex or herdr is
// installed, or one still chosen (removed since: the user must be able to
// switch back), or switched from just now; each an option where it is, or
// is chosen. The note under it says what the option chosen does; after a
// switch, for backendNoteFor, that open tabs stay where they are (way A
// of copy.md 21.2); the one chosen out of reach, a warning. herdr chosen,
// what it can't do yet goes under the row, across it (design.md 4.4,
// copy.md 23.1).
func (p *prefsWindow) backendRow(k tokens) {
	c := ui.Current()
	look := p.of(p.backendOf)
	ui.Show(func() bool { return look().shown }, func() {
		testing := func() {
			ui.DynamicOn(func() string { return look().testing }, func(text string) {
				if text == "" {
					return
				}
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(k.textSecondary)).AccessHidden(true)
					ui.Text(text).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
				})
			})
		}
		limits := func() {
			ui.Show(func() bool { return look().limits }, func() {
				ui.Text(locales.GeneralTermBackendHerdrLimits()).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
			})
		}
		(&group{}).rowBelow(k, locales.GeneralTermBackend(), func() rowNote { return look().note }, testing, func() {
			p.backendSelect().OnChange(func() { p.backendChosen(c) })
		}, limits)
		groupDivider(k)
	})
}

// backendChosen is the user choosing an option of 终端运行在: saved, the
// note after a switch shown for backendNoteFor.
func (p *prefsWindow) backendChosen(c *ui.Context) {
	chosen := p.g.settings.TermBackend()
	backends := p.backendOptions()
	b := backends[max(slices.Index(backendLabels(backends), p.termBackend.Peek()), 0)]
	p.endBackendNote()
	if b == chosen {
		return
	}
	switch b {
	case settings.BackendRex:
		p.backendNote = locales.GeneralTermBackendToRex()
	case settings.BackendHerdr:
		p.backendNote = locales.GeneralTermBackendToHerdr()
	default:
		p.backendNote = locales.GeneralTermBackendToGocast()
	}
	gen := p.backendGen
	c.After(backendNoteFor, func() {
		if gen == p.backendGen {
			p.endBackendNote()
		}
	})
	p.g.settings.SetTermBackend(b)
	p.g.saveSettings()
	p.checkRex()
	p.checkHerdr()
}
