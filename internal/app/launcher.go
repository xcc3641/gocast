package app

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/apps"
	"gocast/internal/calc"
	"gocast/internal/keepawake"
	"gocast/internal/presets"
	"gocast/internal/search"
	"gocast/internal/settings"
	"gocast/internal/sysact"
	"gocast/locales"
)

// The search panel's measures (design.md 2.1–2.4), in DIPs. The window is
// as large as the expanded panel all the time, plus room for its shadow:
// the panel grows and shrinks inside it, drawn in the same frame as its
// content, so that no frame shows it at a size its content was not laid
// out for (no blank frame), and the mouse goes through the rest of the
// window (SetInputRegion).
const (
	panelWidth     = 640
	barHeight      = 66
	listHeight     = 409 // to the panel's bottom, under the actions capsule
	emptyHeight    = 194
	capsuleInset   = 8
	expandedHeight = barHeight + listHeight  // 475
	noResultHeight = barHeight + emptyHeight // 260

	// The window's room around the panel, for its shadow. The window is
	// as wide as the clipboard view (design.md 2.8.1), the search panel
	// centred in it: the view grows 60 at each side, its middle where the
	// search panel's is.
	marginX, marginTop, marginBottom = shadowLeft, shadowTop, shadowBottom
	windowWidth                      = clipWidth + 2*marginX
	searchLeft                       = marginX + (clipWidth-panelWidth)/2
	windowHeight                     = marginTop + expandedHeight + marginBottom

	// The suggestions under an empty query (design.md 2.5a): the items
	// opened most, at most suggestMost, padded to suggestLeast with
	// common ones while there are fewer.
	suggestMost  = 8
	suggestLeast = 5

	// restoreFor is how long the panel keeps its query, choice and
	// suggestions once hidden (Raycast's "pop to root" delay).
	restoreFor = 90 * time.Second
	noticeFor  = 4 * time.Second
)

// entry is what a row opens: an app, a terminal preset, one of Gocast's
// own items (the clipboard history, ...), one of its actions, or the
// calculator's card.
type entry struct {
	calc   bool
	app    *mygo.InstalledApp
	place  string // what tells the app from another of its name: its file name or folder (apps.Places)
	preset string // its ID, for a preset
	own    string // the ID of Gocast's own item (clipItemID, ...)
	action string // the ID of an action (sysact)
	// awake is what a Keep Awake row is, request what it starts
	// (design.md 2.10).
	awake   awakeRow
	request keepawake.Request
}

// action is an item of the actions menu (Cmd-K).
type action struct {
	icon, label string
	caps        []string
	run         func()
	// danger: an action that can't be undone, the menu's last, in the
	// system's red after a separator (Uninstall…, design.md 2.5c).
	danger bool
}

// launcher is the search panel. Its state is read and changed on the main
// thread; the apps come from a goroutine through Window.Update. The view
// follows the state through its model: what changes it marks it changed.
type launcher struct {
	model
	g   *gocast
	win *mygo.Window

	apps    []mygo.InstalledApp
	alts    [][]string // the apps' other names (English, Chinese), by index
	places  []string   // by index, what tells an app from another of its name (apps.Places)
	items   []search.Item
	entries []entry        // by item
	itemAt  map[string]int // the index of each item, by ID
	// rows are the list's: the items matching the query, best first, or
	// the suggestions and Gocast's own items under an empty one; kept as
	// the panel shrinks to its bar alone, for it to shrink with them.
	rows     []panelRow
	query    *ui.Signal[string] // the search field's
	filtered string             // the query of the rows
	chosen   int                // the row chosen
	moved    bool               // the user moved the choice since the rows changed
	// sel is the key of the row chosen (rowKey), which the list shows
	// chosen and a click sets.
	sel    *ui.Signal[string]
	list   *ui.ListElement[panelRow, string]
	boxes  rowBoxes             // the list's rows, by key
	field  *ui.TextInputElement // the search field, as last made
	input  ui.Element
	scroll bool       // show the choice in the next frame
	icons  *iconCache // by app path

	loading, loaded bool // listing the apps; listed them once

	veiled   bool // see veil
	hiddenAt time.Time
	// shown: the panel shows, or is about to, as show and openClip set
	// it before they order the window in; hide clears it. Hidden (and
	// at first), the panel draws nothing (see view).
	shown     bool
	shows     int  // the times it showed (the Mole found is of one, withMole)
	selectAll bool // select the query as the field shows (restored on show)
	region    float32

	notice       string // in the footer for a while: a failure, a path copied
	noticeDanger bool
	noticeGen    int
	announce     bool
	// noticeAct is what an action said (design.md 2.9), which notice
	// holds the text of: its symbol and color, and its button.
	noticeAct *actionNotice

	// askWindows: a window action found Gocast not allowed to arrange
	// windows; the banner over the list asks (copy.md 15.5) until it is.
	// windowsReady: allowed since, the banner says so for a while.
	askWindows, windowsReady bool
	windowsReadyN            int

	menuOpen   bool
	menuQuery  *ui.Signal[string]
	menuChosen int
	menuField  *ui.TextInputElement
	menuInput  ui.Element
	menuItems  []action // the menu's actions, as it opened
	menuShown  []int    // those matching menuQuery

	// mole is Mole and the apps it lists, for Uninstall… (uninstall.go).
	mole *moleCache

	// rec is the card recording the hotkey of an app or preset, in the
	// menu's place (design.md 2.5b).
	rec      hotkeyRecorder
	recInput ui.Element

	// own are Gocast's own items, the rows after the suggestions
	// (design.md 2.5a).
	own []ownItem
	// ranked are the items opened most, as they ranked as the panel
	// showed: the suggestions do not move while it shows.
	ranked []string
	// searchOnly: the panel shows its search bar alone under an empty
	// query (Settings › General, as it showed), until expanded (Cmd-K or
	// Down) to the suggestions.
	searchOnly, expanded bool
	// updated is the version Gocast relaunched to by itself, which the
	// panel says 已更新到 once, as it next shows more than its search bar
	// (design.md 4.5), or "".
	updated string

	// clip is the clipboard history's view, which the panel turns into
	// (design.md 2.8).
	clip *clipView
	// regionW is the width of the panel the input region is for.
	regionW float32

	// The calculator's card (design.md 2.3a), the first row while calcOn:
	// the evaluation of the query, and the last one not being typed,
	// whose answer shows greyed while the next is typed.
	calcRes  calc.Result
	calcLast *calc.Result
	calcOn   bool
	// target is where Cmd-Return pastes the answer: the app the panel
	// showed over, or the floating terminal.
	target pasteTarget
}

// makeLauncher makes the search panel's state, without its window (a
// test's).
func makeLauncher(g *gocast) *launcher {
	return &launcher{g: g, icons: newIconCache(), filtered: noQuery,
		query: ui.NewSignal(""), menuQuery: ui.NewSignal(""), sel: ui.NewSignal("")}
}

