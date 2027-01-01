package app

// Settings › Search & Shortcuts (settings-design.md 4.1, design.md 4.4,
// copy.md 19, 11.3): a tile for each of Gocast's own shortcuts, which a
// click records (hotkeytiles.go), over one list of all the search panel
// finds, and the rest that can have a shortcut, in fixed groups (Gocast,
// System & Window, Presets, System Apps, Other Apps), searched and
// filtered; each row records its own shortcut inline, and its switch says
// whether the search shows it. The page scrolls as a whole, its search
// field staying at the top.

import (
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/keepawake"
	"gocast/internal/search"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/internal/sysact"
	"gocast/locales"
)

// The measures of the list (settings-design.md 4.1).
const (
	hkRowHeight   = rowList
	hkTitleHeight = rowListTitle // a group's title
	hkRowRadius   = 10
	hkRowPad      = 10 // a row's padding, left and right
	hkListPad     = 4  // the list's block, around the list
	hkIcon        = 20
	hkIconRadius  = 6
	hkRecGap      = 12 // between the name and the recorder
	hkRecWidth    = 150
	hkRecHeight   = 30
	hkRecRadius   = 9
	hkRecPad      = 8  // in the recorder, at its left
	hkSwitchGap   = 16 // between the recorder and the switch
	hkSwitchW     = 32 // the small switch
	hkSwitchH     = 18
	hkDescLeft    = hkIcon + 10 // the line under a row, from the row's padding: under the name
	hkNoteHeight  = 52          // the line under Gocast's own in With Shortcut, none set
	hkExpandFor   = 120 * time.Millisecond
	hkTurnFor     = 160 * time.Millisecond // a group's arrow

	hkSearchHeight = 32
	hkSearchGap    = 10                                     // between the search field and the filter, and under them
	hkStuck        = 42                                     // where they stay as the page scrolls, from the window's top
	hkListTop      = hkStuck + hkSearchHeight + hkSearchGap // what shows of the list begins here then
)

// hkListWidth is a row's width: the page's content's, less
// the list card's padding.
const hkListWidth = pageWidth - 2*hkListPad

// hkNoteWidth is the widest a line of the list empty, or of the note
// under Gocast's own, is: 20 clear of either side (design.md 4.4).
const hkNoteWidth = hkListWidth - 2*20

// The filters of the list, in the segmented control's order.
const (
	hkFilterAll = iota
	hkFilterSet
	hkFilterHidden
)

// The kinds of row, which assistive technology reads.
const (
	hkGocast = iota
	hkApp
	hkPreset
	hkSystem
	hkWindow
)

// errSpotlightBusy: ⌘Space for the search panel while Spotlight has it,
// which the system's hot keys don't refuse (both would open).
var errSpotlightBusy = errors.New("spotlight has Cmd-Space")

// hkRow is a row of the list.
type hkRow struct {
	// id: "own:1" to "own:3", "note:" + item, "gocast:" + item, "app:"
	// + bundle ID, "preset:" + ID, "action:" + ID, "awake:" + item.
	id   string
	own  int             // 1 to 3 for Gocast's own shortcuts, by its row; else 0
	item settings.Hotkey // the others', but Quit Gocast's
	// noKeys: no recorder, Quit Gocast (design.md 4.4).
	noKeys bool
	kind   int
	group  string // one of settings.Groups
	// searchID is the search item the row's switch hides, "" for no
	// switch (the search panel's own shortcut).
	searchID string
	symbol   string // a Gocast row's or Keep Awake's, on a square
	name     string
	path     string // an app's bundle, "" for a preset or an app missing
	missing  bool   // an app not installed, kept for its hotkey
	match    search.Item
}

// hkLine is a line of the list: a group's title (row -1), a row, or
// the line under the rows (group ""); of the rows as made gen-th.
type hkLine struct {
	group string
	row   int
	gen   int
}

// hotkeyPage is the state of Settings › Search & Shortcuts.
type hotkeyPage struct {
	rows []hkRow // all, by group, in their order
	made string  // what rows were made of (hotkeyRowsOf)
	gen  int     // counts the times rows were made
	// matched are the rows the query and filter left as they last
	// changed, in order: a row changed since (its shortcut cleared,
	// shown again) stays until they change (design.md 4.4).
	matched []int
	lines   []hkLine // what the list shows: the groups' titles, their rows
	// folded are the groups collapsed while searching, which shows them
	// all: until the query changes, the settings' kept as they are.
	folded []string
	// none: With Shortcut, and no app or preset has one: a line says so
	// under Gocast's own, as the list's last row.
	// theme is the window's, for the switches: the list's has no accent.
	theme  func() *ui.Theme
	none   bool
	query  *ui.Signal[string]
	filter *ui.Signal[int]
	// chosen is the line chosen, -1 for none, sel its key (lineKey), the list's.
	chosen int
	sel    *ui.Signal[string]
	list   *ui.ListElement[hkLine, string]
	search ui.Element
	field  *ui.TextInputElement
	rec    hkRecording
	// view is what the page scrolls in, content what scrolls there, card the
	// list's block. held: the
	// search field was at the window's top as the list changed, and the page
	// stays as high as keeps it there.
	view, content, card ui.Element
	held                bool
	// boxes are the lines of the list made, by their keys: where they are.
	boxes map[string]ui.Element
	// resized counts the times a row's height changed, for the list to be
	// measured again (hotkeyList).
	resized *ui.Signal[int]
	// flash is the row pointed out (revealRow), glow how much of its fill
	// shows; reveal the one to point out once the page is laid out.
	flash, reveal string
	glow          *ui.Animated
	c             *ui.Context // the page's
	flashes       int
	// notes is what a row says under its name of a shortcut that does not
	// work as set, dismiss its ×; nil for nothing.
	notes   func(r *hkRow) hkNote
	dismiss func(r *hkRow)
	// say is read out, as sayN counts it.
	say  string
	sayN int
}

// newHotkeyPage is the page's state, empty.
func newHotkeyPage() hotkeyPage {
	return hotkeyPage{boxes: map[string]ui.Element{}, query: ui.NewSignal(""), filter: ui.NewSignal(hkFilterAll), sel: ui.NewSignal(""), resized: ui.NewSignal(0)}
}

// hkRecording is the recorder of a row, as it records.
type hkRecording struct {
	id   string // the row recording, "" for none
	tile bool   // its tile was clicked, not its row in the list: it alone records, and what is wrong shows under the tiles
	// mods are the modifiers held, shown before the key comes; pressed
	// the shortcut pressed last, refused with problem; movable when
	// another app's or preset's, from, has it, which Use Here moves.
	mods    ui.Modifiers
	pressed string
	problem string
	movable bool
	from    settings.Hotkey
}

// at reports whether the row with the ID records at its tile, or in the
// list.
func (rec *hkRecording) at(id string, tile bool) bool { return rec.id == id && rec.tile == tile }

func (p *prefsWindow) isRecording() bool { return p.hk.rec.id != "" }

// --- The rows ---

// hotkeyRowsOf is what the rows are made of: the apps the search panel
// found and the presets, which change them.
func (p *prefsWindow) hotkeyRowsOf() string {
	l := p.g.launcher
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(l.apps)))
	if len(l.apps) > 0 {
		b.WriteString(l.apps[0].Path) // the apps found again
		b.WriteString(l.apps[len(l.apps)-1].Path)
	}
	for _, ps := range p.g.presets {
		b.WriteString("\x00" + ps.ID + "\x01" + presetTitle(ps))
	}
	return b.String()
}

