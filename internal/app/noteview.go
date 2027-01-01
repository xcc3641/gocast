package app

// The notes window's view (design.md 11.2 to 11.8): the top bar, the find
// bar, the banner of a note not saved, the editor (a web page) or the
// empty state, the notices, and the cards over them.

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// The view's measures (design.md 11.3, 11.4), in DIPs.
const (
	noteButtonSize = 28
	noteTitleInset = 108 // the title's room from either side: the buttons' 102, and 6
	// The text's room above and below: 4 in the page (notesweb's
	// editor.css), the rest below it, where the text scrolled is cut.
	notePadTop     = 4
	notePadBottom  = 20
	findBarHeight  = 40
	findButtonSize = 24
	noteNoticeIn   = 8
)

// view makes the window's content.
func (n *notesWindow) view() {
	c := ui.Current()
	n.ctx = c
	followThemes(themed)
	c.Root().Style(s.Background(s.Transparent))
	// The page's look follows the appearance, the accent, the zoom and
	// the language, live.
	ui.Effect(func() {
		n.tracked()
		n.follow()
	})
	n.shortcuts()
	size, vibrancy := c.Size(), c.Vibrancy()
	kit := func() tokens { return kitOf(c.Preferences().HighContrast) }
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color {
		if k := kit(); vibrancy.Get() {
			return k.glassTint.Alpha(terminalTint)
		} else {
			return k.glassTint
		}
	}))
	panelOutline(root, ui.Untrack(kit)).Style(s.BorderColor(s.Transparent)) // drawn last, over the page
	root.OnPointerMove(n.pointerMoved)
	root.Children(func() {
		n.kitted(n.topBar)
		ui.Show(n.of(func() bool { return n.find.open && n.cur != nil }), func() { n.kitted(n.findBar) })
		ui.Show(n.of(func() bool { return n.cur != nil && n.cur.failed }), func() { n.kitted(n.banner) })
		ui.Show(n.of(n.stopBanner), func() { n.kitted(n.syncBanner) })
		dyn(&n.model, func() notesArea {
			switch {
			case n.cur == nil:
				return areaEmpty
			case n.web != nil || n.testPage != nil:
				return areaPage
			}
			return areaNoPage
		}, func(a notesArea) {
			if a == areaEmpty {
				n.kitted(n.emptyState)
			} else {
				n.editorArea()
			}
		})
		ui.Show(n.of(func() bool { return n.notice != nil }), func() {
			n.kitted(func(k tokens) {
				noticeCapsule(k, noteNoticeIn, float32(noteNoticeIn), func() float32 { return size.Get().Width - 2*noteNoticeIn }, n.of(func() notice {
					if n.notice == nil {
						return notice{} // going: it keeps what it said
					}
					shown := *n.notice
					shown.iconColor, shown.color = k.textOnGlass, k.text
					return shown
				}))
			})
		})
		ui.Show(n.of(n.keptShows), func() { n.kitted(n.keptCapsule) })
		// The notice gone, the page takes the pointer where it was as a box
		// moves (backdrop): this one, empty.
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(0), s.Height(n.of(func() float32 {
			if n.notice != nil {
				return 1
			}
			if n.keptShows() {
				return 2
			}
			return 0
		}))).AccessHidden(true)
		n.kitted(n.contents)
		n.backdrop(notesBarHeight, n.of(func() bool { return n.browse.open || n.menu.open || n.held }), n.closeCardsBack)
		ui.Show(n.of(func() bool { return n.browse.open }), func() { n.kitted(n.browseCard) })
		ui.Show(n.of(func() bool { return n.menu.open }), func() { n.kitted(n.menuCard) })
		// The window's outline, over the page too: on a display of one pixel
		// a DIP, the page takes the outline's own pixels beside it.
		panelOutline(ui.Box(), ui.Untrack(kit)).Style(s.Position(s.Absolute), s.Top(-panelBorderWidth), s.Left(-panelBorderWidth), s.Right(-panelBorderWidth), s.Bottom(-panelBorderWidth),
			s.BorderColor(func() s.Color { return kit().panelBorder })).PassThrough(true).AccessHidden(true)
	})
	// Last, what it does being of the state as it shows.
	ui.Watch(func() notesState { return notesState{n.signal().Get(), size.Get().Width} }, func(st, _ notesState) { n.settle(st.width) })
}

