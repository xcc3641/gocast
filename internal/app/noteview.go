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

// view draws the window.
func (n *notesWindow) view() {
	c := ui.Current()
	c.SetTheme(themed())
	k := tokensFor()
	c.Root().Style(s.Background(s.Transparent))
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	n.services = c.Services()
	n.follow(k)
	n.shortcuts()
	n.findAll()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(glassFill(k, terminalTint)))
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	n.pointerX, n.pointerY, _ = root.PointerPosition()
	panelOutline(root, k).Children(func() {
		n.topBar(k)
		if n.find.open && n.cur != nil {
			n.findBar(k)
		}
		if n.cur != nil && n.cur.failed {
			n.banner(k)
		}
		if n.cur == nil {
			n.emptyState(k)
		} else {
			n.editorArea(k)
		}
		if nt := n.notice; nt != nil {
			shown := *nt
			shown.iconColor, shown.color = k.textOnGlass, k.text
			noticeCapsule(k, noteNoticeIn, noteNoticeIn, w-2*noteNoticeIn, shown)
		}
		n.contents(k, w, h)
		if n.browse.open || n.menu.open || n.held {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key("cardBackdrop")
			n.backdrop(notesBarHeight, n.closeCardsBack)
		}
		if n.browse.open {
			n.browseCard(k, w, h)
		}
		if n.menu.open {
			n.menuCard(k)
		}
	})
	if n.say != "" {
		c.Announce(n.say)
		n.say = ""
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
}

// follow follows what the text is styled by: the appearance, the accent
// and the zoom, which the page is told as they change, live.
func (n *notesWindow) follow(k tokens) {
	c := ui.Current()
	dark := c.Theme().Dark
	base := ui.LightTheme()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if dark {
		base = ui.DarkTheme()
	}
	n.design = noteLook{zoom: float32(n.g.settings.Zoom()) / 100, k: k, dark: dark, accent: base.WithPreferences(c.Preferences()).Accent,
		glass: glassFill(k, terminalTint)}
	n.restyle()
}

