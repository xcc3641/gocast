package app

// What is over the list of Settings › Search & Shortcuts, and how the page
// scrolls (settings-design.md 4.1): the tiles of Gocast's own shortcuts,
// which record as the list's rows do; the search field, which stays at the
// top; the row another window asks for, pointed out.

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/shortcut"
	"gocast/locales"
)

// The measures of the tiles.
const (
	hkTileGap    = 12
	hkTileHeight = 92
	hkTilePad    = 10 // the least beside the keys
	hkTilesUnder = 34 // from the tiles' names to the search field
	hkTileLine   = 17 // a line under a tile's name, which is in that room
)

// How long a row pointed out keeps its fill, and how long that takes to go;
// with less motion, it goes at once after both.
const (
	flashFor  = 900 * time.Millisecond
	flashFade = 700 * time.Millisecond
)

// hkTileWidth is how wide a tile is: all are in one row.
func hkTileWidth() float32 {
	n := float32(len(ownShortcuts))
	return (pageWidth - (n-1)*hkTileGap) / n
}

func ownRowID(row int) string { return "own:" + strconv.Itoa(row) }

// tileLine is the line under the name of the tile of one of Gocast's own
// shortcuts, no text for none: Spotlight has ⌘Space, or as its row's.
func (p *prefsWindow) tileLine(row int) hkNote {
	if p.g.spotlightHas(row) {
		return hkNote{text: locales.ShortcutSpotlightBusy(), spoken: locales.ShortcutSpotlightBusy()}
	}
	if r := p.hkRowByID(ownRowID(row)); r != nil {
		return p.rowNote(r)
	}
	return hkNote{}
}

// standing is what stands wrong with one of Gocast's own shortcuts, ""
// for nothing, or for what its row says already (rowNote).
func (p *prefsWindow) standing(row int) string {
	s := p.problem[row]
	if s == locales.ShortcutTaken() || s == locales.HotkeyInUse() {
		if r := p.hkRowByID(ownRowID(row)); r != nil && p.rowNote(r).warn {
			return ""
		}
	}
	return s
}

// tilesProblem is the line under the tiles: what is wrong with the
// shortcut pressed for one, or stands wrong with one.
func (p *prefsWindow) tilesProblem() hkDesc {
	if rec := &p.hk.rec; rec.tile {
		return hkDesc{text: rec.problem, danger: true, movable: rec.movable}
	}
	for _, row := range ownRows() {
		if s := p.standing(row); s != "" {
			return hkDesc{text: s, danger: true}
		}
	}
	return hkDesc{}
}

// keyTiles are the tiles of Gocast's own shortcuts, with what is wrong with
// one under them, down to the search field.
func (p *prefsWindow) keyTiles(k tokens) {
	ui.Row().Style(style.Gap(hkTileGap), style.Align(style.Start), style.NoShrink(true)).Children(func() {
		for _, row := range ownRows() {
			p.keyTile(k, row)
		}
	})
	problem := p.of(p.tilesProblem)
	height := ui.AnimateTo(func() float32 {
		d := problem()
		switch {
		case d.text == "":
			return 0
		case d.movable:
			return noteTop + buttonHeight
		}
		return noteTop + noteLine*float32(textLines(d.text, 12, pageWidth-2*cardPadX))
	}, ui.Animation{Duration: hkExpandFor})
	ui.Box().Style(style.Height(height.Get), style.NoShrink(true)).Children(func() {
		ui.DynamicOn(problem, func(d hkDesc) {
			if d.text == "" {
				return
			}
			ui.Row().Style(style.Margin(noteTop, cardPadX, 0, cardPadX), style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				noteText(k, d.text).Style(style.TextColor(k.setDanger), style.Shrink(1)).Role(ui.RoleStatus)
				if d.movable {
					setButton(k, locales.HotkeysUseHere()).Style(style.NoShrink(true)).KeepFocus().OnClick(p.useHere)
				}
			})
		})
	})
	// The names have room for a line under them: one having it pushes
	// nothing down.
	ui.Box().Style(style.NoShrink(true), style.Height(p.of(func() float32 {
		for _, row := range ownRows() {
			if p.tileLine(row).text != "" {
				return hkTilesUnder - hkTileLine
			}
		}
		return hkTilesUnder
	})))
}