// notesArea is what the window shows under its bars.
type notesArea int

const (
	areaEmpty  notesArea = iota // the empty state
	areaPage                    // the page
	areaNoPage                  // no web view (tests)
)

// notesState is what settle follows: a revision of the state, and the
// window's width.
type notesState struct {
	rev   int
	width float32
}

// kitted makes body with the window's tokens, again as the system's
// contrast changes: every part of the window but the page, which stays.
func (n *notesWindow) kitted(body func(k tokens)) {
	c := ui.Current()
	ui.DynamicOn(func() bool { return c.Preferences().HighContrast }, func(hc bool) { body(kitOf(hc)) })
}

// settle does, once the state changed, what goes with showing it: the
// contents close where they don't show, the page is told what to find,
// the find field or the editor takes the focus, and what is said is read
// out. The window is w wide.
func (n *notesWindow) settle(w float32) {
	again := false
	t, f := &n.toc, &n.find
	if !n.tocShows(w) {
		again = t.open
		n.closeToc()
		t.hot = false
	} else if t.typed {
		t.hot = false
	}
	counted := f.counted
	n.findAll()
	again = again || counted != f.counted
	if f.focus && f.open {
		f.focus = false
		if f.input.Valid() { // shown just now, it takes it itself
			f.input.Focus()
		}
	}
	// Not while the page loads, as Gocast opens for the note: it takes the
	// focus once it is ready.
	if d := n.cur; d != nil && n.focusText && !n.loading() && !n.browse.open && !n.menu.open && !f.focus {
		n.focusText = false
		if n.web != nil {
			n.web.Focus()
		}
		toPage(n, notesFocusEvent, pageKey{Key: d.key})
	}
	if say := n.say; say != "" {
		n.say = ""
		n.ctx.Announce(say)
	}
	if n.shown && n.stopBanner() && !n.stop.said {
		n.stop.said = true
		n.ctx.Announce(locales.SyncBanner())
	}
	n.sayKept()
	if again {
		n.redraw()
	}
}

// pointerMoved follows the pointer over Gocast's own: the contents, which
// typing hid, show again (design.md 11.4a).
func (n *notesWindow) pointerMoved(x, y float32) {
	n.pointerX, n.pointerY = x, y
	if t := &n.toc; t.typed && (x != t.px || y != t.py) {
		t.typed = false
		n.redraw()
	}
}

// noteLook is what the page's look follows: the zoom (1 for 100%), the
// appearance and its tokens, the accent, and the window's glass tint,
// which the page paints itself.
type noteLook struct {
	zoom   float32
	k      tokens
	dark   bool
	accent s.Color
	glass  s.Color
	foot   float32 // the room under the text (keptFoot)
}

// follow follows what the text is styled by: the appearance, the accent
// and the zoom, which the page is told as they change, live.
func (n *notesWindow) follow() {
	c := n.ctx
	dark, prefs := c.Theme().Dark, c.Preferences()
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	k := tokensOf(dark, prefs.HighContrast) // the page takes this appearance's own
	glass := k.glassTint
	if c.Vibrancy().Get() {
		glass = glass.Alpha(terminalTint)
	}
	n.design = noteLook{zoom: float32(n.g.settings.Zoom()) / 100, k: k, dark: dark, accent: base.WithPreferences(prefs).Accent, glass: glass, foot: n.keptFoot(c.Size().Get().Width)}
	n.restyle()
}

// shortcuts are the window's keys, Esc, and Return in the empty state:
// the page leaves the window's keys, which come here with the native
// UI's.
func (n *notesWindow) shortcuts() {
	for _, wk := range windowKeys {
		ui.Shortcut(wk.mods, wk.key, func() { n.command(wk.key, wk.mods) })
	}
	ui.Shortcut(0, ui.KeyEscape, n.escape)
	ui.Show(n.of(func() bool { return n.cur == nil && !n.browse.open && !n.menu.open }), func() {
		ui.Shortcut(0, ui.KeyEnter, n.newNote)
	})
}

