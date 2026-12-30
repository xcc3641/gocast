package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocast/internal/cli"
	"gocast/internal/notes"
)

// The independent review's proofs of the gocast command: each fails for as
// long as what it describes is so, but TestReviewCommandCrowd.

// A line the command gave up on is not added later: the user looked, saw it
// was not there, and wrote it again.
func TestReviewAppendGivenUp(t *testing.T) {
	ct := commandTester(t, "en", "list\n- milk")
	ct.pageLoaded = true
	old := remoteWait
	t.Cleanup(func() { remoteWait = old })
	remoteWait = 100 * time.Millisecond
	first := ct.run("note", "append", "list", "- eggs")
	t.Logf("first: %d %s", first.code, first.err)
	ct.pageTook(ct.cur.key, ct.cur.offer.base, false) // an input method composes there
	if out := ct.ok("note", "show", "list"); strings.Contains(out, "eggs") {
		t.Fatalf("there already: %q", out)
	}
	ct.run("note", "append", "list", "- eggs") // again, as told to
	ct.fire()                                  // composed: the page takes what waits
	for range 2 {
		if d := ct.cur; d.offer != nil {
			ct.pageTook(d.key, d.offer.base, true)
		}
	}
	if got := ct.files(t)[noteID(0)]; strings.Count(got, "eggs") > 1 {
		t.Errorf("doubled: %q", got)
	}
}

// A line said not to be saved, "Try again", is not kept: trying again would
// double it.
func TestReviewSaveFailedKept(t *testing.T) {
	ct := commandTester(t, "en", "list\n- milk")
	ct.pageLoaded = true
	dir := ct.store.Dir()
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	d := ct.cur
	var said cli.Reply
	add := func() {
		ct.g.carryOut(cli.Request{Op: cli.OpAppend, Note: "list", Text: "- eggs"}, func(r cli.Reply) { said = r })
	}
	add()
	ct.pageTook(d.key, d.offer.base, true)  // the page shows it; the file can't be written
	ct.pageTook(d.key, d.offer.base, false) // more was typed: the page keeps its text
	if said.Error != cli.CodeSave {
		t.Fatalf("said %+v", said)
	}
	os.Chmod(dir, 0o700)
	add() // the user tries again
	ct.pageTook(d.key, d.offer.base, true)
	if got := ct.files(t)[noteID(0)]; strings.Count(got, "eggs") > 1 {
		t.Errorf("doubled: %q", got)
	}
}

// A note deleted while a line waits for it stays deleted as Gocast quits.
func TestReviewQuitBringsBack(t *testing.T) {
	useFakeTrash(t)
	ct := commandTester(t, "en", "list\n- milk", "two\n")
	ct.pageLoaded = true
	var said *cli.Reply
	ct.g.carryOut(cli.Request{Op: cli.OpAppend, Note: "list", Text: "- eggs"}, func(r cli.Reply) { said = &r })
	ct.remove(noteID(0))
	ct.appendNow()
	if got, there := ct.files(t)[noteID(0)]; there {
		t.Errorf("back: %q, said %+v", got, said)
	}
}

// A title is found however its accents are written: a file name's, pasted,
// has them apart, a keyboard's has not.
func TestReviewTitleAccents(t *testing.T) {
	ct := commandTester(t, "en", "Cafe\u0301\n")
	if r := ct.run("note", "show", "Caf\u00e9"); r.code != 0 {
		t.Errorf("%+v", r)
	}
}

// show prints the note's bytes as they are.
func TestReviewShowBytes(t *testing.T) {
	ct := commandTester(t, "en", "one\n")
	const latin1 = "caf\xe9\n"
	if err := os.WriteFile(filepath.Join(ct.store.Dir(), "old"+notes.Ext), []byte(latin1), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := ct.ok("note", "show", "old"); out != latin1 {
		t.Errorf("%q, want %q", out, latin1)
	}
}

// Passes: notes made and lines added to the open note at the same time are
// all there, once each.
func TestReviewCommandCrowd(t *testing.T) {
	ct := commandTester(t, "en", "log")
	var all []<-chan ran
	for i := range 40 {
		all = append(all, ct.start("", "note", "append", "log", "line-"+strconv.Itoa(i)+"."), ct.start("made "+strconv.Itoa(i)+".", "note"))
	}
	for _, done := range all {
		if r := ct.wait(done); r.code != 0 {
			t.Errorf("%+v", r)
		}
	}
	files := ct.files(t)
	log := files[noteID(0)]
	delete(files, noteID(0))
	made := ""
	for _, s := range files {
		made += s
	}
	for i := range 40 {
		if n := strings.Count(log, "line-"+strconv.Itoa(i)+"."); n != 1 {
			t.Errorf("line %d: %d times", i, n)
		}
		if n := strings.Count(made, "made "+strconv.Itoa(i)+"."); n != 1 {
			t.Errorf("note %d: %d times", i, n)
		}
	}
}