// makeHotkeyRows makes the rows, by group (design.md 4.4): Gocast's, in
// their order; the system's actions, Keep Awake's rows, the window's
// actions, in copy.md's order (Left Half, Right Half... together); the
// presets, the system's apps and the others, those with a hotkey the
// search panel does not know too, by name (Chinese names by their
// pinyin), as the search panel sorts them.
func (p *prefsWindow) makeHotkeyRows() []hkRow {
	g, l := p.g, p.g.launcher
	rows := make([]hkRow, 0, 9+len(g.presets)+len(l.apps)+len(sysact.Actions)+5)
	gocast := func(r hkRow) {
		r.kind, r.group = hkGocast, settings.GroupGocast
		names := ownSearchNames(r.searchID, "")
		if r.own > 0 {
			names = nil
		}
		r.match = search.NewItem(r.id, r.name, names...)
		rows = append(rows, r)
	}
	ownIDs := [4]string{"", "", termItemID, clipItemID} // the search panel's own has no item
	for r := 1; r <= 3; r++ {
		gocast(hkRow{id: "own:" + strconv.Itoa(r), own: r, name: shortcutLabel(r), searchID: ownIDs[r]})
	}
	// The notes' three after them, with no default (design.md 11.1,
	// copy.md 16.8).
	for _, item := range settings.NoteItems {
		gocast(hkRow{id: "note:" + item, item: settings.Hotkey{Note: item}, name: noteItemName(item),
			searchID: noteOwnID(item), symbol: ownSymbolOf(noteOwnID(item))})
	}
	for _, item := range settings.OwnItems {
		id, symbol := ownHotkeyItemID(item), "plus"
		if item == settings.OwnSettings {
			symbol = "gearshape"
		}
		gocast(hkRow{id: id, item: settings.Hotkey{Own: item}, name: ownHotkeyName(item), searchID: id, symbol: symbol})
	}
	gocast(hkRow{id: quitItemID, noKeys: true, name: locales.TrayQuit(), searchID: quitItemID, symbol: "power"})

	// The system's actions, Keep Awake's rows after them, then the
	// window's.
	action := func(a sysact.Action) {
		id, name, kind := actionPrefix+a.ID, actionName(a.ID), hkSystem
		if a.Kind == sysact.KindWindow {
			kind = hkWindow
		}
		rows = append(rows, hkRow{id: id, item: actionHotkey(a.ID), kind: kind, group: settings.GroupSystem, name: name,
			searchID: id, match: search.NewItem(id, name, actionSearchNames(a.ID)...)})
	}
	for _, a := range sysact.Actions {
		if a.Kind != sysact.KindWindow {
			action(a)
		}
	}
	en, zh := locales.In("en"), locales.In("zh-Hans")
	awakeNames := []string{en.AwakeTitle(), zh.AwakeTitle()}
	for _, item := range awakeHotkeyItems() {
		id, name := awakeItemID(item), awakeItemName(item)
		names := awakeNames
		if r, ok := awakeRequest(item); ok { // by their names in both languages too
			names = append([]string{keepawake.Words{Msgs: en}.Title(r, time.Time{}), keepawake.Words{Msgs: zh}.Title(r, time.Time{})}, names...)
		}
		rows = append(rows, hkRow{id: id, item: settings.Hotkey{Awake: item}, kind: hkSystem, group: settings.GroupSystem,
			name: name, searchID: id, symbol: "cup.and.saucer", match: search.NewItem(id, name, names...)})
	}
	for _, a := range sysact.Actions {
		if a.Kind == sysact.KindWindow {
			action(a)
		}
	}

	type keyed struct {
		row hkRow
		key string
	}
	var items []keyed
	add := func(r hkRow) { items = append(items, keyed{r, search.SortKey(r.name)}) }
	for _, ps := range g.presets {
		id, name := "preset:"+ps.ID, presetTitle(ps)
		add(hkRow{id: id, item: settings.Hotkey{Preset: ps.ID}, kind: hkPreset, group: settings.GroupPresets, name: name, searchID: id, match: search.NewItem(id, name)})
	}
	known := make(map[string]bool, len(l.apps))
	for i, a := range l.apps {
		known[a.ID] = true
		var alts []string
		if i < len(l.alts) {
			alts = l.alts[i]
		}
		id := "app:" + a.ID
		add(hkRow{id: id, item: settings.Hotkey{App: a.ID}, kind: hkApp, group: itemGroup(id, a.Path), name: a.Name, path: a.Path, searchID: id, match: search.NewItem(id, a.Name, alts...)})
	}
	for _, h := range g.settings.Hotkeys() {
		if h.App == "" || known[h.App] {
			continue
		}
		// Not among the apps the search panel found: installed elsewhere,
		// or gone (design.md 4.4: greyed, kept for its hotkey).
		r := hkRow{id: "app:" + h.App, item: h, kind: hkApp, path: sysAppPath(h.App)}
		r.missing = r.path == ""
		if r.missing {
			r.name = g.hotkeyLabel(h)
		} else {
			r.name = strings.TrimSuffix(filepath.Base(r.path), ".app")
		}
		r.searchID, r.group = r.id, itemGroup(r.id, r.path)
		r.match = search.NewItem(r.id, r.name)
		add(r)
	}
	slices.SortStableFunc(items, func(a, b keyed) int { return strings.Compare(a.key, b.key) })
	for _, group := range []string{settings.GroupPresets, settings.GroupSystemApps, settings.GroupOtherApps} {
		for _, it := range items {
			if it.row.group == group {
				rows = append(rows, it.row)
			}
		}
	}
	return rows
}

// syncHotkeyRows makes the rows again when the apps or presets changed
// (the apps found as the page shows, a preset renamed), keeping the query,
// the filter and the choice.
func (p *prefsWindow) syncHotkeyRows() {
	made := p.hotkeyRowsOf()
	if made == p.hk.made && p.hk.rows != nil {
		return
	}
	p.hk.made = made
	p.hk.rows = p.makeHotkeyRows()
	p.hk.gen++
	p.filterHotkeys(false)
}

// enterShortcuts starts the page afresh (design.md 4.4): All, the search
// field empty and focused, no row chosen till Down chooses the first, at
// the top.
func (p *prefsWindow) enterShortcuts() {
	p.stopRecording(false)
	p.hk.held, p.hk.flash, p.hk.reveal = false, "", ""
	p.hk.query.Set("")
	p.hk.filter.Set(hkFilterAll)
	p.hk.chosen = -1
	p.hk.sel.Set("")
	p.hk.made = ""
	p.syncHotkeyRows()
	p.scrollOf(pageShortcuts).ScrollTo(0, 0)
	p.hk.search.Focus()
}

// rowHidden reports whether the search leaves out the row's item.
func (p *prefsWindow) rowHidden(r *hkRow) bool {
	return r.searchID != "" && p.g.settings.Hidden(r.searchID, r.group)
}

// filterHotkeys finds the rows the query and the filter leave, in their
// order, and lays them out; with top, the first line chosen, at the top.
// The search panel's own shortcut, which has a tile and no switch, is
// among them only as it is searched for.
// A row whose hotkey was cleared under With Shortcut, or shown again
// under Hidden, stays until this runs again (design.md 4.4: it does not
// go from under the pointer).
func (p *prefsWindow) filterHotkeys(top bool) {
	h := &p.hk
	q := strings.TrimSpace(h.query.Peek())
	h.matched = h.matched[:0]
	h.folded = nil
	anySet := false
	for i := range h.rows {
		r := &h.rows[i]
		if r.own == 1 && q == "" {
			continue
		}
		accel := p.rowAccel(r)
		if r.own == 0 && accel != "" {
			anySet = true
		}
		switch h.filter.Peek() {
		case hkFilterSet:
			if r.own == 0 && accel == "" {
				continue
			}
		case hkFilterHidden:
			if !p.rowHidden(r) {
				continue
			}
		}
		if q != "" {
			if rank, _ := r.match.Rank(q); rank < 0 {
				continue
			}
		}
		h.matched = append(h.matched, i)
	}
	h.none = h.filter.Peek() == hkFilterSet && !anySet && len(h.matched) > 0
	p.layoutHotkeys()
	if top {
		p.chooseLine(0)
		p.listToTop()
	}
}

// collapsed reports whether the list shows the group collapsed: as the
// settings keep it, but all expanded while searching, unless collapsed
// since (design.md 4.4).
func (p *prefsWindow) collapsed(group string) bool {
	if strings.TrimSpace(p.hk.query.Peek()) != "" {
		return slices.Contains(p.hk.folded, group)
	}
	return p.g.settings.Collapsed(group)
}