func newLauncher(g *gocast) *launcher {
	l := makeLauncher(g)
	l.clip = newClipView(l)
	l.icons.changed = l.redraw
	l.clip.icons.changed = func() {
		l.redraw()
		g.prefsChanged() // Settings › Shortcuts and Clipboard show them too
	}
	l.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         appName,
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true, // the panel draws its own, around its own shape
		Width:         windowWidth,
		Height:        windowHeight,
		DisableResize: true,
		Content:       ui.View(l.view),
	})
	// Hide rather than close, on Escape and Cmd-W, and when the user goes
	// elsewhere: the panel shows again at once, as it was.
	l.win.OnClose(func(e *mygo.CloseEvent) {
		if !g.quitting {
			e.PreventDefault()
			l.hide()
		}
	})
	l.win.OnBlur(l.hide)
	l.rebuild()
	return l
}

// compact reports whether the panel shows its search bar alone: under an
// empty query, as Settings › General asks, until expanded (design.md 2.5a).
func (l *launcher) compact() bool {
	return l.empty() && l.searchOnly && !l.expanded
}

// empty reports whether the query is empty.
func (l *launcher) empty() bool { return strings.TrimSpace(l.query.Peek()) == "" }

// targetHeight is the height of the panel for what it shows now.
func (l *launcher) targetHeight() float32 {
	switch {
	case l.compact():
		return barHeight
	case len(l.rows) > 0:
		return expandedHeight
	case l.loading && !l.loaded && l.searchOnly:
		return barHeight // the apps come: no "no results" yet
	case l.loading && !l.loaded:
		return expandedHeight // as it was: it does not move as the user types
	default:
		return noResultHeight
	}
}

func (l *launcher) view() {
	c := ui.Current()
	followThemes(themed)
	c.Root().Style(style.Background(style.Transparent))
	// Hidden, the panel draws nothing, so that it shows nothing stale as
	// it shows again: the window keeps the last frame it drew, which
	// AppKit shows as it orders the window in, until the window server
	// tells it shows, a pass or more later, and the frame of what it shows
	// now draws (frames wait while it is out of sight). Its last frame
	// would be the search panel as the clipboard shortcut opens the
	// clipboard view, or the reverse (design.md 2.8.1). Hide veils it, as
	// MyGo draws no frame once the window hid, until the first frame of
	// what shows. Not shown yet, at first, it draws nothing. Each showing
	// makes the panel anew, at its size, without animating to it.
	hidden := c.WindowHidden()
	ui.AfterFrame(func() {
		if !hidden.Peek() {
			l.unveil()
		}
	})
	ui.Show(func() bool { return !hidden.Get() && l.of(func() bool { return l.shown })() }, func() {
		ui.DynamicOn(func() bool { return c.Preferences().HighContrast }, func(hc bool) {
			k := kitOf(hc)
			dyn(&l.model, func() bool { return l.clip.open }, func(open bool) {
				if open {
					l.clip.view(k)
					return
				}
				l.panel(k)
			})
		})
	})
	// What a notice says, assistive technology reads.
	ui.Watch(l.of(func() int { return l.noticeGen }), func(int, int) {
		if l.announce {
			l.announce = false
			c.Announce(l.notice)
		}
	})
	// The mouse goes through the window but over the panel.
	ui.Watch(l.of(func() [2]float32 {
		switch {
		case !l.shown:
			return [2]float32{l.regionW, l.region}
		case l.clip.open:
			return [2]float32{clipWidth, expandedHeight}
		}
		return [2]float32{panelWidth, l.targetHeight()}
	}), func(r, _ [2]float32) { l.setRegion(r[0], r[1]) })
}

// panel is the search panel: its search bar, and under it its rows, the
// "no results" message, or, while it shrinks to its bar, what it showed;
// its footer, its actions menu and its hotkey recorder over them.
func (l *launcher) panel(k tokens) {
	// The recorder takes every key.
	ui.Show(l.of(func() bool { return !l.rec.on }), l.shortcuts)
	target := l.of(l.targetHeight)
	// What the panel lays out below its bar: the rows, the "no results"
	// message, or, while it shrinks to its bar, what it showed.
	body := l.of(func() float32 {
		if l.compact() {
			if len(l.rows) == 0 {
				return noResultHeight
			}
			return expandedHeight
		}
		return l.targetHeight()
	})
	h := ui.AnimateTo(target, ui.Animation{Spring: ui.SpringOptions{Duration: 120 * time.Millisecond}})
	panel := ui.Column().Style(style.Position(style.Absolute), style.Left(searchLeft), style.Top(marginTop), style.Width(panelWidth), style.Overflow(style.Clip),
		style.Height(h.Get)).Material(glassOf(k, searchTint))
	panelShadow(panelOutline(panel, k), k)
	panel.Children(func() {
		l.searchBar(k)
		ui.Show(func() bool { return body() > barHeight }, func() {
			ui.Column().Style(style.Height(func() float32 { return body() - barHeight }), style.NoShrink(true)).Children(func() {
				l.windowsBanner(k)
				dyn(&l.model, func() int {
					switch {
					case len(l.rows) > 0:
						return 1
					case l.loading && !l.loaded: // the apps come: no "no results" yet
						return 0
					}
					return 2
				}, func(what int) {
					switch what {
					case 1:
						l.resultList(k)
					case 2:
						l.noResults(k)
					}
				})
			})
			l.footer(k, h)
		})
		ui.Show(l.of(func() bool { return l.menuOpen }), func() { l.actionsMenu(k) })
		ui.Show(l.of(func() bool { return l.rec.on }), func() { l.recorderCard(k) })
	})
}

// setRegion takes the mouse over the panel, w wide and h high, centred in
// the window; it goes through the rest of it.
func (l *launcher) setRegion(w, h float32) {
	if w == l.regionW && h == l.region || l.win == nil { // nil: drawn in a test
		return
	}
	l.regionW, l.region = w, h
	left := marginX + (clipWidth-w)/2
	l.win.SetInputRegion([]mygo.Rectangle{{X: int(left), Y: marginTop, Width: int(w), Height: int(h)}})
}

// shortcuts are the panel's Command keys, whatever has the focus.
func (l *launcher) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		l.toggleMenu()
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		l.hide()
	})
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		l.hide()
		l.g.openSettings("")
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() {
		if e, ok := l.current(); ok && e.app != nil {
			l.copyPath(*e.app)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyE, func() {
		if e, ok := l.current(); ok && e.preset != "" {
			l.editPreset(e.preset)
		}
	})
}

func (l *launcher) searchBar(k tokens) {
	ui.Row().Style(style.Height(barHeight), style.NoShrink(true), style.Padding(0, rightLine, 0, 20), style.Gap(12), style.Align(style.Center)).Children(func() {
		// Half a DIP low (a margin of 1 in a centred row), so that its
		// middle meets the 20 pt text's: the caps' and the Chinese
		// characters' ink are 0.75 and 1 below the row's middle.
		gocastMark(k).Style(style.Margin(1, 0, 0, 0))
		field := ui.TextInputBase(l.query).
			Placeholder(locales.SearchPlaceholder()).
			OnTextKey(l.textKey).OnChange(l.typed)
		field.Ref(&l.input).Style(style.Grow(1), style.FontSize(20), style.CaretColor(style.Palette.Accent)).
			Label(locales.SearchPlaceholder()).AutoFocus()
		l.field = field
		if l.selectAll { // restored as it shows: typing replaces it
			l.selectAll = false
			field.SetTextSelection(0, len([]rune(l.query.Peek())))
		}
		ui.Show(l.of(func() bool { return l.loading && !l.loaded && !l.empty() }), func() {
			ui.Spinner().Style(style.Width(14), style.Height(14))
		})
	})
}

