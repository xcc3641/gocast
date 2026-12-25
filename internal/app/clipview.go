package app

// clipview.go draws the clipboard history's view, which the search panel
// turns into (design.md 2.8, copy.md 6): the search bar with the type
// filter, the list at the left, the preview and its info at the right, the
// capsules, the Cmd-K card, the banners and the confirmation of clearing.
// clipmodel.go works out what it shows; clipservice.go keeps the history.

import (
	"log"
	"slices"
	"strconv"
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

// clipView is the clipboard history's view, which shows in the search
// panel's window and follows its state (launcher.model): what changes it
// marks it changed (l.redraw). Its state is read and changed on the main
// thread.
type clipView struct {
	l    *launcher
	open bool
	// fromSearch: the view came from the search panel, which Escape goes
	// back to; else from its shortcut, and Escape hides the panel.
	fromSearch bool

	query    *ui.Signal[string] // the search field's
	queried  string             // the query of the rows
	filter   clipboard.Filter
	entries  []clipboard.Entry
	rows     []clipRow
	total    int // the items in the history
	chosen   int // the row chosen, -1 for none
	chosenID string
	// sel is the key of the row chosen (rowKey), which the list shows
	// chosen and a click sets.
	sel    *ui.Signal[string]
	list   *ui.ListElement[clipRow, string]
	boxes  rowBoxes             // the list's rows, by key
	field  *ui.TextInputElement // the search field, as last made
	input  ui.Element
	scroll bool // show the choice once the list shows

	// target is where to paste: the app frontmost as the view opened,
	// Gocast aside, or the floating terminal when it was key.
	target  pasteTarget
	trusted bool // Gocast may press ⌘V, as of the view opening
	ready   bool // "Ready to paste" shows
	readyN  int

	filterOpen   bool
	filterChosen int

	menuOpen   bool
	menuQuery  *ui.Signal[string]
	menuChosen int
	menuField  *ui.TextInputElement
	menuInput  ui.Element
	menuItems  []clipAction
	menuShown  []int

	confirmClear bool

	notice       string
	noticeDanger bool
	noticeGen    int
	// announce is read out, as announceN counts it said.
	announce  string
	announceN int

	thumbs     map[string]*ui.Bitmap // by entry ID; nil where it can't be read
	fileThumbs map[string]*fileThumb // of image files, by path
	fileSizes  map[string][2]int     // of image files, by path, from their headers; 0×0 unreadable
	icons      *iconCache            // by path and size
	image      clipImage
	pane       ui.Rect // the preview's content box, as last worked out
}

// clipImage is the image the preview shows, read on a goroutine.
type clipImage struct {
	id     string
	bitmap *ui.Bitmap
	done   bool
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
	return &clipView{l: l, chosen: -1, query: ui.NewSignal(""), sel: ui.NewSignal(""), menuQuery: ui.NewSignal(""),
		thumbs: map[string]*ui.Bitmap{}, fileThumbs: map[string]*fileThumb{}, fileSizes: map[string][2]int{}, icons: newIconCache()}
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
		l.unveilLater()
	}
	// The view's field takes the focus as it shows (searchBar).
	l.redraw()
}