// layoutHotkeys lays out the rows matched by group, under their titles,
// a group collapsed by its title alone, a group with none not at all;
// the choice stays on its line.
func (p *prefsWindow) layoutHotkeys() {
	h := &p.hk
	was := ""
	if h.chosen >= 0 && h.chosen < len(h.lines) {
		was = p.lineKey(h.chosen)
	}
	// Made anew, not over the list's: it compares them.
	lines := make([]hkLine, 0, len(h.lines))
	for _, group := range settings.Groups {
		at := len(lines)
		for _, i := range h.matched {
			if h.rows[i].group != group {
				continue
			}
			if len(lines) == at {
				lines = append(lines, hkLine{group: group, row: -1, gen: h.gen})
				if p.collapsed(group) {
					break
				}
			}
			lines = append(lines, hkLine{group: group, row: i, gen: h.gen})
		}
	}
	h.lines = lines
	if was != "" {
		// Its line gone with a group collapsed, none is chosen.
		h.chosen = -1
		h.sel.Set("")
		for i := range h.lines {
			if p.lineKey(i) == was {
				p.chooseLine(i)
				break
			}
		}
	}
	p.changed()
}

// chooseLine chooses the line at i, but the line under the rows: the last
// row then.
func (p *prefsWindow) chooseLine(i int) {
	h := &p.hk
	if i >= len(h.lines) {
		i = len(h.lines) - 1
	}
	h.chosen, h.flash = max(i, 0), ""
	h.sel.Set(p.lineKey(h.chosen))
	p.changed()
}

// showChoice scrolls the page as little as shows the line chosen, under
// the search field.
func (p *prefsWindow) showChoice() { p.showLine(p.hk.chosen, false) }

// groupCounts are how many rows of the group the list has, and how many
// of them the search leaves out (design.md 4.4).
func (p *prefsWindow) groupCounts(group string) (n, hidden int) {
	for _, i := range p.hk.matched {
		r := &p.hk.rows[i]
		if r.group != group {
			continue
		}
		n++
		if p.rowHidden(r) {
			hidden++
		}
	}
	return n, hidden
}

// toggleGroup collapses the group, or expands it, keeping it so in the
// settings; while searching, only until the query changes.
func (p *prefsWindow) toggleGroup(group string) {
	p.stopRecording(false)
	if strings.TrimSpace(p.hk.query.Peek()) != "" {
		if i := slices.Index(p.hk.folded, group); i >= 0 {
			p.hk.folded = slices.Delete(p.hk.folded, i, i+1)
		} else {
			p.hk.folded = append(p.hk.folded, group)
		}
	} else {
		p.g.settings.SetCollapsed(group, !p.g.settings.Collapsed(group))
		p.g.saveSettings()
	}
	p.layoutHotkeys()
	p.showChoice()
}

// setGroupFolded collapses or expands the group, if it is not so.
func (p *prefsWindow) setGroupFolded(group string, fold bool) {
	if p.collapsed(group) != fold {
		p.toggleGroup(group)
	}
}

// groupShown reports whether the search shows the group: not hidden
// whole.
func (p *prefsWindow) groupShown(group string) bool { return !p.g.settings.GroupHidden(group) }

// setRowShown shows the row's item in the search, or hides it, at once.
func (p *prefsWindow) setRowShown(r *hkRow, on bool) {
	if r.searchID == "" {
		return
	}
	p.g.setSearchHidden(r.searchID, r.group, !on)
	p.changed()
}

// setGroupShown shows the group in the search, or hides it whole, at
// once.
func (p *prefsWindow) setGroupShown(group string, on bool) {
	p.g.setGroupHidden(group, !on)
	p.changed()
}

// toggleShown turns the switch of the line chosen: its row's, or its
// group's (design.md 4.4: Space, the list focused).
func (p *prefsWindow) toggleShown() {
	h := &p.hk
	if h.chosen < 0 || h.chosen >= len(h.lines) {
		return
	}
	if r := p.hkRowAt(h.chosen); r != nil {
		p.setRowShown(r, p.rowHidden(r))
		return
	}
	group := h.lines[h.chosen].group
	p.setGroupShown(group, !p.groupShown(group))
}

// lineKey is what keeps the choice on its line: the row's ID, the
// group's for its title.
func (p *prefsWindow) lineKey(i int) string {
	if r := p.hkRowAt(i); r != nil {
		return r.id
	}
	if g, ok := p.hkTitleAt(i); ok {
		return "group:" + g
	}
	return "none"
}

// rowAccel is a row's shortcut, "" for none: Gocast's own as registered,
// else as the settings ask (the system refused it).
func (p *prefsWindow) rowAccel(r *hkRow) string {
	if r.own == 0 {
		return p.g.settings.Hotkey(r.item)
	}
	if k := *p.g.shortcutRows()[r.own].key; k != "" {
		return k
	}
	switch r.own {
	case 1:
		return p.g.settings.Launcher()
	case 2:
		return p.g.settings.Shortcut(2)
	}
	return p.g.settings.Shortcut(3)
}

// ownDefault is the default of one of Gocast's own shortcuts: ⌥⇧Space for
// the search panel while Spotlight has ⌘Space.
func (p *prefsWindow) ownDefault(row int) string {
	switch row {
	case 1:
		if p.g.spotlight {
			return settings.FallbackLauncherShortcut
		}
		return p.g.settings.DefaultShortcut(1)
	case 2:
		return settings.DefaultTerminalShortcut
	}
	return settings.DefaultClipboardShortcut
}

// typeLabel is the label of a row's kind: App, Preset, System, Window or
// Gocast.
func typeLabel(kind int) string {
	switch kind {
	case hkApp:
		return locales.SearchTagApp()
	case hkPreset:
		return locales.SearchTagPreset()
	case hkSystem:
		return locales.SearchTagSystem()
	case hkWindow:
		return locales.SearchTagWindow()
	}
	return locales.SearchTagGocast()
}

// groupName is the name of a group of settings.Groups (copy.md 19.2).
func groupName(group string) string {
	switch group {
	case settings.GroupSystem:
		return locales.GroupSystem()
	case settings.GroupPresets:
		return locales.GroupPresets()
	case settings.GroupSystemApps:
		return locales.GroupSystemApps()
	case settings.GroupOtherApps:
		return locales.GroupOtherApps()
	}
	return locales.GroupGocast()
}

// hkRowAt is the row shown at i, nil for a group's title or the line
// under the rows.
func (p *prefsWindow) hkRowAt(i int) *hkRow {
	if i < 0 || i >= len(p.hk.lines) || p.hk.lines[i].row < 0 {
		return nil
	}
	return &p.hk.rows[p.hk.lines[i].row]
}

// hkTitleAt is the group whose title shows at i, ok false for a row.
func (p *prefsWindow) hkTitleAt(i int) (group string, ok bool) {
	if i < 0 || i >= len(p.hk.lines) || p.hk.lines[i].row >= 0 {
		return "", false
	}
	return p.hk.lines[i].group, true
}

// hkRowByID is the row with the ID, nil if none.
func (p *prefsWindow) hkRowByID(id string) *hkRow {
	for i := range p.hk.rows {
		if p.hk.rows[i].id == id {
			return &p.hk.rows[i]
		}
	}
	return nil
}

// --- Recording ---

// startRecording records the shortcut of the row shown at i, choosing it,
// every global shortcut off meanwhile, so that pressing one reaches the
// recorder (design.md 4.4). One row records at a time.
func (p *prefsWindow) startRecording(i int) {
	if r := p.hkRowAt(i); r != nil && p.record(r, false) {
		p.chooseLine(i)
		p.showChoice()
	}
}

// record records the shortcut of a row, its tile clicked or not, unless it
// records there already or has no recorder.
func (p *prefsWindow) record(r *hkRow, tile bool) bool {
	if r.noKeys || p.hk.rec.at(r.id, tile) {
		return false
	}
	p.stopRecording(false)
	p.g.suspendShortcuts()
	p.hk.rec = hkRecording{id: r.id, tile: tile}
	if r.own > 0 {
		p.problem[r.own] = ""
	}
	p.changed()
	return true
}

// stopRecording ends the recording, the shortcuts on again; with back,
// the keyboard goes back to the search field.
func (p *prefsWindow) stopRecording(back bool) {
	if p.hk.rec.id == "" {
		return
	}
	p.hk.rec = hkRecording{}
	if p.g.suspended { // not resumed by the change that ended it
		p.g.resumeShortcuts()
	}
	if back {
		p.hk.search.Focus()
	}
	p.changed()
}