// typed is the user changing the query: the rows found for it.
func (l *launcher) typed() {
	l.filter()
	l.changed()
}

// textKey takes the keys of the search field that move the choice and act
// on it, as they come, before the field: none while the input method
// composes, whose keys (arrows, Enter, Escape) are its own.
func (l *launcher) textKey(key ui.TextKey) bool {
	if l.field != nil && l.field.Composing() {
		return false
	}
	defer l.changed()
	// Keys typed before this one have reached the query: act on it as it
	// is now (type-ahead, then Enter at once).
	if l.queryKey() != l.filtered && !l.compact() {
		l.filter()
	}
	mods := key.Mods
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		switch {
		case l.query.Peek() != "":
			key.SetText("") // and the query
			l.filter()
		case l.searchOnly && l.expanded: // back to the bar alone
			l.expanded = false
			l.filter()
		default:
			l.hide()
		}
		return true
	case key.Key == ui.KeyEnter && mods == 0:
		l.primary()
		return true
	case key.Key == ui.KeyEnter && mods == ui.Cmd:
		l.secondary()
		return true
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
		l.move(1)
		return true
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
		l.move(-1)
		return true
	}
	return false
}

func (l *launcher) move(step int) {
	if l.compact() {
		if step > 0 {
			l.expand()
		}
		return
	}
	if len(l.rows) == 0 {
		return
	}
	l.moved = true
	i := stepRow(l.rows, l.chosen, step) // no wrapping
	l.pick(i)
	if l.list == nil || !l.boxes.whole(l.list.Element, l.rowKey(i)) {
		l.reveal()
	}
}

// expand shows the suggestions under the search bar alone (Cmd-K or Down,
// design.md 2.5a), the first chosen.
func (l *launcher) expand() {
	l.expanded = true
	l.filtered = noQuery
	l.filter()
	l.changed()
}

// choose chooses the row i, the list showing it chosen, and scrolls it
// into view.
func (l *launcher) choose(i int) {
	l.pick(i)
	l.reveal()
}

// pick chooses the row i, the list showing it chosen, where it is.
func (l *launcher) pick(i int) {
	l.chosen = i
	key := ""
	if i >= 0 && i < len(l.rows) {
		key = l.rowKey(i)
	}
	l.sel.Set(key)
}

// reveal scrolls the row chosen into view, once the list shows.
func (l *launcher) reveal() {
	l.scroll = true
	l.showChosen()
}

// showChosen scrolls the list to the row chosen, once it shows it.
func (l *launcher) showChosen() {
	if !l.scroll || l.list == nil || !l.list.Valid() {
		return
	}
	l.scroll = false
	if l.chosen >= 0 && l.chosen < len(l.rows) {
		l.list.ScrollTo(l.chosen, 0)
	}
}

func (l *launcher) resultList(k tokens) {
	ui.Themed(searchListTheme(k)).Style(style.Background(style.Transparent), style.Grow(1)).Children(func() { // the glass shows through
		// Room at the end for the last row to scroll above the actions
		// capsule, which floats over the list. The rows draw their
		// selection themselves, the calculator's card its own way. The
		// keys move the choice from the field; a click gives it back the
		// focus.
		l.list = ui.List(l.of(func() []panelRow { return l.rows }), l.keyOf, func(r panelRow, lr ui.ListRow) { l.row(k, r, lr) }).
			Select(l.sel).KeepAccent().RowLabel(l.labelOf).
			OnActivate(func(panelRow) {
				if !l.compact() {
					l.primary() // a double click
				}
				l.changed()
			}).
			Style(style.Grow(1), style.Padding(0, listInset, capsuleInset+capsuleHeight+capsuleInset, listInset))
		l.list.OnChange(func() {
			// A click chose a row: the keyboard stays in the field.
			if i := l.rowOf(l.sel.Peek()); i >= 0 {
				l.chosen = i
			}
			l.moved = true
			l.input.Focus()
			l.changed()
		})
		l.scroll = true
		l.showChosen()
	})
}

// rowOf is the index of the row of key, or -1.
func (l *launcher) rowOf(key string) int {
	for i := range l.rows {
		if l.rowKey(i) == key {
			return i
		}
	}
	return -1
}

// row shows a row, in the selection gray when chosen: the calculator's
// card, Gocast's own item, or a search item.
func (l *launcher) row(k tokens, r panelRow, lr ui.ListRow) {
	l.boxes.add(l.keyOf(r), lr.Element())
	if r.calc {
		l.calcRow(k, lr.Selected)
		return
	}
	dyn(&l.model, func() rowLook { return l.lookOf(r) }, func(v rowLook) {
		if v.own {
			l.ownRow(k, v, lr.Selected)
			return
		}
		l.itemRow(k, v, lr.Selected)
	})
}

// rowLook is what a row shows, as of the state.
type rowLook struct {
	own                  bool // Gocast's own item
	icon                 string
	title, subtitle, tag string
	accel                string
	action               string     // an action's, for its diagram
	bitmap               *ui.Bitmap // the icon, nil until it is read
	preset, dimmed       bool
	titleWidth           float32
}

// lookOf is what the row r shows now; nothing for a row the rows have
// lost (the list drops it).
func (l *launcher) lookOf(r panelRow) rowLook {
	if r.own >= 0 {
		if r.own >= len(l.own) {
			return rowLook{}
		}
		o := l.own[r.own]
		return rowLook{own: true, icon: o.symbol, title: o.label, accel: o.accel, tag: locales.SearchTagGocast()}
	}
	if r.item < 0 || r.item >= len(l.items) {
		return rowLook{}
	}
	it := l.items[r.item]
	e := l.entries[r.item]
	v := rowLook{title: it.Title, subtitle: e.place, tag: locales.SearchTagApp(), accel: l.entryAccel(e)}
	switch {
	case e.own != "":
		v.tag, v.icon = locales.SearchTagGocast(), ownSymbol(l.own, e.own)
	case e.action != "":
		v.tag, v.action = actionTag(e.action), e.action
	case e.awake != awakeNone:
		v.tag, v.subtitle, v.icon = locales.SearchTagSystem(), l.awakeSubtitle(e), awakeSymbol(e)
		v.dimmed = e.awake == awakeHint // nothing to start yet (design.md 2.10)
	case e.app == nil:
		v.tag, v.preset = locales.SearchTagPreset(), true
		if j := presets.Find(l.g.presets, e.preset); j >= 0 {
			v.subtitle = l.g.presetSubtitle(l.g.presets[j])
		}
	default:
		v.bitmap = l.icon(*e.app)
	}
	if v.subtitle != "" {
		v.titleWidth = textWidth(it.Title, 14)
	}
	return v
}

// ownRow shows Gocast's own item as a search result shows (design.md
// 2.5a): its symbol on a square, its name, and "Gocast" at the right,
// with its shortcut's keys before it on the row chosen alone.
func (l *launcher) ownRow(k tokens, v rowLook, chosen func() bool) {
	listRow(k, chosen, func() {
		symbolSquare(k, v.icon)
		listTitle(k, v.title)
		ui.Spacer()
		ui.Show(chosen, func() { rowKeycaps(k, v.accel) })
		listNote(k, v.tag).Style(style.NoShrink(true))
	})
}

