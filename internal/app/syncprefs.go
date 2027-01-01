package app

// syncprefs.go is Settings › Sync (settings-design.md 4.4, copy.md 28): the
// two things synced with iCloud, each a tile with its switch; how both stand
// together, while either is on (syncstate.go); and what goes where.

import (
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// The measures of the page (settings-design.md 4.4), in DIPs.
const (
	syncTileGap, syncTileRadius = 12, 16
	syncArtHeight               = 122 // the drawing, over the tile's name
	syncTileTextGap             = 6
	syncTileBottom              = 14
	syncTileFor                 = 180 * time.Millisecond // as it turns on or off
	syncOffOpacity              = 0.55

	syncStatusTop, syncNoteTop = 12, 14
	syncStatusPadY             = 9
	syncIconCell, syncIconGap  = 15, 7
	syncIconSize               = 12
	syncButtonGap              = 8

	paperW, paperH, paperRadius = 72, 84, 9
	paperOverlap                = 12
)

// syncCap are the keycaps of the second tile's drawing.
var syncCap = capSize{height: 52, radius: 12, edge: 2, gap: 8, glyph: 20, pad: 10, word: 15, wordPad: 30}

func (p *prefsWindow) syncPage(k tokens) {
	p.sayStatus()
	groupTitle(k, locales.SyncGroup(), "")
	ui.Row().Style(style.Gap(syncTileGap), style.Align(style.Stretch)).Children(func() {
		p.syncTile(k, p.on(&p.g.settings.SyncNotes, true), locales.SyncNotesName(), locales.SyncNotesHint(), locales.SyncNotesLabel(), p.g.setSync, func() { syncPapers(k) })
		p.syncTile(k, p.on(&p.g.settings.SyncSettings, true), locales.SyncSettingsName(), locales.SyncSettingsHint(), locales.SyncSettingsLabel(), p.g.setSyncSettings, func() {
			setCaps(k, syncCap, []string{"⌘", "Space"}, k.text)
		})
	})
	rows := p.of(p.statusRows)
	ui.Show(func() bool { return len(rows()) > 0 }, func() {
		card(k).Style(style.Margin(syncStatusTop, 0, 0, 0)).Children(func() {
			ui.For(rows, func(r statusRow) statusRow { return r }, func(r statusRow) { p.statusRow(k, r) })
		})
	})
	setNote(k, locales.SyncAbout(), locales.SyncAboutTried(), locales.SyncAboutStays()).Style(style.Margin(syncNoteTop, cardPadX, 0, cardPadX))
}

// syncTile is a tile of the page: its drawing, its name with the switch,
// named label, and what it takes in. Raised while on. Only the switch turns
// it: what it does to what is in iCloud is not to come of a click beside it.
func (p *prefsWindow) syncTile(k tokens, on *ui.Signal[bool], name, hint, label string, set func(bool), art func()) {
	c := ui.Current()
	moves := style.When(func() bool { return !c.Preferences().ReduceMotion },
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: syncTileFor}, Colors: true, Shadow: true, Opacity: true}))
	off := func() bool { return !on.Get() }
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.Radius(syncTileRadius), style.Padding(0, cardPadX, syncTileBottom, cardPadX),
		style.When(on.Get, lifted(k)), style.When(off, flat(k)), moves).Children(func() {
		ui.Box().Style(style.Height(syncArtHeight), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
			style.When(off, style.Opacity(syncOffOpacity)), moves).AccessHidden(true).Children(art)
		ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.Grow(1), style.Shrink(1))
			setSwitch(k, on, label).OnChange(func() { set(on.Peek()) })
		})
		noteText(k, hint).Style(style.Margin(syncTileTextGap, 0, 0, 0))
	})
}

// syncPapers is the first tile's drawing: two notes, the second over the
// edge of the first.
func syncPapers(k tokens) {
	ink := style.LightDark(style.RGBA(0, 0, 0, 0.16), style.RGBA(255, 255, 255, 0.30))
	paper := func(turn, left float32) {
		ui.Box().Style(style.Width(paperW), style.Height(paperH), style.NoShrink(true), style.Margin(0, 0, 0, left), style.Radius(paperRadius), style.Rotate(turn), style.Background(k.setCap),
			style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing}, style.BoxShadow{Y: 1, Blur: 2, Color: k.setShade2}, style.BoxShadow{Y: 5, Blur: 14, Color: k.setShade3})).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				color := pt.Theme().Resolve(ink)
				pt.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 11, W: 31, H: 6}, color, 3)
				for i, w := range []float32{52, 46, 52, 26} {
					pt.Fill(ui.Rect{X: r.X + 10, Y: r.Y + 26 + 9.3*float32(i), W: w, H: 3.5}, color, 1.75)
				}
			})
	}
	ui.Row().Children(func() {
		paper(-7, 0)
		paper(5, -paperOverlap)
	})
}

// statusRow is a row of the status card: its line, and whether it is the
// first.
type statusRow struct {
	statusLine
	first bool
}

func (p *prefsWindow) statusRows() []statusRow {
	p.on(&p.g.settings.SyncNotes, true).Get()
	p.on(&p.g.settings.SyncSettings, true).Get()
	var rows []statusRow
	for i, l := range p.g.statusLines() {
		rows = append(rows, statusRow{l, i == 0})
	}
	return rows
}

// statusRow is a row of the status card: its icon in the middle of the
// text's first line, the text, which wraps, and its buttons, always whole.
func (p *prefsWindow) statusRow(k tokens, l statusRow) {
	color := k.setText2
	if l.warn {
		color = k.setWarn
	}
	if !l.first {
		groupDivider(k)
	}
	setRow(rowStatus, syncStatusPadY).Children(func() {
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.Gap(syncIconGap), style.Align(style.Start)).Children(func() {
			ui.Box().Style(style.Width(syncIconCell), style.Height(noteLine), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).AccessHidden(true).Children(func() {
				if l.icon == spinnerIcon {
					ui.Spinner().Style(style.Width(syncIconSize), style.Height(syncIconSize), style.TextColor(color))
				} else {
					sfsymbols.Symbol(l.icon).Size(syncIconSize).Color(color)
				}
			})
			noteText(k, l.text).Style(style.TextColor(color), style.Shrink(1))
		})
		if l.buttons[0] == noStatusButton {
			return
		}
		ui.Row().Style(style.Gap(syncButtonGap), style.NoShrink(true)).Children(func() {
			for _, b := range l.buttons {
				if b != noStatusButton {
					setButton(k, b.label()).Style(style.NoShrink(true)).OnClick(func() { p.g.pressStatus(b) })
				}
			}
		})
	})
}