// recordKey takes every key while a row records: Escape alone cancels;
// Return moves the shortcut another has, when it may; a modifier shows as
// it is held; a shortcut is saved at once, or refused with why, the row
// recording on (design.md 4.4).
func (p *prefsWindow) recordKey(ev ui.InputEvent) bool {
	rec := &p.hk.rec
	r := p.hkRowByID(rec.id)
	if r == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyDown, ui.InputKeyUp:
	case ui.InputText, ui.InputCompose, ui.InputCommand:
		return true // nothing typed
	default:
		return false
	}
	if ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
		switch {
		case ev.Key == ui.KeyEscape:
			p.stopRecording(true)
			return true
		case ev.Key == ui.KeyEnter && rec.movable:
			p.useHere()
			return true
		}
	}
	pressed := shortcut.Pressed(ev)
	if pressed == "" || ev.Kind == ui.InputKeyUp { // a modifier, or a key let go
		rec.mods = ev.Mods
		if ev.Kind == ui.InputKeyDown && pressed == "" && ev.Mods != 0 {
			rec.problem, rec.pressed, rec.movable = "", "", false // pressing again: recording afresh
		}
		p.changed()
		return true
	}
	if ev.Repeat {
		return true
	}
	accel, ok := shortcut.FromEvent(ev)
	var err error
	switch {
	case !ok:
		err = errHotkeyInvalid
	case r.own > 0:
		err = p.setOwnShortcut(r.own, accel)
	default:
		err = p.g.setHotkey(r.item, accel)
	}
	if err == nil {
		p.stopRecording(true) // the change resumed the shortcuts
		return true
	}
	p.g.suspendShortcuts() // resumed, refused by the system: recording on
	rec.pressed, rec.mods = pressed, ev.Mods
	rec.problem, rec.movable, rec.from = p.recorderProblem(err)
	p.hk.say = r.name + listSep() + rec.problem
	p.hk.sayN++
	p.changed()
	return true
}

// setOwnShortcut makes accel the shortcut of one of Gocast's own rows, as
// setHotkey does an app's: refused when it is not one the recorder takes,
// another has it, Spotlight has it (⌘Space) or the system refuses it.
// Call it with the shortcuts suspended: they resume, unless it is refused
// before it is tried.
func (p *prefsWindow) setOwnShortcut(row int, accel string) error {
	n, ok := shortcut.Normalize(accel)
	if !ok || !shortcut.Valid(n) {
		return errHotkeyInvalid
	}
	own := p.g.ownShortcuts()
	own[row] = nil // its own: no conflict
	if o, ok := shortcutOwner(n, own, p.g.settings, settings.Hotkey{}); ok {
		return &hotkeyConflictError{o}
	}
	if row == 1 && shortcut.Same(n, settings.DefaultLauncherShortcut) && shortcut.SpotlightHasCmdSpace() {
		return errSpotlightBusy
	}
	return p.g.setShortcut(row, accel)
}

// recorderProblem is what a row says of a shortcut refused (copy.md 11.2,
// 11.3), and whether Use Here may move it from the other, from.
func (p *prefsWindow) recorderProblem(err error) (problem string, movable bool, from settings.Hotkey) {
	var ce *hotkeyConflictError
	switch {
	case errors.As(err, &ce) && ce.owner.row > 0:
		return locales.HotkeysUsedByGocast(shortcutLabel(ce.owner.row)), false, from
	case errors.As(err, &ce):
		return locales.ShortcutUsedFor(p.g.hotkeyLabel(ce.owner.item)), true, ce.owner.item
	case errors.Is(err, errShortcutTaken):
		return locales.HotkeyInUse(), false, from
	case errors.Is(err, errSpotlightBusy):
		return locales.ShortcutSpotlightBusy(), false, from
	}
	return locales.HotkeyNeedsModifier(), false, from
}

// useHere moves the shortcut another app or preset has to the row
// recording, which ends (copy.md 11.3: no confirmation, no notice); if
// the system refuses it, the row says so and records on.
func (p *prefsWindow) useHere() {
	rec := &p.hk.rec
	r := p.hkRowByID(rec.id)
	if r == nil || !rec.movable {
		return
	}
	var err error
	if r.own > 0 {
		err = p.g.takeHotkey(r.own, rec.from)
	} else {
		err = p.g.moveHotkey(rec.from, r.item)
	}
	if err != nil {
		p.g.suspendShortcuts()
		rec.problem, rec.movable = locales.HotkeyInUse(), false
		p.hk.say = r.name + listSep() + rec.problem
		p.hk.sayN++
		p.changed()
		return
	}
	p.stopRecording(true)
}

// clearRow clears the shortcut of a row: an app's or preset's goes, one
// of Gocast's own goes back to its default (design.md 4.4).
func (p *prefsWindow) clearRow(r *hkRow) {
	p.stopRecording(false)
	if r.noKeys {
		return
	}
	if r.own > 0 {
		p.resetShortcut(r.own)
		return
	}
	if p.g.settings.Hotkey(r.item) != "" {
		p.g.removeHotkey(r.item)
	}
	p.changed()
}

// resetShortcut gives one of Gocast's own shortcuts its default again,
// unless another has it or the system refuses it: the row says why then.
func (p *prefsWindow) resetShortcut(row int) {
	def := p.ownDefault(row)
	if shortcut.Same(def, p.rowAccel(&hkRow{own: row})) {
		return
	}
	p.g.suspendShortcuts()
	err := p.setOwnShortcut(row, def)
	if p.g.suspended {
		p.g.resumeShortcuts()
	}
	p.problem[row] = ""
	if err != nil {
		p.problem[row], _, _ = p.recorderProblem(err)
	}
	p.changed()
}

// --- Drawing ---

func (p *prefsWindow) shortcutsPage(k tokens) {
	c := ui.Current()
	h := &p.hk
	// The rows made again as the apps or presets change.
	ui.Watch(p.of(p.hotkeyRowsOf), func(string, string) { p.syncHotkeyRows() })
	ui.Show(p.of(func() bool { return !p.isRecording() }), func() {
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { h.search.Focus() })
		ui.Shortcut(ui.Cmd, ui.KeyBackspace, func() {
			if r := p.hkRowAt(h.chosen); r != nil {
				p.clearRow(r)
			}
		})
	})
	h.c = c
	h.glow = ui.NewAnimated(0, ui.Animation{Duration: flashFade})
	p.spotlightNotice(k)
	p.keyTiles(k)
	// As the page scrolls past it, the search field stays, the rows going
	// under it and the ground around it (searchCover has what is over it).
	// It begins 1 over the field, for the field's edge.
	const side = pageLeft
	ui.Row().Style(style.Position(style.Sticky), style.Top(hkStuck), style.ZIndex(1), style.NoShrink(true), style.Background(k.setGround),
		style.Margin(-1, -side, 0, -side), style.Padding(1, side, hkSearchGap, side), style.Gap(hkSearchGap), style.Align(style.Center)).Children(func() {
		p.hotkeySearch(k)
		setSegmented(k, h.filter, locales.HotkeysFilterAll(), locales.HotkeysFilterSet(), locales.HotkeysFilterHidden()).Label(locales.HotkeysFilter()).OnChange(func() {
			p.stopRecording(false)
			p.filterHotkeys(true)
		})
	})
	ui.Column().Style(style.NoShrink(true), style.MinHeight(p.of(func() float32 {
		if h.held {
			return h.view.Bounds().H - hkListTop - pageBottom
		}
		return 0
	}))).Children(func() {
		card(k).Ref(&h.card).Style(style.NoShrink(true), style.Padding(hkListPad)).Children(func() {
			ui.Show(p.of(func() bool { return len(h.lines) == 0 }), func() { p.hotkeysEmpty(k) }, func() { p.hotkeyList(k) })
		})
		setNote(k, locales.HotkeysIntro()).Style(style.NoShrink(true))
	})
	p.revealSoon()
	// What the recorder says, a problem, assistive technology reads.
	ui.Watch(p.of(func() int { return h.sayN }), func(int, int) {
		if h.say != "" {
			c.Announce(h.say)
			h.say = ""
		}
	})
}