// enterClip is openClip's state: all of it changes before the window
// shows, which then draws the clipboard view as its first frame.
func (l *launcher) enterClip(target pasteTarget, fromSearch bool) {
	v := l.clip
	v.target = target
	v.fromSearch = fromSearch
	v.open = true
	v.query.Set("")
	v.filter = clipboard.FilterAll
	v.filterOpen, v.menuOpen, v.confirmClear = false, false, false
	v.notice = ""
	v.chosen, v.chosenID = -1, ""
	v.image = clipImage{}
	v.checkTrust()
	v.refresh()
	v.choose(freshChoice(v.rows, v.entries))
	l.menuOpen = false
	l.shows++ // made anew, at its size at once
	l.shown = true
	l.redraw()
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
	l.query.Set("")
	l.filtered, l.rows, l.moved, l.expanded = noQuery, nil, false, false
	l.notice = ""
	l.filter() // the suggestions, the first chosen (design.md 2.8.1)
	l.shows++
	// The search field takes the focus as the panel shows (searchBar).
	l.redraw()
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
		v.announceN++
		v.readyN++
		n := v.readyN
		if v.l.win == nil { // drawn in a test
			return
		}
		time.AfterFunc(readyFor, func() {
			v.l.win.Update(func() {
				if v.readyN == n {
					v.ready = false
					v.l.redraw()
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
	v.l.redraw()
}

// refresh lists the items the query and the filter leave, the choice on
// the item it was on, else on the first.
func (v *clipView) refresh() {
	defer v.l.redraw()
	st := v.svc().store
	v.queried = v.query.Peek()
	if st == nil {
		v.entries, v.rows, v.total = nil, nil, 0
		v.chosen = -1
		return
	}
	v.entries = st.Search(v.queried, v.filter)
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
	v.pick(r)
	v.scroll = true
	v.showChosen()
}

// pick chooses row r (-1 for none), the next item for a section's title,
// where the list is.
func (v *clipView) pick(r int) {
	if r >= 0 && r < len(v.rows) && v.rows[r].title {
		r = moveChoice(v.rows, r, 1)
	}
	if r < 0 || r >= len(v.rows) || v.rows[r].title {
		r = -1
	}
	v.chosen, v.chosenID = r, ""
	key := ""
	if r >= 0 {
		v.chosenID = v.entries[v.rows[r].entry].ID
		key = v.rowKey(v.rows[r])
	}
	v.sel.Set(key)
	v.l.redraw()
}

// revealed is the row to show for the one chosen: it, or its section's
// title over it.
func (v *clipView) revealed() int {
	first, last := v.list.Visible()
	return revealRow(v.rows, v.chosen, first, last)
}

// showChosen scrolls the list to the row chosen, once it shows it, and to
// its section's title over it at the top.
func (v *clipView) showChosen() {
	if !v.scroll || v.chosen < 0 || v.chosen >= len(v.rows) || v.list == nil || !v.list.Valid() {
		return
	}
	v.scroll = false
	v.list.ScrollTo(v.revealed(), 0)
}

// rowKey is a row's key in the list: its item's ID, or its section's for
// a section's title.
func (v *clipView) rowKey(r clipRow) string {
	if r.title {
		return "\x00" + strconv.Itoa(int(r.section))
	}
	return v.entries[r.entry].ID
}

// rowOf is the index of the row of key, or -1.
func (v *clipView) rowOf(key string) int {
	for i, r := range v.rows {
		if v.rowKey(r) == key {
			return i
		}
	}
	return -1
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
	return clipStateOf(s.loaded, unreadable, s.recording(), v.total, v.queried, v.filter, len(v.entries))
}

// canPaste reports whether Return pastes: on in Settings, and allowed.
func (v *clipView) canPaste() bool {
	return v.l.g.settings.PasteOnReturn() && v.target.allowed(v.trusted)
}

// --- Drawing ---

func (v *clipView) view(k tokens) {
	c := ui.Current()
	v.shortcuts()
	panel := ui.Column().Style(style.Position(style.Absolute), style.Left(marginX), style.Top(marginTop), style.Width(clipWidth), style.Height(expandedHeight), style.Overflow(style.Clip)).Material(glassOf(k, searchTint))
	panelShadow(panelOutline(panel, k), k)
	panel.Children(func() {
		v.searchBar(k)
		ui.Column().Style(style.Height(listHeight), style.NoShrink(true)).Children(func() {
			v.banner(k)
			dyn(&v.l.model, v.state, func(state clipState) {
				if state != clipShowList {
					v.emptyState(k, state)
					return
				}
				ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Width(clipListWidth), style.NoShrink(true)).Children(func() { v.listPane(k) })
					ui.Box().Style(style.Width(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
					ui.Column().Style(style.Width(clipPaneWidth), style.NoShrink(true)).Children(func() { v.previewPane(k) })
				})
			})
		})
		v.footer(k)
		ui.Show(v.l.of(func() bool { return v.filterOpen }), func() { v.filterCard(k) })
		ui.Show(v.l.of(func() bool { return v.menuOpen }), func() { v.actionsCard(k) })
		ui.Show(v.l.of(func() bool { return v.confirmClear }), func() { v.confirmation(k) })
	})
	// What the view says, assistive technology reads.
	ui.Watch(v.l.of(func() int { return v.announceN }), func(int, int) {
		if v.announce != "" {
			c.Announce(v.announce)
			v.announce = ""
		}
	})
}

// shortcuts are the view's keys, whatever has the focus (design.md 2.8.9);
// the card's keys work with it closed.
func (v *clipView) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		v.l.hide()
	})
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		v.l.hide()
		v.l.g.openSettings(pageClipboard)
	})
	// While clearing is asked, none of the others.
	ui.Show(v.l.of(func() bool { return !v.confirmClear }), func() {
		ui.Shortcut(ui.Cmd, ui.KeyK, v.toggleMenu)
		ui.Shortcut(ui.Cmd, ui.KeyP, v.toggleFilter)
		ui.Shortcut(ui.Cmd, ui.KeyPeriod, func() {
			if e, ok := v.current(); ok {
				v.run(actPin, e)
			}
		})
		ui.Shortcut(ui.Ctrl, ui.KeyX, func() {
			if e, ok := v.current(); ok {
				v.run(actDelete, e)
			}
		})
		ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyX, v.askClear)
		ui.Shortcut(ui.Cmd, ui.KeyO, func() {
			if e, ok := v.current(); ok && e.Kind == clipboard.KindLink {
				v.run(actOpenLink, e)
			}
		})
	})
}