// itemRow shows a search item: its icon, its name, a preset's folder and
// command, and what it is.
func (l *launcher) itemRow(k tokens, v rowLook, chosen func() bool) {
	row := listRow(k, chosen, func() {
		switch {
		case v.icon != "":
			symbolSquare(k, v.icon)
		case v.action != "":
			listIcon(func() { actionSquare(k, v.action, iconSize, 6, 13, k.textOnGlass) })
		case v.preset:
			presetSquare(k)
		default:
			listIcon(func() {
				if v.bitmap != nil {
					ui.Image(v.bitmap).Style(style.Width(iconCell), style.Height(iconCell))
				} else {
					ui.Avatar(v.title, nil).Style(style.Width(iconSize), style.Height(iconSize)) // its initial
				}
			})
		}
		// The subtitle at most 40% of the row, cut in its middle; the
		// title shrinking first, to 160 (or its width), then the subtitle
		// (design.md 2.3).
		title := listTitle(k, v.title)
		if v.subtitle != "" {
			title.Style(style.Margin(0, -2, 0, 0), style.Shrink(1000), style.MinWidth(min(v.titleWidth, listTitleLeast))) // 8 to the subtitle, not the row's 10
			ui.Text(v.subtitle).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.SingleLine(true), style.MaxWidth(listNoteMax), style.Shrink(1)).TruncateMiddle()
		}
		ui.Spacer()
		// The hotkey's keys, on the row chosen alone (design.md 2.3).
		ui.Show(chosen, func() { rowKeycaps(k, v.accel) })
		listNote(k, v.tag).Style(style.NoShrink(true))
	})
	if v.dimmed { // nothing to start yet (design.md 2.10)
		row.Style(style.Opacity(0.55))
	}
}

// rowKey keeps the choice on its row as the rows change: its item's ID.
func (l *launcher) rowKey(i int) string { return l.keyOf(l.rows[i]) }

// keyOf is the key of the row r: its item's ID, "calc" for the
// calculator's card.
func (l *launcher) keyOf(r panelRow) string {
	switch {
	case r.calc:
		return "calc"
	case r.own >= 0:
		if r.own < len(l.own) {
			return l.own[r.own].id
		}
		return ""
	case r.item >= 0 && r.item < len(l.items):
		return l.items[r.item].ID
	}
	return ""
}

// rowLabel is what assistive technology reads of a row (copy.md 2.3):
// Gocast's own item as the clipboard history's result, "Settings…,
// Gocast", with its shortcut, chosen or not (copy.md 11.4).
func (l *launcher) rowLabel(i int) string { return l.labelOf(l.rows[i]) }

// labelOf is rowLabel of the row r.
func (l *launcher) labelOf(r panelRow) string {
	l.tracked()
	switch {
	case r.calc:
		return l.card(time.Now()).label
	case r.own >= 0:
		if r.own >= len(l.own) {
			return ""
		}
		o := l.own[r.own]
		return o.label + listSep() + locales.SearchTagGocast() + hotkeySpoken(o.accel)
	case r.item < 0 || r.item >= len(l.items):
		return ""
	}
	return l.itemLabel(r.item)
}

// itemLabel is what assistive technology reads of a search item: "Safari,
// App"; "Siri, Siri AI, App" for an app told from another of its name, as
// shown; a preset's folder after.
func (l *launcher) itemLabel(item int) string {
	it, e := l.items[item], l.entries[item]
	sep := listSep()
	if e.own != "" { // "Settings…, Gocast, shortcut Command Comma" (copy.md 2.3, 11.4)
		return it.Title + sep + locales.SearchTagGocast() + hotkeySpoken(l.entryAccel(e))
	}
	if e.action != "" { // "Lock Screen, System" (copy.md 15.6)
		return it.Title + sep + actionTag(e.action) + hotkeySpoken(l.entryAccel(e))
	}
	if e.awake != awakeNone { // "Stop Keeping Awake, System, 25 min left" (copy.md 18.5)
		s := it.Title + sep + locales.SearchTagSystem()
		if sub := l.awakeSubtitle(e); sub != "" {
			s += sep + sub
		}
		return s
	}
	if e.app != nil {
		s := it.Title
		if e.place != "" {
			s += sep + e.place
		}
		s += sep + locales.SearchTagApp()
		return s + hotkeySpoken(l.entryAccel(e))
	}
	if j := presets.Find(l.g.presets, e.preset); j >= 0 {
		return l.g.presetLabel(l.g.presets[j]) + hotkeySpoken(l.entryAccel(e))
	}
	return it.Title + sep + locales.SearchTagPreset() + hotkeySpoken(l.entryAccel(e))
}

// presetLabel is what assistive technology reads of a preset's row:
// "my-app · pi, Preset, ~/Projects/my-app".
func (g *gocast) presetLabel(p presets.Preset) string {
	sep := listSep()
	return presetTitle(p) + sep + locales.SearchTagPreset() + sep + g.shortDir(p)
}

func (l *launcher) noResults(k tokens) {
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 24)).Children(func() {
		// Only the query is cut, at its end, the line at most 544 wide
		// (design.md 2.6).
		before, after := around(locales.SearchNoResults(queryMark), queryMark)
		dyn(&l.model, func() string { return strings.TrimSpace(l.query.Peek()) }, func(q string) {
			ui.Row().Style(style.MaxWidth(panelWidth - 96)).Label(locales.SearchNoResults(q)).Children(func() {
				for i, part := range []string{before, q, after} {
					if part == "" {
						continue
					}
					ui.Text(part).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(b2f(i == 1))).AccessHidden(true)
				}
			})
		})
		ui.Text(locales.SearchNoResultsHint()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Margin(8, 0, 0, 0))
		ui.Show(l.of(func() bool { return len(l.g.presets) == 0 }), func() {
			ui.Text(locales.SearchNoPresetsHint()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Margin(4, 0, 0, 0))
		})
	})
}

// b2f is 1 for true, 0 for false.
func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// queryMark stands for the query in the no-results line, to find what is
// around it.
const queryMark = "\x00"

// around returns what comes before and after mark in s, all of s before
// it if it is not there.
func around(s, mark string) (before, after string) {
	before, after, _ = strings.Cut(s, mark)
	return before, after
}

// footer floats over the end of the list, as Raycast's (design.md 2.4):
// a glass capsule at the bottom right with the primary action and the
// actions menu, each clickable, and one at the bottom left with a notice,
// for a few seconds. h is the panel's height as drawn: with the search bar
// alone the capsule is centred in it (capsuleBottom).
func (l *launcher) footer(k tokens, h *ui.Animated) {
	bottom := func() float32 { return capsuleBottom(h.Get()) }
	room := l.of(func() float32 { return noticeRoom(panelWidth, actionsCapsuleWidth(l.segments(k)...)) })
	// A notice covers the new version pill while it shows (design.md 4.5).
	dyn(&l.model, func() int {
		switch v, _ := l.g.updates.pill(); {
		case l.notice != "":
			return 1
		case v != "":
			return 2
		}
		return 0
	}, func(what int) {
		switch what {
		case 1:
			noticeCapsule(k, capsuleInset, bottom, room, l.of(func() notice { return l.footerNotice(k) }))
		case 2:
			l.updatePill(k, capsuleInset, bottom, room)
		}
	})
	dyn(&l.model, func() footerLook {
		segs := l.segments(k)
		f := footerLook{actions: segs[len(segs)-1].dim}
		if len(segs) > 1 {
			f.primary = segs[0].label
		}
		return f
	}, func(footerLook) { actionsCapsule(k, capsuleInset, bottom, l.segments(k)...) })
}