// keyTile is the tile of one of Gocast's own shortcuts: its keys, which a
// click records anew; Reset to Default in its corner, where they are
// others, as it is pointed at or has the focus.
func (p *prefsWindow) keyTile(k tokens, row int) {
	h := &p.hk
	id, name := ownRowID(row), shortcutLabel(row)
	r := &hkRow{id: id, own: row, name: name, kind: hkGocast}
	look := p.of(func() recorderLook { return p.recorderLook(r, true) })
	recording := func() bool { return look().recording }
	line := p.of(func() hkNote { return p.tileLine(row) })
	label := p.of(func() string {
		if h.rec.at(id, true) {
			return p.recordingLabel(r)
		}
		s, accel := name, p.rowAccel(r)
		if accel == "" {
			s += listSep() + locales.HotkeysNoShortcut()
		}
		s += hotkeySpoken(accel)
		if n := line(); n.spoken != "" {
			s += listSep() + n.spoken
		}
		if problem := p.standing(row); problem != "" {
			s += listSep() + problem
		}
		return s
	})
	ui.Column().Style(style.Width(hkTileWidth()), style.NoShrink(true)).Children(func() {
		hovered := ui.NewSignal(false)
		cell := ui.Box().Style(style.Height(hkTileHeight), style.NoShrink(true)).OnHover(hovered.Set)
		cell.Children(func() {
			tile := ui.ButtonBase().Style(style.Width(style.Fill), style.Height(style.Fill), tileLook(k, recording),
				style.Dynamic(func() style.Attr { return look().ring(k, 2.5, style.Palette.Accent) })).
				Label(label).OnClick(func() { p.record(r, true) })
			tile.Tooltip(func() string { return line().tip })
			tile.Children(func() {
				if ownShortcuts[row-1].item == "" { // which has no row in the list to point out
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(setRadius),
						style.Background(p.of(func() style.Color {
							if h.flash != id {
								return style.Transparent
							}
							return alpha(k.setFill2, h.glow.Get())
						}))).PassThrough(true)
				}
				ui.DynamicOn(look, func(l recorderLook) {
					caps, color := l.caps(k)
					switch {
					case len(caps) > 0:
						setCaps(k, fitCaps(capBig, caps, hkTileWidth()-2*hkTilePad), caps, color)
					case l.recording:
						ui.Column().Style(style.Gap(2), style.Align(style.Center)).AccessHidden(true).Children(func() {
							ui.Text(locales.ShortcutRecording()).Style(style.FontSize(12.5), style.FixedLineHeight(18), style.FontWeight(500), style.TextColor(k.setText2), style.SingleLine(true))
							ui.Text(locales.ShortcutRecordingHint()).Style(style.FontSize(11.5), style.FixedLineHeight(17), style.TextColor(k.setText2), style.SingleLine(true))
						})
					default:
						ui.Text(locales.HotkeysSetShortcut()).Style(style.FontSize(12), style.TextColor(k.setText2), style.SingleLine(true)).AccessHidden(true)
					}
				})
			})
			const (
				noButton = iota
				resetButton
				dismissButton
			)
			which := p.of(func() int {
				switch {
				case recording():
				case line().dismiss:
					return dismissButton
				case !shortcut.Same(look().accel, p.ownDefault(row)):
					return resetButton
				}
				return noButton
			})
			ui.DynamicOn(which, func(which int) {
				corner := style.Of(style.Position(style.Absolute), style.Top(8), style.Right(8))
				switch which {
				case resetButton:
					p.iconButton(k, 20, "arrow.counterclockwise", 11, locales.ShortcutReset(), true, func() { p.clearRow(r) }).
						Style(corner, style.Opacity(func() float32 { return b2f(hovered.Get() || cell.FocusWithin()) }))
				case dismissButton:
					p.iconButton(k, 20, "xmark", 10, dismissLabel(), false, func() { p.dismissNote(r) }).Style(corner)
				}
			})
		})
		tileName(k, name, recording)
		ui.DynamicOn(line, func(n hkNote) {
			if n.text != "" {
				ui.Text(n.text).Style(style.FontSize(11.5), style.FixedLineHeight(hkTileLine), style.TextColor(n.color(k)), style.TextAlign(style.Center), style.MaxLines(2)).AccessHidden(true)
			}
		})
	})
}

// keyTaker has the focus, and takes every key, while a shortcut records
// (design.md 4.4: only Escape cancels; Return is Use Here, or a key alone);
// the focus going elsewhere cancels. It is out of what scrolls, which a row
// recording may be scrolled out of, or not be in the list.
func (p *prefsWindow) keyTaker() {
	h := &p.hk
	type place struct {
		id   string
		tile bool
	}
	dyn(&p.model, func() place { return place{h.rec.id, h.rec.tile} }, func(at place) {
		if at.id == "" {
			return
		}
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(1), style.Height(1)).
			Role(ui.RoleGroup).Label(p.of(func() string {
			if r := p.hkRowByID(at.id); r != nil {
				return p.recordingLabel(r)
			}
			return ""
		})).
			Focusable().FocusRing(false).AutoFocus().
			OnKey(func(ev ui.KeyEvent) bool { return p.recordKey(keyInput(ui.InputKeyDown, ev)) }).
			OnKeyUp(func(ev ui.KeyEvent) bool { return p.recordKey(keyInput(ui.InputKeyUp, ev)) }).
			OnFocus(func(in bool) {
				if !in && h.rec.at(at.id, at.tile) {
					p.stopRecording(false)
				}
			})
	})
}

// --- Scrolling ---

// listAt is where the first line of the list is in the page, from its top,
// as last laid out; 0 before it is.
func (p *prefsWindow) listAt() float32 {
	h := &p.hk
	if card := h.card.Bounds(); card.H > 0 {
		return card.Y - h.content.Bounds().Y + hkListPad
	}
	return 0
}

// stuckAt is how far the page is scrolled for the search field to stay.
func (p *prefsWindow) stuckAt() float32 { return p.listAt() - hkListPad - hkListTop }