// hotkeySearch is the search field over the list, a capsule (settings-
// design.md 4.1): a magnifying glass at its left, a button clearing it
// while it holds any.
func (p *prefsWindow) hotkeySearch(k tokens) {
	h := &p.hk
	ui.Row().Style(style.Grow(1), style.Shrink(1), style.Height(hkSearchHeight), style.Radius(hkSearchHeight/2), style.Background(k.setCard), style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing}),
		style.Padding(0, 10, 0, 12), style.Gap(7), style.Align(style.Center)).Children(func() {
		sfsymbols.Symbol("magnifyingglass").Size(13).Color(k.setText2)
		field := ui.TextInputBase(h.query).Placeholder(locales.HotkeysSearch()).OnTextKey(p.searchKey).OnChange(func() {
			p.stopRecording(false)
			p.filterHotkeys(true)
		})
		field.Ref(&h.search).Style(style.Grow(1), style.Shrink(1), style.FontSize(13), style.CaretColor(style.Palette.Accent)).Label(locales.HotkeysSearch()).AutoFocus()
		h.field = field
		// Out of assistive technology's way, as Escape empties the field
		// too (no copy for it).
		ui.Show(func() bool { return h.query.Get() != "" }, func() {
			ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).AccessHidden(true).OnClick(func() {
				h.query.Set("")
				p.filterHotkeys(true)
				h.search.Focus()
			}).Children(func() { sfsymbols.Symbol("xmark.circle.fill").Size(12).Color(k.textSecondary) })
		})
	})
}

// searchKey takes the keys of the search field that move the choice and
// act on it (design.md 4.4): Up and Down choose, Return records the row
// chosen, Cmd-Backspace clears its shortcut, Escape empties the field;
// none while the input method composes.
func (p *prefsWindow) searchKey(key ui.TextKey) bool {
	h := &p.hk
	if h.field != nil && h.field.Composing() {
		return false
	}
	switch {
	case key.Key == ui.KeyUp && key.Mods == 0:
		p.moveChoice(-1)
	case key.Key == ui.KeyDown && key.Mods == 0:
		p.moveChoice(1)
	case key.Key == ui.KeyEnter && key.Mods == 0:
		p.submitLine(h.chosen)
	case (key.Key == ui.KeyLeft || key.Key == ui.KeyRight) && key.Mods == 0 && key.Text() == "":
		// With nothing typed, no caret to move: the list's.
		p.foldKey(key.Key == ui.KeyLeft)
	case key.Key == ui.KeyBackspace && key.Mods == ui.Cmd:
		if r := p.hkRowAt(h.chosen); r != nil {
			p.clearRow(r)
		}
	case key.Key == ui.KeyEscape && key.Mods == 0:
		if key.Text() == "" {
			return true // already empty: nothing, the window stays
		}
		key.SetText("")
		h.query.Set("")
		p.filterHotkeys(true)
	default:
		return false
	}
	p.changed()
	return true
}

// submitLine is Return, or a double click, on the line at i: a group's
// title collapses or expands; a row records, if it may (design.md 4.4).
func (p *prefsWindow) submitLine(i int) {
	if g, ok := p.hkTitleAt(i); ok {
		p.toggleGroup(g)
		return
	}
	p.startRecording(i)
}

// foldKey is Left (fold) or Right on the line chosen (design.md 4.4): a
// group's title collapses or expands; Left on a row goes to its group's
// title.
func (p *prefsWindow) foldKey(fold bool) {
	h := &p.hk
	if g, ok := p.hkTitleAt(h.chosen); ok {
		p.setGroupFolded(g, fold)
		return
	}
	if !fold || h.chosen < 0 || h.chosen >= len(h.lines) {
		return
	}
	p.stopRecording(false)
	for i := h.chosen; i >= 0; i-- {
		if h.lines[i].row < 0 {
			p.chooseLine(i)
			p.showChoice()
			break
		}
	}
	p.changed()
}

// hkPage is how many lines Page Up and Page Down go.
const hkPage = 10

func (p *prefsWindow) moveChoice(d int) {
	h := &p.hk
	if len(h.lines) == 0 {
		return
	}
	p.chooseLine(min(max(h.chosen+d, 0), len(h.lines)-1))
	p.showChoice()
}

// hotkeysEmpty says why the list is empty, in its middle.
func (p *prefsWindow) hotkeysEmpty(k tokens) {
	text := p.of(func() string {
		if p.hk.filter.Get() == hkFilterHidden && strings.TrimSpace(p.hk.query.Get()) == "" {
			return locales.HiddenEmpty() // copy.md 19.4
		}
		return locales.HotkeysNoMatch()
	})
	ui.Column().Style(style.Height(2*rowListTwo), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 20)).Children(func() {
		ui.Text(text).Style(style.FontSize(13), style.TextColor(k.textSecondary), style.TextAlign(style.Center), style.MaxWidth(hkNoteWidth)).Role(ui.RoleStatus)
	})
}

// noneLine is the line under the rows saying none has a shortcut.
var noneLine = hkLine{row: -1}

// keyOf is a line's key in the list: its row's ID, its group's for its
// title.
func (p *prefsWindow) keyOf(ln hkLine) string {
	switch {
	case ln.row >= 0 && ln.row < len(p.hk.rows):
		return p.hk.rows[ln.row].id
	case ln.group != "":
		return "group:" + ln.group
	}
	return "none"
}

// lineIndex is the index of the line with the key, -1 for none.
func (p *prefsWindow) lineIndex(key string) int {
	for i := range p.hk.lines {
		if p.lineKey(i) == key {
			return i
		}
	}
	return -1
}

func (p *prefsWindow) hotkeyList(k tokens) {
	c := ui.Current()
	h := &p.hk
	// The window's theme, read here: in a row, it is the list's, whose
	// accent shows nothing.
	theme := ui.NewMemo(func() *ui.Theme { return c.Theme() })
	theme.Peek()
	h.theme = theme.Get
	accent := func() style.Color { return theme.Get().Accent }
	lines := p.of(func() []hkLine {
		if h.none {
			return append(slices.Clip(h.lines), noneLine)
		}
		return h.lines
	})
	// The rows draw their own choice (design.md 4.4). Up, Down
	// and Return move it from the search field too, which has the focus:
	// the chosen row stays in Gocast's selection, never MyGo's gray.
	ui.Themed(searchListTheme(k)).Style(style.Background(style.Transparent), style.NoShrink(true)).Children(func() {
		h.list = ui.List(lines, p.keyOf, func(ln hkLine, lr ui.ListRow) { p.hotkeyRow(k, ln, lr, accent) }).
			Select(h.sel).KeepAccent().RowLabel(p.lineLabel).
			OnActivate(func(ln hkLine) { p.submitLine(p.lineIndex(p.keyOf(ln))) }).
			// As high as its rows, in the page that scrolls; those out of
			// what shows of it are not made.
			MadeWhileShown(func(hkLine) bool { return true }).EstimatedRowHeight(hkRowHeight)
		h.list.OnChange(func() {
			// A click chose a line; not the line under the rows.
			i := p.lineIndex(h.sel.Peek())
			if i < 0 {
				i = len(h.lines) - 1
			}
			p.chooseLine(i)
			if r := p.hkRowAt(h.chosen); r == nil || !h.rec.at(r.id, false) {
				p.stopRecording(false)
			}
		})
		// As high as its rows as one grows or shrinks too, never scrolling
		// in itself: the list places a row's new height without its own
		// being measured again. A height changing does that, its least,
		// which is under a line's whatever it is.
		h.list.Style(style.MinHeight(func() float32 { return float32(h.resized.Get() % hkRowHeight) }))
		h.list.FocusRing(false) // the line chosen has it (lineFill)
		h.list.OnFocus(func(in bool) {
			if in && h.list.FocusVisible() { // by Tab: where the choice is, not the list's top
				if h.chosen < 0 { // which shows the focus
					p.chooseLine(0)
				}
				p.soon(func() bool { return true }, p.showChoice)
			}
		})
		// The list's keys (design.md 4.4): Space turns the switch of the
		// line chosen; Left and Right collapse and expand. Those that
		// choose are the page's: it scrolls, not the list.
		h.list.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 || p.isRecording() {
				return false
			}
			switch ev.Key {
			case ui.KeySpace:
				p.toggleShown()
			case ui.KeyLeft:
				p.foldKey(true)
			case ui.KeyRight:
				p.foldKey(false)
			case ui.KeyUp:
				p.moveChoice(-1)
			case ui.KeyDown:
				p.moveChoice(1)
			case ui.KeyPageUp:
				p.moveChoice(-hkPage)
			case ui.KeyPageDown:
				p.moveChoice(hkPage)
			case ui.KeyHome:
				p.moveChoice(-len(h.lines))
			case ui.KeyEnd:
				p.moveChoice(len(h.lines))
			default:
				return false
			}
			return true
		})
	})
}

