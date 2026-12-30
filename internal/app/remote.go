package app

// The gocast command (copy.md 26): the command itself, which this
// executable is when run through a link of that name, and Gocast's side,
// which carries out what it asks (package cli has the rest).

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"golang.org/x/text/unicode/norm"

	"gocast/internal/cli"
	"gocast/internal/keepawake"
	"gocast/internal/notes"
)

var (
	// remoteWait is how long a request may wait for the main thread and
	// what it does there, less than the command waits for its answer.
	remoteWait = 8 * time.Second
	// sysCommandPost runs fn on the main thread; the tests stand in for
	// it.
	sysCommandPost = func(g *gocast, fn func()) { g.notes.post(fn) }
)

// runCommand runs this executable, exe, as the gocast command, and
// returns its exit code. No UI starts.
func runCommand(exe string, args []string) int {
	c := &cli.Command{Args: args, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Version: "dev"}
	bundle, bundled := cli.BundleOf(exe)
	if bundled && bundle.Version != "" {
		c.Version = bundle.Version
	}
	c.Locale = cli.Locale(identifierOf(bundle))
	c.Gocast = &cli.Gocast{Version: c.Version}
	if base, err := os.UserConfigDir(); err == nil {
		dir := instanceDir(filepath.Join(base, identifier), bundle.ID, mygo.IsDev())
		c.Gocast.Path = cli.SocketPath(dir)
		c.Gocast.Lock = filepath.Join(dir, "command.lock")
	}
	if bundled && cli.OwnHome() {
		c.Gocast.Running = func() (bool, time.Time) { return cli.RunningApp(bundle, exe) }
		c.Gocast.Open = func() error { return cli.OpenBundle(bundle.Path) }
	}
	return c.Run()
}

// identifierOf is the bundle's identifier, Gocast's own for a build with
// no bundle.
func identifierOf(b cli.Bundle) string {
	if b.ID == "" {
		return identifier
	}
	return b.ID
}

// openedByCommand reports whether the gocast command opened this Gocast,
// in the background: it shows neither its panel nor Settings.
func openedByCommand() bool { return slices.Contains(os.Args[1:], cli.BackgroundFlag) }

// serveCommands answers the gocast command from now until Gocast quits.
func (g *gocast) serveCommands() {
	path := cli.SocketPath(instanceDir(g.dir, sysBundleID(), sysDevBuild()))
	s, err := cli.Serve(path, appVersion(), g.command)
	if err != nil {
		log.Printf("command: %v", err)
		return
	}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { s.Close(g.updates != nil && g.updates.relaunching) })
}

// command carries out a request on the main thread, and returns its
// reply. One the main thread doesn't get to in time isn't carried out
// later: nobody waits for it any more.
func (g *gocast) command(req cli.Request, begin func() bool) cli.Reply {
	const (
		waiting = iota
		started
		given // up on
	)
	var state atomic.Int32
	got := make(chan cli.Reply, 1)
	sysCommandPost(g, func() {
		if !state.CompareAndSwap(waiting, started) {
			return
		}
		if !begin() {
			got <- cli.Reply{}
			return
		}
		locale := i18n.Locale()
		g.carryOut(req, func(rep cli.Reply) {
			rep.Locale = locale
			got <- rep
		})
	})
	t := time.NewTimer(remoteWait)
	defer t.Stop()
	select {
	case rep := <-got:
		return rep
	case <-t.C:
		state.CompareAndSwap(waiting, given)
		log.Printf("command: %s: no time for it", req.Op)
		return cli.Reply{Error: cli.CodeTimeout}
	}
}

// carryOut does what req asks, on the main thread, and calls done once,
// on it too.
func (g *gocast) carryOut(req cli.Request, done func(cli.Reply)) {
	n := g.notes
	fail := func(c cli.Code) { done(cli.Reply{Error: c}) }
	switch req.Op {
	case cli.OpAdd:
		if code := cli.CheckText(req.Text); code != "" {
			fail(code)
			return
		}
		n.addNote(req.Text, func(id string, err error) {
			if err != nil {
				log.Printf("command: adding a note: %v", err)
				fail(cli.CodeSave)
				return
			}
			done(cli.Reply{Note: n.remoteNote(id)})
		})
	case cli.OpAppend:
		if code := cli.CheckText(req.Text); code != "" {
			fail(code)
			return
		}
		n.withNote(req.Note, done, func(id string) {
			n.appendNote(id, req.Text, func(err error) {
				if errors.Is(err, errStays) {
					fail(cli.CodeTimeout)
					return
				}
				if err != nil {
					log.Printf("command: adding to %s: %v", id, err)
					fail(cli.CodeSave)
					return
				}
				done(cli.Reply{Note: n.remoteNote(id)})
			})
		})
	case cli.OpList, cli.OpSearch:
		n.scan()
		query := ""
		if req.Op == cli.OpSearch {
			query = req.Query
		}
		var rep cli.Reply
		for _, m := range notes.Search(n.remoteNotes(), query) {
			r := n.replyNote(m.Note)
			r.Snippet = m.Snippet
			rep.Notes = append(rep.Notes, r)
		}
		done(rep)
	case cli.OpShow:
		n.withNote(req.Note, done, func(id string) {
			r := n.remoteNote(id)
			if d := n.docs[id]; d != nil {
				r.Text = d.text
			} else if md, err := notesRead(n.store.Path(id)); err == nil {
				r.Text = md
			} else {
				log.Printf("command: reading %s: %v", id, err)
				fail(cli.CodeNotFound)
				return
			}
			if !utf8.ValidString(r.Text) {
				r.Raw = []byte(r.Text)
			}
			done(cli.Reply{Note: r})
		})
	case cli.OpOpen:
		n.withNote(req.Note, done, func(id string) {
			n.together(func() {
				n.showNote(id)
				n.show()
				n.closeCards()
			})
			if n.curID() != id { // its file could not be read
				fail(cli.CodeNotFound)
				return
			}
			done(cli.Reply{Note: n.remoteNote(id)})
		})
	case cli.OpAwake:
		r := keepawake.Request{Kind: keepawake.Forever}
		if req.Minutes != 0 {
			r = keepawake.Request{Kind: keepawake.For, Duration: time.Duration(req.Minutes) * time.Minute}
		}
		if !g.keepAwake(r) {
			fail(cli.CodeAwake)
			return
		}
		done(g.awakeReply())
	case cli.OpAwakeStop:
		rep := cli.Reply{Awake: &cli.Awake{}}
		if g.awakeActive() {
			g.stopAwake()
			rep.Awake.Says = awakeWords().Notice(g.awake.Left())
		}
		done(rep)
	case cli.OpAwakeStatus:
		done(g.awakeReply())
	default:
		// A newer command's: its protocol says the same as this one's by
		// mistake.
		fail(cli.CodeProtocol)
	}
}