// searchBar is the search panel's bar with the type filter at its right
// (design.md 2.8.2).
func (v *clipView) searchBar(k tokens) {
	ui.Row().Style(style.Height(barHeight), style.NoShrink(true), style.Padding(0, rightLine, 0, 20), style.Gap(12), style.Align(style.Center)).Children(func() {
		gocastMark(k).Style(style.Margin(1, 0, 0, 0))
		field := ui.TextInputBase(v.query).
			Placeholder(locales.ClipPlaceholder()).
			OnTextKey(v.textKey).OnChange(v.queryChanged)
		field.Ref(&v.input).Style(style.Grow(1), style.FontSize(20), style.CaretColor(style.Palette.Accent)).
			Label(locales.ClipPlaceholder()).AutoFocus()
		v.field = field
		label := v.l.of(func() string { return filterOf(v.filter).label() })
		ui.Row().Style(style.Height(28), style.Radius(14), style.Padding(0, 10, 0, 12), style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Background(k.keycap),
			style.Pressed(style.Background(k.selection))).
			Role(ui.RoleButton).Label(func() string { return locales.ClipTypeLabel(label()) }).
			KeyShortcuts(ui.Cmd, ui.KeyP).HasPopup(ui.PopupMenu).Expanded(v.l.of(func() bool { return v.filterOpen })).OnClick(v.toggleFilter).
			Children(func() {
				ui.Text(label).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true)).AccessHidden(true)
				sfsymbols.Symbol("chevron.down").Size(10).Weight(sfsymbols.Semibold).Color(k.textOnGlass)
			})
	})
}

// queryChanged lists what the new query finds, the first chosen.
func (v *clipView) queryChanged() {
	v.chosenID = ""
	v.menuOpen = false
	v.refresh()
	v.choose(queryChoice(v.rows, v.entries, v.queried))
}

// textKey takes the search field's keys that move the choice and act on
// it, none while the input method composes (design.md 2.7).
func (v *clipView) textKey(key ui.TextKey) bool {
	if v.field != nil && v.field.Composing() {
		return false
	}
	defer v.l.redraw()
	// Keys typed before this one have reached the query: act on it as it
	// is now (type-ahead, then Return at once).
	if v.query.Peek() != v.queried {
		v.queryChanged()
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
		case v.query.Peek() != "":
			key.SetText("") // and the query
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
	v.pick(moveChoice(v.rows, v.chosen, step))
	if v.chosen < 0 || v.list == nil || !v.list.Valid() ||
		!v.boxes.whole(v.list.Element, v.rowKey(v.rows[v.revealed()])) {
		v.scroll = true
		v.showChosen()
	}
}

// --- The list (design.md 2.8.4) ---

func (v *clipView) listPane(k tokens) {
	ui.Themed(listTheme(k)).Style(style.Background(style.Transparent), style.Grow(1)).Children(func() {
		// The keys move the choice from the field, a click gives it back
		// the focus: the chosen row stays in Gocast's selection, never MyGo's gray.
		v.list = ui.List(v.l.of(func() []clipRow { return v.rows }), v.rowKey, func(r clipRow, lr ui.ListRow) { v.row(k, r, lr) }).
			Select(v.sel).KeepAccent().RowLabel(v.rowLabelOf).
			OnActivate(func(clipRow) { v.primary() }). // a double click
			Style(style.Grow(1), style.Padding(0, listInset, clipBottom, listInset))
		v.list.Label(locales.ClipboardHistory())
		v.list.OnChange(func() {
			// A click chose a row (off a section's title), where it is;
			// the keyboard stays in the field.
			v.pick(v.rowOf(v.sel.Peek()))
			v.input.Focus()
		})
		v.scroll = true
		v.showChosen()
	})
}

// framed shows an image, all of it, in a hairline frame w by h, round by
// radius: the image, of its own make, inside the line.
func framed(k tokens, w, h func() float32, radius float32, image func() *ui.ImageElement) ui.Element {
	inside := func(d func() float32) func() float32 { return func() float32 { return max(0, d()-2) } }
	return ui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true), style.Radius(radius),
		style.BorderWidth(1), style.BorderColor(k.hairline)).Children(func() {
		image().Fit(ui.Contain).Style(style.Width(inside(w)), style.Height(inside(h)), style.NoShrink(true), style.Radius(radius))
	})
}

// rowLabelOf is what assistive technology reads of a row.
func (v *clipView) rowLabelOf(r clipRow) string {
	v.l.tracked()
	if r.title {
		return locales.ClipHeading(sectionTitle(r.section))
	}
	if r.entry >= len(v.entries) { // a row going
		return ""
	}
	return v.rowLabel(v.entries[r.entry])
}

// rowLabel is what assistive technology reads of an item's row.
func (v *clipView) rowLabel(e clipboard.Entry) string {
	return clipLabel(e, sysfmt.Date(e.Time, time.Now(), sysLocale()), v.imageDims)
}

func (v *clipView) row(k tokens, r clipRow, lr ui.ListRow) {
	v.boxes.add(v.rowKey(r), lr.Element())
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
	dyn(&v.l.model, func() clipIcon { return v.iconOf(e) }, func(ic clipIcon) {
		if ic.bitmap == nil {
			listSymbol(k, clipSymbol(e.Kind))
			return
		}
		listIcon(func() {
			if ic.framed {
				w, h := func() float32 { return ic.w }, func() float32 { return ic.h }
				framed(k, w, h, 4, func() *ui.ImageElement { return ui.Image(ic.bitmap) }).AccessHidden(true).Style(style.Opacity(ic.opacity))
				return
			}
			ui.Image(ic.bitmap).Style(style.Width(ic.w), style.Height(ic.h), style.Opacity(ic.opacity)).AccessHidden(true)
		})
	})
}

