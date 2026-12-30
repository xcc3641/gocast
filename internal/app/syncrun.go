package app

// What runs behind the notes window as Gocast runs: the sync with iCloud
// Drive (package notesync), and the watch of the notes' folder, for the
// window to show what changes in it; and the gocast command's installer.

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"gocast/internal/cli"
	"gocast/internal/cliinstall"
	"gocast/internal/fswatch"
	"gocast/internal/notesync"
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
	cloud, cloudDir := notesync.ICloud(), notesync.Folder()
	// GOCAST_ICLOUD is a plain folder in place of iCloud Drive's: for the
	// tests with the app itself.
	if dir := os.Getenv("GOCAST_ICLOUD"); dir != "" {
		cloud, cloudDir = notesync.Pretend(dir), dir
	}
	s := notesync.New(notesync.Options{
		Local: notesLocal{n},
		Cloud: cloud,
		File:  filepath.Join(dir, syncStateName),
		Watch: func(changed func()) (func(), error) {
			return fswatch.Watch([]string{notesDir, cloudDir}, notesSettle, changed)
		},
		Changed: func(notesync.Status) { mygo.RunOnMain(g.syncChanged) },
	})
	g.noteSync = s
	n.deleted = s.Deleted
	if g.settings.SyncNotes {
		s.SetOn(true)
	}
}

// folderSum tells whether a folder's files changed since it last looked:
// their names, sizes and times.
type folderSum struct {
	dir  string
	last map[string]fileStamp
}

type fileStamp struct {
	size int64
	mod  time.Time
}

func newFolderSum(dir string) *folderSum {
	f := &folderSum{dir: dir}
	f.changed()
	return f
}

// changed looks again. It is called on one goroutine at a time.
func (f *folderSum) changed() bool {
	now := map[string]fileStamp{}
	entries, _ := os.ReadDir(f.dir)
	for _, e := range entries {
		if e.Name()[0] == '.' {
			continue
		}
		if info, err := e.Info(); err == nil {
			now[e.Name()] = fileStamp{info.Size(), info.ModTime()}
		}
	}
	same := len(now) == len(f.last)
	for name, s := range now {
		was, ok := f.last[name]
		same = same && ok && was.size == s.size && was.mod.Equal(s.mod)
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