// shortcuts are the window's keys, Esc, and Return in the empty state:
// the page leaves the window's keys, which come here with the native
// UI's.
func (n *notesWindow) shortcuts() {
	c := ui.Current()
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, wk := range windowKeys {
		ui.Shortcut(wk.mods, wk.key, func() {
			n.command(wk.key, wk.mods)
		})
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		n.escape()
	})
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	if n.cur == nil && !n.browse.open && !n.menu.open && c.Shortcut(0, ui.KeyEnter) {
		n.newNote()
	}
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
// the window, Browse, New and Actions at the right; a handle that moves
// the window, with a hairline at its bottom while the text is scrolled;
// with a card open, a press on it, but on the buttons, only closes the
// card (11.6). The text stops at the bar's bottom (the page starts
// there), so the bar takes no tint of its own: on the window's one, it is
// the glass the page lays under the text (editor.css), not a lighter band.
func (n *notesWindow) topBar(k tokens) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("topBar")
	bar := ui.Box().Style(s.Height(notesBarHeight), s.NoShrink(true)).DragWindow()
	bar.Children(func() {
		pinned := n.cur != nil && n.cur.id != "" && n.store.Pinned(n.cur.id)
		ui.Row().Style(s.Position(s.Absolute), s.Left(noteTitleInset), s.Right(noteTitleInset), s.Top(0), s.Bottom(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(4)).Children(func() {
			if pinned {
				pinGlyph(k.textOnGlass).Role(ui.RoleImage).Tooltip(locales.NotesPinnedTip()).Label(locales.NotesPinnedTip())
			}
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			title := ui.Text(n.title()).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(k.textOnGlass), s.SingleLine(true), s.Shrink(1)).Role(ui.RoleHeading)
			if !pinned {
				// Cut short, the title fills its box: its text in the
				// box's middle keeps it in the window's. Pinned, it stays
				// 4 from its pin, the two one group in the middle.
				// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
				title.TextAlign(s.Center)
			}
		})
		if n.browse.open || n.menu.open {
			c.Key("barBackdrop")
			n.backdrop(0, n.closeCardsBack) // under the buttons, which act
		}
		// The buttons' row, and the hairline, let the pointer through to
		// what is under them: the bar, or the backdrop.
		ui.Row().Style(s.Position(s.Absolute), s.Right(10), s.Top((notesBarHeight-noteButtonSize)/2), s.Gap(4)).PassThrough(true).Children(func() {
			browse := noteButton(k, "list.bullet.rectangle", locales.NotesBrowseTip(), n.browse.open).
				HasPopup(ui.PopupDialog).Expanded(n.browse.open)
			if n.cur == nil {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				browse.Style(ui.LiveOpacity(0.4)).AccessDisabled(true) // nothing to browse (design.md 11.8)
			} else {
				browse.OnClick(func() { n.command(ui.KeyP, ui.Cmd) })
			}
			noteButton(k, "plus", locales.NotesNewTip(), false).OnClick(func() { n.command(ui.KeyN, ui.Cmd) })
			// The actions menu, which hangs under it (11.7, copy.md 16.5b).
			noteButton(k, "ellipsis", locales.NotesActionsTip(), n.menu.open).Label(locales.FooterActions()).
				HasPopup(ui.PopupMenu).Expanded(n.menu.open).OnClick(func() { n.command(ui.KeyK, ui.Cmd) })
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if n.scrolled {
			// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(k.hairline)).AccessHidden(true).PassThrough(true)
		}
	})
}

// backdrop lays a box over the window from top down, under the cards: a
// press there, of any button, runs close and goes no further, not to the
// page, which would put the caret or start a selection, nor to the top
// bar, which would move the window (design.md 11.6, 11.7). The page,
// native under the window's UI, takes the pointer wherever nothing
// painted over it does: the box covers it.
func (n *notesWindow) backdrop(top float32, close func()) {
	e := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(top), s.Bottom(0)).AccessHidden(true)
	// TODO(mygo 1.0): PressedButton is gone: read Button of .OnPointer's ui.PointerEvent
	if _, ok := e.PressedButton(); ok {
		close()
	}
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
		if src, ok := sfsymbols.Image("pin.fill", px, col, sfsymbols.Options{}); ok {
			p.Image(src, box, ui.Contain)
		}
	})
	return e
}

// noteButton is roundButton at the top bar's 28 (design.md 11.3), or the
// find bar's 24 with a symbol of 12.
func noteButton(k tokens, symbol, tip string, on bool) ui.Element {
	return roundButtonSized(k, symbol, tip, on, noteButtonSize, 14)
}

func roundButtonSized(k tokens, symbol, tip string, on bool, size, symbolSize float32) ui.Element {
	b := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		Role(ui.RoleButton).Label(tip).Tooltip(tip)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if on || b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(k.selection)
	}
	b.Children(func() { sfsymbols.Symbol(symbol).Size(symbolSize).Color(k.textOnGlass) })
	return b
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
func (n *notesWindow) editorArea(k tokens) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.Align(s.Stretch), s.Padding(0, 0, notePadBottom-notePadTop, 0)).Children(func() {
		var e ui.Element
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case n.web != nil:
			e = ui.WebView(n.web).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0))
		case n.testPage != nil:
			// Placed as the web view is, for tests to see where it takes
			// the pointer (ui.Tester.WebViewAt).
			e = ui.NativeView(n.testPage).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0))
		default:
			e = ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0))
		}
		n.toc.ed = e.Bounds()
		if n.focusText && !n.browse.open && !n.menu.open && !n.find.focus {
			n.focusText = false
			if n.web != nil {
				n.web.Focus()
			}
			if d := n.cur; d != nil {
				toPage(n, notesFocusEvent, pageKey{Key: d.key})
			}
		}
	})
}