// clipIcon is what an item's icon shows: a picture, faded or not, framed
// for a thumbnail; its kind's symbol without one.
type clipIcon struct {
	bitmap  *ui.Bitmap
	w, h    float32
	framed  bool
	opacity float32
}

// iconOf is an item's icon: an image's thumbnail, or a file's icon, read
// on a goroutine for an image file.
func (v *clipView) iconOf(e clipboard.Entry) clipIcon {
	switch e.Kind {
	case clipboard.KindImage:
		if b := v.thumb(e); b != nil {
			w, h := fitSize(float32(e.Width), float32(e.Height), iconCell, iconCell)
			return clipIcon{bitmap: b, w: w, h: h, framed: true, opacity: 1}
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
		if t != nil && t.bitmap != nil {
			w, h := fitSize(float32(t.w), float32(t.h), iconCell, iconCell)
			opacity := float32(1)
			if !there {
				opacity = 0.4
			}
			return clipIcon{bitmap: t.bitmap, w: w, h: h, framed: true, opacity: opacity}
		}
		if len(e.Files) > 0 {
			if b := v.fileIcon(e.Files[0], iconCell); b != nil {
				// An image file gone before it was read: its icon, faded
				// (design.md 2.8.4).
				opacity := float32(1)
				if !there && len(e.Files) == 1 && clipboard.IsImageFile(e.Files[0]) {
					opacity = 0.4
				}
				return clipIcon{bitmap: b, w: iconCell, h: iconCell, opacity: opacity}
			}
		}
	}
	return clipIcon{}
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
			v.l.redraw()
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
	outer := ui.Column().Style(style.Grow(1), style.Padding(0, clipPanePad, clipBottom, clipPanePad))
	size := outer.Size()
	// The preview's box, worked out from the pane rather than read from
	// the box: a new item's box is new, and the info under it has as many
	// lines as the item has, so the image has its size from its first
	// frame and never shrinks into it (design.md 2.8.5).
	pane := v.l.of(func() ui.Rect {
		e, ok := v.current()
		if !ok {
			return v.pane
		}
		return v.paneOf(size.Get(), len(v.infos(e)))
	})
	outer.Children(func() {
		// A new item's preview starts at its top.
		dyn(&v.l.model, v.previewKey, func(key previewKey) {
			e, ok := v.current()
			if !ok {
				return
			}
			box := ui.Column().Style(style.Grow(1), style.Shrink(1), style.Padding(16, 0)).Role(ui.RoleGroup).Label(locales.ClipPreview())
			box.Children(func() { v.preview(k, e, pane) })
			ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
			dyn(&v.l.model, func() string {
				e, _ := v.current()
				return infosKey(v.infos(e))
			}, func(string) { v.infoRows(k) })
		})
	})
}

// previewKey tells a preview from another: its item's, and which of its
// files are there.
type previewKey struct {
	id    string
	there string
}

func (v *clipView) previewKey() previewKey {
	e, ok := v.current()
	if !ok {
		return previewKey{}
	}
	key := previewKey{id: e.ID}
	if e.Kind == clipboard.KindFiles {
		b := make([]byte, len(e.Files))
		for i, f := range e.Files {
			b[i] = '0'
			if fileExists(f) {
				b[i] = '1'
			}
		}
		key.there = string(b)
	}
	return key
}

// infos are the lines of info of the item e under its preview.
func (v *clipView) infos(e clipboard.Entry) []clipInfo {
	return clipInfos(e, time.Now(), sysLocale(), filesSize, v.imageDims)
}

// infosKey tells lines of info from others.
func infosKey(infos []clipInfo) string {
	var b strings.Builder
	for _, in := range infos {
		b.WriteString(in.label)
		b.WriteByte(0)
		b.WriteString(in.value)
		b.WriteByte(0)
		if in.source {
			b.WriteByte(1)
		}
	}
	return b.String()
}

// paneOf is the preview's box in the pane of size (zero before it was
// laid out: the pane under no banner), over infos lines of info.
func (v *clipView) paneOf(size ui.Size, infos int) ui.Rect {
	infoH := float32(infos*clipInfoRow + 1)
	if size.Width > 0 {
		v.pane = ui.Rect{X: clipPanePad, W: size.Width - 2*clipPanePad, H: size.Height - clipBottom - infoH}
	} else {
		v.pane = ui.Rect{W: clipPaneWidth - 2*clipPanePad, H: listHeight - clipBottom - infoH}
	}
	return v.pane
}

// infoRows are the lines of info of the item chosen under its preview.
func (v *clipView) infoRows(k tokens) {
	e, ok := v.current()
	if !ok {
		return
	}
	for i, in := range v.infos(e) {
		if i > 0 {
			ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(k.hairline)).AccessHidden(true)
		}
		h := float32(clipInfoRow)
		if i > 0 {
			h--
		}
		ui.Row().Style(style.Height(h), style.NoShrink(true), style.Gap(16), style.Align(style.Center)).Label(locales.ClipInfoLabel(in.label, in.value)).Children(func() {
			ui.Text(in.label).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
			ui.Row().Style(style.Grow(1), style.Shrink(1), style.Gap(6), style.Justify(style.End), style.Align(style.Center)).AccessHidden(true).Children(func() {
				if in.source && e.App.Name != "" {
					if path := v.appPath(e.App.BundleID); path != "" {
						dyn(&v.l.model, func() *ui.Bitmap { return v.fileIcon(path, 14) }, func(b *ui.Bitmap) {
							if b != nil {
								ui.Image(b).Style(style.Width(14), style.Height(14), style.NoShrink(true))
							}
						})
					}
				}
				t := ui.Text(in.value).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				if e.Kind == clipboard.KindFiles && in.label == locales.ClipInfoLocation() {
					t.TruncateMiddle()
				}
			})
		})
	}
}