// title is the top bar's: the note's, Untitled for none, nothing in the
// empty state.
func (n *notesWindow) title() string {
	if n.cur == nil {
		return ""
	}
	if t := noteTitle(n.cur.text); t != "" {
		return t
	}
	return locales.NotesUntitled()
}

// topBar draws the top bar (design.md 11.3): the title in the middle of
// the window, the close button at the left (closeDot), Browse, New and
// Actions at the right; a handle that moves
// the window, with a hairline at its bottom while the text is scrolled;
// with a card open, a press on it, but on the buttons, only closes the
// card (11.6). The text stops at the bar's bottom (the page starts
// there), so the bar takes no tint of its own: on the window's one, it is
// the glass the page lays under the text (editor.css), not a lighter band.
func (n *notesWindow) topBar(k tokens) {
	pinned := n.of(func() bool { return n.cur != nil && n.cur.id != "" && n.store.Pinned(n.cur.id) })
	browsing, acting := n.of(func() bool { return n.browse.open }), n.of(func() bool { return n.menu.open })
	none := n.of(func() bool { return n.cur == nil })
	ui.Box().Style(s.Height(notesBarHeight), s.NoShrink(true)).DragWindow().Children(func() {
		ui.Row().Style(s.Position(s.Absolute), s.Left(noteTitleInset), s.Right(noteTitleInset), s.Top(0), s.Bottom(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(4)).Children(func() {
			ui.Show(pinned, func() {
				pinGlyph(k.textOnGlass).Role(ui.RoleImage).Tooltip(locales.NotesPinnedTip).Label(locales.NotesPinnedTip)
			})
			// Cut short, the title fills its box: its text in the box's
			// middle keeps it in the window's. Pinned, it stays 4 from its
			// pin, the two one group in the middle.
			ui.Text(n.of(n.title)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(k.textOnGlass), s.SingleLine(true), s.Shrink(1),
				s.TextAlign(func() s.Alignment {
					if pinned() {
						return s.Start
					}
					return s.Center
				})).Role(ui.RoleHeading)
		})
		n.backdrop(0, func() bool { return browsing() || acting() }, n.closeCardsBack) // under the buttons, which act
		// The buttons' row, and the hairline, let the pointer through to
		// what is under them: the bar, or the backdrop.
		ui.Row().Style(s.Position(s.Absolute), s.Right(10), s.Top((notesBarHeight-noteButtonSize)/2), s.Gap(4)).PassThrough(true).Children(func() {
			// Dimmed in the empty state, nothing to browse (design.md
			// 11.8), where ⌘P does nothing.
			noteButton(k, "list.bullet.rectangle", locales.NotesBrowseTip, browsing).
				HasPopup(ui.PopupDialog).Expanded(browsing).AccessDisabled(none).
				Style(s.Opacity(func() float32 {
					if none() {
						return 0.4
					}
					return 1
				})).OnClick(func() { n.command(ui.KeyP, ui.Cmd) })
			noteButton(k, "plus", locales.NotesNewTip, never).OnClick(func() { n.command(ui.KeyN, ui.Cmd) })
			// The actions menu, which hangs under it (11.7, copy.md 16.5b).
			noteButton(k, "ellipsis", locales.NotesActionsTip, acting).Label(locales.FooterActions).
				HasPopup(ui.PopupMenu).Expanded(acting).OnClick(func() { n.command(ui.KeyK, ui.Cmd) })
		})
		n.closeDot()
		ui.Show(n.of(func() bool { return n.stop.stopped && n.stop.closed }), func() { n.stopIcon(k) })
		ui.Show(n.of(func() bool { return n.scrolled }), func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(k.hairline)).AccessHidden(true).PassThrough(true)
		})
	})
}

// never is a button never on.
func never() bool { return false }

// backdrop lays a box over the window from top down, under the cards: a
// press there, of any button, runs close and goes no further, not to the
// page, which would put the caret or start a selection, nor to the top
// bar, which would move the window (design.md 11.6, 11.7). The page,
// native under the window's UI, takes the pointer wherever nothing
// painted over it does: the box covers it. Off, the box is empty rather
// than gone: MyGo gives the page the pointer back as boxes move, not as
// one that paints nothing goes.
func (n *notesWindow) backdrop(top float32, on func() bool, close func()) {
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(top), s.Bottom(0), s.When(on, s.Right(0))).AccessHidden(true).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				close()
			}
		})
}