// footerLook is what tells the actions capsule from another: its primary
// action, and Actions dimmed.
type footerLook struct {
	primary string
	actions bool
}

// can reports whether the result chosen, e, can be acted on: the
// calculator's card with no answer can't, though Cmd-K opens its actions,
// dimmed (design.md 2.3a).
func (l *launcher) can(e entry, ok bool) bool {
	return ok && (!e.calc || l.card(time.Now()).ok())
}

// segments are the actions capsule's: the primary action, and Actions.
func (l *launcher) segments(k tokens) []segment {
	e, ok := l.current()
	can := l.can(e, ok)
	var segs []segment
	if can {
		segs = append(segs, segment{label: primaryName(e), color: k.text, key: ui.KeyEnter, caps: []string{"↩"}, act: l.primary})
	}
	// No results: nothing to act on. The search bar alone: the
	// suggestions (design.md 2.5a).
	return append(segs, segment{label: locales.FooterActions(), color: k.textOnGlass, mods: ui.Cmd, key: ui.KeyK,
		caps: []string{"⌘", "K"}, dim: !can && !l.compact(), act: l.toggleMenu})
}

// footerNotice is the notice the footer says.
func (l *launcher) footerNotice(k tokens) notice {
	n := notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.textOnGlass, text: l.notice}
	if l.noticeDanger {
		n.icon, n.iconColor, n.color = "exclamationmark.triangle.fill", k.danger, k.danger
	}
	if a := l.noticeAct; a != nil {
		n = l.actionNoticeOf(k, *a)
	}
	return n
}

// capsuleBottom is how far the actions capsule is from the bottom of the
// panel's inside, within its 0.5 border, at the height h (design.md 2.4):
// 8 at the bottom right of the list, and centred in the search bar alone,
// 15 above and below from the panel's edges (14.5 within the border),
// where it would otherwise sit low (22 above, 8 below). Between the two,
// as the panel grows or shrinks, it comes down to 8 over the panel's first
// 6.5 and then follows its bottom, so that it never jumps.
func capsuleBottom(h float32) float32 {
	const centred = (barHeight-capsuleHeight)/2 - panelBorderWidth // 14.5
	return capsuleInset + max(0, centred-capsuleInset-(h-barHeight))
}

// primaryName is the name of the primary action of what the row opens
// (copy.md 2.2a): Open; Open in Floating Terminal for a preset; Quit for
// Quit Gocast; Relaunch for Relaunch to Update (design.md 4.5).
func primaryName(e entry) string {
	switch {
	case e.calc:
		return locales.CalcCopyAnswer()
	case e.own == quitItemID:
		return locales.FooterQuit()
	case e.own == updateItemID:
		return locales.UpdateRelaunch()
	case e.own == newNoteItemID:
		return locales.FooterCreate()
	case e.action != "":
		return locales.FooterRun()
	case e.awake == awakeStop:
		return locales.FooterStop()
	case e.awake != awakeNone:
		return locales.FooterStart()
	case e.own == "" && e.app == nil:
		return locales.FooterOpenInTerminal()
	}
	return locales.FooterOpen()
}

// chosenRow returns the row chosen, while the panel shows rows.
func (l *launcher) chosenRow() (panelRow, bool) {
	if l.compact() || l.chosen < 0 || l.chosen >= len(l.rows) {
		return panelRow{}, false
	}
	return l.rows[l.chosen], true
}

// current returns what the row chosen opens.
func (l *launcher) current() (entry, bool) {
	r, ok := l.chosenRow()
	switch {
	case !ok:
		return entry{}, false
	case r.calc:
		return entry{calc: true}, true
	case r.own >= 0:
		return entry{own: l.own[r.own].id}, true
	case l.entries[r.item].awake == awakeHint: // nothing to act on, as no results
		return entry{}, false
	}
	return l.entries[r.item], true
}

// currentID returns the item ID of the row chosen, which usage.json
// scores.
func (l *launcher) currentID() string {
	r, ok := l.chosenRow()
	switch {
	case !ok, r.calc:
		return ""
	case r.own >= 0:
		return l.own[r.own].id
	}
	return l.items[r.item].ID
}

// --- The actions menu (Cmd-K) ---

func (l *launcher) toggleMenu() {
	if l.menuOpen {
		l.closeMenu()
		return
	}
	if l.compact() { // the search bar alone: the suggestions
		l.expand()
		return
	}
	if _, ok := l.current(); !ok {
		return
	}
	// Its field takes the focus as it shows (actionsMenu).
	l.menuOpen = true
	l.menuQuery.Set("")
	l.menuChosen = 0
	l.menuItems = l.actions()
	l.prefetchMole()
	l.filterMenu()
	l.redraw()
}

func (l *launcher) closeMenu() {
	l.menuOpen = false
	l.input.Focus()
	l.redraw()
}

// redraw shows the state changed: the panel's bindings follow it. On the
// main thread.
func (l *launcher) redraw() { l.changed() }

// actions are what the menu offers for the result chosen, its primary
// action first (copy.md 2.2), then Hide from Search when it may be hidden
// (design.md 2.5), an app's Uninstall… the very last, after a separator,
// in red (design.md 2.5c).
func (l *launcher) actions() []action {
	as := l.rowActions()
	if len(as) == 0 {
		return as
	}
	if a, ok := l.hideAction(); ok {
		as = append(as, a)
	}
	if a, ok := l.uninstallAction(); ok {
		as = append(as, a)
	}
	return as
}