func (v *clipView) preview(k tokens, e clipboard.Entry, pane func() ui.Rect) {
	switch e.Kind {
	case clipboard.KindLink:
		ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Gap(12)).Children(func() {
			sfsymbols.Symbol("link").Size(24).Color(k.textOnGlass)
			ui.Text(strings.TrimSpace(e.Text)).Style(style.FontSize(13), style.TextColor(k.text), style.TextAlign(style.Center), style.MaxLines(5)).Selectable()
		})
	case clipboard.KindImage:
		v.imagePreview(k, e, pane)
	case clipboard.KindFiles:
		if path, ok := imageFileOf(e); ok {
			v.imageFilePreview(k, e, path, pane)
			return
		}
		v.filesPreview(k, e)
	default:
		text, cut := previewText(e.Text)
		ui.ScrollView().Style(style.Grow(1), style.Shrink(1)).Children(func() {
			ui.Text(text).Style(style.Font("monospace"), style.FontSize(12), style.FixedLineHeight(18), style.TextColor(k.text)).PreserveSpaces().Selectable()
			if cut {
				ui.Text("…").Style(style.Font("monospace"), style.FontSize(12), style.FixedLineHeight(18), style.TextColor(k.textOnGlass))
			}
		})
	}
}

// imagePreview shows the image whole, scaled down to fit and never up,
// read on a goroutine; its thumbnail meanwhile, and a spinner once it
// takes long.
func (v *clipView) imagePreview(k tokens, e clipboard.Entry, pane func() ui.Rect) {
	if v.image.id != e.ID {
		v.loadImage(e.ID, v.storedImage(e.ID))
	}
	thumb := v.thumb(e)
	v.showImage(k, func() (int, int) { return e.Width, e.Height }, func() *ui.Bitmap { return thumb }, clipTitle(e), pane)
}

// imageFilePreview is imagePreview of an image file (imageFileOf).
func (v *clipView) imageFilePreview(k tokens, e clipboard.Entry, path string, pane func() ui.Rect) {
	if v.image.id != e.ID {
		v.loadImage(e.ID, imageFile(path))
	}
	t := v.fileThumb(path)
	px := func() (int, int) {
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
		return w, h
	}
	v.showImage(k, px, func() *ui.Bitmap { return t.bitmap }, clipTitle(e), pane)
}

// showImage shows the image the preview read, or thumb till then, of
// pxW×pxH pixels, scaled down to fit and never up; a spinner once it
// takes long.
func (v *clipView) showImage(k tokens, px func() (int, int), thumb func() *ui.Bitmap, label string, pane func() ui.Rect) {
	c := ui.Current()
	src := v.l.of(func() *ui.Bitmap {
		if b := v.image.bitmap; b != nil {
			return b
		}
		return thumb()
	})
	box := v.l.of(func() [2]float32 {
		pxW, pxH := px()
		scale := float32(sysMaxScale())
		r := pane()
		boxW, boxH := r.W, r.H-32
		w0, h0 := float32(pxW)/scale, float32(pxH)/scale
		w, h := fitSize(w0, h0, min(boxW, w0), min(boxH, h0))
		return [2]float32{w, h}
	})
	w := func() float32 { return box()[0] }
	h := func() float32 { return box()[1] }
	slow := ui.NewSignal(false)
	if !v.image.done {
		c.After(imageSpinAfter, func() { slow.Set(true) })
	}
	spin := v.l.of(func() bool { return !v.image.done })
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(w), style.Height(h), style.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return src() != nil }, func() {
				framed(k, w, h, 6, func() *ui.ImageElement {
					im := ui.Image(func() ui.ImageSource {
						if b := src(); b != nil {
							return b
						}
						return nil
					})
					im.Label(label)
					return im
				})
			})
			ui.Show(func() bool { return slow.Get() && spin() }, func() {
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(w), style.Height(h), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
				})
			})
		})
	})
}

