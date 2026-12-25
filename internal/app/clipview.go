package app

// clipview.go draws the clipboard history's view, which the search panel
// turns into (design.md 2.8, copy.md 6): the search bar with the type
// filter, the list at the left, the preview and its info at the right, the
// capsules, the Cmd-K card, the banners and the confirmation of clearing.
// clipmodel.go works out what it shows; clipservice.go keeps the history.

import (
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/clipboard"
	"gocast/internal/search"
	"gocast/internal/sysfmt"
	"gocast/locales"
)

// The clipboard view's measures (design.md 2.8), in DIPs.
const (
	clipWidth      = 760
	clipListWidth  = 300
	clipPaneWidth  = clipWidth - clipListWidth - 1 // 459, past the 1 DIP divider
	clipTitleMax   = 226                           // a row's title
	clipPanePad    = 20                            // the right pane's sides
	clipBottom     = 52                            // under the list and the info, for the capsules
	clipInfoRow    = 28
	clipNoticeMax  = clipListWidth - 2*capsuleInset // 284
	clipActionsMax = clipPaneWidth - 2*capsuleInset // 443
	clipAppNameMax = 160                            // the app's name in "Paste to …"
	clipFilterW    = 200                            // the type filter's card
	clipConfirmW   = 340
	readyFor       = 3 * time.Second // "Ready to paste" shows
	imageSpinAfter = 150 * time.Millisecond
)

// clipSearchWords find the clipboard history's row in the search panel,
// besides its name (copy.md 6.1).
var clipSearchWords = []string{"Clipboard History", "剪贴板历史", "剪贴板", "粘贴板", "剪切板", "历史", "clipboard", "paste", "history"}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// clipView is the clipboard history's view. Its state is read and changed
// on the main thread.
type clipView struct {
	l    *launcher
	open bool
	// fromSearch: the view came from the search panel, which Escape goes
	// back to; else from its shortcut, and Escape hides the panel.
	fromSearch bool

	query     string
	filter    clipboard.Filter
	entries   []clipboard.Entry
	rows      []clipRow
	total     int // the items in the history
	chosen    int // the row chosen, -1 for none
	chosenID  string
	list      ui.ListState
	input     ui.Handle
	composing bool
	scroll    bool

	// target is where to paste: the app frontmost as the view opened,
	// Gocast aside, or the floating terminal when it was key.
	target  pasteTarget
	trusted bool // Gocast may press ⌘V, as of the view opening
	ready   bool // "Ready to paste" shows
	readyN  int

	filterOpen   bool
	filterChosen int

	menuOpen      bool
	menuComposing bool
	menuQuery     string
	menuChosen    int
	menuInput     ui.Handle
	menuItems     []clipAction
	menuShown     []int

	confirmClear bool

	notice       string
	noticeDanger bool
	noticeGen    int
	announce     string

	thumbs     map[string]*ui.Bitmap // by entry ID; nil where it can't be read
	fileThumbs map[string]*fileThumb // of image files, by path
	fileSizes  map[string][2]int     // of image files, by path, from their headers; 0×0 unreadable
	icons      *iconCache            // by path and size
	image      clipImage
	pane       ui.Rect // the preview's content box, as last laid out
}

// clipImage is the image the preview shows, read on a goroutine.
type clipImage struct {
	id      string
	bitmap  *ui.Bitmap
	started time.Time
	done    bool
}

// fileThumb is the thumbnail of an image file and its size in pixels,
// read on a goroutine; bitmap stays nil if the file can't be read.
type fileThumb struct {
	bitmap *ui.Bitmap
	w, h   int
	done   bool
}

// The system's, which tests replace (a test has no main loop): the
// language Gocast shows, the largest scale of the displays, and the icons
// of a file and of a type of file.
var (
	sysLocale   = func() string { return mygo.App.Locale() }
	sysMaxScale = func() float64 {
		scale := 1.0
		for _, d := range mygo.Screen.Displays() {
			scale = max(scale, d.ScaleFactor)
		}
		return scale
	}
	sysFileIcon = func(path string, size int) ([]byte, error) { return mygo.Shell.FileIcon(path, size) }
	sysTypeIcon = func(ext string, size int) ([]byte, error) { return mygo.Shell.TypeIcon(ext, size) }
)

func newClipView(l *launcher) *clipView {
	return &clipView{l: l, chosen: -1, thumbs: map[string]*ui.Bitmap{}, fileThumbs: map[string]*fileThumb{}, fileSizes: map[string][2]int{}, icons: newIconCache()}
}

func (v *clipView) svc() *clipService { return v.l.g.clip }

// --- Entering and leaving (design.md 2.8.1) ---

// openClip turns the panel into the clipboard view, fresh: fromSearch,
// from the search panel, which Escape goes back to; else shown at once.
func (l *launcher) openClip(fromSearch bool) {
	l.enterClip(pasteTarget{app: frontmostOther(), floating: l.g.term.focused()}, fromSearch)
	if !l.win.IsVisible() {
		l.iconsShown()
		d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
		wa := d.WorkArea
		l.win.SetPosition(wa.X+(wa.Width-windowWidth)/2, wa.Y+wa.Height/5-marginTop)
		l.win.Show()
	}
	l.clip.input.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	l.win.Invalidate()
}

// enterClip is openClip's state: all of it changes before the window
// shows, which then draws the clipboard view as its first frame.
func (l *launcher) enterClip(target pasteTarget, fromSearch bool) {
	v := l.clip
	v.target = target
	v.fromSearch = fromSearch
	v.open = true
	v.query, v.filter = "", clipboard.FilterAll
	v.filterOpen, v.menuOpen, v.confirmClear = false, false, false
	v.notice = ""
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	v.list = ui.ListState{}
	v.chosen, v.chosenID = -1, ""
	v.image = clipImage{}
	v.checkTrust()
	v.refresh()
	v.choose(freshChoice(v.rows, v.entries))
	l.menuOpen = false
	l.gen++ // at its size at once, without animating to it
	l.shown = true
}

// toggleClip is the clipboard shortcut: it hides the view, else turns the
// panel into it.
func (l *launcher) toggleClip() {
	switch {
	case l.win.IsVisible() && l.clip.open:
		l.hide()
	case l.win.IsVisible():
		l.openClip(true)
	default:
		l.openClip(false)
	}
}