// lineFill is the fill of a line of the list: chosen, under the pointer,
// or pointed out (revealRow).
func (p *prefsWindow) lineFill(k tokens, lr ui.ListRow, key string) style.Attr {
	return style.Of(
		style.Background(p.of(func() style.Color {
			if p.hk.flash == key {
				return alpha(k.setFill2, p.hk.glow.Get())
			}
			return chosenFill(k, lr.Selected())
		})),
		style.When(func() bool { return !lr.Selected() }, style.Hover(style.Background(k.setFill))),
		style.Dynamic(func() style.Attr {
			if lr.Selected() && p.hk.list.FocusVisible() {
				return style.Shadow(style.BoxShadow{Spread: 2.5, Color: p.hk.theme().Focus})
			}
			return style.Of()
		}))
}

// groupTitle draws a group's title (design.md 4.4): a line over it but
// over the first; the arrow, the name, how many rows, how many of them
// hidden; the group's switch. A click but on the switch collapses or
// expands it.
func (p *prefsWindow) groupTitle(k tokens, lr ui.ListRow, group string) {
	counts := p.of(func() [2]int {
		n, hidden := p.groupCounts(group)
		return [2]int{n, hidden}
	})
	turn := ui.AnimateTo(p.of(func() float32 {
		if p.collapsed(group) {
			return 0
		}
		return 90
	}), ui.Animation{Duration: hkTurnFor})
	col := ui.Column().Style(style.NoShrink(true))
	p.hk.boxes["group:"+group] = col
	col.Children(func() {
		ui.Show(func() bool { return lr.Index() > 0 }, func() {
			ui.Box().Style(style.Height(1), style.NoShrink(true), style.Margin(0, hkRowPad), style.Background(k.setLine)).AccessHidden(true)
		})
		ui.Row().Style(style.Height(hkTitleHeight), style.NoShrink(true), style.Padding(0, hkRowPad), style.Radius(hkRowRadius), style.Align(style.Center), p.lineFill(k, lr, "group:"+group)).
			OnClick(func() { p.toggleGroup(group) }).Children(func() {
			ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Rotate(turn.Get)).AccessHidden(true).Children(func() {
				sfsymbols.Symbol("chevron.right").Size(10).Weight(sfsymbols.Semibold).Color(k.setText2)
			})
			ui.Text(groupName(group)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1), style.Margin(0, 6, 0, 4)).AccessHidden(true)
			ui.Text(func() string {
				n := counts()
				s := strconv.Itoa(n[0])
				if n[1] > 0 && p.hk.filter.Get() != hkFilterHidden {
					s += " · " + locales.GroupHiddenCount(n[1])
				}
				return s
			}).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
			ui.Box().Style(style.Grow(1))
			p.smallSwitch(k, p.of(func() bool { return p.groupShown(group) }), func(on bool) { p.setGroupShown(group, on) },
				locales.GroupShowTip(), locales.GroupSwitchSpoken(groupName(group)))
		})
	})
}

// chosenFill is the fill of a line of the list, chosen or not.
func chosenFill(k tokens, chosen bool) style.Color {
	if chosen {
		return k.selection
	}
	return style.Transparent
}

// smallSwitch is a switch of the list, in the window's theme, for its
// accent: on as on says; turned, set gets it.
func (p *prefsWindow) smallSwitch(k tokens, on func() bool, set func(bool), tip, label string) {
	sig := ui.NewSignal(ui.Untrack(on))
	ui.Watch(on, func(v, _ bool) { sig.Set(v) })
	ui.Themed(p.hk.theme).Style(style.Background(style.Transparent), style.NoShrink(true)).Children(func() {
		setSmallSwitch(k, sig, label).Tooltip(tip).OnChange(func() { set(sig.Peek()) })
	})
}

// hkDesc is the line under a row: what it says, in the danger color for
// a problem, and whether Use Here moves the shortcut.
type hkDesc struct {
	text            string
	danger, movable bool
}

// hotkeyRow draws a line: a group's title, or a row: icon, name,
// recorder, switch; under it, while it records or something is wrong, a
// line saying so (design.md 4.4).
func (p *prefsWindow) hotkeyRow(k tokens, ln hkLine, lr ui.ListRow, accent func() style.Color) {
	h := &p.hk
	switch {
	case ln.row < 0 && ln.group != "":
		p.groupTitle(k, lr, ln.group)
		return
	case ln.row < 0:
		ui.Box().Style(style.Height(hkNoteHeight), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 20)).AccessHidden(true).Children(func() {
			ui.Text(locales.HotkeysNoneSet()).Style(style.FontSize(13), style.TextColor(k.textSecondary), style.TextAlign(style.Center), style.MaxWidth(hkNoteWidth))
		})
		return
	}
	r := &h.rows[ln.row]
	hovered := ui.NewSignal(false)
	hot := func() bool { return hovered.Get() || lr.Selected() }
	desc := p.of(func() hkDesc { return p.rowDesc(r, p.rowAccel(r), h.rec.at(r.id, false)) })
	note := p.of(func() hkNote {
		if h.rec.at(r.id, false) {
			return hkNote{}
		}
		return p.rowNote(r)
	})
	// The height of what is beside the recorder.
	line := func() float32 {
		if note().text != "" && desc().text == "" {
			return rowListTwo
		}
		return hkRowHeight
	}
	height := ui.AnimateTo(p.of(func() float32 { return p.rowHeight(r) }), ui.Animation{Duration: hkExpandFor})
	ui.Watch(height.Get, func(float32, float32) { h.resized.Set(h.resized.Peek() + 1) })
	box := ui.Column().Style(style.NoShrink(true), style.Padding(0, hkRowPad), style.Radius(hkRowRadius), style.Overflow(style.Clip), style.Height(height.Get), p.lineFill(k, lr, r.id)).OnHover(hovered.Set)
	h.boxes[r.id] = box
	switch {
	case r.missing:
		box.Tooltip(locales.HotkeysAppMissingTip())
	default:
		box.Tooltip(func() string { return note().tip })
	}
	box.Children(func() {
		ui.Row().Style(style.Height(line), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			p.rowIcon(k, r)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Margin(0, hkRecGap, 0, 10), style.Gap(1)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					name := ui.Text(r.name).Style(style.FontSize(13), style.FixedLineHeight(18), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1)).AccessHidden(true)
					beside := func(s string) {
						ui.Text(s).Style(style.FontSize(12), style.TextColor(k.setText2), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
					}
					switch {
					case r.missing:
						name.Style(style.TextColor(k.setText2))
						beside(locales.HotkeysAppMissing())
					case r.own == 1:
						ui.Show(p.of(func() bool { return p.g.spotlight }), func() { beside(locales.ShortcutSpotlightBusy()) })
					}
				})
				ui.DynamicOn(note, func(n hkNote) {
					if n.text != "" {
						noteText(k, n.text).Style(style.SingleLine(true), style.TextColor(n.color(k))).AccessHidden(true)
					}
				})
			})
			ui.Show(func() bool { return note().dismiss }, func() {
				p.iconButton(k, 20, "xmark", 10, dismissLabel(), false, func() { p.dismissNote(r) }).Style(style.Margin(0, 6, 0, 6-hkRecGap))
			})
			p.recorder(k, lr, r, hot, accent)
			// The switch, or its room (design.md 4.4: the search panel's
			// own shortcut has none).
			cell := ui.Box().Style(style.Width(hkSwitchW), style.Height(hkSwitchH), style.NoShrink(true), style.Margin(0, 0, 0, hkSwitchGap))
			if r.searchID != "" {
				cell.Children(func() {
					p.smallSwitch(k, p.of(func() bool { return !p.rowHidden(r) }), func(on bool) { p.setRowShown(r, on) },
						locales.RowShowTip(), locales.RowSwitchSpoken(r.name))
				})
			}
		})
		ui.DynamicOn(desc, func(d hkDesc) {
			if d.text == "" {
				return
			}
			color := k.setText2
			if d.danger {
				color = k.setDanger
			}
			up := float32(-2)
			if d.movable { // the button's edge clear of the row's
				up = -4
			}
			ui.Row().Style(style.NoShrink(true), style.Margin(up, 0, 0, hkDescLeft), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(d.text).Style(style.FontSize(12), style.TextColor(color), style.MaxLines(2), style.Shrink(1)).AccessHidden(true)
				if d.movable {
					ui.ButtonBase().Style(style.Height(20), style.Padding(0, 8), style.Radius(10), raised(k), style.TextColor(k.text), style.NoShrink(true),
						style.Hover(style.Background(k.setRaiseHover)), style.Pressed(style.Background(k.setRaisePress))).
						Label(locales.HotkeysUseHere()).KeepFocus().OnClick(p.useHere).Children(func() {
						ui.Text(locales.HotkeysUseHere()).Style(style.FontSize(12), style.SingleLine(true))
					})
				}
			})
		})
	})
}