// loadImage reads the preview's image of the item id on a goroutine,
// with read; none without.
func (v *clipView) loadImage(id string, read func() *ui.Bitmap) {
	v.image = clipImage{id: id}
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
	if len(e.Files) == 1 {
		path := e.Files[0]
		gone := !fileExists(path)
		ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			dyn(&v.l.model, func() *ui.Bitmap { return v.fileIcon(path, 64) }, func(b *ui.Bitmap) {
				if b == nil {
					return
				}
				img := ui.Image(b).Style(style.Width(64), style.Height(64))
				if gone {
					img.Style(style.Opacity(0.4))
				}
				img.AccessHidden(true)
			})
			ui.Text(clipTitle(e)).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.TextAlign(style.Center), style.MaxLines(2), style.Margin(12, 0, 0, 0)).Selectable()
			if gone {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Margin(8, 0, 0, 0)).Children(func() {
					sfsymbols.Symbol("exclamationmark.triangle.fill").Size(12).Color(k.warning)
					ui.Text(locales.ClipFileMissing()).Style(style.FontSize(12), style.TextColor(k.warning))
				})
			}
		})
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.Shrink(1)).Children(func() {
		for _, path := range e.Files {
			gone := !fileExists(path)
			ui.Row().Style(style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
				dyn(&v.l.model, func() *ui.Bitmap { return v.fileIcon(path, 16) }, func(b *ui.Bitmap) {
					if b != nil {
						ui.Image(b).Style(style.Width(16), style.Height(16), style.NoShrink(true)).AccessHidden(true)
					} else { // a file gone has no icon: keep the names in line
						sfsymbols.Symbol("doc").Size(16).Color(k.textOnGlass).Style(style.NoShrink(true))
					}
				})
				t := ui.Text(baseName(path)).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				if gone {
					t.Style(style.TextColor(k.textOnGlass), style.Strikethrough(true)).Label(baseName(path) + listSep() + locales.ClipFileMissing())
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
		if state == clipLoading {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			return
		}
		// What it says of the query or the filter, as they change.
		dyn(&v.l.model, func() emptyLook {
			switch state {
			case clipNoResults:
				return emptyLook{query: strings.TrimSpace(v.query.Get())}
			case clipNoneOfKind:
				return emptyLook{filter: v.filter}
			}
			return emptyLook{}
		}, func(look emptyLook) { v.emptyContent(k, state, look) })
	})
}

// emptyLook is what an empty state shows of the state: the query found
// nothing, or nothing is of the filter's kind.
type emptyLook struct {
	query  string
	filter clipboard.Filter
}

func (v *clipView) emptyContent(k tokens, state clipState, look emptyLook) {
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
		f := filterOf(look.filter)
		symbol, title, body = f.symbol, f.none(), ""
	}
	sfsymbols.Symbol(symbol).Size(28).Color(color).Style(style.Margin(0, 0, 12, 0))
	if state == clipNoResults {
		// Only the query cut, as the search panel's (design.md 2.6).
		q := look.query
		before, after := around(locales.SearchNoResults(queryMark), queryMark)
		ui.Row().Style(style.MaxWidth(clipWidth - 96)).Label(locales.SearchNoResults(q)).Children(func() {
			for i, part := range []string{before, q, after} {
				if part == "" {
					continue
				}
				ui.Text(part).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(b2f(i == 1))).AccessHidden(true)
			}
		})
	} else {
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.TextAlign(style.Center))
	}
	if body != "" {
		ui.Text(body).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.TextAlign(style.Center), style.MaxWidth(520), style.Margin(8, 0, 0, 0))
	}
	if state == clipOffNone {
		clipButton(k, locales.ClipTurnOn(), true, func() { v.svc().setRecording(true) }).Style(style.Margin(16, 0, 0, 0))
	}
}

// clipButton is a button of the banners and the confirmation (design.md
// 2.8.7): 28 high, the accent's for the main one, else keycap gray.
func clipButton(k tokens, label string, primary bool, act func()) ui.Element {
	// No border: the theme's button has one, inside its 28, around a
	// fill 26 high (design.md 2.8.7: the fill is the button).
	b := ui.Button(label).Style(style.Height(28), style.Radius(6), style.Padding(0, 12), style.FontSize(13), style.BorderWidth(0), style.BorderColor(style.Transparent)).OnClick(act)
	if primary {
		return b.Style(style.Background(style.Palette.Accent), style.TextColor(style.Hex("#FFFFFF")))
	}
	return b.Style(style.Background(k.keycap), style.TextColor(k.text))
}