// leaveClip goes back to the search panel, empty: its suggestions, the
// first chosen, or its bar alone (design.md 2.8.1).
func (l *launcher) leaveClip() {
	l.clip.closed()
	l.query, l.filtered, l.rows, l.moved, l.expanded = "", noQuery, nil, false, false
	l.notice = ""
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	l.list = ui.ListState{}
	l.filter() // the suggestions, the first chosen (design.md 2.8.1)
	l.gen++
	l.input.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	l.win.Invalidate()
}

// closed forgets the view as it closes.
func (v *clipView) closed() {
	v.open = false
	v.menuOpen, v.filterOpen, v.confirmClear = false, false, false
	v.image = clipImage{}
	v.entries, v.rows = nil, nil
}

// checkTrust asks the system whether Gocast may press ⌘V, as the view
// opens: allowed since the banner asked, it says so for a while.
func (v *clipView) checkTrust() {
	s := v.svc()
	v.trusted = s.trusted()
	if s.asked && v.trusted {
		s.asked = false
		v.ready = true
		v.announce = locales.ClipAXReady()
		v.readyN++
		n := v.readyN
		time.AfterFunc(readyFor, func() {
			v.l.win.Update(func() {
				if v.readyN == n {
					v.ready = false
				}
			})
		})
	}
}

// historyChanged shows the history as it is now, the choice on its item.
func (v *clipView) historyChanged() {
	if !v.open {
		return
	}
	was := v.chosen
	v.refresh()
	if v.chosen < 0 && len(v.rows) > 0 && was >= 0 {
		v.choose(moveChoice(v.rows, min(was, len(v.rows)-1), 0))
	}
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

// refresh lists the items the query and the filter leave, the choice on
// the item it was on, else on the first.
func (v *clipView) refresh() {
	st := v.svc().store
	if st == nil {
		v.entries, v.rows, v.total = nil, nil, 0
		v.chosen = -1
		return
	}
	v.entries = st.Search(v.query, v.filter)
	v.total = st.Len()
	v.rows = clipRows(v.entries, time.Now())
	r := rowOfID(v.rows, v.entries, v.chosenID)
	if r < 0 {
		r = firstItem(v.rows)
	}
	v.choose(r)
}

// choose chooses row r (-1 for none), and shows it in the next frame.
func (v *clipView) choose(r int) {
	if r >= 0 && r < len(v.rows) && v.rows[r].title {
		r = moveChoice(v.rows, r, 1)
	}
	if r < 0 || r >= len(v.rows) || v.rows[r].title {
		r = -1
	}
	v.chosen, v.chosenID = r, ""
	if r >= 0 {
		v.chosenID = v.entries[v.rows[r].entry].ID
	}
	v.list.Selected = &v.chosen
	v.list.Choose(r)
	v.scroll = true
}

// current is the item chosen.
func (v *clipView) current() (clipboard.Entry, bool) {
	if v.chosen < 0 || v.chosen >= len(v.rows) || v.rows[v.chosen].title {
		return clipboard.Entry{}, false
	}
	return v.entries[v.rows[v.chosen].entry], true
}

func (v *clipView) state() clipState {
	s := v.svc()
	unreadable := s.store != nil && s.store.Unreadable()
	return clipStateOf(s.loaded, unreadable, s.recording(), v.total, v.query, v.filter, len(v.entries))
}

// canPaste reports whether Return pastes: on in Settings, and allowed.
func (v *clipView) canPaste() bool {
	return v.l.g.settings.PasteOnReturn() && v.target.allowed(v.trusted)
}

// --- Drawing ---

func (v *clipView) view(k tokens) {
	c := ui.Current()
	v.shortcuts()
	state := v.state()
	s := v.svc()
	banner := clipBanner(state, s.recording(), s.asked, v.l.g.settings.PasteOnReturn(), v.target.allowed(v.trusted), v.ready)

	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(v.l.gen)
	panel := ui.Column().Style(style.Position(style.Absolute), style.Left(marginX), style.Top(marginTop), style.Width(clipWidth), style.Height(expandedHeight), style.Overflow(style.Clip)).Material(glassOf(k, searchTint))
	panelShadow(panelOutline(panel, k), k)
	panel.Children(func() {
		v.searchBar(k)
		ui.Column().Style(style.Height(listHeight), style.NoShrink(true)).Children(func() {
			v.banner(k, banner)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state == clipShowList {
				ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Width(clipListWidth), style.NoShrink(true)).Children(func() { v.listPane(k) })
					// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
					ui.Column().Style(style.Width(clipPaneWidth), style.NoShrink(true)).Children(func() { v.previewPane(k) })
				})
			} else {
				v.emptyState(k, state)
			}
		})
		v.footer(k, state)
		if v.filterOpen {
			v.filterCard(k)
		}
		if v.menuOpen {
			v.actionsCard(k)
		}
		if v.confirmClear {
			v.confirmation(k)
		}
	})
	if v.announce != "" {
		c.Announce(v.announce)
		v.announce = ""
	}
}

// shortcuts are the view's keys, whatever has the focus (design.md 2.8.9);
// the card's keys work with it closed.
func (v *clipView) shortcuts() {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		v.l.hide()
	})
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		v.l.hide()
		v.l.g.openSettings(pageClipboard)
	})
	if v.confirmClear {
		return
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		v.toggleMenu()
	})
	ui.Shortcut(ui.Cmd, ui.KeyP, func() {
		v.toggleFilter()
	})
	e, ok := v.current()
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	if c.Shortcut(ui.Cmd, ui.KeyPeriod) && ok {
		v.run(actPin, e)
	}
	if c.Shortcut(ui.Ctrl, ui.KeyX) && ok {
		v.run(actDelete, e)
	}
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyX, func() {
		v.askClear()
	})
	if c.Shortcut(ui.Cmd, ui.KeyO) && ok && e.Kind == clipboard.KindLink {
		v.run(actOpenLink, e)
	}
}

