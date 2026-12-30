package app

// syncprefs.go is Settings › Notes (design.md 4.4, copy.md 25): the sync
// with iCloud, its switch and, while it is on, how it stands.

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/locales"
)

// The status row's measures (design.md 4.4), in DIPs.
const (
	syncRowHeight, syncRowPadY   = 40, 8
	syncIconCell, syncIconGap    = 15, 6
	syncLineHeight, syncIconSize = 17, 12
	syncButtonGap                = 8
)

// syncButtons are the buttons at the right of the status row.
type syncButtons int

const (
	syncNoButtons   syncButtons = iota
	syncFilesPane               // Open System Settings, at Files & Folders
	syncAccountPane             // the same, at Apple Account
	syncMissingPair             // Put Back in iCloud, Move to Trash Too
	syncRetry                   // Try Again
)

// syncLine is what the status row shows. settled is Syncing and Synced,
// between which a change is not read out.
type syncLine struct {
	icon    string // spinnerIcon for a spinner
	text    string
	warn    bool
	settled bool
	buttons syncButtons
}

// syncLineOf is what the status row shows of the sync, on (design.md 4.4's
// table).
func syncLineOf(s *syncShow) syncLine {
	if s.trashed > 0 {
		return syncLine{icon: "trash", text: locales.SyncTrashed(s.trashed)}
	}
	const warning = "exclamationmark.triangle"
	switch s.shown.State {
	case notesync.Asking:
		return syncLine{icon: "info.circle", text: locales.SyncAsking()}
	case notesync.Synced:
		return syncLine{icon: "checkmark.circle", text: locales.SyncSynced(), settled: true}
	case notesync.Offline:
		return syncLine{icon: "wifi.slash", text: locales.SyncOffline()}
	case notesync.NoPermission:
		return syncLine{icon: warning, text: locales.SyncNoPermission(), warn: true, buttons: syncFilesPane}
	case notesync.NoDrive:
		return syncLine{icon: warning, text: locales.SyncNoDrive(), warn: true, buttons: syncAccountPane}
	case notesync.Full:
		return syncLine{icon: warning, text: locales.SyncFull(), warn: true, buttons: syncAccountPane}
	case notesync.Missing:
		return syncLine{icon: warning, text: locales.SyncMissing(s.shown.Notes), warn: true, buttons: syncMissingPair}
	case notesync.Failed:
		return syncLine{icon: warning, text: locales.SyncFailed(), warn: true, buttons: syncRetry}
	}
	// Syncing, or just turned on, the sync not started yet.
	return syncLine{icon: spinnerIcon, text: locales.SyncSyncing(), settled: true}
}

func (p *prefsWindow) notesPage(k tokens) {
	p.sayNotesStatus()
	newGroup(k, func(g *group) {
		g.row(k, locales.SyncSwitch(), locales.SyncHint(), func() {
			ui.Switch(p.syncNotes, "").Label(locales.SyncSwitch()).OnChange(func() { p.g.setSync(p.syncNotes.Peek()) })
		})
		ui.Show(p.syncNotes.Get, func() {
			groupDivider(k)
			dyn(&p.model, func() syncLine { return syncLineOf(&p.g.sync) }, func(l syncLine) { p.syncStatusRow(k, l) })
		})
	})
}

// sayNotesStatus reads the status row out as it changes, but not between
// Syncing and Synced (copy.md 25.6); what changed while Settings was out
// of sight, once it shows again.
func (p *prefsWindow) sayNotesStatus() {
	c := ui.Current()
	type seen struct {
		line   syncLine // none while the sync is off
		hidden bool
	}
	hidden := c.WindowHidden()
	first, last := true, syncLine{}
	ui.Watch(p.of(func() seen {
		s := seen{hidden: hidden.Get()}
		if p.syncNotes.Get() {
			s.line = syncLineOf(&p.g.sync)
		}
		return s
	}), func(s, _ seen) {
		if s.hidden {
			return
		}
		if !first && s.line.text != "" && s.line.text != last.text && !(s.line.settled && last.settled) {
			c.Announce(s.line.text)
		}
		first, last = false, s.line
	})
}

// syncStatusRow is the status row: its icon in the middle of the text's
// first line, the text, which wraps, and its buttons, always whole.
func (p *prefsWindow) syncStatusRow(k tokens, l syncLine) {
	color := k.textSecondary
	if l.warn {
		color = k.warning
	}
	ui.Row().Style(style.MinHeight(syncRowHeight), style.Padding(syncRowPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.Shrink(1), style.Gap(syncIconGap), style.Align(style.Start)).Children(func() {
			ui.Box().Style(style.Width(syncIconCell), style.Height(syncLineHeight), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).AccessHidden(true).Children(func() {
				if l.icon == spinnerIcon {
					ui.Spinner().Style(style.Width(syncIconSize), style.Height(syncIconSize), style.TextColor(color))
				} else {
					sfsymbols.Symbol(l.icon).Size(syncIconSize).Color(color)
				}
			})
			ui.Text(l.text).Style(style.FontSize(12), style.FixedLineHeight(syncLineHeight), style.TextColor(color), style.Shrink(1))
		})
		button := func(label string, act func()) {
			ui.Button(label).Style(style.Height(24), style.FontSize(12), style.NoShrink(true)).OnClick(act)
		}
		if l.buttons == syncNoButtons {
			return
		}
		ui.Row().Style(style.Gap(syncButtonGap), style.NoShrink(true)).Children(func() {
			switch l.buttons {
			case syncFilesPane:
				button(locales.ClipOpenSettings(), func() { openSystemSettings(filesSettingsURL) })
			case syncAccountPane:
				button(locales.ClipOpenSettings(), func() { openSystemSettings(accountSettingsURL) })
			case syncMissingPair:
				button(locales.SyncPutBack(), p.g.putBackSync)
				button(locales.SyncTrashToo(), p.g.trashSync)
			case syncRetry:
				button(locales.NotesTryAgain(), p.g.retrySync)
			}
		})
	})
}
