package app

// The notes window's word that the sync stopped and only the user can make
// it go on (design.md 11.14, copy.md 25.3): a banner under the top bar,
// once per stop, then a small icon in the top bar for as long as it is
// stopped.

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/locales"
)

// The cloud's square in the banner and the top bar, for it to be as large
// as the symbol at 16 and 14 is in design.md 11.14's pictures: it is wide,
// and drawn to fit in its square, so smaller than the others at one size.
const (
	stopBannerCloud = 22
	stopIconCloud   = 19
)

// stopCloseGap is the gap from the banner's button to its ×.
const stopCloseGap = 6

// noteStop is whether the sync is stopped, and of this stop: how it stood,
// the banner closed, and read out.
type noteStop struct {
	stopped      bool
	why          notesync.State
	closed, said bool
}

// stopNames are the reasons as settings.json keeps them.
var stopNames = map[notesync.State]string{
	notesync.NoPermission: "noPermission",
	notesync.Lost:         "lost",
	notesync.NoDrive:      "noDrive",
	notesync.Full:         "full",
	notesync.Missing:      "missing",
}

// syncStands follows how the sync stands, as it is shown. Until it is
// synced, or off, it is not known if it goes on: neither the banner nor
// the icon shows, but the same stop after it is not a new one, nor after
// Gocast is opened again.
func (n *notesWindow) syncStands(st notesync.State) {
	if n == nil {
		return
	}
	was := n.stop
	switch {
	case st.NeedsUser():
		if was.why != st {
			n.stop = noteStop{closed: n.g.settings.SyncStopClosed == stopNames[st]}
			if !n.stop.closed {
				n.keepClosed("")
			}
		}
		n.stop.stopped, n.stop.why = true, st
	case st == notesync.Synced, st == notesync.Off && !n.g.settings.SyncNotes:
		n.stop = noteStop{}
		n.keepClosed("")
	default:
		n.stop.stopped = false
	}
	if n.stop != was {
		n.redraw()
	}
}

// stopBanner reports whether the banner shows: that of a note not saved
// goes first.
func (n *notesWindow) stopBanner() bool {
	return n.stop.stopped && !n.stop.closed && (n.cur == nil || !n.cur.failed)
}

// closeStop closes the banner, the icon in its place.
func (n *notesWindow) closeStop() {
	n.stop.closed = true
	n.keepClosed(stopNames[n.stop.why])
	n.redraw()
}

// keepClosed keeps why as the stop whose banner was closed.
func (n *notesWindow) keepClosed(why string) {
	if n.g.settings.SyncStopClosed != why {
		n.g.settings.SyncStopClosed = why
		n.g.saveSettings()
	}
}

// seeWhy opens Settings › Sync, which says why.
func (n *notesWindow) seeWhy() {
	n.closeStop()
	n.g.openSettings(pageSync)
}

// syncBanner draws the banner: the place and the look of a note not
// saved's (banner), in the warning color, its button not the main one's.
func (n *notesWindow) syncBanner(k tokens) {
	ui.Row().Style(s.Margin(4, 8, 0, 8), s.Radius(12), s.Background(k.keycap), s.Padding(10, 8, 10, 14), s.Align(s.Center), s.NoShrink(true)).
		Role(ui.RoleGroup).Label(locales.SyncBanner).Children(func() {
		sfsymbols.Symbol("exclamationmark.icloud").Size(stopBannerCloud).Color(k.warning)
		ui.Text(locales.SyncBanner).Style(s.FontSize(13), s.TextColor(k.text), s.Grow(1), s.Shrink(1), s.Margin(0, 16, 0, 10))
		clipButton(k, locales.SyncSeeWhy(), false, n.seeWhy).Style(s.NoShrink(true))
		closeButton(k, func() {
			n.closeStop()
			n.backToText()
		}).Style(s.Margin(0, 0, 0, stopCloseGap))
	})
}

// stopIcon draws the icon in the top bar, right of the close button, which
// opens Settings › Sync.
func (n *notesWindow) stopIcon(k tokens) {
	ui.Box().Style(s.Position(s.Absolute), s.Left(noteCloseLeft+noteButtonSize), s.Top((notesBarHeight-noteButtonSize)/2), s.Width(noteButtonSize), s.Height(noteButtonSize), s.Radius(noteButtonSize/2),
		s.Align(s.Center), s.Justify(s.Center), s.Pressed(s.Background(k.selection))).
		Role(ui.RoleButton).Label(locales.SyncStoppedTip).Tooltip(locales.SyncStoppedTip).OnClick(n.seeWhy).
		Children(func() { sfsymbols.Symbol("exclamationmark.icloud").Size(stopIconCloud).Color(k.warning) })
}

// closeButton is the × of a banner or a capsule that stays till it is
// closed: 10, in 24 to click (design.md 11.14), as the new version pill's.
func closeButton(k tokens, act func()) ui.Element {
	return ui.Box().Style(s.Width(pillDismissSize), s.Height(pillDismissSize), s.Radius(pillDismissSize/2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Pressed(s.Background(k.selection))).
		Role(ui.RoleButton).Label(locales.Dismiss).Tooltip(locales.Dismiss).OnClick(act).
		Children(func() { sfsymbols.Symbol("xmark").Size(10).Weight(sfsymbols.Semibold).Color(k.textOnGlass) })
}