// rowDesc is the line under a row: while it records, the hint or what is
// wrong with the shortcut pressed; else what stands wrong with its own,
// as one the system refused; no text for none.
func (p *prefsWindow) rowDesc(r *hkRow, accel string, recording bool) hkDesc {
	if recording {
		if rec := p.hk.rec; rec.problem != "" {
			return hkDesc{rec.problem, true, rec.movable}
		}
		return hkDesc{text: locales.ShortcutRecordingHint()}
	}
	if r.own > 0 {
		return hkDesc{text: p.standing(r.own), danger: true}
	}
	if p.rowNote(r).text != "" {
		return hkDesc{} // it says so
	}
	if st, ok := p.g.hotkeyStatus(r.item); ok && st == hotkeyTaken && accel != "" {
		return hkDesc{text: locales.HotkeyInUse(), danger: true}
	}
	return hkDesc{}
}

// descHeight is a row's height with the line under it: 56 for a line of
// text, 72 for two (design.md 4.4).
func (p *prefsWindow) descHeight(desc string, movable bool) float32 {
	width := float32(hkListWidth - hkRowPad - hkDescLeft - hkRowPad)
	if movable {
		width -= textWidth(locales.HotkeysUseHere(), 12) + 16 + 8
	}
	if textLines(desc, 12, width) > 1 {
		return 72
	}
	return rowListTwo
}

// rowHeight is how high a row is, or gets to be.
func (p *prefsWindow) rowHeight(r *hkRow) float32 {
	if d := p.rowDesc(r, p.rowAccel(r), p.hk.rec.at(r.id, false)); d.text != "" {
		return p.descHeight(d.text, d.movable)
	}
	if p.rowNote(r).text != "" && !p.hk.rec.at(r.id, false) {
		return rowListTwo
	}
	return hkRowHeight
}

// rowIcon is a row's icon, 20: the app's, else the system's generic
// application icon, faded for an app missing; a symbol on a square for
// a preset and Gocast's own; an action's, as the search panel's, scaled
// to 20 (design.md 4.4).
func (p *prefsWindow) rowIcon(k tokens, r *hkRow) {
	square := func(symbol string, size float32) {
		ui.Box().Style(style.Width(hkIcon), style.Height(hkIcon), style.Radius(hkIconRadius), style.Background(k.setFill2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).AccessHidden(true).
			Children(func() { sfsymbols.Symbol(symbol).Size(size).Color(k.text) })
	}
	switch {
	case r.own > 0:
		square([4]string{"", "magnifyingglass", "apple.terminal", "doc.on.clipboard"}[r.own], 11)
		return
	case r.symbol != "":
		square(r.symbol, 11)
		return
	case r.kind == hkPreset:
		square("apple.terminal.fill", 11)
		return
	case r.kind == hkSystem || r.kind == hkWindow:
		actionSquare(k, r.item.Action, hkIcon, hkIconRadius, 11, k.textSecondary)
		return
	}
	icon := p.of(func() *ui.Bitmap {
		b := p.g.launcher.clip.genericAppIcon(hkIcon)
		if r.path != "" {
			if icon := p.g.launcher.clip.fileIcon(r.path, hkIcon); icon != nil {
				b = icon
			}
		}
		return b
	})
	ui.DynamicOn(icon, func(b *ui.Bitmap) {
		look := style.Of(style.Width(hkIcon), style.Height(hkIcon), style.NoShrink(true), style.Opacity(missingOpacity(r)))
		if b == nil {
			ui.Avatar(r.name, nil).Style(look).AccessHidden(true)
			return
		}
		ui.Image(b).Style(look).AccessHidden(true)
	})
}

// missingOpacity is the opacity of a row's icon: 40% for an app missing.
func missingOpacity(r *hkRow) float32 {
	if r.missing {
		return 0.4
	}
	return 1
}

// hkNote is what a row says under its name of a shortcut that does not
// work as it is set (settings-design.md 6, copy.md 28.3): in the warning's
// color when warn, the keys dimmed then; with a × when dismiss. tip is its
// tooltip, spoken what assistive technology reads after the row's name and
// shortcut. No text for nothing to say.
type hkNote struct {
	text, tip, spoken string
	warn, dismiss     bool
}

func (n hkNote) color(k tokens) style.Color {
	if n.warn {
		return k.setWarn
	}
	return k.setText2
}

func (p *prefsWindow) rowNote(r *hkRow) hkNote {
	if p.hk.notes == nil || r.noKeys {
		return hkNote{}
	}
	return p.hk.notes(r)
}

// dismissLabel is what assistive technology calls its ×.
func dismissLabel() string { return locales.HotkeyGivenDismiss() }

func (p *prefsWindow) dismissNote(r *hkRow) {
	if p.hk.dismiss != nil {
		p.hk.dismiss(r)
	}
	p.changed()
}

// recorderLook is what a recorder shows, a row's or a tile's.
type recorderLook struct {
	accel     string
	recording bool
	problem   string
	pressed   string
	mods      ui.Modifiers
	faint     bool // the shortcut does not work here
}

// recorderLook is what the recorder of a row shows, its tile's or the
// list's: the one clicked alone records (settings-design.md 4.1).
func (p *prefsWindow) recorderLook(r *hkRow, tile bool) recorderLook {
	rec := &p.hk.rec
	l := recorderLook{accel: p.rowAccel(r), recording: rec.at(r.id, tile), faint: p.rowNote(r).warn}
	if l.recording {
		l.problem, l.pressed, l.mods = rec.problem, rec.pressed, rec.mods
	}
	return l
}

// caps are the keys it shows, and their color; none as it says something.
func (l recorderLook) caps(k tokens) ([]string, style.Color) {
	switch {
	case l.recording && l.problem != "":
		return shortcut.Caps(l.pressed), k.text
	case l.recording && l.mods != 0:
		return shortcut.ModifierCaps(l.mods), k.text
	case l.recording || l.accel == "":
		return nil, k.text
	case l.faint:
		return shortcut.Caps(l.accel), alpha(k.setText2, 0.75)
	}
	return shortcut.Caps(l.accel), k.text
}

// ring is the ring around a recorder as it records, width wide, on
// setRaise: in the danger color once what was pressed is refused.
func (l recorderLook) ring(k tokens, width float32, accent style.Color) style.Attr {
	if !l.recording {
		return style.Of()
	}
	if l.problem != "" {
		accent = k.setDanger
	}
	return style.Of(style.Background(k.setRaise), style.Shadow(style.BoxShadow{Spread: width, Color: accent}))
}

// fitCaps is the size of keycaps, smaller where caps would be wider than
// room.
func fitCaps(size capSize, caps []string, room float32) capSize {
	width := size.gap * float32(len(caps)-1)
	for _, c := range caps {
		glyph, pad := size.glyph, size.pad
		if len([]rune(c)) > 1 {
			glyph, pad = size.word, size.wordPad
		}
		width += max(size.height, textWidth(c, glyph)+2*pad)
	}
	f := room / width
	if f >= 1 {
		return size
	}
	return capSize{height: f * size.height, radius: f * size.radius, edge: size.edge, gap: f * size.gap,
		glyph: f * size.glyph, pad: f * size.pad, word: f * size.word, wordPad: f * size.wordPad}
}

// recorder is a row's recorder, 150 by 30 (settings-design.md 4.1): the
// keys of its shortcut, "Set Shortcut" without one, the keys held while it
// records; at its right, clear (an app's or preset's) or Reset to Default
// (Gocast's own). The keys are keyTaker's as it records.
func (p *prefsWindow) recorder(k tokens, lr ui.ListRow, r *hkRow, hot func() bool, accent func() style.Color) {
	if r.noKeys { // its room alone (design.md 4.4: Quit Gocast)
		ui.Box().Style(style.Width(hkRecWidth), style.Height(hkRecHeight), style.NoShrink(true))
		return
	}
	const button = 16
	look := p.of(func() recorderLook { return p.recorderLook(r, false) })
	b := ui.Row().Style(style.Width(hkRecWidth), style.Height(hkRecHeight), style.NoShrink(true), style.Radius(hkRecRadius), style.Padding(0, 7, 0, hkRecPad), style.Gap(4), style.Align(style.Center),
		style.When(func() bool { return !look().recording }, style.Hover(style.Background(k.setFill))),
		style.Dynamic(func() style.Attr { return look().ring(k, 2, accent()) }))
	b.OnClick(func() { p.startRecording(lr.Index()) })
	b.Children(func() {
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(look, func(l recorderLook) {
				caps, color := l.caps(k)
				if len(caps) > 0 {
					if r.missing && !l.recording {
						color = k.setText2
					}
					setCaps(k, fitCaps(capSmall, caps, hkRecWidth-hkRecPad-7-4-button), caps, color)
					return
				}
				s := locales.HotkeysSetShortcut()
				if l.recording {
					s = locales.ShortcutRecording()
				}
				ui.Text(s).Style(style.FontSize(12), style.TextColor(k.setText2), style.SingleLine(true)).AccessHidden(true)
			})
		})
		const (
			noButton = iota
			resetButton
			clearButton
		)
		which := func() int {
			l := look()
			switch {
			case l.recording:
			case r.own > 0 && !shortcut.Same(l.accel, p.ownDefault(r.own)):
				return resetButton
			case r.own == 0 && l.accel != "" && hot():
				return clearButton
			}
			return noButton
		}
		ui.DynamicOn(which, func(which int) {
			switch which {
			case resetButton:
				p.iconButton(k, button, "arrow.counterclockwise", 11, locales.ShortcutReset(), true, func() { p.clearRow(r) })
			case clearButton:
				p.iconButton(k, button, "xmark.circle.fill", 12, locales.HotkeysRemoveFor(r.name), false, func() { p.clearRow(r) })
			}
		})
	})
}

