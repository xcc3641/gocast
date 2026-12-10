package app

// The notes window's view (design.md 11.2 to 11.8): the top bar, the find
// bar, the banner of a note not saved, the editor (a web page) or the
// empty state, the notices, and the cards over them.

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/plugins/sfsymbols"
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
func (n *notesWindow) view(c *ui.Context) {
	c.SetTheme(themed(c))
	k := tokensFor(c)
	c.Root().Background(ui.Transparent)
	n.services = c.Services()
	n.follow(c, k)
	n.shortcuts(c)
	n.findAll()
	w, h := c.Size()
	root := ui.Column(c).Fill().Background(glassFill(c, k, terminalTint))
	n.pointerX, n.pointerY, _ = root.PointerPosition()
	panelOutline(root, k).Children(func() {
		n.topBar(c, k)
		if n.find.open && n.cur != nil {
			n.findBar(c, k)
		}
		if n.cur != nil && n.cur.failed {
			n.banner(c, k)
		}
		if n.cur == nil {
			n.emptyState(c, k)
		} else {
			n.editorArea(c, k)
		}
		if nt := n.notice; nt != nil {
			shown := *nt
			shown.iconColor, shown.color = k.textOnGlass, k.text
			noticeCapsule(c, k, noteNoticeIn, noteNoticeIn, w-2*noteNoticeIn, shown)
		}
		n.contents(c, k, w, h)
		if n.browse.open || n.menu.open || n.held {
			c.Key("cardBackdrop")
			n.backdrop(c, notesBarHeight, n.closeCardsBack)
		}
		if n.browse.open {
			n.browseCard(c, k, w, h)
		}
		if n.menu.open {
			n.menuCard(c, k)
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
	accent ui.Color
	glass  ui.Color
}

// follow follows what the text is styled by: the appearance, the accent
// and the zoom, which the page is told as they change, live.
func (n *notesWindow) follow(c *ui.Context, k tokens) {
	dark := c.Theme().Dark
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	n.design = noteLook{zoom: float32(n.g.settings.Zoom()) / 100, k: k, dark: dark, accent: base.WithPreferences(c.Preferences()).Accent,
		glass: glassFill(c, k, terminalTint)}
	n.restyle()
}

// shortcuts are the window's keys, Esc, and Return in the empty state:
// the page leaves the window's keys, which come here with the native
// UI's.
func (n *notesWindow) shortcuts(c *ui.Context) {
	for _, wk := range windowKeys {
		if c.Shortcut(wk.mods, wk.key) {
			n.command(wk.key, wk.mods)
		}
	}
	if c.Shortcut(0, ui.KeyEscape) {
		n.escape()
	}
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
func (n *notesWindow) topBar(c *ui.Context, k tokens) {
	c.Key("topBar")
	bar := ui.Box(c).Height(notesBarHeight).Shrink(0).DragWindow()
	bar.Children(func() {
		pinned := n.cur != nil && n.cur.id != "" && n.store.Pinned(n.cur.id)
		ui.Row(c).Absolute().Left(noteTitleInset).Right(noteTitleInset).Top(0).Bottom(0).
			Justify(ui.Center).AlignItems(ui.Center).Gap(4).Children(func() {
			if pinned {
				pinGlyph(c, k.textOnGlass).Role(ui.RoleImage).Tooltip(locales.NotesPinnedTip()).Label(locales.NotesPinnedTip())
			}
			title := ui.Text(c, n.title()).FontSize(13).FontWeight(500).TextColor(k.textOnGlass).SingleLine().Shrink(1).Role(ui.RoleHeading)
			if !pinned {
				// Cut short, the title fills its box: its text in the
				// box's middle keeps it in the window's. Pinned, it stays
				// 4 from its pin, the two one group in the middle.
				title.TextAlign(ui.Center)
			}
		})
		if n.browse.open || n.menu.open {
			c.Key("barBackdrop")
			n.backdrop(c, 0, n.closeCardsBack) // under the buttons, which act
		}
		// The buttons' row, and the hairline, let the pointer through to
		// what is under them: the bar, or the backdrop.
		ui.Row(c).Absolute().Right(10).Top((notesBarHeight - noteButtonSize) / 2).Gap(4).PassThrough().Children(func() {
			browse := noteButton(c, k, "list.bullet.rectangle", locales.NotesBrowseTip(), n.browse.open).
				HasPopup(ui.PopupDialog).Expanded(n.browse.open)
			if n.cur == nil {
				browse.Opacity(0.4).AccessDisabled(true) // nothing to browse (design.md 11.8)
			} else {
				browse.OnClick(func() { n.command(ui.KeyP, ui.Cmd) })
			}
			noteButton(c, k, "plus", locales.NotesNewTip(), false).OnClick(func() { n.command(ui.KeyN, ui.Cmd) })
			// The actions menu, which hangs under it (11.7, copy.md 16.5b).
			noteButton(c, k, "ellipsis", locales.NotesActionsTip(), n.menu.open).Label(locales.FooterActions()).
				HasPopup(ui.PopupMenu).Expanded(n.menu.open).OnClick(func() { n.command(ui.KeyK, ui.Cmd) })
		})
		if n.scrolled {
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(k.hairline).AccessHidden(true).PassThrough()
		}
	})
}

// backdrop lays a box over the window from top down, under the cards: a
// press there, of any button, runs close and goes no further, not to the
// page, which would put the caret or start a selection, nor to the top
// bar, which would move the window (design.md 11.6, 11.7). The page,
// native under the window's UI, takes the pointer wherever nothing
// painted over it does: the box covers it.
func (n *notesWindow) backdrop(c *ui.Context, top float32, close func()) {
	e := ui.Box(c).Absolute().Left(0).Right(0).Top(top).Bottom(0).AccessHidden(true)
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
func pinGlyph(c *ui.Context, col ui.Color) ui.Element {
	e := ui.Box(c).Size(pinInkW, pinSize).Shrink(0)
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
func noteButton(c *ui.Context, k tokens, symbol, tip string, on bool) ui.Element {
	return roundButtonSized(c, k, symbol, tip, on, noteButtonSize, 14)
}

func roundButtonSized(c *ui.Context, k tokens, symbol, tip string, on bool, size, symbolSize float32) ui.Element {
	b := ui.Box(c).Size(size, size).Radius(size / 2).Center().Shrink(0).
		Role(ui.RoleButton).Label(tip).Tooltip(tip)
	if on || b.Pressed() {
		b.Background(k.selection)
	}
	b.Children(func() { sfsymbols.Symbol(c, symbol).Size(symbolSize).Color(k.textOnGlass) })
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
func (n *notesWindow) editorArea(c *ui.Context, k tokens) {
	ui.Column(c).Grow(1).Shrink(1).AlignItems(ui.Stretch).Padding(0, 0, notePadBottom-notePadTop, 0).Children(func() {
		var e ui.Element
		switch {
		case n.web != nil:
			e = ui.WebView(c, n.web).Grow(1).Shrink(1).MinHeight(0)
		case n.testPage != nil:
			// Placed as the web view is, for tests to see where it takes
			// the pointer (ui.Tester.WebViewAt).
			e = ui.NativeView(c, n.testPage).Grow(1).Shrink(1).MinHeight(0)
		default:
			e = ui.Box(c).Grow(1).Shrink(1).MinHeight(0)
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
func (n *notesWindow) findBar(c *ui.Context, k tokens) {
	f := &n.find
	c.Key("findBar")
	// 12 from the window's edges, the outline's width in them.
	ui.Row(c).Height(findBarHeight).Shrink(0).Padding(0, 12-panelBorderWidth).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Height(26).Radius(7).Background(k.keycap).Grow(1).Shrink(1).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			sfsymbols.Symbol(c, "magnifyingglass").Size(12).Color(k.textOnGlass)
			in := ui.TextInputBase(c, &f.query).Bind(&f.input).Grow(1).FontSize(13).
				Placeholder(locales.NotesFindPlaceholder()).Label(locales.NotesFindPlaceholder()).
				OnTextKey(n.findKey)
			f.composing = in.Composing()
			if in.Changed() {
				f.match = 0
				n.findAll()
			}
			if f.focus {
				f.focus = false
				in.Focus()
			}
		})
		if f.query != "" && f.counted {
			if f.count == 0 {
				ui.Text(c, locales.NotesFindNone()).FontSize(12).TextColor(k.danger).SingleLine().Shrink(0).Role(ui.RoleStatus)
			} else {
				i, all := strconv.Itoa(f.match+1), strconv.Itoa(f.count)
				ui.Text(c, locales.NotesFindCount(i, all)).FontSize(12).TextColor(k.textOnGlass).FontFeatures("tnum").
					SingleLine().Shrink(0).Label(locales.NotesFindCountSpoken(i, all))
			}
		}
		// ↑ 2 ↓, then 4 to ✕: in a row of their own, out of the bar's 8.
		ui.Row(c).Gap(2).Shrink(0).Children(func() {
			findButton(c, k, "chevron.up", locales.NotesFindPrevious()).OnClick(func() { n.stepFind(-1) })
			findButton(c, k, "chevron.down", locales.NotesFindNext()).OnClick(func() { n.stepFind(1) })
			findButton(c, k, "xmark", locales.NotesFindClose()).Margin(0, 0, 0, 2).OnClick(n.closeFind)
		})
	})
}

func findButton(c *ui.Context, k tokens, symbol, tip string) ui.Element {
	return roundButtonSized(c, k, symbol, tip, false, findButtonSize, 12)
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
func (n *notesWindow) banner(c *ui.Context, k tokens) {
	c.Key("saveFailed")
	ui.Row(c).Margin(4, 8, 0, 8).Radius(12).Background(k.keycap).Padding(10, 14).AlignItems(ui.Center).Shrink(0).
		Role(ui.RoleGroup).Label(locales.NotesSaveFailed()).Children(func() {
		sfsymbols.Symbol(c, "exclamationmark.triangle.fill").Size(16).Color(k.danger)
		ui.Text(c, locales.NotesSaveFailed()).FontSize(13).TextColor(k.text).Grow(1).Shrink(1).Margin(0, 16, 0, 10)
		clipButton(c, k, locales.NotesTryAgain(), true, n.retry).Shrink(0)
	})
}

// emptyState is the window with no notes, the last deleted (design.md
// 11.8).
func (n *notesWindow) emptyState(c *ui.Context, k tokens) {
	ui.Column(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Padding(0, 24, notesBarHeight, 24).Children(func() {
		sfsymbols.Symbol(c, "note.text").Size(28).Color(k.textOnGlass).Margin(0, 0, 12, 0)
		ui.Text(c, locales.NotesEmptyTitle()).FontSize(14).FontWeight(500).TextColor(k.text).TextAlign(ui.Center)
		ui.Text(c, locales.NotesEmptyBody()).FontSize(13).TextColor(k.textOnGlass).TextAlign(ui.Center).Margin(8, 0, 0, 0)
		clipButton(c, k, locales.NotesNewItem(), true, n.newNote).Margin(16, 0, 0, 0)
	})
}