// rowActions are the menu's actions for the result chosen, but Hide from
// Search.
func (l *launcher) rowActions() []action {
	e, ok := l.current()
	if !ok {
		return nil
	}
	if e.calc {
		return l.calcActions()
	}
	if e.own != "" { // its primary action alone (design.md 2.5a)
		as := []action{{ownSymbol(l.own, e.own), primaryName(e), []string{"↩"}, l.primary, false}}
		if h, ok := entryHotkey(e); ok { // a note's item: and its hotkey (design.md 11.1)
			as = append(as, l.hotkeyActions(h, l.g.hotkeyLabel(h), e)...)
		}
		return as
	}
	if e.awake != awakeNone { // Start or Stop alone
		return []action{{awakeSymbol(e), primaryName(e), []string{"↩"}, l.primary, false}}
	}
	if e.action != "" { // Run, and its hotkey (design.md 2.9)
		as := []action{{"play", primaryName(e), []string{"↩"}, l.primary, false}}
		return append(as, l.hotkeyActions(actionHotkey(e.action), actionName(e.action), e)...)
	}
	if e.app != nil {
		app := *e.app
		as := []action{
			{"arrow.up.forward.app", locales.ActionOpen(), []string{"↩"}, l.primary, false},
			{"folder", locales.ActionShowInFinder(), []string{"⌘", "↩"}, l.secondary, false},
			{"doc.on.doc", locales.ActionCopyPath(), []string{"⌘", "⇧", "C"}, func() { l.copyPath(app) }, false},
		}
		h, _ := entryHotkey(e)
		as = append(as, l.hotkeyActions(h, app.Name, e)...)
		if sysIsRunning(app.ID) {
			as = append(as, action{"xmark.circle", locales.ActionQuitApp(app.Name), nil, func() {
				sysQuit(app.ID)
				l.hide()
			}, false})
		}
		return as
	}
	id := e.preset
	as := []action{
		{"apple.terminal", locales.ActionOpenInTerminal(), []string{"↩"}, l.primary, false},
		{"plus.square.on.square", locales.ActionNewTab(), []string{"⌘", "↩"}, l.secondary, false},
		{"pencil", locales.ActionEditPreset(), []string{"⌘", "E"}, func() { l.editPreset(id) }, false},
	}
	as = append(as, l.hotkeyActions(settings.Hotkey{Preset: id}, l.presetName(id), e)...)
	return append(as, action{"folder", locales.ActionShowFolder(), nil, func() {
		if j := presets.Find(l.g.presets, id); j >= 0 {
			l.hide()
			mygo.Shell.ShowItemInFolder(l.g.workDir(l.g.presets[j]))
		}
	}, false})
}

// menuDim reports whether the menu's actions can't be taken: the
// calculator's with no answer, all dimmed, as the card is now (the rates
// may come while the menu shows; design.md 2.3a).
func (l *launcher) menuDim() bool {
	e, ok := l.current()
	return ok && e.calc && !l.card(time.Now()).ok()
}

func (l *launcher) filterMenu() {
	l.menuShown = l.menuShown[:0]
	for i, a := range l.menuItems {
		if search.NewKey(a.label).Rank(l.menuQuery.Peek()) >= 0 {
			l.menuShown = append(l.menuShown, i)
		}
	}
	l.menuChosen = max(0, min(l.menuChosen, len(l.menuShown)-1))
}

func (l *launcher) runMenu(i int) {
	if i < 0 || i >= len(l.menuShown) {
		return
	}
	a := l.menuItems[l.menuShown[i]]
	if l.menuDim() {
		return
	}
	l.menuOpen = false
	l.input.Focus()
	a.run()
	l.redraw()
}

func (l *launcher) menuKey(key ui.TextKey) bool {
	if l.menuField != nil && l.menuField.Composing() {
		return false
	}
	defer l.redraw()
	l.filterMenu() // as in textKey: the keys typed before this one
	mods := key.Mods
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		l.closeMenu()
		return true
	case key.Key == ui.KeyEnter && mods == 0:
		l.runMenu(l.menuChosen)
		return true
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
		l.menuChosen = min(l.menuChosen+1, len(l.menuShown)-1)
		return true
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
		l.menuChosen = max(l.menuChosen-1, 0)
		return true
	}
	return false
}

func (l *launcher) actionsMenu(k tokens) {
	popupMenu(k, 1, 1).Style(style.Right(capsuleInset), style.Bottom(capsuleInset+capsuleHeight+8)).Children(func() {
		menuField(k, func() {
			f := ui.TextInputBase(l.menuQuery).
				Placeholder(locales.ActionsPlaceholder()).
				OnTextKey(l.menuKey).OnChange(func() {
				l.filterMenu()
				l.redraw()
			})
			f.Ref(&l.menuInput).Style(style.Grow(1), style.FontSize(13), style.CaretColor(style.Palette.Accent)).
				Label(locales.ActionsPlaceholder()).AutoFocus()
			l.menuField = f
		})
		menuItems(func() {
			ui.Show(l.of(func() bool { return len(l.menuShown) == 0 }), func() {
				ui.Text(locales.ActionsNoMatch()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Padding(8))
			})
			// The rows of the actions matching, by their index in the
			// menu's; all dimmed while the calculator's card has no
			// answer.
			dyn(&l.model, l.menuDim, func(dim bool) {
				ui.For(l.of(func() []int { return slices.Clone(l.menuShown) }), func(ai int) int { return ai }, func(ai int) {
					a := l.menuItems[ai]
					at := func() int { return slices.Index(l.menuShown, ai) }
					chosen := l.of(func() bool { return at() == l.menuChosen })
					run := func() { l.runMenu(at()) }
					if a.danger {
						// The rows it follows shown: a line between.
						ui.Show(l.of(func() bool { return at() > 0 }), func() { menuSeparator(k) })
						menuRowDanger(k, a.icon, a.label, a.caps, chosen, run)
						return
					}
					menuRowDim(k, a.icon, a.label, "", a.caps, chosen, dim, run)
				})
			})
		})
	})
}

// --- Acting ---

// primary opens the result chosen: an app, or a preset in the floating
// terminal (its tab, if it has one).
func (l *launcher) primary() { l.act(false) }

// secondary shows an app in Finder, or opens a preset in a new tab.
func (l *launcher) secondary() { l.act(true) }

func (l *launcher) act(second bool) {
	defer l.redraw()
	e, ok := l.current()
	if !ok {
		return
	}
	if e.calc {
		l.calcAct(second)
		return
	}
	if e.own != "" { // its primary action alone
		if second {
			return
		}
		if scored(e.own) {
			l.g.record(e.own, l.query.Peek())
		}
		if i := ownIndex(l.own, e.own); i >= 0 && l.own[i].run != nil {
			l.own[i].run()
		}
		return
	}
	if e.action != "" {
		if !second {
			l.g.record(l.currentID(), l.query.Peek())
			l.g.runAction(e.action, fromPanel, l.target.app.PID)
		}
		return
	}
	if e.awake != awakeNone {
		if second {
			return
		}
		l.awakeAct(e) // no usage: the rows keep their order (copy.md 18.1)
		return
	}
	l.g.record(l.currentID(), l.query.Peek())
	l.hide() // the keyboard goes back to the app the user was in first
	if e.app == nil {
		l.g.term.openPreset(e.preset, second)
		return
	}
	if second {
		mygo.Shell.ShowItemInFolder(e.app.Path)
		return
	}
	if err := mygo.Shell.LaunchApp(*e.app); err != nil {
		log.Printf("launching %s: %v", e.app.Name, err)
		l.show()
		l.say(locales.SearchOpenFailed(e.app.Name), true)
	}
}

func (l *launcher) copyPath(app mygo.InstalledApp) {
	mygo.Clipboard.WriteText(app.Path)
	l.say(locales.FooterPathCopied(), false)
}

func (l *launcher) editPreset(id string) {
	l.hide()
	l.g.editPreset(id)
}

// say shows a notice in the footer for a few seconds.
func (l *launcher) say(text string, danger bool) {
	l.notice, l.noticeDanger, l.announce = text, danger, true
	l.noticeAct = nil
	l.noticeGen++
	l.fadeNotice()
	l.redraw()
}

