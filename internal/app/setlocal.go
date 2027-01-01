package app

// What is set here, as the settings' sync reads and changes it
// (setsync.Local): the settings and the presets, on the main thread, a
// change in effect at once.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"gocast/internal/notesync"
	"gocast/internal/setsync"
	"gocast/internal/settings"
)

// presetsHereName is the file of what the presets have on this Mac alone
// (setsync.Here), beside presets.json.
const presetsHereName = "presets-here.json"

func (g *gocast) presetsHerePath() string { return filepath.Join(g.dir, presetsHereName) }

// setSyncStateName is the file of what the settings' sync knows, beside the
// notes' (syncStateName).
const setSyncStateName = "settings-sync.json"

// settingsSync runs the sync of the settings; nil in the tests that don't
// set one up.
type settingsSync interface {
	SetOn(on bool)
	Look()
	Check()
	Status() notesync.Status
	News() setsync.News
	Dismiss(key string)
	Said(taken []setsync.Taken)
	ReplacedSeen()
}

// loadPresetsHere reads presets-here.json; an error if it is not what
// Gocast wrote.
func (g *gocast) loadPresetsHere() error {
	g.presetsHere = setsync.Here{}
	data, err := os.ReadFile(g.presetsHerePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(data, &g.presetsHere)
	}
	if err != nil {
		g.presetsHere = setsync.Here{}
		return fmt.Errorf("%s: %w", presetsHereName, err)
	}
	return nil
}

func (g *gocast) writePresetsHere(h setsync.Here) error {
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	tmp := g.presetsHerePath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.presetsHerePath())
}

// settlePresetsHere follows the presets, changed here: a variable given its
// value is missing no more.
func (g *gocast) settlePresetsHere() {
	h := g.allSet().Settled()
	if g.presetsErr != nil || reflect.DeepEqual(h, g.presetsHere) || len(h)+len(g.presetsHere) == 0 {
		return
	}
	g.presetsHere = h
	if err := g.writePresetsHere(h); err != nil {
		log.Printf("presets: %v", err)
	}
}

// loadSettings reads settings.json, and says how that went.
func (g *gocast) loadSettings() (err error) {
	if g.settings, err = settings.Load(g.settingsPath()); err != nil {
		log.Printf("settings: %v", err)
	}
	return err
}

// beginSettingsAnew reads what the presets have on this Mac alone, and has
// the settings' sync, whose state is in dir, begin anew if what was set is
// lost (settingsLost): all of it comes back from iCloud then.
func (g *gocast) beginSettingsAnew(dir string, settingsErr error) {
	err := g.loadPresetsHere()
	if err != nil {
		log.Printf("presets: %v", err)
	}
	state := filepath.Join(dir, setSyncStateName)
	_, stErr := os.Stat(state)
	g.setSynced = stErr == nil
	if !g.settingsLost(state, settingsErr, err) {
		return
	}
	log.Print("settings sync: what was set is lost; beginning anew")
	if err := os.Remove(state); err != nil {
		log.Printf("settings sync: %v", err)
	}
}

func (g *gocast) allSet() setsync.All {
	return setsync.All{Settings: g.settings, Presets: g.presets, Here: g.presetsHere}
}

