package app

// What runs behind the notes window as Gocast runs: the sync with iCloud
// Drive (package notesync), and the watch of the notes' folder, for the
// window to show what changes in it; and the gocast command's installer.

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"gocast/internal/cli"
	"gocast/internal/cliinstall"
	"gocast/internal/fswatch"
	"gocast/internal/notesync"
	"gocast/internal/setsync"
	"gocast/internal/sysfmt"
	"gocast/locales"
)

// syncStateName is the file of what the sync knows, in the folder of this
// build's own (termHostDir).
const syncStateName = "notes-sync.json"

// notesSettle is how long the notes' folder changes before the window
// looks at it.
const notesSettle = 300 * time.Millisecond

// setUpNotes starts what follows the notes' folder; the sync, if Settings
// has it on. dir is where this build keeps what is its own.
func (g *gocast) setUpNotes(dir string) {
	n := g.notes
	notesDir := n.store.Dir()
	seen := newFolderSum(notesDir)
	if _, err := fswatch.Watch([]string{notesDir}, notesSettle, func() {
		// Told of Gocast's own files too, it looks off the main thread
		// first.
		if seen.changed() {
			n.post(n.rescan)
		}
	}); err != nil {
		log.Printf("notes: watching the folder: %v", err)
	}
	if exe, err := os.Executable(); err == nil {
		b, _ := cli.BundleOf(exe)
		g.cliInstall = &commandInstaller{i: cliinstall.New(b.Path)}
	}
	if !syncShips {
		return
	}
	cloud, cloudDir := iCloudFolder()
	s := notesync.New(notesync.Options{
		Local: notesLocal{n},
		Cloud: cloud,
		File:  filepath.Join(dir, syncStateName),
		Watch: func(changed func()) (func(), error) {
			return fswatch.Watch([]string{notesDir, cloudDir}, notesSettle, changed)
		},
		Changed: func(notesync.Status) { mygo.RunOnMain(g.syncChanged) },
		Replaced: func(name, title string, texts []notesync.Replaced) (id, text string) {
			locale := ""
			notesLocal{n}.onMain(func(done func()) { locale = i18n.Locale(); done() })
			return replacedNote(locale, name, title, texts)
		},
	})
	g.noteSync = s
	n.deleted = s.Deleted
	s.SetOn(g.settings.SyncNotes)
	g.setUpSettingsSync(dir, s)
}

// setUpSettingsSync starts the sync of the settings, if Settings has it on,
// in the folder of the notes', of which notes is the sync.
func (g *gocast) setUpSettingsSync(dir string, notes *notesync.Sync) {
	cloud, cloudDir := iCloudFolder()
	s := setsync.New(setsync.Options{
		Local: settingsLocal{g: g, post: mygo.RunOnMain},
		Cloud: cloud,
		File:  filepath.Join(dir, setSyncStateName),
		Dir:   g.dir,
		Files: []string{g.settingsPath(), g.presetsPath(), g.presetsHerePath()},
		Watch: func(changed func()) (func(), error) {
			return fswatch.Watch([]string{cloudDir}, notesSettle, changed)
		},
		// The folder gone, the notes' sync asks what became of it: now, or
		// once it is on.
		MayMake: func() bool { return notes.Status().State != notesync.Missing && notes.FolderGone() },
		Changed: func() { mygo.RunOnMain(g.syncChanged) },
	})
	g.settingsSync = s
	s.SetOn(g.settings.SyncSettings)
}

// iCloudFolder is Gocast's folder in iCloud Drive, and its path, for a sync
// of its own. GOCAST_ICLOUD is a plain folder in its place: for the tests
// with the app itself.
func iCloudFolder() (notesync.Cloud, string) {
	if dir := os.Getenv("GOCAST_ICLOUD"); dir != "" {
		return notesync.Pretend(dir), dir
	}
	return notesync.ICloud(), notesync.Folder()
}

// folderSum tells whether a folder's files changed since it last looked:
// their names, sizes and times, or another in a file's place.
type folderSum struct {
	dir  string
	last map[string]fs.FileInfo
}

func newFolderSum(dir string) *folderSum {
	f := &folderSum{dir: dir}
	f.changed()
	return f
}

// changed looks again. It is called on one goroutine at a time.
func (f *folderSum) changed() bool {
	now := map[string]fs.FileInfo{}
	entries, _ := os.ReadDir(f.dir)
	for _, e := range entries {
		if e.Name()[0] == '.' {
			continue
		}
		if info, err := e.Info(); err == nil {
			now[e.Name()] = info
		}
	}
	same := len(now) == len(f.last)
	for name, s := range now {
		was, ok := f.last[name]
		same = same && ok && was.Size() == s.Size() && was.ModTime().Equal(s.ModTime()) && os.SameFile(was, s)
	}
	f.last = now
	return !same
}

// commandInstaller is Settings' installer over package cliinstall, whose
// Install and Remove wait for the user.
type commandInstaller struct{ i *cliinstall.Installer }

func (c *commandInstaller) Status() cliStatus {
	st := c.i.State()
	return cliStatus{state: map[cliinstall.Kind]cliState{
		cliinstall.None: cliNone, cliinstall.Installed: cliOurs,
		cliinstall.Homebrew: cliHomebrew, cliinstall.Other: cliAnother,
	}[st.Kind], path: st.Path}
}

func (c *commandInstaller) Install(done func(cliResult)) {
	c.run(c.i.Install, cliinstall.Installed, done)
}

func (c *commandInstaller) Remove(done func(cliResult)) {
	c.run(c.i.Remove, cliinstall.None, done)
}

func (c *commandInstaller) run(do func() (cliinstall.State, error), want cliinstall.Kind, done func(cliResult)) {
	go func() {
		st, err := do()
		res := cliDone
		switch {
		case err != nil:
			log.Printf("gocast command: %v", err)
			res = cliFailed
		case st.Kind != want:
			res = cliCancelled
		}
		mygo.RunOnMain(func() { done(res) })
	}()
}

// replacedNote is the note put into the Trash beside the note of that name
// and title: the texts of it that gave way to others (copy.md 25.8).
func replacedNote(locale, name, title string, texts []notesync.Replaced) (id, text string) {
	l := locales.In(locale)
	if title == "" {
		title = l.NotesUntitled()
	}
	b := []string{l.SyncReplacedTitle(title), l.SyncReplacedAbout()}
	for i, t := range texts {
		when := sysfmt.Long(t.At, locale)
		if i > 0 {
			when = l.SyncReplacedLines(when)
		} else if len(texts) > 1 {
			when = l.SyncReplacedWhole(when)
		}
		b = append(b, "---", "**"+when+"**", strings.TrimRight(t.Text, "\r\n"))
	}
	return l.SyncReplacedFile(name), strings.Join(b, "\n\n") + "\n"
}