// closeCardsBack closes the cards, the caret back in the text.
func (n *notesWindow) closeCardsBack() {
	n.closeCards()
	n.focusText = true
	n.redraw()
}

// The pin before a pinned note's title, in the top bar and Browse Notes'
// rows (design.md 11.3, 11.6): pin.fill at 10, its ink 8.5 high in the
// symbol's square and 5.7 wide.
const (
	pinSize = 10
	pinInkW = 6
)

// pinGlyph draws the pin in a box as wide as its ink, not the symbol's
// square, whose empty sides doubled the 4 between pin and title and moved
// a pinned title 14 rather than 10 (design.md 11.6).
func pinGlyph(col s.Color) ui.Element {
	e := ui.Box().Style(s.Width(pinInkW), s.Height(pinSize), s.NoShrink(true))
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		box := ui.Rect{X: r.X + (r.W-pinSize)/2, Y: r.Y + (r.H-pinSize)/2, W: pinSize, H: pinSize}
		px := int(math.Ceil(float64(pinSize * max(p.Scale(), 1))))
		if src, ok := sfsymbols.Image("pin.fill", px, p.Theme().Resolve(col), sfsymbols.Options{}); ok {
			p.Image(src, box, ui.Contain)
		}
	})
	return e
}

// noteButton is roundButton at the top bar's 28 (design.md 11.3), or the
// find bar's 24 with a symbol of 12.
func noteButton(k tokens, symbol string, tip func() string, on func() bool) ui.Element {
	return roundButtonSized(k, symbol, tip, on, noteButtonSize, 14)
}

func roundButtonSized(k tokens, symbol string, tip func() string, on func() bool, size, symbolSize float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Pressed(s.Background(k.selection)), s.When(on, s.Background(k.selection))).
		Role(ui.RoleButton).Label(tip).Tooltip(tip).
		Children(func() { sfsymbols.Symbol(symbol).Size(symbolSize).Color(k.textOnGlass) })
}

// editorArea draws the note's text (design.md 11.4, 11.13): the page,
// from the window's sides to the room below the text, where the text
// scrolled is cut as the top bar cuts it above (11.3); the page lays the
// text out 24 from the sides, at most 680 wide in the middle, 4 from its
// top. With no web view (tests), testPage or an empty box in its place.
//
// The room below is 16, not 16 less the outline's 0.5 as the other
// rooms are: the page's box must be whole points tall (the window's
// height, less the outline's 0.5 twice, the top bar's 44 and this), or
// the web view, rounded down, leaves a line of the bare material, which
// nothing paints, under the text.
func (n *notesWindow) editorArea() {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.Align(s.Stretch), s.Padding(0, 0, notePadBottom-notePadTop, 0)).Children(func() {
		var e ui.Element
		switch {
		case n.web != nil:
			e = ui.WebView(n.web)
		case n.testPage != nil:
			// Placed as the web view is, for tests to see where it takes
			// the pointer (ui.Tester.WebViewAt).
			e = ui.WebView(n.testPage)
		default:
			e = ui.Box()
		}
		e.Style(s.Grow(1), s.Shrink(1), s.MinHeight(0))
		n.toc.ed = e
	})
}

