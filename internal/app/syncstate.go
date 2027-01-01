package app

// What Settings › Sync says of both syncs, the notes' and that of the
// shortcuts and settings (copy.md 28.2, settings-design.md 4.4): each is
// paced on its own (syncShow) and fails on its own; what stops both is said
// once, and Synced only of both.

import (
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/internal/setsync"
	"gocast/locales"
)

// statusButton is a button of a status line: label names it, and
// pressStatus does what it does.
type statusButton int

const (
	noStatusButton  statusButton = iota
	allowICloud                  // Allow Access…, to iCloud Drive
	openFilesPane                // Open System Settings, at Files & Folders
	openAccountPane              // the same, at Apple Account
	putBackNotes                 // Put Back in iCloud
	trashNotesToo                // Move to Trash Too
	retryNotes                   // Try Again, each for its own sync
	retrySettings
	showBackup   // Show in Finder: what this Mac had before
	reopenToRead // Relaunch Gocast, which may have iCloud Drive read again
)

func (b statusButton) label() string {
	switch b {
	case allowICloud:
		return locales.SyncAllow()
	case openFilesPane, openAccountPane:
		return locales.ClipOpenSettings()
	case putBackNotes:
		return locales.SyncPutBack()
	case trashNotesToo:
		return locales.SyncTrashToo()
	case retryNotes, retrySettings:
		return locales.NotesTryAgain()
	case showBackup:
		return locales.ActionShowInFinder()
	case reopenToRead:
		return locales.SyncReopen()
	}
	return ""
}

// sysReveal shows a file in Finder.
var sysReveal = func(path string) { mygo.Shell.ShowItemInFolder(path) }

func (g *gocast) pressStatus(b statusButton) {
	switch b {
	case allowICloud:
		g.askICloud()
	case openFilesPane:
		openSystemSettings(filesSettingsURL)
	case openAccountPane:
		openSystemSettings(accountSettingsURL)
	case putBackNotes:
		g.putBackSync()
	case trashNotesToo:
		g.trashSync()
	case retryNotes:
		g.retrySync()
	case retrySettings:
		g.steerSettingsSync(true, settingsSync.Check)
	case showBackup:
		if dir := g.setNews().Backup; dir != "" {
			sysReveal(dir)
		}
	case reopenToRead:
		g.reopenToRead()
	}
}

// reopenedToReadArg tells a Gocast that the button Relaunch Gocast of
// Settings › Sync opened it: it shows that page again.
const reopenedToReadArg = "--relaunched-to-sync"

var (
	sysReopenedToRead = func() bool { return slices.Contains(os.Args[1:], reopenedToReadArg) }
	sysReopenToRead   = func() { mygo.App.Relaunch(reopenedToReadArg) }
	// sysConfirmReopen asks before commands stop with Gocast.
	sysConfirmReopen = func() bool {
		mygo.App.Focus()
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Message:       locales.SyncReopenTitle(),
			Detail:        locales.ConfirmTerminalsStop(),
			Buttons:       []string{locales.UpdateRelaunch(), locales.Cancel()},
			DefaultButton: 1,
			CancelButton:  1,
		})
		return err == nil && r.Button == 0
	}
)

// reopenToRead quits Gocast and opens it again, asking first where that ends
// commands of the floating terminal.
func (g *gocast) reopenToRead() {
	if g.term == nil || !g.term.runsHere() || sysConfirmReopen() {
		sysReopenToRead()
	}
}

// statusLine is a line of the status card: its icon, an SF Symbol or
// spinnerIcon, its text, in the warning's color when warn, and up to two
// buttons. settled is Syncing and Synced, between which a change is not
// read out.
type statusLine struct {
	icon, text string
	warn       bool
	settled    bool
	once       bool // for one visit of the page (leftSyncPage)
	buttons    [2]statusButton
}

