package app

// The notes window's view (design.md 11.2 to 11.8): the top bar, the find
// bar, the banner of a note not saved, the editor or the empty state, the
// notices, and the cards over them.

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"gocast/locales"
)

// The view's measures (design.md 11.3, 11.4), in DIPs.
const (
	noteButtonSize = 28
	noteTitleInset = 76 // the title's room from either side: the buttons'
	noteTextMax    = 680
	notePadX       = 24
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
	c.Root().Style(style.Background(style.Transparent))
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	n.services = c.Services()
	n.follow(k)
	n.shortcuts()
	if d := n.cur; d != nil {
		n.snapshot(d.doc)
		n.findAll()
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(glassFill(k, terminalTint))).ObserveInput(n.observe)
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

// follow follows what the text is styled by: the appearance, the accent
// and the zoom; the text is laid out again as they change.
func (n *notesWindow) follow(k tokens) {
	c := ui.Current()
	dark := c.Theme().Dark
	base := ui.LightTheme()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if dark {
		base = ui.DarkTheme()
	}
	d := noteDesign{zoom: float32(n.g.settings.Zoom()) / 100, k: k, dark: dark, accent: base.WithPreferences(c.Preferences()).Accent}
	if d != n.design {
		n.design = d
		n.spansVer++
	}
}

// shortcuts are the window's keys where the editor has not the focus (it
// takes them itself, in onKey), Esc, and Return in the empty state.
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

// noteTitle is a note's title as the top bar shows it: its first line,
// without a rule, trimmed (copy.md 16.2: its marks are not in the text).
func noteTitle(t richtext.Text) string {
	_, end := t.ParagraphRange(0)
	s := strings.ReplaceAll(t.Slice(0, end).String(), string(richtext.ObjectReplacement), "")
	return strings.TrimSpace(s)
}

// title is the top bar's: the note's, Untitled for none, nothing in the
// empty state.
func (n *notesWindow) title() string {
	if n.cur == nil {
		return ""
	}
	if t := noteTitle(n.cur.doc.Text()); t != "" {
		return t
	}
	return locales.NotesUntitled()
}

// topBar draws the top bar (design.md 11.3): the title in the middle of
// the window, Browse and New at the right; a handle that moves the
// window, which takes the tint and a hairline while the text is scrolled
// under it.
func (n *notesWindow) topBar(k tokens) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("topBar")
	bar := ui.Box().Style(style.Height(notesBarHeight), style.NoShrink(true)).DragWindow()
	if n.scrolled {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		bar.Background(glassFill(k, terminalTint))
	}
	bar.Children(func() {
		pinned := n.cur != nil && n.cur.id != "" && n.store.Pinned(n.cur.id)
		ui.Row().Style(style.Position(style.Absolute), style.Left(noteTitleInset), style.Right(noteTitleInset), style.Top(0), style.Bottom(0), style.Justify(style.Center), style.Align(style.Center), style.Gap(4)).Children(func() {
			if pinned {
				sfsymbols.Symbol("pin.fill").Size(10).Color(k.textOnGlass).Tooltip(locales.NotesPinnedTip()).Label(locales.NotesPinnedTip())
			}
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(n.title()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.textOnGlass), style.SingleLine(true), style.Shrink(1)).Role(ui.RoleHeading)
		})
		ui.Row().Style(style.Position(style.Absolute), style.Right(10), style.Top((notesBarHeight-noteButtonSize)/2), style.Gap(4)).Children(func() {
			browse := noteButton(k, "list.bullet.rectangle", locales.NotesBrowseTip(), n.browse.open).
				HasPopup(ui.PopupDialog).Expanded(n.browse.open)
			if n.cur == nil {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				browse.Style(ui.LiveOpacity(0.4)).AccessDisabled(true) // nothing to browse (design.md 11.8)
			} else {
				browse.OnClick(func() { n.command(ui.KeyP, ui.Cmd) })
			}
			noteButton(k, "plus", locales.NotesNewTip(), false).OnClick(func() { n.command(ui.KeyN, ui.Cmd) })
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if n.scrolled {
			// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(1), style.Background(k.hairline)).AccessHidden(true)
		}
	})
}

// noteButton is roundButton at the top bar's 28 (design.md 11.3), or the
// find bar's 24 with a symbol of 12.
func noteButton(k tokens, symbol, tip string, on bool) ui.Element {
	return roundButtonSized(k, symbol, tip, on, noteButtonSize, 14)
}

func roundButtonSized(k tokens, symbol, tip string, on bool, size, symbolSize float32) ui.Element {
	b := ui.Box().Size(size, size).Style(style.Radius(size/2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
		Role(ui.RoleButton).Label(tip).Tooltip(tip)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if on || b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(k.selection)
	}
	b.Children(func() { sfsymbols.Symbol(symbol).Size(symbolSize).Color(k.textOnGlass) })
	return b
}

// editorArea draws the note's text (design.md 11.4): 24 from the sides,
// at most 680 wide in the middle. The editor goes from edge to edge, the
// room around the text inside it (its theme's Padding), for the text to
// scroll under the top bar and the scroll bar to be at the window's
// edge; only the bottom's room is outside it, as Padding's is the same
// above and below. The column around it clips it at the top bar's bottom
// edge (design.md 11.3): the editor paints a line partly scrolled out
// whole, its own Clip holding only children, and the text would show
// over the bar.
func (n *notesWindow) editorArea(k tokens) {
	c := ui.Current(
	// The window's outline insets what is in it by its width: the text is
	// 24 from the window's edge, not the outline's.
	)
	d := n.cur

	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, _ := c.Size()
	th := n.design.theme()
	th.Padding = [2]float32{max(notePadX-panelBorderWidth, (w-2*panelBorderWidth-noteTextMax)/2), notePadTop}
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Overflow(style.Clip), style.Padding(0, 0, notePadBottom-notePadTop-panelBorderWidth, 0)).Children(func() {
		opts := richtext.EditorOptions{
			Label:        locales.NotesEditorLabel(n.title()),
			Placeholder:  locales.NotesPlaceholder(),
			Font:         n.design.font(),
			Theme:        th,
			OnKey:        n.onKey,
			OnCommand:    n.onCommand,
			OnLink:       n.openLink,
			Spans:        n.spans,
			SpansVersion: n.spansVer,
			Space:        n.space,
		}
		n.tocBefore(d, th.Padding[0])
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key(d) // a view a note: each keeps its scroll
		// Editor, for Padding, without its field's look.
		e := richtext.Editor(d.doc, opts).Bind(&n.editor).Grow(1).
			Background(style.Transparent).Border(0, style.Transparent).Radius(0).MinHeight(0)
		if n.focusText && !n.browse.open && !n.menu.open && !n.find.focus {
			n.focusText = false
			e.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if v := d.doc.Version(); v != n.seenVer || d != n.seenDoc {
			if d == n.seenDoc {
				if e.Changed() {
					n.afterEdit(d.doc) // typed: its shortcuts, then saved soon
				} else {
					n.edited() // a format's key, undo: saved soon
				}
			}
			n.seenDoc, n.seenVer = d, d.doc.Version()
		}
		n.codeCopyButton(k, e, d, th.Padding[0])
		n.tocAfter(e, d, th.Padding[0])
		vis := d.doc.VisibleParagraphs()
		n.scrolled = len(vis) > 0 && (vis[0].Index > 0 || vis[0].Top < notePadTop-0.5)
	})
}

// onCommand takes the menus' Paste as ⌘V and Paste and Match Style as
// ⇧⌘V, as the keys do where the menu bar does not take them: a URL over
// a selection links it (design.md 11.9), another app's copy keeps the
// note's formats, and in a block of code the text pastes as code.
func (n *notesWindow) onCommand(name string) bool {
	if n.cur == nil {
		return false
	}
	mods := ui.Cmd
	switch name {
	case "paste":
	case "pasteAndMatchStyle":
		mods |= ui.Shift
	default:
		return false
	}
	if fn := n.formatKey(n.cur.doc, ui.KeyV, mods); fn != nil {
		fn()
		return true
	}
	return false
}

// findBar draws the find bar (design.md 11.4): the field, the count, the
// buttons Previous, Next and Close.
func (n *notesWindow) findBar(k tokens) {
	c := ui.Current()
	f := &n.find
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("findBar")
	// 12 from the window's edges, the outline's width in them.
	ui.Row().Style(style.Height(findBarHeight), style.NoShrink(true), style.Padding(0, 12-panelBorderWidth), style.Gap(8), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(26), style.Radius(7), style.Background(k.keycap), style.Grow(1), style.Shrink(1), style.Padding(0, 8), style.Gap(6), style.Align(style.Center)).Children(func() {
			sfsymbols.Symbol("magnifyingglass").Size(12).Color(k.textOnGlass)
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep f.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			in := ui.TextInputBase(&f.query).
				Placeholder(locales.NotesFindPlaceholder()).
				OnTextKey(n.findKey).Bind(&f.input).Style(style.Grow(1), style.FontSize(13)).
				Label(locales.NotesFindPlaceholder())

			f.composing = in.Composing()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if in.Changed() {
				f.match = 0
				n.findAll()
				n.showMatch()
			}
			if f.focus {
				f.focus = false
				// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
				in.Focus()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if f.query != "" {
			if len(f.matches) == 0 {
				// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.NotesFindNone()).Style(style.FontSize(12), style.TextColor(k.danger), style.SingleLine(true), style.NoShrink(true)).Role(ui.RoleStatus)
			} else {
				i, all := strconv.Itoa(f.match+1), strconv.Itoa(len(f.matches))
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.NotesFindCount(i, all)).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true)).Label(locales.NotesFindCountSpoken(i, all))
			}
		}
		// ↑ 2 ↓, then 4 to ✕: in a row of their own, out of the bar's 8.
		ui.Row().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
			findButton(k, "chevron.up", locales.NotesFindPrevious()).OnClick(func() { n.stepFind(-1) })
			findButton(k, "chevron.down", locales.NotesFindNext()).OnClick(func() { n.stepFind(1) })
			findButton(k, "xmark", locales.NotesFindClose()).Style(style.Margin(0, 0, 0, 2)).OnClick(n.closeFind)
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
	ui.Row().Style(style.Margin(4, 8, 0, 8), style.Radius(12), style.Background(k.keycap), style.Padding(10, 14), style.Align(style.Center), style.NoShrink(true)).
		Role(ui.RoleGroup).Label(locales.NotesSaveFailed()).Children(func() {
		sfsymbols.Symbol("exclamationmark.triangle.fill").Size(16).Color(k.danger)
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesSaveFailed()).Style(style.FontSize(13), style.TextColor(k.text), style.Grow(1), style.Shrink(1), style.Margin(0, 16, 0, 10))
		clipButton(k, locales.NotesTryAgain(), true, n.retry).Style(style.NoShrink(true))
	})
}

// emptyState is the window with no notes, the last deleted (design.md
// 11.8).
func (n *notesWindow) emptyState(k tokens) {
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 24, notesBarHeight, 24)).Children(func() {
		sfsymbols.Symbol("note.text").Size(28).Color(k.textOnGlass).Margin(0, 0, 12, 0)
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesEmptyTitle()).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.TextAlign(style.Center))
		// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.NotesEmptyBody()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.TextAlign(style.Center), style.Margin(8, 0, 0, 0))
		clipButton(k, locales.NotesNewItem(), true, n.newNote).Style(style.Margin(16, 0, 0, 0))
	})
}