// searchBar is the search panel's bar with the type filter at its right
// (design.md 2.8.2).
func (v *clipView) searchBar(k tokens) {
	ui.Row().Style(style.Height(barHeight), style.NoShrink(true), style.Padding(0, rightLine, 0, 20), style.Gap(12), style.Align(style.Center)).Children(func() {
		gocastMark(k).Style(style.Margin(1, 0, 0, 0))
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep v.query in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		field := ui.TextInputBase(&v.query).
			Placeholder(locales.ClipPlaceholder()).
			OnTextKey(v.textKey).Bind(&v.input).Style(style.Grow(1), style.FontSize(20)).
			Label(locales.ClipPlaceholder())

		v.composing = field.Composing()
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if field.Changed() {
			v.queryChanged()
		}
		f := filterOf(v.filter)
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		b := ui.Row().Style(style.Height(28), style.Radius(14), style.Padding(0, 10, 0, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Background(k.keycap)).Role(ui.RoleButton).Label(locales.ClipTypeLabel(f.label())).
			KeyShortcuts(ui.Cmd, ui.KeyP).HasPopup(ui.PopupMenu).Expanded(v.filterOpen).OnClick(v.toggleFilter)
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(k.selection)
		}
		b.Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(f.label()).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true)).AccessHidden(true)
			sfsymbols.Symbol("chevron.down").Size(10).Weight(sfsymbols.Semibold).Color(k.textOnGlass)
		})
	})
}

// queryChanged lists what the new query finds, the first chosen.
func (v *clipView) queryChanged() {
	v.chosenID = ""
	v.menuOpen = false
	v.refresh()
	v.choose(queryChoice(v.rows, v.entries, v.query))
}

// textKey takes the search field's keys that move the choice and act on
// it, none while the input method composes (design.md 2.7).
func (v *clipView) textKey(key ui.TextKey) bool {
	if v.composing {
		return false
	}
	// As the search panel's: the query as it is now, the bound value put
	// back for the field to write.
	bound := v.query
	if q := key.Text(); q != v.query {
		v.query = q
		v.queryChanged()
		defer func() { v.query = bound }()
	}
	mods := key.Mods
	if v.confirmClear {
		switch {
		case key.Key == ui.KeyEnter && mods == 0:
			v.clear()
		case key.Key == ui.KeyEscape && mods == 0:
			v.confirmClear = false
		}
		return true
	}
	if v.filterOpen {
		switch {
		case key.Key == ui.KeyEscape && mods == 0:
			v.filterOpen = false
		case key.Key == ui.KeyEnter && mods == 0:
			v.setFilter(clipFilters[v.filterChosen].filter)
		case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
			v.filterChosen = min(v.filterChosen+1, len(clipFilters)-1)
		case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
			v.filterChosen = max(v.filterChosen-1, 0)
		default:
			return false
		}
		return true
	}
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		switch {
		case v.query != "":
			key.SetText("")
			bound, v.query = "", ""
			v.queryChanged()
		case v.fromSearch:
			v.l.leaveClip()
		default:
			v.l.hide()
		}
		return true
	case key.Key == ui.KeyEnter && mods == 0:
		v.primary()
		return true
	case key.Key == ui.KeyEnter && mods == ui.Cmd:
		if e, ok := v.current(); ok {
			v.run(actCopy, e)
		}
		return true
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
		v.move(1)
		return true
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
		v.move(-1)
		return true
	}
	return false
}

func (v *clipView) move(step int) {
	if len(v.rows) == 0 {
		return
	}
	v.choose(moveChoice(v.rows, v.chosen, step))
}

// --- The list (design.md 2.8.4) ---

func (v *clipView) listPane(k tokens) {
	v.list.Selected = &v.chosen
	// The keys move it from the field, which keeps the focus: the chosen
	// row stays in Gocast's selection, never MyGo's gray.
	v.list.KeepAccent = true
	v.list.Key = func(i int) any {
		if r := v.rows[i]; r.title {
			return r.section
		}
		return v.entries[v.rows[i].entry].ID
	}
	v.list.Label = func(i int) string {
		if r := v.rows[i]; r.title {
			return locales.ClipHeading(sectionTitle(r.section))
		}
		return v.rowLabel(v.entries[v.rows[i].entry])
	}
	var list ui.Element
	ui.Themed(listTheme(k)).Style(style.Background(style.Transparent), style.Grow(1)).Children(func() {
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		list = ui.List(&v.list, len(v.rows), func(i int) { v.row(k, i) }).Style(style.Grow(1), style.Padding(0, listInset, clipBottom, listInset)).Label(locales.ClipboardHistory())
	})
	if v.scroll && v.chosen >= 0 && v.chosen < len(v.rows) {
		v.scroll = false
		first, last := v.list.Visible()
		v.list.ScrollIntoView(revealRow(v.rows, v.chosen, first, last))
	}
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if list.Changed() {
		v.choose(v.chosen) // off a section's title
		v.scroll = false
		v.input.Focus()
	}
	list.OnSubmit(func() {
		v.primary() // a double click
	})
}

// rowLabel is what assistive technology reads of an item's row.
func (v *clipView) rowLabel(e clipboard.Entry) string {
	return clipLabel(e, sysfmt.Date(e.Time, time.Now(), sysLocale()), v.imageDims)
}

func (v *clipView) row(k tokens, i int) {
	r := v.rows[i]
	if r.title {
		listSection(k, sectionTitle(r.section), locales.ClipHeading(sectionTitle(r.section)))
		return
	}
	e := v.entries[r.entry]
	listRow(k, false, func() {
		v.rowIcon(k, e)
		t := listTitle(k, clipTitle(e)).Style(style.MaxWidth(clipTitleMax))
		if e.Kind == clipboard.KindLink {
			t.TruncateMiddle()
		}
	}).Label(v.rowLabel(e))
}