func (v *clipView) banner(k tokens) {
	c := ui.Current()
	which := v.l.of(func() int {
		s := v.svc()
		return clipBanner(v.state(), s.recording(), s.asked, v.l.g.settings.PasteOnReturn(), v.target.allowed(v.trusted), v.ready)
	})
	ui.Show(func() bool { return which() != bannerNone }, func() {
		// The banner shown last, which it keeps as it fades out.
		last := bannerNone
		shown := func() int {
			if w := which(); w != bannerNone {
				last = w
			}
			return last
		}
		ready := func() bool { return shown() == bannerReady }
		block := ui.Row().Style(style.Margin(8, 8, 8, 8), style.Radius(12), style.Background(k.keycap), style.Padding(12, 14), style.Gap(10), style.NoShrink(true), style.Align(style.Center),
			style.When(ready, style.Height(44), style.Padding(0, 14)))
		if !ui.Untrack(c.Preferences).ReduceMotion {
			block.Style(style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 150 * time.Millisecond}))
		}
		block.Children(func() {
			ui.DynamicOn(shown, func(which int) {
				if which == bannerReady {
					ui.Row().Style(style.Grow(1), style.Gap(10), style.Align(style.Center)).Role(ui.RoleStatus).Children(func() {
						sfsymbols.Symbol("checkmark.circle.fill").Size(16).Color(k.success)
						ui.Text(locales.ClipAXReady()).Style(style.FontSize(13), style.TextColor(k.text))
					})
					return
				}
				symbol, title, body := "hand.raised.fill", locales.ClipAXTitle(), locales.ClipAXBody()
				if which == bannerOff {
					symbol, title, body = "pause.circle.fill", locales.ClipOffTitle(), locales.ClipOffBody()
				}
				ui.Row().Style(style.Grow(1), style.Gap(10), style.Align(style.Center)).Role(ui.RoleGroup).Label(title).Children(func() {
					ui.Box().Style(style.AlignSelf(style.Start)).Children(func() {
						sfsymbols.Symbol(symbol).Size(16).Color(k.textOnGlass)
					})
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2), style.Margin(0, 6, 0, 0)).Children(func() {
						ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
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
			})
		})
	})
}

// --- The capsules (design.md 2.8.6) ---

func (v *clipView) footer(k tokens) {
	bottom := float32(capsuleInset)
	ui.Show(v.l.of(func() bool { return v.notice != "" }), func() {
		noticeCapsule(k, capsuleInset, bottom, float32(clipNoticeMax), v.l.of(func() notice { return v.footerNotice(k) }))
	})
	dyn(&v.l.model, func() footerLook {
		segs := v.segments(k)
		f := footerLook{actions: segs[len(segs)-1].dim}
		if len(segs) > 1 {
			f.primary = segs[0].label
		}
		return f
	}, func(footerLook) { actionsCapsule(k, capsuleInset, bottom, v.segments(k)...) })
}

// footerNotice is the notice the footer says.
func (v *clipView) footerNotice(k tokens) notice {
	n := notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.text, text: v.notice}
	if v.noticeDanger {
		n.icon, n.iconColor, n.color = "exclamationmark.triangle.fill", k.danger, k.danger
	}
	return n
}

// segments are the actions capsule's: the primary action, and Actions.
func (v *clipView) segments(k tokens) []segment {
	state := v.state()
	_, ok := v.current()
	ok = ok && state == clipShowList
	var segs []segment
	if ok {
		segs = append(segs, segment{label: v.primaryLabel(), color: k.text, key: ui.KeyEnter, caps: []string{"↩"}, act: v.primary})
	} else if state == clipOffNone {
		segs = append(segs, segment{label: locales.ClipTurnOn(), color: k.text, key: ui.KeyEnter, caps: []string{"↩"}, act: v.primary})
	}
	return append(segs, segment{label: locales.FooterActions(), color: k.textOnGlass, mods: ui.Cmd, key: ui.KeyK,
		caps: []string{"⌘", "K"}, dim: !ok, act: v.toggleMenu})
}

// primaryLabel names what Return does (copy.md 6.5): pasting into the app,
// its name cut to 160 inside the quotes, or copying.
func (v *clipView) primaryLabel() string {
	if !v.canPaste() {
		return locales.ClipCopy()
	}
	name := fitText(v.target.app.Name, clipAppNameMax, func(s string) float32 { return textWidth(s, 13) })
	return v.target.label(name)
}

// say shows a notice at the bottom left for a few seconds, read out.
func (v *clipView) say(text string, danger bool) {
	v.notice, v.noticeDanger, v.announce = text, danger, text
	v.announceN++
	v.noticeGen++
	gen := v.noticeGen
	v.l.redraw()
	if v.l.win == nil { // drawn in a test
		return
	}
	time.AfterFunc(noticeFor, func() {
		v.l.win.Update(func() {
			if v.noticeGen == gen {
				v.notice = ""
				v.l.redraw()
			}
		})
	})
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
	v.l.redraw()
}

func (v *clipView) setFilter(f clipboard.Filter) {
	v.filterOpen = false
	v.filter = f
	v.chosenID = ""
	v.refresh()
}