// sayAction shows what an action says in the footer (design.md 2.9):
// for a few seconds, but a notice with a button, until dismissed.
// Each anew, as Return is pressed again and again on Volume Up.
func (l *launcher) sayAction(n actionNotice) {
	l.notice, l.noticeDanger, l.announce = n.text, false, true
	l.noticeAct = &n
	l.noticeGen++
	switch {
	case n.long:
		l.fadeNoticeAfter(hiddenNoticeFor)
	case n.settings == "":
		l.fadeNotice()
	}
	l.redraw()
}

// fadeNotice clears the notice said last after a few seconds.
func (l *launcher) fadeNotice() { l.fadeNoticeAfter(noticeFor) }

// fadeNoticeAfter clears the notice said last after d.
func (l *launcher) fadeNoticeAfter(d time.Duration) {
	gen := l.noticeGen
	if l.win == nil { // drawn in a test
		return
	}
	time.AfterFunc(d, func() {
		l.win.Update(func() {
			if l.noticeGen == gen {
				l.notice, l.noticeAct = "", nil
				l.redraw()
			}
		})
	})
}

// --- Items ---

// ownItems are Gocast's own items, with the shortcuts as they are.
func (l *launcher) ownItems() []ownItem {
	return gocastItems(l.g.terminalKey, l.g.clipKey, gocastDo{
		clipboard: func() { l.openClip(true) },
		terminal:  func() { l.hide(); l.g.term.open() },
		addPreset: func() { l.hide(); l.g.addPreset() },
		settings:  func() { l.hide(); l.g.openSettings("") },
		quit:      mygo.App.Quit,
		update:    l.g.updates.readyVersion(),
		relaunch:  func() { l.g.updates.relaunch() }, // the panel stays, saying so (design.md 4.5)
		// The panel hides, the notes window shows (design.md 11.1).
		notes:          func() { l.hide(); l.g.notes.open(notesShow) },
		newNote:        func() { l.hide(); l.g.notes.open(notesNew) },
		searchNotes:    func() { l.hide(); l.g.notes.open(notesBrowse) },
		notesKey:       l.g.settings.Hotkey(settings.Hotkey{Note: settings.NoteOpen}),
		newNoteKey:     l.g.settings.Hotkey(settings.Hotkey{Note: settings.NoteNew}),
		searchNotesKey: l.g.settings.Hotkey(settings.Hotkey{Note: settings.NoteSearch}),
		addPresetKey:   l.g.settings.Hotkey(settings.Hotkey{Own: settings.OwnAddPreset}),
		settingsKey:    l.g.settings.Hotkey(settings.Hotkey{Own: settings.OwnSettings}),
	})
}

// rebuild makes the searchable items, the terminal presets then the apps,
// and finds the rows again, keeping the choice on its row.
func (l *launcher) rebuild() {
	defer l.redraw()
	// Keep the choice on its row as the apps come in, unless it is the
	// first row the user left as it was: the new first row takes it.
	was := ""
	if _, ok := l.chosenRow(); ok {
		was = l.rowKey(l.chosen)
	}
	first := l.chosen == l.firstRow() && !l.moved
	l.own = l.ownItems()
	l.items, l.entries = l.items[:0], l.entries[:0]
	now := time.Now()
	for _, p := range l.g.presets {
		id := "preset:" + p.ID
		it := search.NewItem(id, presetTitle(p), p.Command, "Terminal", "终端")
		it.Score = l.g.usage.Score(id, now)
		l.items = append(l.items, it)
		l.entries = append(l.entries, entry{preset: p.ID})
	}
	// Gocast's own items, by their titles in both languages, the
	// clipboard history also by the words users say for it (copy.md 2.2a,
	// 6.1).
	for _, o := range l.own {
		it := search.NewItem(o.id, o.label, ownSearchNames(o.id, l.g.updates.readyVersion())...)
		it.Score = l.g.usage.Score(o.id, now)
		l.items = append(l.items, it)
		l.entries = append(l.entries, entry{own: o.id})
	}
	// The actions, after the apps of the same match, by their names in
	// both languages and the other words of copy.md 15.
	for _, a := range sysact.Actions {
		id := actionPrefix + a.ID
		it := search.NewItem(id, actionName(a.ID), actionSearchNames(a.ID)...)
		it.Score = l.g.usage.Score(id, now)
		it.Tier = actionTier(a)
		l.items = append(l.items, it)
		l.entries = append(l.entries, entry{action: a.ID})
	}
	l.awakeItems(now)
	for i := range l.apps {
		app := &l.apps[i]
		id := "app:" + app.ID
		it := search.NewItem(id, app.Name, l.alts[i]...)
		it.Score = l.g.usage.Score(id, now)
		l.items = append(l.items, it)
		l.entries = append(l.entries, entry{app: app, place: l.places[i]})
	}
	l.itemAt = make(map[string]int, len(l.items))
	for i, it := range l.items {
		l.itemAt[it.ID] = i
	}
	if l.compact() {
		l.rows = l.find() // of the items as they are, for the panel to shrink with
		return
	}
	l.filtered = l.queryKey()
	l.rows = l.find()
	chosen := l.firstRow()
	if !first && was != "" {
		for i := range l.rows {
			if l.rowKey(i) == was {
				chosen = i
				break
			}
		}
	}
	l.choose(chosen)
}

// filter finds the rows of a new query, the first chosen: the results, or
// the suggestions under an empty one, first at the top (design.md 2.5a).
// The search bar alone keeps the rows it had, which the panel shrinks
// with.
func (l *launcher) filter() {
	defer l.sayUpdated() // once the footer shows, 已更新到 (design.md 4.5)
	if !l.empty() {
		l.expanded = false // cleared again, the search bar alone
	}
	if l.compact() {
		l.filtered = noQuery // expanded, it starts afresh
		return
	}
	if l.queryKey() == l.filtered {
		return
	}
	l.filtered = l.queryKey()
	l.moved = false
	l.menuOpen = false
	l.rows = l.find()
	l.choose(l.firstRow())
}

// queryKey is the query the rows are for: "" for an empty one.
func (l *launcher) queryKey() string {
	if l.empty() {
		return ""
	}
	return l.query.Peek()
}

// noQuery is l.filtered when no rows were found for the query.
const noQuery = "\x00"

// find returns the rows of the query: its results, or the suggestions and
// Gocast's own items for an empty one.
func (l *launcher) find() []panelRow {
	l.evalCalc()
	if l.empty() {
		return suggestionRows(suggested(l.ranked, padIDs(l.g.presets), l.suggestable), l.itemIndex, l.own, l.shownOwn)
	}
	// Those hidden left out (design.md 4.4).
	q := l.query.Peek()
	rows := l.awakeRows(l.withoutHidden(itemRows(search.Filter(l.items, q, l.g.usage.Choice(q, time.Now())))))
	if l.calcOn { // the calculator's card first (design.md 2.3a)
		rows = append([]panelRow{{calc: true, item: -1, own: -1}}, rows...)
	}
	return rows
}

// exists reports whether the item with the ID is there to open: an app
// still installed, a preset not deleted.
func (l *launcher) exists(id string) bool {
	if strings.HasPrefix(id, ownItemPrefix) {
		return ownIndex(l.own, id) >= 0
	}
	_, ok := l.itemAt[id]
	return ok
}