// rowIcon is an item's icon: its kind's symbol, an image's thumbnail, or
// a file's icon.
func (v *clipView) rowIcon(k tokens, e clipboard.Entry) {
	switch e.Kind {
	case clipboard.KindImage:
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if b := v.thumb(e); b != nil {
			w, h := fitSize(float32(e.Width), float32(e.Height), iconCell, iconCell)
			listIcon(func() {
				// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(b).Fit(ui.Contain).Style(style.Width(w), style.Height(h), style.Radius(4), style.BorderWidth(1), style.BorderColor(k.hairline)).AccessHidden(true)
			})
			return
		}
	case clipboard.KindFiles:
		path, there := imageFileOf(e)
		t := v.fileThumbs[path]
		if there {
			t = v.fileThumb(path)
		} else if len(e.Files) == 1 {
			// Moved or deleted since it was read: its thumbnail, faded
			// (design.md 2.8.4); the file's icon if it was never read.
			t = v.fileThumbs[e.Files[0]]
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t != nil && t.bitmap != nil {
			w, h := fitSize(float32(t.w), float32(t.h), iconCell, iconCell)
			opacity := float32(1)
			if !there {
				opacity = 0.4
			}
			listIcon(func() {
				// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(t.bitmap).Fit(ui.Contain).Style(style.Width(w), style.Height(h), style.Radius(4), style.BorderWidth(1), style.BorderColor(k.hairline), style.Opacity(opacity)).AccessHidden(true)
			})
			return
		}
		if len(e.Files) > 0 {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if b := v.fileIcon(e.Files[0], iconCell); b != nil {
				// An image file gone before it was read: its icon, faded
				// (design.md 2.8.4).
				opacity := float32(1)
				if !there && len(e.Files) == 1 && clipboard.IsImageFile(e.Files[0]) {
					opacity = 0.4
				}
				listIcon(func() {
					ui.Image(b).Style(style.Width(iconCell), style.Height(iconCell), style.Opacity(opacity)).AccessHidden(true)
				})
				return
			}
		}
	}
	listSymbol(k, clipSymbol(e.Kind))
}

// fitSize is w by h scaled to fit in maxW by maxH, keeping its shape.
func fitSize(w, h, maxW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	s := min(maxW/w, maxH/h)
	return w * s, h * s
}

// thumb is an image's thumbnail, read once.
func (v *clipView) thumb(e clipboard.Entry) *ui.Bitmap {
	if b, ok := v.thumbs[e.ID]; ok {
		return b
	}
	var b *ui.Bitmap
	if len(e.Thumbnail) > 0 {
		b, _ = ui.DecodeBitmap(e.Thumbnail)
	}
	v.thumbs[e.ID] = b
	return b
}

// imageFileOf is the image file of an item of one file that is an image
// still there, such as a screenshot a screenshot tool copied as a file,
// which shows as an image.
func imageFileOf(e clipboard.Entry) (string, bool) {
	if e.Kind != clipboard.KindFiles || len(e.Files) != 1 || !clipboard.IsImageFile(e.Files[0]) || !fileExists(e.Files[0]) {
		return "", false
	}
	return e.Files[0], true
}

// imageDims is how large an item's image file is, once its thumbnail is
// read; not while the file is gone.
func (v *clipView) imageDims(e clipboard.Entry) (w, h int, ok bool) {
	path, ok := imageFileOf(e)
	if !ok {
		return 0, 0, false
	}
	return v.fileSize(path)
}

// fileSize is how large the image file at path is, read once from its
// header, so the preview has its final size from its first frame
// (design.md 2.8.5).
func (v *clipView) fileSize(path string) (w, h int, ok bool) {
	d, ok := v.fileSizes[path]
	if !ok {
		d[0], d[1], _ = clipboard.ImageFileSize(path)
		v.fileSizes[path] = d
	}
	return d[0], d[1], d[0] > 0 && d[1] > 0
}

// fileThumb is the thumbnail of the image file at path, read once on a
// goroutine; not done meanwhile.
func (v *clipView) fileThumb(path string) *fileThumb {
	if t, ok := v.fileThumbs[path]; ok {
		return t
	}
	t := &fileThumb{}
	v.fileThumbs[path] = t
	var b *ui.Bitmap
	var w, h int
	v.background(func() {
		thumb, tw, th, err := clipboard.ImageFileThumbnail(path)
		if err == nil {
			b, _ = ui.DecodeBitmap(thumb)
			w, h = tw, th
		}
	}, func() { t.bitmap, t.w, t.h, t.done = b, w, h, true })
	return t
}

// background runs work on a goroutine, then done on the window's thread
// and draws again; in a test, which has no window, both at once.
func (v *clipView) background(work, done func()) {
	if v.l.win == nil {
		work()
		done()
		return
	}
	go func() {
		work()
		v.l.win.Update(func() {
			done()
			// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
			v.l.win.Invalidate()
		})
	}()
}

// fileIcon is the icon of the file or app at path, size DIPs, drawn for
// the sharpest display, and kept (see iconCache).
func (v *clipView) fileIcon(path string, size int) *ui.Bitmap {
	return v.icons.get(fileIconKey(path, size), path, func() *ui.Bitmap { return decodeIcon(path, size) })
}

// fileIconKey is where fileIcon keeps the icon of path at size.
func fileIconKey(path string, size int) string { return path + "\x00" + string(rune(size)) }

// genericAppIcon is the system's icon for an application with none of
// its own, size by size (an app not installed: design.md 4.4), or nil.
func (v *clipView) genericAppIcon(size int) *ui.Bitmap {
	return v.icons.get(genericAppIconKey(size), "", func() *ui.Bitmap {
		data, err := sysTypeIcon("app", int(float64(size)*sysMaxScale()))
		if err != nil {
			return nil
		}
		return iconBitmap(data)
	})
}

// genericAppIconKey is where genericAppIcon keeps its icon of size among
// the icons: no path starts with a NUL.
func genericAppIconKey(size int) string { return "\x00app\x00" + string(rune(size)) }

// appPath is where the app with the bundle ID is: among the apps the
// search panel found, else running.
func (v *clipView) appPath(bundleID string) string {
	return appPathOf(v.l, bundleID)
}

func appPathOf(l *launcher, bundleID string) string {
	if bundleID == "" {
		return ""
	}
	for _, a := range l.apps {
		if a.ID == bundleID {
			return a.Path
		}
	}
	return sysAppPath(bundleID)
}

// --- The preview and its info (design.md 2.8.5) ---

func (v *clipView) previewPane(k tokens) {
	c := ui.Current()
	e, ok := v.current()
	if !ok {
		return
	}
	infos := clipInfos(e, time.Now(), sysLocale(), filesSize, v.imageDims)
	outer := ui.Column().Style(style.Grow(1), style.Padding(0, clipPanePad, clipBottom, clipPanePad))
	// The preview's box, worked out from the pane rather than read from
	// the box: a new item's box is new, and the info under it has as many
	// lines as the item has, so the image has its size from its first
	// frame and never shrinks into it (design.md 2.8.5).
	infoH := float32(len(infos)*clipInfoRow + 1)
	if b := outer.Bounds(); b.W > 0 {
		v.pane = ui.Rect{X: b.X + clipPanePad, Y: b.Y, W: b.W - 2*clipPanePad, H: b.H - clipBottom - infoH}
	} else {
		// Not laid out yet: the pane under no banner.
		v.pane = ui.Rect{W: clipPaneWidth - 2*clipPanePad, H: listHeight - clipBottom - infoH}
	}
	outer.Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key(e.ID) // a new item's preview starts at its top
		box := ui.Column().Style(style.Grow(1), style.Shrink(1), style.Padding(16, 0)).Role(ui.RoleGroup).Label(locales.ClipPreview())
		box.Children(func() { v.preview(k, e) })
		// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, in := range infos {
			if i > 0 {
				// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
			}
			h := float32(clipInfoRow)
			if i > 0 {
				h--
			}
			ui.Row().Style(style.Height(h), style.NoShrink(true), style.Gap(16), style.Align(style.Center)).Label(locales.ClipInfoLabel(in.label, in.value)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(in.label).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
				ui.Row().Style(style.Grow(1), style.Shrink(1), style.Gap(6), style.Justify(style.End), style.Align(style.Center)).AccessHidden(true).Children(func() {
					if in.source && e.App.Name != "" {
						if path := v.appPath(e.App.BundleID); path != "" {
							if b := v.fileIcon(path, 14); b != nil {
								ui.Image(b).Style(style.Width(14), style.Height(14), style.NoShrink(true))
							}
						}
					}
					// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					t := ui.Text(in.value).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
					if e.Kind == clipboard.KindFiles && in.label == locales.ClipInfoLocation() {
						t.TruncateMiddle()
					}
				})
			})
		}
	})
}