func (v *clipView) filterCard(k tokens) {
	top := float32(barHeight-28)/2 + 28 + 6
	popupMenu(k, 1, 0).Style(style.Width(clipFilterW), style.Right(capsuleInset), style.Top(top)).
		Role(ui.RoleMenu).Label(v.l.of(func() string { return locales.ClipTypeLabel(filterOf(v.filter).label()) })).Children(func() {
		ui.Column().Style(style.Padding(menuPad)).Children(func() {
			for i, f := range clipFilters {
				on := v.l.of(func() bool { return f.filter == v.filter })
				chosen := v.l.of(func() bool { return i == v.filterChosen })
				ui.Row().Style(style.Height(menuRowHeight), style.Padding(0, menuRowPadR, 0, menuRowPad), style.Radius(8), style.Gap(8), style.Align(style.Center),
					style.When(chosen, style.Background(k.selection))).
					Role(ui.RoleMenuItemRadio).Checked(on).Label(f.label()).OnClick(func() { v.setFilter(f.filter) }).
					Children(func() {
						sfsymbols.Symbol(f.symbol).Size(16).Color(k.text)
						ui.Text(f.label()).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Grow(1), style.Shrink(1))
						ui.Show(on, func() { sfsymbols.Symbol("checkmark").Size(12).Color(k.text) })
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
	// Its field takes the focus as it shows (actionsCard).
	v.filterOpen = false
	v.menuOpen = true
	v.menuQuery.Set("")
	v.menuChosen = 0
	v.menuItems = clipActions(e, v.canPaste(), v.target)
	v.filterMenu()
	v.l.redraw()
}

func (v *clipView) closeMenu() {
	v.menuOpen = false
	v.input.Focus()
	v.l.redraw()
}

func (v *clipView) filterMenu() {
	v.menuShown = v.menuShown[:0]
	for i, a := range v.menuItems {
		if search.NewKey(a.label).Rank(v.menuQuery.Peek()) >= 0 {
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
	v.l.redraw()
}

func (v *clipView) menuKey(key ui.TextKey) bool {
	if v.menuField != nil && v.menuField.Composing() {
		return false
	}
	defer v.l.redraw()
	v.filterMenu() // as in textKey: the keys typed before this one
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
	popupMenu(k, 1, 1).Style(style.Right(capsuleInset), style.Bottom(capsuleInset+capsuleHeight+8)).Children(func() {
		menuField(k, func() {
			f := ui.TextInputBase(v.menuQuery).
				Placeholder(locales.ActionsPlaceholder()).
				OnTextKey(v.menuKey).OnChange(func() {
				v.filterMenu()
				v.l.redraw()
			})
			f.Ref(&v.menuInput).Style(style.Grow(1), style.FontSize(13), style.CaretColor(style.Palette.Accent)).
				Label(locales.ActionsPlaceholder()).AutoFocus()
			v.menuField = f
		})
		menuItems(func() {
			ui.Show(v.l.of(func() bool { return len(v.menuShown) == 0 }), func() {
				ui.Text(locales.ActionsNoMatch()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Padding(8))
			})
			// The rows of the actions matching, by their index in the
			// card's.
			ui.For(v.l.of(func() []int { return slices.Clone(v.menuShown) }), func(ai int) int { return ai }, func(ai int) {
				a := v.menuItems[ai]
				at := func() int { return slices.Index(v.menuShown, ai) }
				// A line over a group's first, the card not filtered.
				ui.Show(v.l.of(func() bool { return a.divided && at() > 0 && strings.TrimSpace(v.menuQuery.Get()) == "" }), func() { menuSeparator(k) })
				clipMenuRow(k, a, v.l.of(func() bool { return at() == v.menuChosen }), func() { v.runMenu(at()) })
			})
		})
	})
}

// clipMenuRow is a row of the actions card: as menuRow, in the danger
// color for deleting and clearing.
func clipMenuRow(k tokens, a clipAction, chosen func() bool, act func()) {
	if !a.danger {
		menuRow(k, a.symbol, a.label, "", a.caps, chosen, act)
		return
	}
	ui.Row().Style(style.Height(menuRowHeight), style.Padding(0, menuRowPadR, 0, menuRowPad), style.Radius(8), style.Gap(8), style.Align(style.Center),
		style.When(chosen, style.Background(k.selection))).
		Role(ui.RoleMenuItem).Label(a.label).OnClick(act).Children(func() {
		sfsymbols.Symbol(a.symbol).Size(16).Color(k.danger)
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
	defer v.l.redraw()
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
			v.announceN++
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
	v.l.redraw()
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
	v.l.redraw()
}

func (v *clipView) clear() {
	v.confirmClear = false
	v.svc().clear()
	v.chosenID = ""
	v.refresh()
	v.choose(freshChoice(v.rows, v.entries))
	v.l.redraw()
}

func (v *clipView) confirmation(k tokens) {
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Background(k.scrim), style.Align(style.Center), style.Justify(style.Center)).
		OnClick(func() {}).Children(func() {
		ui.Column().Style(style.Width(clipConfirmW), style.Padding(20), style.Radius(12), style.BorderWidth(1), style.BorderColor(k.capsuleBorder), style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(0, 0, 0, 0.20)})).Material(glassOf(k, searchTint)).
			Role(ui.RoleAlertDialog).Label(locales.ClipClearTitle()).Children(func() {
			ui.Text(locales.ClipClearTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			ui.Text(locales.ClipClearBody()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Margin(6, 0, 0, 0))
			ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Margin(16, 0, 0, 0)).Children(func() {
				clipButton(k, locales.Cancel(), false, func() {
					v.confirmClear = false
					v.l.redraw()
				})
				clipButton(k, locales.ClipClearConfirm(), false, v.clear).Style(style.Background(k.danger), style.TextColor(style.Hex("#FFFFFF")))
			})
		})
	})
}