// statusLines are the lines of the status card, none with both syncs off.
func (g *gocast) statusLines() []statusLine {
	var on []notesync.State
	notes, set := notesync.Off, notesync.Off
	shown := func(s *syncShow) notesync.State {
		st := s.shown.State
		if st == notesync.Off {
			st = notesync.Syncing // just turned on, the sync not started yet
		}
		return st
	}
	if g.settings.SyncNotes {
		notes = shown(&g.sync)
		on = append(on, notes)
	}
	if g.settings.SyncSettings {
		if set = shown(&g.settingsShow); set == notesync.Missing {
			set = notesync.Syncing // the notes' sync asks what became of the folder
		}
		on = append(on, set)
	}
	if len(on) == 0 {
		return nil
	}
	any := func(st notesync.State) bool { return slices.Contains(on, st) }
	const warning = "exclamationmark.triangle"
	warn := func(text string, buttons ...statusButton) statusLine {
		l := statusLine{icon: warning, text: text, warn: true}
		copy(l.buttons[:], buttons)
		return l
	}
	// What stops both, alone.
	switch {
	case any(notesync.NoDrive):
		return []statusLine{warn(locales.SyncNoDrive(), openAccountPane)}
	case g.cloudAsk.asking:
		return []statusLine{{icon: "info.circle", text: locales.SyncAsking()}}
	case any(notesync.Lost):
		return []statusLine{warn(locales.SyncLost(), reopenToRead)}
	case any(notesync.NoPermission) && sysReopenedToRead():
		return []statusLine{warn(locales.SyncStillLost(), openFilesPane)}
	case any(notesync.NoPermission) && g.cloudAsk.failed:
		return []statusLine{warn(locales.SyncNoPermission(), openFilesPane)}
	case any(notesync.NoPermission):
		return []statusLine{warn(locales.SyncRefused(), allowICloud)}
	case any(notesync.Full):
		return []statusLine{warn(locales.SyncFull(), openAccountPane)}
	}
	// What one of them has to say, the notes' first.
	var lines []statusLine
	switch {
	case notes != notesync.Off && g.sync.trashed > 0:
		lines = append(lines, statusLine{icon: "trash", text: locales.SyncTrashed(g.sync.trashed)})
	case notes == notesync.Missing:
		lines = append(lines, warn(locales.SyncMissing(g.sync.shown.Notes), putBackNotes, trashNotesToo))
	case notes == notesync.Failed:
		lines = append(lines, warn(locales.SyncFailed(), retryNotes))
	}
	if set == notesync.Failed {
		lines = append(lines, warn(locales.SyncSettingsFailed(), retrySettings))
	}
	if len(lines) == 0 {
		switch {
		case any(notesync.Asking):
			lines = append(lines, statusLine{icon: "info.circle", text: locales.SyncAsking()})
		case any(notesync.Offline):
			lines = append(lines, statusLine{icon: "wifi.slash", text: locales.SyncOffline()})
		case any(notesync.Syncing):
			lines = append(lines, statusLine{icon: spinnerIcon, text: locales.SyncSyncing(), settled: true})
		default:
			lines = append(lines, statusLine{icon: "checkmark.circle", text: locales.SyncSynced(), settled: true})
		}
	}
	if n := g.setNews(); set != notesync.Off && n.Replaced > 0 {
		l := statusLine{icon: "info.circle", text: locales.SyncReplaced(n.Replaced), once: true}
		if n.Backup != "" {
			l.buttons[0] = showBackup
		}
		lines = append(lines, l)
	}
	return lines
}

// leftSyncPage is done with what was said once: another page shows, or
// Settings hides. What did not show yet waits for the next visit.
func (g *gocast) leftSyncPage() {
	if lines := g.statusLines(); len(lines) > 0 && lines[len(lines)-1].once {
		g.settingsSync.ReplacedSeen()
		g.prefsChanged()
	}
}

// settingsStatus is how the sync of the settings stands.
func (g *gocast) settingsStatus() notesync.Status {
	if g.settingsSync == nil {
		return notesync.Status{}
	}
	return g.settingsSync.Status()
}

// setNews is what the sync of the settings has to say.
func (g *gocast) setNews() setsync.News {
	if g.settingsSync == nil {
		return setsync.News{}
	}
	return g.settingsSync.News()
}

// setSyncSettings turns the sync of the shortcuts and settings on or off, at
// once, and keeps it, as setSync the notes'.
func (g *gocast) setSyncSettings(on bool) {
	g.settings.SyncSettings = on
	g.setSynced = g.setSynced || on
	g.saveSettings()
	g.cloudAsk.turnedOn = on
	g.steerSettingsSync(on, func(s settingsSync) { s.SetOn(on) })
}

// steerSettingsSync is steerSync for the sync of the settings.
func (g *gocast) steerSettingsSync(begins bool, do func(settingsSync)) {
	if begins {
		g.settingsShow.pace.begin(sysSyncNow())
	}
	if g.settingsSync != nil {
		do(g.settingsSync)
	}
	g.syncChanged()
}

// sayStatus reads the lines of the status card out as they come, but not
// between Syncing and Synced (copy.md 28.6); what changed while Settings was
// out of sight, once it shows again. Called in the page's view.
func (p *prefsWindow) sayStatus() {
	c := ui.Current()
	hidden := c.WindowHidden()
	type seen struct {
		texts   string // one on each line
		settled bool
		hidden  bool
	}
	first, last := true, seen{}
	ui.Watch(p.of(func() seen {
		s := seen{hidden: hidden.Get()}
		lines := p.g.statusLines()
		for _, l := range lines {
			s.texts += l.text + "\n"
		}
		s.settled = len(lines) == 1 && lines[0].settled
		return s
	}), func(s, _ seen) {
		if s.hidden {
			return
		}
		if !first && !(s.settled && last.settled) {
			was := strings.Split(last.texts, "\n")
			var news []string
			for _, text := range strings.Split(s.texts, "\n") {
				if text != "" && !slices.Contains(was, text) {
					news = append(news, text)
				}
			}
			if len(news) > 0 {
				c.Announce(strings.Join(news, sentenceSep()))
			}
		}
		first, last = false, s
	})
}

// leftPage is done with the page that shows, as another does, or Settings
// hides: what it says for one visit, and, hidden, that Recently Deleted was
// opened.
func (p *prefsWindow) leftPage(hides bool) {
	if p.page == pageSync {
		p.g.leftSyncPage()
	}
	if hides {
		p.g.kept.opened().Set(false)
	}
}