// iconButton is a button of a symbol alone, size by size, darker as it is
// pointed at and pressed.
func (p *prefsWindow) iconButton(k tokens, size float32, symbol string, symbolSize float32, label string, tip bool, act func()) ui.Element {
	hovered, pressed := ui.NewSignal(false), ui.NewSignal(false)
	b := ui.ButtonBase().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true)).
		Label(label).OnClick(act).OnHover(hovered.Set).OnPress(pressed.Set)
	if tip {
		b.Tooltip(label)
	}
	return b.Children(func() {
		liveSymbol(symbol, symbolSize, func() style.Color {
			if hovered.Get() || pressed.Get() {
				return k.text
			}
			return k.setText2
		})
	})
}

// lineLabel is what assistive technology reads of a line of the list.
func (p *prefsWindow) lineLabel(ln hkLine) string {
	p.tracked()
	if ln.row < 0 && ln.group == "" {
		return locales.HotkeysNoneSet()
	}
	return p.hotkeyRowLabel(p.lineIndex(p.keyOf(ln)))
}

// hotkeyRowLabel is what assistive technology reads of a row (copy.md
// 11.4): "Terminal, App, shortcut Option Command T"; "…, no shortcut";
// a missing app's; the row recording, or what is wrong with the shortcut
// pressed.
func (p *prefsWindow) hotkeyRowLabel(i int) string {
	sep := listSep()
	if g, ok := p.hkTitleAt(i); ok { // "System Apps, 38 items, 37 hidden, expanded" (copy.md 19.5)
		n, hidden := p.groupCounts(g)
		s := locales.GroupSpoken(groupName(g), n)
		if hidden > 0 && p.hk.filter.Peek() != hkFilterHidden {
			s += sep + locales.GroupHiddenCount(hidden)
		}
		if p.collapsed(g) {
			return s + sep + locales.GroupCollapsed()
		}
		return s + sep + locales.GroupExpanded()
	}
	if r := p.hkRowAt(i); r != nil {
		if p.hk.rec.at(r.id, false) {
			return p.recordingLabel(r)
		}
		return p.rowLabel(r)
	}
	return locales.HotkeysNoneSet()
}

// recordingLabel is hotkeyRowLabel of the row recording, in the list or
// at its tile.
func (p *prefsWindow) recordingLabel(r *hkRow) string {
	sep, rec := listSep(), &p.hk.rec
	switch {
	case rec.movable:
		return r.name + sep + locales.HotkeysUsedForSpoken(p.g.hotkeyLabel(rec.from))
	case rec.problem != "":
		return r.name + sep + rec.problem
	}
	return r.name + sep + locales.HotkeysRecordingSpoken()
}

// rowLabel is hotkeyRowLabel of a row not recording.
func (p *prefsWindow) rowLabel(r *hkRow) string {
	sep := listSep()
	accel, note := p.rowAccel(r), p.rowNote(r)
	s := r.name
	if !note.warn { // copy.md 28.6
		s += sep + typeLabel(r.kind)
	}
	if r.missing {
		s += sep + locales.HotkeysAppMissingSpoken()
	}
	switch {
	case r.noKeys:
	case accel == "":
		s += sep + locales.HotkeysNoShortcut()
	default:
		s += hotkeySpoken(accel)
	}
	if note.spoken != "" {
		s += sep + note.spoken
	}
	if p.rowHidden(r) { // copy.md 19.5
		s += sep + locales.RowHiddenSpoken()
	}
	return s
}

// The notices of the Shortcuts page.
const (
	noticeNone      = iota
	noticeSpotlight // Spotlight has ⌘Space: ⌥⇧Space stands in
	noticeSolved    // ⌘Space is the search panel's now
)

// noticeSolvedFor is how long "Now using ⌘Space" shows.
const noticeSolvedFor = 3 * time.Second

// spotlightNotice is the notice over the tiles, a card:
// that Spotlight has ⌘Space, with a button to System Settings and one to
// keep ⌥⇧Space; then, once the user freed ⌘Space, that the search panel
// has it, for a while (design.md 4.4). It fades as it goes.
func (p *prefsWindow) spotlightNotice(k tokens) {
	dyn(&p.model, func() int { return p.notice }, func(notice int) {
		if notice == noticeNone {
			return
		}
		block := card(k).Style(style.Direction(style.Horizontal), style.Padding(14), style.Gap(10), style.Margin(0, 0, 16, 0), style.NoShrink(true), style.Align(style.Start),
			style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, ExitDuration: 150 * time.Millisecond}))
		if notice == noticeSolved {
			block.Style(style.Align(style.Center)).Role(ui.RoleStatus).Children(func() {
				sfsymbols.Symbol("checkmark.circle.fill").Size(16).Color(k.success)
				ui.Text(locales.ShortcutSpotlightSolved()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text))
			})
			return
		}
		block.Role(ui.RoleGroup).Label(locales.ShortcutSpotlightTitle()).Children(func() {
			ui.Box().Style(style.Height(18), style.NoShrink(true), style.Justify(style.Center)).Children(func() { // the title's line
				sfsymbols.Symbol("exclamationmark.triangle").Size(14).Color(k.setWarn)
			})
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
				ui.Text(locales.ShortcutSpotlightTitle()).Style(style.FontSize(13), style.FixedLineHeight(18), style.FontWeight(500), style.TextColor(k.text)).Role(ui.RoleHeading)
				noteText(k, locales.ShortcutSpotlightBody())
				ui.Row().Style(style.Gap(8), style.Margin(8, 0, 0, 0)).Children(func() { // 10 under the text with the column's gap
					setButton(k, locales.ShortcutSpotlightOpen()).OnClick(func() {
						if err := mygo.Shell.OpenExternal(shortcut.SpotlightURL); err != nil {
							log.Printf("system settings: %v", err)
						}
					})
					setButton(k, locales.ShortcutSpotlightKeep()).OnClick(func() {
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