// stuck reports whether the search field is at the window's top.
func (p *prefsWindow) stuck() bool {
	y := p.scrollOf(pageShortcuts).Y()
	return y > 0 && y >= p.stuckAt()
}

// searchCover is the ground over the search field as it stays, for the
// rows to go under.
func (p *prefsWindow) searchCover(k tokens) {
	ui.Show(p.of(p.stuck), func() {
		// Down to where the field's row begins; short of the bar the page
		// scrolls by, as the fade (pageFade).
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(12), style.Height(hkStuck-1), style.Background(k.setGround), style.ZIndex(1)).AccessHidden(true)
	})
}

// listToTop shows the list from its first line, if the page is scrolled
// past that: the search field stays where it is.
func (p *prefsWindow) listToTop() {
	if p.stuck() {
		p.hk.held = true
		p.scrollOf(pageShortcuts).ScrollTo(0, p.stuckAt())
	}
}

// lineHeight is how high the line at i is.
func (p *prefsWindow) lineHeight(i int) float32 {
	switch r := p.hkRowAt(i); {
	case r != nil:
		return p.rowHeight(r)
	case i == 0:
		return hkTitleHeight
	}
	return hkTitleHeight + 1 // with the line over it
}

// lineAt is where the line at i is in the page, from its top; not sure, as
// the list takes the lines it has not made to be, where the line is not made.
func (p *prefsWindow) lineAt(i int) (at float32, sure bool) {
	h := &p.hk
	if i < 0 {
		return 0, false
	}
	if b := h.boxes[p.lineKey(i)].Bounds(); b.H > 0 {
		return b.Y - h.content.Bounds().Y, true
	}
	at = p.listAt()
	for j := range i {
		at += p.lineHeight(j)
	}
	return at, false
}

// soon does what do does once the page is laid out again and ready, if it
// gets to be.
func (p *prefsWindow) soon(ready func() bool, do func()) {
	const frame, tries = 16 * time.Millisecond, 30
	c, n := p.hk.c, 0
	var again func()
	again = func() {
		if n++; ready() {
			do()
		} else if n < tries {
			c.After(frame, again)
		}
	}
	c.After(frame, again)
}

// showLine scrolls the page as little as shows the line at i of the list
// whole, under the search field as it stays; with middle, to the middle.
func (p *prefsWindow) showLine(i int, middle bool) {
	h := &p.hk
	if p.listAt() == 0 || i < 0 || i >= len(h.lines) {
		return
	}
	top, sure := p.lineAt(i)
	if !sure { // about there: then, the line made, as it is
		key := p.lineKey(i)
		p.soon(func() bool {
			_, sure := p.lineAt(p.lineIndex(key))
			return sure
		}, func() { p.showLine(p.lineIndex(key), middle) })
	}
	s, view, height := p.scrollOf(pageShortcuts), h.view.Bounds(), p.lineHeight(i)
	y := view.Y - h.content.Bounds().Y
	if _, to, ok := s.Target(); ok {
		y = to
	}
	from, to := top-hkListTop-hkListPad, top+height+hkListPad-view.H
	switch {
	case middle:
		y = top + height/2 - (hkListTop+view.H)/2
	case y > from:
		y = from
	case y < to:
		y = to
	default:
		return
	}
	s.ScrollTo(0, max(y, 0))
}

// revealRow shows the row with the ID in the middle of the list, and points
// it out: its group expanded, all of the rows listed. The search panel's
// own shortcut is shown by its tile. Show the page first.
func (p *prefsWindow) revealRow(id string) {
	h := &p.hk
	p.stopRecording(false)
	p.syncHotkeyRows()
	r := p.hkRowByID(id)
	if r == nil {
		return
	}
	h.query.Set("")
	h.filter.Set(hkFilterAll)
	if p.g.settings.Collapsed(r.group) {
		p.g.settings.SetCollapsed(r.group, false)
		p.g.saveSettings()
	}
	p.filterHotkeys(false)
	h.reveal = id
	if h.card.Valid() { // else as the page is made
		p.revealSoon()
	}
}

// revealSoon points out the row revealRow was asked for, once the page is
// laid out.
func (p *prefsWindow) revealSoon() {
	h := &p.hk
	if h.reveal == "" {
		return
	}
	p.soon(func() bool { return h.card.Bounds().H > 0 }, func() {
		if id := h.reveal; id != "" {
			h.reveal = ""
			p.pointOut(id)
		}
	})
}

func (p *prefsWindow) pointOut(id string) {
	h := &p.hk
	c := h.c
	if i := p.lineIndex(id); i >= 0 {
		p.chooseLine(i)
		p.showLine(i, true)
	} else {
		p.scrollOf(pageShortcuts).ScrollTo(0, 0)
	}
	h.flash = id
	h.flashes++
	n := h.flashes
	h.glow.Jump(1)
	wait, still := flashFor, c.Preferences().ReduceMotion
	if still {
		wait += flashFade
	}
	c.After(wait, func() {
		switch {
		case h.flashes != n:
		case still:
			h.glow.Jump(0)
		default:
			h.glow.Set(0)
		}
	})
	p.changed()
}