func (v *clipView) preview(k tokens, e clipboard.Entry) {
	switch e.Kind {
	case clipboard.KindLink:
		ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Gap(12)).Children(func() {
			sfsymbols.Symbol("link").Size(24).Color(k.textOnGlass)
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(strings.TrimSpace(e.Text)).Style(style.FontSize(13), style.TextColor(k.text), style.TextAlign(style.Center), style.MaxLines(5)).Selectable()
		})
	case clipboard.KindImage:
		v.imagePreview(k, e)
	case clipboard.KindFiles:
		if path, ok := imageFileOf(e); ok {
			v.imageFilePreview(k, e, path)
			return
		}
		v.filesPreview(k, e)
	default:
		text, cut := previewText(e.Text)
		ui.ScrollView().Style(style.Grow(1), style.Shrink(1)).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(text).Style(style.Font("monospace"), style.FontSize(12), style.FixedLineHeight(18), style.TextColor(k.text)).PreserveSpaces().Selectable()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cut {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("…").Style(style.Font("monospace"), style.FontSize(12), style.FixedLineHeight(18), style.TextColor(k.textOnGlass))
			}
		})
	}
}

// imagePreview shows the image whole, scaled down to fit and never up,
// read on a goroutine; its thumbnail meanwhile, and a spinner once it
// takes long.
func (v *clipView) imagePreview(k tokens, e clipboard.Entry) {
	if v.image.id != e.ID {
		v.loadImage(e.ID, v.storedImage(e.ID))
	}
	v.showImage(k, e.Width, e.Height, v.thumb(e), clipTitle(e))
}

// imageFilePreview is imagePreview of an image file (imageFileOf).
func (v *clipView) imageFilePreview(k tokens, e clipboard.Entry, path string) {
	if v.image.id != e.ID {
		v.loadImage(e.ID, imageFile(path))
	}
	t := v.fileThumb(path)
	w, h, ok := v.fileSize(path)
	if !ok {
		w, h = t.w, t.h
		if b := v.image.bitmap; b != nil {
			w, h = b.Size()
		}
	}
	if w <= 0 || h <= 0 { // not read yet: a spinner where it will be
		w, h = 64, 64
	}
	v.showImage(k, w, h, t.bitmap, clipTitle(e))
}

// showImage shows the image the preview read, or thumb till then, of
// pxW×pxH pixels, scaled down to fit and never up; a spinner once it
// takes long.
func (v *clipView) showImage(k tokens, pxW, pxH int, thumb *ui.Bitmap, label string) {
	c := ui.Current()
	b := v.image.bitmap
	if b == nil {
		b = thumb
	}
	scale := float32(sysMaxScale())
	boxW, boxH := v.pane.W, v.pane.H-32
	w0, h0 := float32(pxW)/scale, float32(pxH)/scale
	w, h := fitSize(w0, h0, min(boxW, w0), min(boxH, h0))
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if b != nil {
				// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(b).Fit(ui.Contain).Style(style.Width(w), style.Height(h), style.Radius(6), style.BorderWidth(1), style.BorderColor(k.hairline)).Label(label)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !v.image.done && time.Since(v.image.started) >= imageSpinAfter {
				// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(w), style.Height(h), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
				})
			} else if !v.image.done {
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(imageSpinAfter)
			}
		})
	})
}

// loadImage reads the preview's image of the item id on a goroutine,
// with read; none without.
func (v *clipView) loadImage(id string, read func() *ui.Bitmap) {
	v.image = clipImage{id: id, started: time.Now()}
	if read == nil {
		v.image.done = true
		return
	}
	var b *ui.Bitmap
	v.background(func() { b = read() }, func() {
		if v.image.id == id {
			v.image.bitmap, v.image.done = b, true
		}
	})
}

// storedImage reads the image of the item id from the history; nil
// without one.
func (v *clipView) storedImage(id string) func() *ui.Bitmap {
	st := v.svc().store
	if st == nil {
		return nil
	}
	return func() *ui.Bitmap {
		content, err := st.Content(id)
		if err != nil || len(content.PNG) == 0 {
			return nil
		}
		b, err := ui.DecodeBitmap(content.PNG)
		if err != nil {
			log.Printf("clipboard: image: %v", err)
		}
		return b
	}
}

// imageFile reads the image file at path: ui decodes what it can, upright
// as a photo's EXIF says, and the rest (TIFF) is decoded here.
func imageFile(path string) func() *ui.Bitmap {
	return func() *ui.Bitmap {
		data, err := clipboard.ReadImageFile(path)
		if err != nil {
			return nil
		}
		if b, err := ui.DecodeBitmap(data); err == nil {
			return b
		}
		img, err := clipboard.DecodeImage(data)
		if err != nil {
			log.Printf("clipboard: image file: %v", err)
			return nil
		}
		return ui.NewBitmap(img)
	}
}