// itemIndex is the index of the search item with the ID, or -1.
func (l *launcher) itemIndex(id string) int {
	if i, ok := l.itemAt[id]; ok {
		return i
	}
	return -1
}

// load lists the installed apps and their other names on a goroutine, as
// at each show, where apps may have come or gone since.
func (l *launcher) load() {
	if l.loading {
		return
	}
	l.loading = true
	go func() {
		found, err := mygo.Shell.InstalledApps()
		if err != nil {
			log.Print(err)
		}
		type named struct {
			app  mygo.InstalledApp
			alts []string
			key  string
		}
		list := make([]named, len(found))
		locale := mygo.App.Locale()
		for i, app := range found {
			info := apps.Names(app.Path)
			alts := append([]string{app.Name}, info.Names...)
			// The name in the language the app shows, which the system's
			// name may not be (see apps.Info.Localized).
			if n := info.Localized(locale); n != "" {
				app.Name = n
			}
			list[i] = named{app, alts, search.SortKey(app.Name)}
		}
		// By name, Chinese names among the others by their pinyin.
		slices.SortStableFunc(list, func(a, b named) int { return strings.Compare(a.key, b.key) })
		// One of the copies of an app; apps of one name told apart by
		// their folders.
		all := make([]apps.App, len(list))
		for i, n := range list {
			all[i] = apps.App{ID: n.app.ID, Path: n.app.Path, Name: n.app.Name}
		}
		keep := apps.Unique(all)
		found = found[:0]
		alts := make([][]string, len(keep))
		kept := make([]apps.App, len(keep))
		for i, j := range keep {
			found = append(found, list[j].app)
			alts[i] = list[j].alts
			kept[i] = all[j]
		}
		places := apps.Places(kept)
		l.win.Update(func() {
			l.apps, l.alts, l.places, l.loading, l.loaded = found, alts, places, false, true
			l.rebuild()
			l.g.prefsChanged() // Settings › Clipboard shows the apps it ignores, Shortcuts the apps
		})
	}()
}

// --- Showing and hiding ---

// show shows the panel on the display with the pointer, its top a fifth of
// the way down: as it was if it hid less than 90 seconds ago, its query
// selected so that typing replaces it; else empty, with the suggestions
// (or its bar alone, as Settings › General asks).
func (l *launcher) show() {
	if l.win.IsVisible() {
		if l.clip.open {
			l.leaveClip()
		}
		l.input.Focus()
		return
	}
	// Where Cmd-Return pastes the calculator's answer, as the clipboard
	// view's (design.md 2.3a, 2.8.6): known before Gocast comes forward.
	l.target = pasteTarget{app: frontmostOther(), floating: l.g.term.focused()}
	l.checkWindows()
	l.iconsShown()
	l.g.calc.shown() // the region and number format, and the rates if due
	l.enterSearch(time.Now())
	l.calcChanged() // a query kept, in the region and with the rates as they are now
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	l.win.SetPosition(wa.X+(wa.Width-windowWidth)/2, wa.Y+wa.Height/5-marginTop)
	// The search field takes the focus as the panel shows (searchBar).
	l.win.Show()
	l.unveilLater()
	if l.g.loadPresets() {
		l.g.presetsChanged()
	}
	l.g.refreshAppHotkeys(false) // an app installed again
	l.load()
}

// veil makes the hidden window all but transparent: it keeps the last
// frame it drew, which AppKit shows as it orders the window in, until the
// frame of what it shows now draws, and unveils it. Not wholly
// transparent, AppKit still zooms it in as it shows.
func (l *launcher) veil() {
	l.veiled = true
	l.win.SetOpacity(0.004)
}

// unveil shows the panel, its frame drawn: what Core Animation holds of
// it goes to the window server first, or the frame before it would show.
func (l *launcher) unveil() {
	if l.veiled && l.shown {
		l.veiled = false
		flushAnimations()
		l.win.SetOpacity(1)
	}
}

// unveilLater unveils the panel shown should no frame of it draw.
func (l *launcher) unveilLater() {
	shows := l.shows
	time.AfterFunc(200*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if l.shows == shows {
				l.unveil()
			}
		})
	})
}

// enterSearch is show's state: all of it changes before the window
// shows, which then draws the search panel as its first frame.
func (l *launcher) enterSearch(now time.Time) {
	defer l.redraw()
	l.clip.open = false
	restore := restoring(l.hiddenAt, now)
	// The setting as the panel shows: switched while it shows, it does not
	// change (design.md 4.4).
	l.searchOnly = l.g.settings.SearchOnly
	l.shown = true
	l.shows++
	l.own = l.ownItems()
	// Ranked as it shows, the suggestions do not move until it shows again
	// with an empty query after 90 seconds (design.md 2.5a).
	if !restore || !l.empty() {
		l.ranked = l.g.usage.Ranked(now)
	}
	if !restore {
		l.query.Set("")
		l.filtered, l.rows, l.moved, l.expanded = noQuery, nil, false, false
		l.notice, l.noticeAct = "", nil
	}
	l.filter() // afresh; as they were, if restored
	l.selectAll = restore && l.query.Peek() != ""
	l.menuOpen = false
	l.stopRecorder()
	// The panel is made anew as it shows (view): at its size, without
	// animating to it, its list scrolled to the row chosen.
}

func (l *launcher) hide() {
	if !l.win.IsVisible() {
		return
	}
	l.leave(time.Now())
	l.win.Hide()
	l.veil()
	l.redraw()
}

// leave is hide's state: the search panel kept for 90 seconds, the
// clipboard view not (design.md 2.8.1); nothing drawn (see view).
func (l *launcher) leave(now time.Time) {
	if l.clip.open {
		l.clip.closed()
	} else {
		l.hiddenAt = now
	}
	l.menuOpen = false
	l.stopRecorder() // the recording void
	l.shown = false
}

// toggle shows or hides the search panel: from the clipboard view, it goes
// back to the search panel, empty (design.md 2.8.1).
func (l *launcher) toggle() {
	if l.win.IsVisible() && l.clip.open {
		l.leaveClip()
		return
	}
	if l.win.IsVisible() {
		l.hide()
	} else {
		l.show()
	}
}

// icon returns an app's icon, drawn for the sharpest display the first time
// it shows (a few milliseconds), and kept; nil while it can't be had (an
// app being installed), asked for again later (see iconCache).
func (l *launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
	return l.icons.get(app.Path, app.Path, func() *ui.Bitmap { return decodeIcon(app.Path, iconCell) })
}

// iconsShown is the panel showing, for the icons it and Settings keep: an
// app updated since gets its icon again, one without gets asked again.
func (l *launcher) iconsShown() {
	l.icons.shown()
	l.clip.icons.shown()
}

// presetTitle is a preset's name, or "Terminal" for one without.
func presetTitle(p presets.Preset) string {
	if strings.TrimSpace(p.Name) == "" {
		return locales.TermTabDefault()
	}
	return p.Name
}

// presetSubtitle says where and what a preset runs: "~/Projects/x · pi".
func (g *gocast) presetSubtitle(p presets.Preset) string {
	if strings.TrimSpace(p.Command) == "" {
		return locales.PresetSubtitleShell(g.shortDir(p))
	}
	return locales.PresetSubtitle(g.shortDir(p), p.Command)
}