// awakeReply is Keep Awake as it is.
func (g *gocast) awakeReply() cli.Reply {
	a := &cli.Awake{}
	if s := g.awake.State(); s.Active() {
		a.Active = true
		if !s.Deadline.IsZero() {
			a.Ends = &s.Deadline
		}
		a.Says = awakeWords().Notice(g.awake.Left())
	}
	return cli.Reply{Awake: a}
}

// --- In the floating terminal ---

// sysCommandDir is the folder of the gocast command in the bundle Gocast
// runs from, "" for a build that has none.
var sysCommandDir = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	b, ok := cli.BundleOf(exe)
	if !ok {
		return ""
	}
	link := cli.LinkIn(b.Path)
	if _, err := os.Stat(link); err != nil {
		return ""
	}
	return filepath.Dir(link)
}

// withCommand is the environment env of a terminal with the gocast
// command found in it, installed or not: its folder last on the PATH, for
// a gocast the user has elsewhere to come first. A login zsh keeps it
// there: macOS's path_helper puts the system's folders before what the
// PATH has.
func withCommand(env []string) []string {
	dir := sysCommandDir()
	if dir == "" {
		return env
	}
	path := os.Getenv("PATH")
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok { // the preset's own
			path = v
			continue
		}
		out = append(out, kv)
	}
	if path == "" {
		path = "/usr/bin:/bin:/usr/sbin:/sbin"
	}
	if !slices.Contains(filepath.SplitList(path), dir) {
		path += string(filepath.ListSeparator) + dir
	}
	return append(out, "PATH="+path)
}

// --- The notes ---

// withNote calls fn with the ID of the note input names (find), or
// answers that there is none, or which there are.
func (n *notesWindow) withNote(input string, done func(cli.Reply), fn func(id string)) {
	n.scan()
	found := findNotes(n.remoteNotes(), input)
	switch len(found) {
	case 0:
		done(cli.Reply{Error: cli.CodeNotFound})
	case 1:
		fn(found[0].ID)
	default:
		rep := cli.Reply{Error: cli.CodeAmbiguous}
		for _, note := range found {
			rep.Notes = append(rep.Notes, n.replyNote(note))
		}
		done(rep)
	}
}

// findNotes are the notes of list that input names: the one with that ID,
// else those with that title, else those with it in other letter case.
func findNotes(list []*notes.Note, input string) []*notes.Note {
	input = strings.TrimSpace(norm.NFC.String(input))
	if input == "" {
		return nil
	}
	title := func(note *notes.Note) string { return strings.TrimSpace(norm.NFC.String(note.Title())) }
	for _, same := range []func(*notes.Note) bool{
		func(note *notes.Note) bool { return norm.NFC.String(note.ID) == input },
		func(note *notes.Note) bool { return title(note) == input },
		func(note *notes.Note) bool { return strings.EqualFold(title(note), input) },
	} {
		var found []*notes.Note
		for _, note := range list {
			if same(note) {
				found = append(found, note)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

// remoteNotes are the notes in the list's order, those with text not
// written yet as they are in the window.
func (n *notesWindow) remoteNotes() []*notes.Note {
	list := n.store.List()
	for i, note := range list {
		if d := n.docs[note.ID]; d != nil && d.dirty() {
			list[i] = notes.Of(d.id, d.text, n.now())
		}
	}
	return list
}

// remoteNote is the note id for a reply.
func (n *notesWindow) remoteNote(id string) *cli.Note {
	for _, note := range n.remoteNotes() {
		if note.ID == id {
			r := n.replyNote(note)
			return &r
		}
	}
	return &cli.Note{ID: id, Modified: n.now()}
}

func (n *notesWindow) replyNote(note *notes.Note) cli.Note {
	return cli.Note{ID: note.ID, Title: note.Title(), Modified: note.Modified, Pinned: n.store.Pinned(note.ID)}
}