func (v *clipView) filesPreview(k tokens, e clipboard.Entry) {
	c := ui.Current()
	if len(e.Files) == 1 {
		path := e.Files[0]
		gone := !fileExists(path)
		ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if b := v.fileIcon(path, 64); b != nil {
				img := ui.Image(b).Style(style.Width(64), style.Height(64)).AccessHidden(true)
				if gone {
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					img.Style(ui.LiveOpacity(0.4))
				}
			}
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(clipTitle(e)).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.TextAlign(style.Center), style.MaxLines(2), style.Margin(12, 0, 0, 0)).Selectable()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gone {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Margin(8, 0, 0, 0)).Children(func() {
					sfsymbols.Symbol("exclamationmark.triangle.fill").Size(12).Color(k.warning)
					// TODO(mygo 1.0): .TextColor(k.warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.ClipFileMissing()).Style(style.FontSize(12), style.TextColor(k.warning))
				})
			}
		})
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.Shrink(1)).Children(func() {
		for _, path := range e.Files {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(path)
			gone := !fileExists(path)
			ui.Row().Style(style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if b := v.fileIcon(path, 16); b != nil {
					ui.Image(b).Style(style.Width(16), style.Height(16), style.NoShrink(true)).AccessHidden(true)
				} else { // a file gone has no icon: keep the names in line
					sfsymbols.Symbol("doc").Size(16).Color(k.textOnGlass).Shrink(0)
				}
				// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				t := ui.Text(baseName(path)).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				if gone {
					// TODO(mygo 1.0): .Strikethrough is an attribute now: put s.Strikethrough(true) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
					t.TextColor(k.textOnGlass).Strikethrough().Label(baseName(path) + listSep() + locales.ClipFileMissing())
				}
			})
		}
	})
}

func baseName(path string) string {
	path = strings.TrimRight(path, "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

// --- States (design.md 2.8.8) and banners (2.8.7) ---

func (v *clipView) emptyState(k tokens, state clipState) {
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 24, 44, 24)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state == clipLoading {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			return
		}
		symbol, color := "doc.on.clipboard", k.textOnGlass
		title, body := locales.ClipEmptyTitle(), locales.ClipEmptyBody()
		switch state {
		case clipOffNone:
			symbol, title, body = "pause.circle", locales.ClipOffTitle(), locales.ClipOffBody()
		case clipUnreadable:
			symbol, color = "exclamationmark.triangle", k.warning
			title, body = locales.ClipUnreadableTitle(), locales.ClipUnreadableBody()
		case clipNoResults:
			symbol, title, body = "magnifyingglass", "", locales.ClipNoResultsHint()
		case clipNoneOfKind:
			f := filterOf(v.filter)
			symbol, title, body = f.symbol, f.none(), ""
		}
		sfsymbols.Symbol(symbol).Size(28).Color(color).Margin(0, 0, 12, 0)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state == clipNoResults {
			// Only the query cut, as the search panel's (design.md 2.6).
			q := strings.TrimSpace(v.query)
			before, after := around(locales.SearchNoResults(queryMark), queryMark)
			ui.Row().Style(style.MaxWidth(clipWidth - 96)).Label(locales.SearchNoResults(q)).Children(func() {
				for i, part := range []string{before, q, after} {
					if part == "" {
						continue
					}
					// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					t := ui.Text(part).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
					if i == 1 {
						// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
						t.Shrink(1)
					}
				}
			})
		} else {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.TextAlign(style.Center))
		}
		if body != "" {
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(body).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.TextAlign(style.Center), style.MaxWidth(520), style.Margin(8, 0, 0, 0))
		}
		if state == clipOffNone {
			clipButton(k, locales.ClipTurnOn(), true, func() { v.svc().setRecording(true) }).Style(style.Margin(16, 0, 0, 0))
		}
	})
}

// clipButton is a button of the banners and the confirmation (design.md
// 2.8.7): 28 high, the accent's for the main one, else keycap gray.
func clipButton(k tokens, label string, primary bool, act func()) ui.Element {
	// No border: the theme's button has one, inside its 28, around a
	// fill 26 high (design.md 2.8.7: the fill is the button).
	b := ui.Button(label).Style(style.Height(28), style.Radius(6), style.Padding(0, 12), style.FontSize(13), style.BorderWidth(0), style.BorderColor(style.Transparent)).OnClick(act)
	if primary {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.Accent).TextColor(style.Hex("#FFFFFF"))
	} else {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(k.keycap).TextColor(k.text)
	}
	return b
}

func (v *clipView) banner(k tokens, which int) {
	c := ui.Current()
	if which == bannerNone {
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
	c.Key("banner")
	// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	block := ui.Row().Style(style.Margin(8, 8, 8, 8), style.Radius(12), style.Background(k.keycap), style.Padding(12, 14), style.Gap(10), style.NoShrink(true)).Transition(tr)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if which == bannerReady {
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		block.Height(44).Padding(0, 14).AlignItems(style.Center).Role(ui.RoleStatus).Children(func() {
			sfsymbols.Symbol("checkmark.circle.fill").Size(16).Color(k.success)
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ClipAXReady()).Style(style.FontSize(13), style.TextColor(k.text))
		})
		return
	}
	symbol, title, body := "hand.raised.fill", locales.ClipAXTitle(), locales.ClipAXBody()
	if which == bannerOff {
		symbol, title, body = "pause.circle.fill", locales.ClipOffTitle(), locales.ClipOffBody()
	}
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	block.AlignItems(style.Center).Role(ui.RoleGroup).Label(title).Children(func() {
		ui.Box().Style(style.AlignSelf(style.Start)).Children(func() {
			sfsymbols.Symbol(symbol).Size(16).Color(k.textOnGlass)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2), style.Margin(0, 6, 0, 0)).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(body).Style(style.FontSize(12), style.TextColor(k.textOnGlass))
		})
		ui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
			if which == bannerOff {
				clipButton(k, locales.ClipTurnOn(), true, func() { v.svc().setRecording(true) })
				return
			}
			clipButton(k, locales.ClipJustCopy(), false, func() { v.svc().setPasteOnReturn(false) })
			clipButton(k, locales.ClipOpenSettings(), true, v.svc().openAccessibility)
		})
	})
}

// --- The capsules (design.md 2.8.6) ---