// findBar draws the find bar (design.md 11.4): the field, the count, the
// buttons Previous, Next and Close.
func (n *notesWindow) findBar(k tokens) {
	c := ui.Current()
	f := &n.find
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("findBar")
	// 12 from the window's edges, the outline's width in them.
	ui.Row().Style(s.Height(findBarHeight), s.NoShrink(true), s.Padding(0, 12-panelBorderWidth), s.Gap(8), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(26), s.Radius(7), s.Background(k.keycap), s.Grow(1), s.Shrink(1), s.Padding(0, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
			sfsymbols.Symbol("magnifyingglass").Size(12).Color(k.textOnGlass)
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep f.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			in := ui.TextInputBase(&f.query).
				Placeholder(locales.NotesFindPlaceholder()).
				OnTextKey(n.findKey).Bind(&f.input).Style(s.Grow(1), s.FontSize(13)).
				Label(locales.NotesFindPlaceholder())

			f.composing = in.Composing()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if in.Changed() {
				f.match = 0
				n.findAll()
			}
			if f.focus {
				f.focus = false
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				in.Focus()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if f.query != "" && f.counted {
			if f.count == 0 {
				// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.NotesFindNone()).Style(s.FontSize(12), s.TextColor(k.danger), s.SingleLine(true), s.NoShrink(true)).Role(ui.RoleStatus)
			} else {
				i, all := strconv.Itoa(f.match+1), strconv.Itoa(f.count)
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.NotesFindCount(i, all)).Style(s.FontSize(12), s.TextColor(k.textOnGlass), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true)).Label(locales.NotesFindCountSpoken(i, all))
			}
		}
		// ↑ 2 ↓, then 4 to ✕: in a row of their own, out of the bar's 8.
		ui.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
			findButton(k, "chevron.up", locales.NotesFindPrevious()).OnClick(func() { n.stepFind(-1) })
			findButton(k, "chevron.down", locales.NotesFindNext()).OnClick(func() { n.stepFind(1) })
			findButton(k, "xmark", locales.NotesFindClose()).Style(s.Margin(0, 0, 0, 2)).OnClick(n.closeFind)
		})
	})
}

func findButton(k tokens, symbol, tip string) ui.Element {
	return roundButtonSized(k, symbol, tip, false, findButtonSize, 12)
}

// findKey takes the find field's keys: Return the next match, Shift-Return
// the one before, Esc closes the bar; none while the input method
// composes.
func (n *notesWindow) findKey(key ui.TextKey) bool {
	if n.find.composing {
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
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("saveFailed")
	// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Margin(4, 8, 0, 8), s.Radius(12), s.Background(k.keycap), s.Padding(10, 14), s.Align(s.Center), s.NoShrink(true)).
		Role(ui.RoleGroup).Label(locales.NotesSaveFailed()).Children(func() {
		sfsymbols.Symbol("exclamationmark.triangle.fill").Size(16).Color(k.danger)
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesSaveFailed()).Style(s.FontSize(13), s.TextColor(k.text), s.Grow(1), s.Shrink(1), s.Margin(0, 16, 0, 10))
		clipButton(k, locales.NotesTryAgain(), true, n.retry).Style(s.NoShrink(true))
	})
}

// emptyState is the window with no notes, the last deleted (design.md
// 11.8).
func (n *notesWindow) emptyState(k tokens) {
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(0, 24, notesBarHeight, 24)).Children(func() {
		sfsymbols.Symbol("note.text").Size(28).Color(k.textOnGlass).Margin(0, 0, 12, 0)
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesEmptyTitle()).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(k.text), s.TextAlign(s.Center))
		// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesEmptyBody()).Style(s.FontSize(13), s.TextColor(k.textOnGlass), s.TextAlign(s.Center), s.Margin(8, 0, 0, 0))
		clipButton(k, locales.NotesNewItem(), true, n.newNote).Style(s.Margin(16, 0, 0, 0))
	})
}