// settingsLost reports whether files of what is set are gone, or can't be
// read, which the sync wrote of in state: what they had was not removed by
// the user, and the sync begins anew. settingsErr is how reading
// settings.json went, hereErr presets-here.json.
func (g *gocast) settingsLost(state string, settingsErr, hereErr error) bool {
	if _, err := os.Stat(state); err != nil {
		return false
	}
	if settingsErr != nil || g.presetsErr != nil || hereErr != nil {
		return true
	}
	for _, path := range []string{g.settingsPath(), g.presetsPath(), g.presetsHerePath()} {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// settingsLocal is what is set here, for the sync's goroutine.
type settingsLocal struct {
	g *gocast
	// post runs fn on the main thread.
	post func(fn func())
}

func (l settingsLocal) onMain(fn func()) {
	c := make(chan struct{})
	l.post(func() { defer close(c); fn() })
	<-c
}

func (l settingsLocal) Now() (a setsync.All, err error) {
	l.onMain(func() {
		if a, err = l.g.setNow(); errors.Is(err, setsync.ErrLost) {
			l.g.presetsLost = false // said
		}
	})
	return a, err
}

// setNow is a copy of what is set, its files there.
func (g *gocast) setNow() (setsync.All, error) {
	if g.loadPresets() { // edited by hand meanwhile
		g.presetsChanged()
	}
	if g.presetsErr != nil {
		return setsync.All{}, g.presetsErr
	}
	if g.presetsLost {
		return setsync.All{}, setsync.ErrLost
	}
	for path, write := range map[string]func() error{
		g.settingsPath():    func() error { return g.settings.Save(g.settingsPath()) },
		g.presetsPath():     func() error { return g.writePresets(g.presets) },
		g.presetsHerePath(): func() error { return g.writePresetsHere(g.presetsHere) },
	} {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			if err := write(); err != nil {
				return setsync.All{}, err
			}
		}
	}
	return copyAll(g.allSet())
}

// copyAll is a with nothing in common with it.
func copyAll(a setsync.All) (b setsync.All, err error) {
	data, err := json.Marshal(a)
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	return b, err
}

func (l settingsLocal) Change(renamed map[string]string, change func(setsync.All) (setsync.All, error)) (err error) {
	l.onMain(func() { err = l.g.changeSet(renamed, change) })
	return err
}

// settingNow reports whether the user sets something just now that a change
// would take from under them: a recorder listens, or a preset is edited.
func (g *gocast) settingNow() bool {
	return g.suspended || g.prefs != nil && (g.prefs.isRecording() || g.prefs.editing.Peek() || g.prefs.draftChanged())
}

// changeSet puts what change makes of what is set in its place, in the
// files first.
func (g *gocast) changeSet(renamed map[string]string, change func(setsync.All) (setsync.All, error)) error {
	if g.settingNow() {
		return setsync.ErrBusy
	}
	now, err := g.setNow()
	if err != nil {
		return err
	}
	next, err := change(now)
	if err != nil {
		return err
	}
	// Gocast's own before this Mac's presets, which name their variables:
	// should it end here, nothing of them is taken for the user's change.
	if err := g.writePresetsHere(next.Here); err != nil {
		return err
	}
	if err := g.writePresets(next.Presets); err != nil {
		return errors.Join(err, g.writePresetsHere(g.presetsHere))
	}
	if err := next.Settings.Save(g.settingsPath()); err != nil {
		return errors.Join(err, g.writePresets(g.presets), g.writePresetsHere(g.presetsHere))
	}
	was := g.settings
	g.settings, g.presets, g.presetsHere = next.Settings, next.Presets, next.Here
	g.setChanged(was, renamed)
	return nil
}

// setChanged has what the sync set in effect, at once, as Settings does:
// was is how it was. The floating terminal shows where it is now as it
// next shows, not to go from under the pointer.
func (g *gocast) setChanged(was settings.Settings, renamed map[string]string) {
	now := g.settings
	g.presetsRenamed(renamed)
	if !sameShortcuts(was, now) {
		g.takeShortcuts()
	}
	if g.clip != nil {
		g.clip.ignoredChanged()
		if now.ClipboardCopyOnly {
			g.clip.asked = false
		}
	}
	g.followSettings(was)
	g.tellPresets()
	g.searchChanged()
	g.updateTray()
	if g.prefs != nil {
		g.prefs.showSet()
		g.prefsChanged()
	}
}

// followSettings has in effect, at once, the settings that are others than
// they were: a setting that something is to follow as it changes has a line
// here, whoever changed it.
func (g *gocast) followSettings(was settings.Settings) {
	now := g.settings
	if g.calc != nil && was.CalculatorOff != now.CalculatorOff {
		g.calc.turned()
	}
	if g.awake != nil && was.AwakeScreenOff != now.AwakeScreenOff {
		if err := g.awake.SetAllowDisplaySleep(now.AwakeScreenOff); err != nil {
			log.Printf("keep awake: %v", err)
		}
	}
	if was.TermLook() != now.TermLook() {
		g.term.lookChanged()
	}
	if was.FontSize != now.FontSize {
		g.term.fontChanged()
	}
	if g.notes != nil && was.Zoom() != now.Zoom() {
		g.notes.redraw()
	}
}

// presetsRenamed follows presets that have other IDs now: in the tabs that
// run them, and in what the search learned of them.
func (g *gocast) presetsRenamed(renamed map[string]string) {
	if len(renamed) == 0 {
		return
	}
	for _, s := range g.term.sessions() {
		if to, ok := renamed[s.presetID]; ok {
			s.presetID, s.preset.ID = to, to
			g.term.saveMeta(s)
		}
	}
	if g.usage == nil {
		return
	}
	for from, to := range renamed {
		g.usage.Rename("preset:"+from, "preset:"+to)
	}
	if err := g.usage.Save(g.usagePath(), time.Now()); err != nil {
		log.Printf("usage: %v", err)
	}
}

// sameShortcuts reports whether a and b have the same shortcuts.
func sameShortcuts(a, b settings.Settings) bool {
	return a.Launcher() == b.Launcher() && a.Shortcut(2) == b.Shortcut(2) && a.Shortcut(3) == b.Shortcut(3) &&
		maps.Equal(a.AppHotkeys, b.AppHotkeys) && maps.Equal(a.PresetHotkeys, b.PresetHotkeys) &&
		maps.Equal(a.ActionHotkeys, b.ActionHotkeys) && maps.Equal(a.NoteHotkeys, b.NoteHotkeys) &&
		maps.Equal(a.GocastHotkeys, b.GocastHotkeys) && maps.Equal(a.AwakeHotkeys, b.AwakeHotkeys)
}

// takeShortcuts lets go of every shortcut, and takes those of the settings.
func (g *gocast) takeShortcuts() {
	g.suspendShortcuts()
	g.suspended = false
	g.launcherKey, g.terminalKey, g.clipKey = "", "", ""
	for row := range g.prefs.problem {
		g.prefs.problem[row] = ""
	}
	g.registerShortcuts()
}