func (v *clipView) footer(k tokens, state clipState) {
	_, ok := v.current()
	ok = ok && state == clipShowList
	var segs []segment
	if ok {
		segs = append(segs, segment{label: v.primaryLabel(), color: k.text, key: ui.KeyEnter, caps: []string{"↩"}, act: v.primary})
	} else if state == clipOffNone {
		segs = append(segs, segment{label: locales.ClipTurnOn(), color: k.text, key: ui.KeyEnter, caps: []string{"↩"}, act: v.primary})
	}
	segs = append(segs, segment{label: locales.FooterActions(), color: k.textOnGlass, mods: ui.Cmd, key: ui.KeyK,
		caps: []string{"⌘", "K"}, dim: !ok, act: v.toggleMenu})
	if v.notice != "" {
		n := notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.text, text: v.notice}
		if v.noticeDanger {
			n.icon, n.iconColor, n.color = "exclamationmark.triangle.fill", k.danger, k.danger
		}
		noticeCapsule(k, capsuleInset, capsuleInset, clipNoticeMax, n)
	}
	actionsCapsule(k, capsuleInset, capsuleInset, segs...)
}

// primaryLabel names what Return does (copy.md 6.5): pasting into the app,
// its name cut to 160 inside the quotes, or copying.
func (v *clipView) primaryLabel() string {
	c := ui.Current()
	if !v.canPaste() {
		return locales.ClipCopy()
	}
	name := fitText(v.target.app.Name, clipAppNameMax, func(s string) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: s, Style: style.FontSize(13)})
		return w
	})
	return v.target.label(name)
}

// say shows a notice at the bottom left for a few seconds, read out.
func (v *clipView) say(text string, danger bool) {
	v.notice, v.noticeDanger, v.announce = text, danger, text
	v.noticeGen++
	gen := v.noticeGen
	time.AfterFunc(noticeFor, func() {
		v.l.win.Update(func() {
			if v.noticeGen == gen {
				v.notice = ""
			}
		})
	})
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

// --- The type filter (design.md 2.8.2) ---

func (v *clipView) toggleFilter() {
	if v.filterOpen {
		v.filterOpen = false
	} else if !v.confirmClear {
		v.menuOpen = false
		v.filterOpen = true
		for i, f := range clipFilters {
			if f.filter == v.filter {
				v.filterChosen = i
			}
		}
		v.input.Focus()
	}
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) setFilter(f clipboard.Filter) {
	v.filterOpen = false
	v.filter = f
	v.chosenID = ""
	v.refresh()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) filterCard(k tokens) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("filterCard")
	top := float32(barHeight-28)/2 + 28 + 6
	// TODO(mygo 1.0): .Top(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	popupMenu(k, 1, 0).Style(style.Width(clipFilterW), style.Right(capsuleInset), style.Top(top)).
		Role(ui.RoleMenu).Label(locales.ClipTypeLabel(filterOf(v.filter).label())).Children(func() {
		ui.Column().Style(style.Padding(menuPad)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, f := range clipFilters {
				on := f.filter == v.filter
				bg := style.Transparent
				if i == v.filterChosen {
					bg = k.selection
				}
				filter := f.filter
				c.Key(i)
				ui.Row().Style(style.Height(menuRowHeight), style.Padding(0, menuRowPadR, 0, menuRowPad), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(bg)).Role(ui.RoleMenuItemRadio).Checked(on).Label(f.label()).OnClick(func() { v.setFilter(filter) }).
					Children(func() {
						sfsymbols.Symbol(f.symbol).Size(16).Color(k.text)
						// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(f.label()).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Grow(1), style.Shrink(1))
						if on {
							sfsymbols.Symbol("checkmark").Size(12).Color(k.text)
						}
					})
			}
		})
	})
}

// --- The actions card (Cmd-K, design.md 2.8.6) ---

func (v *clipView) toggleMenu() {
	if v.menuOpen {
		v.closeMenu()
		return
	}
	e, ok := v.current()
	if !ok || v.state() != clipShowList || v.confirmClear {
		return
	}
	v.filterOpen = false
	v.menuOpen = true
	v.menuQuery = ""
	v.menuChosen = 0
	v.menuItems = clipActions(e, v.canPaste(), v.target)
	v.filterMenu()
	v.menuInput.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) closeMenu() {
	v.menuOpen = false
	v.input.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) filterMenu() {
	v.menuShown = v.menuShown[:0]
	for i, a := range v.menuItems {
		if search.NewKey(a.label).Rank(v.menuQuery) >= 0 {
			v.menuShown = append(v.menuShown, i)
		}
	}
	v.menuChosen = max(0, min(v.menuChosen, len(v.menuShown)-1))
}

func (v *clipView) runMenu(i int) {
	if i < 0 || i >= len(v.menuShown) {
		return
	}
	a := v.menuItems[v.menuShown[i]]
	v.menuOpen = false
	v.input.Focus()
	if e, ok := v.current(); ok {
		v.run(a.id, e)
	}
}

func (v *clipView) menuKey(key ui.TextKey) bool {
	if v.menuComposing {
		return false
	}
	if q := key.Text(); q != v.menuQuery {
		bound := v.menuQuery
		v.menuQuery = q
		v.filterMenu()
		defer func() { v.menuQuery = bound }()
	}
	mods := key.Mods
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		v.closeMenu()
	case key.Key == ui.KeyEnter && mods == 0:
		v.runMenu(v.menuChosen)
	case key.Key == ui.KeyEnter && mods == ui.Cmd:
		v.closeMenu()
		if e, ok := v.current(); ok {
			v.run(actCopy, e)
		}
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
		v.menuChosen = min(v.menuChosen+1, len(v.menuShown)-1)
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
		v.menuChosen = max(v.menuChosen-1, 0)
	default:
		return false
	}
	return true
}