// findBar draws the find bar (design.md 11.4): the field, the count, the
// buttons Previous, Next and Close.
func (n *notesWindow) findBar(k tokens) {
	f := &n.find
	// 12 from the window's edges, the outline's width in them.
	ui.Row().Style(s.Height(findBarHeight), s.NoShrink(true), s.Padding(0, 12-panelBorderWidth), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Height(26), s.Radius(7), s.Background(k.keycap), s.Grow(1), s.Shrink(1), s.Padding(0, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
			sfsymbols.Symbol("magnifyingglass").Size(12).Color(k.textOnGlass)
			f.field = ui.TextInputBase(f.query).
				Placeholder(locales.NotesFindPlaceholder).
				OnTextKey(n.findKey).OnChange(n.typedFind)
			f.field.Ref(&f.input).Style(s.Grow(1), s.FontSize(13), s.CaretColor(s.Palette.Accent)).
				Label(locales.NotesFindPlaceholder).AutoFocus()
		})
		dyn(&n.model, func() findCount {
			switch {
			case f.query.Get() == "" || !f.counted:
				return findUnsaid
			case f.count == 0:
				return findNone
			}
			return findSome
		}, func(what findCount) {
			at := func() (i, all string) { return strconv.Itoa(f.match + 1), strconv.Itoa(f.count) }
			switch what {
			case findNone:
				ui.Text(locales.NotesFindNone).Style(s.FontSize(12), s.TextColor(k.danger), s.SingleLine(true), s.NoShrink(true)).Role(ui.RoleStatus)
			case findSome:
				ui.Text(n.of(func() string { return locales.NotesFindCount(at()) })).
					Style(s.FontSize(12), s.TextColor(k.textOnGlass), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true)).
					Label(n.of(func() string { return locales.NotesFindCountSpoken(at()) }))
			}
		})
		// ↑ 2 ↓, then 4 to ✕: in a row of their own, out of the bar's 8.
		ui.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
			findButton(k, "chevron.up", locales.NotesFindPrevious).OnClick(func() { n.stepFind(-1) })
			findButton(k, "chevron.down", locales.NotesFindNext).OnClick(func() { n.stepFind(1) })
			findButton(k, "xmark", locales.NotesFindClose).Style(s.Margin(0, 0, 0, 2)).OnClick(n.closeFind)
		})
	})
}

// findCount is what the find bar says of the matches.
type findCount int

const (
	findUnsaid findCount = iota // nothing: no query, or not found yet
	findNone
	findSome
)

func findButton(k tokens, symbol string, tip func() string) ui.Element {
	return roundButtonSized(k, symbol, tip, never, findButtonSize, 12)
}

// findKey takes the find field's keys: Return the next match, Shift-Return
// the one before, Esc closes the bar; none while the input method
// composes.
func (n *notesWindow) findKey(key ui.TextKey) bool {
	if f := n.find.field; f != nil && f.Composing() {
		return false
	}
	switch {
	case key.Key == ui.KeyEnter && key.Mods == 0:
		n.stepFind(1)
	case key.Key == ui.KeyEnter && key.Mods == ui.Shift:
		n.stepFind(-1)
	case key.Key == ui.KeyEscape && key.Mods == 0:
		n.closeFind()
	default:
		return false
	}
	return true
}

// banner draws the block of a note not saved (design.md 11.5).
func (n *notesWindow) banner(k tokens) {
	ui.Row().Style(s.Margin(4, 8, 0, 8), s.Radius(12), s.Background(k.keycap), s.Padding(10, 14), s.Align(s.Center), s.NoShrink(true)).
		Role(ui.RoleGroup).Label(locales.NotesSaveFailed).Children(func() {
		sfsymbols.Symbol("exclamationmark.triangle.fill").Size(16).Color(k.danger)
		ui.Text(locales.NotesSaveFailed).Style(s.FontSize(13), s.TextColor(k.text), s.Grow(1), s.Shrink(1), s.Margin(0, 16, 0, 10))
		clipButton(k, locales.NotesTryAgain(), true, n.retry).Style(s.NoShrink(true))
	})
}

// emptyState is the window with no notes, the last deleted (design.md
// 11.8).
func (n *notesWindow) emptyState(k tokens) {
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 24, notesBarHeight, 24)).Children(func() {
		sfsymbols.Symbol("note.text").Size(28).Color(k.textOnGlass).Style(s.Margin(0, 0, 12, 0))
		ui.Text(locales.NotesEmptyTitle).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(k.text), s.TextAlign(s.Center))
		ui.Text(locales.NotesEmptyBody).Style(s.FontSize(13), s.TextColor(k.textOnGlass), s.TextAlign(s.Center), s.Margin(8, 0, 0, 0))
		clipButton(k, locales.NotesNewItem(), true, n.newNote).Style(s.Margin(16, 0, 0, 0))
	})
}