func (v *clipView) actionsCard(k tokens) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("actionsMenu")
	popupMenu(k, 1, 1).Style(style.Right(capsuleInset), style.Bottom(capsuleInset+capsuleHeight+8)).Children(func() {
		menuField(k, func() {
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep v.menuQuery in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			f := ui.TextInputBase(&v.menuQuery).
				Placeholder(locales.ActionsPlaceholder()).
				OnTextKey(v.menuKey).Bind(&v.menuInput).Style(style.Grow(1), style.FontSize(13)).
				Label(locales.ActionsPlaceholder())

			v.menuComposing = f.Composing()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if f.Changed() {
				v.filterMenu()
			}
		})
		menuItems(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(v.menuShown) == 0 {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.ActionsNoMatch()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Padding(8))
			}
			filtering := strings.TrimSpace(v.menuQuery) != ""
			for i, ai := range v.menuShown {
				a := v.menuItems[ai]
				if a.divided && !filtering && i > 0 {
					menuSeparator(k)
				}
				idx := i
				clipMenuRow(k, a, i == v.menuChosen, func() { v.runMenu(idx) })
			}
		})
	})
}

// clipMenuRow is a row of the actions card: as menuRow, in the danger
// color for deleting and clearing.
func clipMenuRow(k tokens, a clipAction, chosen bool, act func()) {
	c := ui.Current()
	if !a.danger {
		menuRow(k, a.symbol, a.label, "", a.caps, chosen, act)
		return
	}
	bg := style.Transparent
	if chosen {
		bg = k.selection
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(a.label)
	ui.Row().Style(style.Height(menuRowHeight), style.Padding(0, menuRowPadR, 0, menuRowPad), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(bg)).
		Role(ui.RoleMenuItem).Label(a.label).OnClick(act).Children(func() {
		sfsymbols.Symbol(a.symbol).Size(16).Color(k.danger)
		// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.label).Style(style.FontSize(13), style.TextColor(k.danger), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.Margin(0, menuNameGap-8, 0, 0))
		if len(a.caps) > 0 {
			keycaps(k, a.caps, 12)
		}
	})
}

// --- Acting ---

// primary is Return: pasting, or copying (design.md 2.8.6, 2.8.7); with
// recording off and no history, turning it on.
func (v *clipView) primary() {
	state := v.state()
	if state == clipOffNone {
		v.svc().setRecording(true)
		return
	}
	e, ok := v.current()
	if !ok || state != clipShowList {
		return
	}
	s := v.svc()
	switch {
	case v.canPaste():
		v.run(actPaste, e)
	case v.l.g.settings.PasteOnReturn() && !s.asked:
		// The first Return that would paste without the permission: copied,
		// the banner asks for it, the panel stays.
		if v.copyOnly(e) {
			s.asked = true
			v.say(locales.ClipCopiedPressCmdV(), false)
			v.announce = locales.ClipAXTitle()
		}
	default:
		v.run(actCopy, e)
	}
}

// copyOnly puts the item on the pasteboard, keeping the panel: false when
// it can't, which the notice says.
func (v *clipView) copyOnly(e clipboard.Entry) bool {
	if missingFile(e.Files) {
		v.say(locales.ClipFileMissing(), true)
		return false
	}
	if err := v.svc().copy(e.ID); err != nil {
		log.Printf("clipboard: copying: %v", err)
		return false
	}
	return true
}

// run takes an action on the item e.
func (v *clipView) run(id clipActionID, e clipboard.Entry) {
	s := v.svc()
	switch id {
	case actPaste, actPastePlain:
		if !v.canPaste() {
			v.run(actCopy, e)
			return
		}
		if err := s.paste(e.ID, id == actPastePlain, v.target); err != nil {
			if err == errFilesGone {
				v.say(locales.ClipFileMissing(), true)
			} else {
				log.Printf("clipboard: pasting: %v", err)
			}
			return
		}
		v.l.hide()
	case actCopy:
		if v.copyOnly(e) {
			v.l.hide()
		}
	case actOpenLink:
		if err := mygo.Shell.OpenExternal(strings.TrimSpace(e.Text)); err != nil {
			log.Printf("clipboard: opening the link: %v", err)
			return
		}
		v.l.hide()
	case actShowInFinder:
		if len(e.Files) > 0 {
			v.l.hide()
			mygo.Shell.ShowItemInFolder(e.Files[0])
		}
	case actPin:
		if s.store == nil {
			return
		}
		if err := s.store.SetPinned(e.ID, !e.Pinned); err != nil {
			log.Printf("clipboard: pinning: %v", err)
			return
		}
		v.chosenID = e.ID
		v.refresh()
		if e.Pinned {
			v.say(locales.ClipUnpinned(), false)
		} else {
			v.say(locales.ClipPinned(), false)
		}
	case actDelete:
		if s.store == nil {
			return
		}
		next := nextAfterDelete(v.rows, v.entries, v.chosen)
		if err := s.store.Delete(e.ID); err != nil {
			log.Printf("clipboard: deleting: %v", err)
			return
		}
		delete(v.thumbs, e.ID)
		v.chosenID = next
		v.refresh()
		v.say(locales.ClipDeleted(), false)
	case actClear:
		v.askClear()
	}
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

// --- Clearing (design.md 2.8.8) ---

func (v *clipView) askClear() {
	s := v.svc()
	if s.store == nil || s.store.Unreadable() || !s.store.CanClear() {
		return // in the view, unreadable history clears from Settings
	}
	v.menuOpen, v.filterOpen = false, false
	v.confirmClear = true
	v.input.Focus()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) clear() {
	v.confirmClear = false
	v.svc().clear()
	v.chosenID = ""
	v.refresh()
	v.choose(freshChoice(v.rows, v.entries))
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	v.l.win.Invalidate()
}

func (v *clipView) confirmation(k tokens) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("confirmClear")
	// TODO(mygo 1.0): .Background(k.scrim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Background(k.scrim), style.Align(style.Center), style.Justify(style.Center)).
		OnClick(func() {}).Children(func() {
		// TODO(mygo 1.0): .Border(k.capsuleBorder) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(clipConfirmW), style.Padding(20), style.Radius(12), style.BorderWidth(1), style.BorderColor(k.capsuleBorder), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: style.RGBA(0, 0, 0, 0.20)})).Material(glassOf(k, searchTint)).
			Role(ui.RoleAlertDialog).Label(locales.ClipClearTitle()).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ClipClearTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ClipClearBody()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Margin(6, 0, 0, 0))
			ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Margin(16, 0, 0, 0)).Children(func() {
				clipButton(k, locales.Cancel(), false, func() { v.confirmClear = false })
				// TODO(mygo 1.0): .Background(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				clipButton(k, locales.ClipClearConfirm(), false, v.clear).Style(style.Background(k.danger), style.TextColor(style.Hex("#FFFFFF")))
			})
		})
	})
}
