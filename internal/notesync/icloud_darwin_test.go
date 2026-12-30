package notesync

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"howett.net/plist"
)

// noted is a time with a part of a second, as a note's is.
var noted = time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)

// testCloud is a Cloud in a folder of the test's own, which iCloud knows
// nothing of, and whose files evicted are as if in iCloud alone.
func testCloud(t *testing.T) (c *icloud, evict func(name string)) {
	t.Helper()
	dir := t.TempDir()
	drive := filepath.Join(dir, "drive")
	do(t, os.Mkdir(drive, 0o755))
	c = newICloud(drive, "Gocast", filepath.Join(dir, "caches"))
	c.token = noToken
	evicted := map[uint64]bool{}
	c.evicted = func(st *syscall.Stat_t) bool { return evicted[st.Ino] }
	do(t, c.Open(true))
	return c, func(name string) {
		info, err := os.Lstat(filepath.Join(c.root, name))
		do(t, err)
		evicted[info.Sys().(*syscall.Stat_t).Ino] = true
	}
}

// put writes a file of the folder as another app would.
func put(t *testing.T, c *icloud, name, text string) {
	t.Helper()
	path := filepath.Join(c.root, name)
	do(t, os.MkdirAll(filepath.Dir(path), 0o755))
	do(t, os.WriteFile(path, []byte(text), 0o644))
}

// is checks what a file of the folder holds, "-" for not there.
func is(t *testing.T, c *icloud, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(c.root, name))
	got := string(data)
	if errors.Is(err, fs.ErrNotExist) {
		got = "-"
	} else {
		do(t, err)
	}
	if got != want {
		t.Errorf("%s holds %q, want %q", name, got, want)
	}
}

func wantErr(t *testing.T, what string, err error, want ...error) {
	t.Helper()
	for _, w := range want {
		if !errors.Is(err, w) {
			t.Errorf("%s: %v, want %v", what, err, w)
		}
	}
}

// Opening tells iCloud Drive off from the folder not there, and makes only
// the folder.
func TestOpen(t *testing.T) {
	dir := t.TempDir()
	drive := filepath.Join(dir, "drive")
	c := newICloud(drive, "Gocast", filepath.Join(dir, "caches"))
	in := false
	c.token = func() objc.ID {
		if in {
			return noToken()
		}
		return 0
	}
	wantErr(t, "signed out", c.Open(true), ErrNoDrive)
	in = true
	wantErr(t, "no iCloud Drive", c.Open(true), ErrNoDrive)
	do(t, os.Mkdir(drive, 0o755))
	wantErr(t, "no folder", c.Open(false), ErrNoFolder)
	do(t, c.Open(true))
	do(t, c.Open(false))
	do(t, os.Remove(c.root))
	put(t, c, "", "a file in its place")
	if err := c.Open(true); err == nil {
		t.Error("a file is taken for the folder")
	}
}

// A folder the user does not let Gocast read is ErrNoPermission, for each
// method; a single file that can't be read is not.
func TestNoPermission(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may read everything")
	}
	c, _ := testCloud(t)
	put(t, c, "a.md", "one")
	do(t, os.Chmod(filepath.Join(c.root, "a.md"), 0))
	if _, _, err := c.Read("a.md"); err == nil || errors.Is(err, ErrNoPermission) {
		t.Errorf("a file that can't be read: %v", err)
	}
	do(t, os.Chmod(c.root, 0))
	defer os.Chmod(c.root, 0o755)
	wantErr(t, "Open", c.Open(true), ErrNoPermission)
	_, err := c.List("")
	wantErr(t, "List", err, ErrNoPermission)
	_, _, err = c.Read("a.md")
	wantErr(t, "Read", err, ErrNoPermission)
	wantErr(t, "Write", c.Write("b.md", nil, noted, nil), ErrNoPermission)
	wantErr(t, "Remove", c.Remove("a.md", []byte("one")), ErrNoPermission)
}

// A write goes through only when the file is what the caller knows, sets
// the time it is asked to, and leaves nothing behind.
func TestWrite(t *testing.T) {
	c, _ := testCloud(t)
	write := func(name, text string, was []byte) error { return c.Write(name, []byte(text), noted, was) }
	do(t, write("a.md", "one", nil))
	data, mod, err := c.Read("a.md")
	do(t, err)
	if string(data) != "one" || !mod.Equal(noted) {
		t.Errorf("read %q of %v", data, mod)
	}
	wantErr(t, "a new file over one there", write("a.md", "new", nil), ErrChanged)
	wantErr(t, "over another text", write("a.md", "two", []byte("on")), ErrChanged)
	wantErr(t, "over one gone", write("b.md", "two", []byte("one")), ErrChanged)
	is(t, c, "a.md", "one")
	is(t, c, "b.md", "-")
	do(t, write("a.md", "", []byte("one")))
	// An empty file is not one that is not there.
	wantErr(t, "a new file over an empty one", write("a.md", "new", nil), ErrChanged)
	data, _, err = c.Read("a.md")
	do(t, err)
	do(t, write("a.md", "two", data))
	is(t, c, "a.md", "two")

	do(t, write(".gocast/b.json", "{}", nil))
	is(t, c, ".gocast/b.json", "{}")
	for _, name := range []string{"../x.md", "/x.md", "a/../../x.md", ""} {
		if write(name, "out", nil) == nil {
			t.Errorf("written to %q", name)
		}
	}
	for _, dir := range []string{c.root, c.tmp} {
		if left, _ := filepath.Glob(filepath.Join(dir, tmpPrefix+"*")); len(left) > 0 {
			t.Errorf("left behind: %v", left)
		}
	}
}

// A removal too goes through only when the file is what the caller knows.
func TestRemove(t *testing.T) {
	c, _ := testCloud(t)
	put(t, c, "a.md", "one")
	wantErr(t, "another text", c.Remove("a.md", []byte("two")), ErrChanged)
	wantErr(t, "one gone", c.Remove("b.md", []byte("two")), ErrChanged)
	is(t, c, "a.md", "one")
	do(t, c.Remove("a.md", []byte("one")))
	is(t, c, "a.md", "-")
}

// With the whole folder gone, a file is not said to be gone, which would
// be the user's removing it, and nothing makes the folder again.
func TestFolderGone(t *testing.T) {
	c, _ := testCloud(t)
	do(t, os.Remove(c.root))
	_, _, err := c.Read("a.md")
	wantErr(t, "Read", err, ErrNoFolder)
	_, err = c.List("")
	wantErr(t, "List", err, ErrNoFolder)
	_, err = c.List(".gocast")
	wantErr(t, "List of the folder in it", err, ErrNoFolder)
	wantErr(t, "Write", c.Write("a.md", nil, noted, nil), ErrNoFolder)
	wantErr(t, "Write in the folder in it", c.Write(".gocast/a", nil, noted, nil), ErrNoFolder)
	wantErr(t, "Remove", c.Remove("a.md", []byte("one")), ErrNoFolder)
	is(t, c, "", "-")
}

// The list has the files with their names, sizes and times, says of a
// folder that it is one, and has no files being written, nor Finder's own.
func TestList(t *testing.T) {
	c, evict := testCloud(t)
	put(t, c, "a.md", "one")
	do(t, os.Chtimes(filepath.Join(c.root, "a.md"), noted, noted))
	put(t, c, "笔记.md", "gone to iCloud")
	evict("笔记.md")
	put(t, c, ".tmp-123", "half")
	put(t, c, ".DS_Store", "x")
	if items, err := c.List(".gocast"); err != nil || len(items) != 0 {
		t.Errorf("a folder not there: %v, %v", items, err)
	}
	put(t, c, ".gocast/b.json", "{}")
	do(t, os.Mkdir(filepath.Join(c.root, "d.md"), 0o755))
	// macOS 13's stand-in for a file that is only in iCloud.
	stub, err := plist.Marshal(map[string]any{"NSURLFileSizeKey": 1234, "NSURLNameKey": "c.md"}, plist.BinaryFormat)
	do(t, err)
	put(t, c, ".c.md.icloud", string(stub))

	items, err := c.List("")
	do(t, err)
	var got []string
	for _, it := range items {
		if it.Folder != (it.Name == "d.md") {
			t.Errorf("%s a folder: %v", it.Name, it.Folder)
		}
		got = append(got, fmt.Sprint(it.Name, " ", it.Size, " here ", it.Here, " sent ", it.Sent))
		if it.Name == "a.md" && !it.Modified.Equal(noted) {
			t.Errorf("modified %v", it.Modified)
		}
	}
	slices.Sort(got)
	want := []string{
		// Here is no iCloud, which would have a.md.
		"a.md 3 here true sent false",
		"c.md 1234 here false sent true",
		"d.md 0 here false sent false",
		"笔记.md 14 here false sent true",
	}
	if !slices.Equal(got, want) {
		t.Errorf("listed %q, want %q", got, want)
	}
	items, err = c.List(".gocast")
	do(t, err)
	if len(items) != 1 || items[0].Name != "b.json" {
		t.Errorf("in the folder: %v", items)
	}
}

// A file that is only in iCloud is neither read, written over nor removed:
// what it holds is not known. A folder whose list is only there is not
// empty.
func TestNotHere(t *testing.T) {
	c, evict := testCloud(t)
	put(t, c, "a.md", "one")
	evict("a.md")
	put(t, c, ".b.md.icloud", "stub")
	for _, name := range []string{"a.md", "b.md"} {
		_, _, err := c.Read(name)
		wantErr(t, "Read "+name, err, ErrNotHere)
		wantErr(t, "Write "+name, c.Write(name, []byte("two"), noted, []byte("one")), ErrChanged, ErrNotHere)
		wantErr(t, "Write new "+name, c.Write(name, []byte("two"), noted, nil), ErrChanged, ErrNotHere)
		wantErr(t, "Remove "+name, c.Remove(name, []byte("one")), ErrChanged, ErrNotHere)
	}
	is(t, c, "a.md", "one")
	is(t, c, "b.md", "-")
	evict("")
	_, err := c.List("")
	wantErr(t, "List", err, ErrNotHere)
}

// The threads that read do not download, the coordinated block's too, and
// are as they were afterwards.
func TestNoDownloads(t *testing.T) {
	c, _ := testCloud(t)
	policy := func() int32 { return mac.getPolicy(policyDownloads, policyThread) }
	do(t, onThread(func() error {
		return c.coordinate(filepath.Join(c.root, "a.md"), writingContent, func() error {
			if p := policy(); p != policyDownloadsOff {
				t.Errorf("policy %d in the block", p)
			}
			do(t, onThread(func() error { return nil }))
			if p := policy(); p != policyDownloadsOff {
				t.Errorf("policy %d after another call", p)
			}
			return nil
		})
	}))
}

// holding keeps the file name to itself, as iCloud does while it puts a new
// text there, till release, which first runs change.
func holding(t *testing.T, c *icloud, name string) (release func(change func())) {
	t.Helper()
	other := newICloud(c.drive, "Gocast", c.tmp)
	held, changes, done := make(chan struct{}), make(chan func()), make(chan error, 1)
	go func() {
		done <- onThread(func() error {
			return other.coordinate(filepath.Join(c.root, name), writingContent, func() error {
				close(held)
				(<-changes)()
				return nil
			})
		})
	}()
	select {
	case <-held:
	case err := <-done:
		t.Fatal("could not hold the file: ", err)
	}
	return func(change func()) {
		changes <- change
		do(t, <-done)
	}
}

// A write and a removal wait for iCloud to be done with the file, and see
// the text it put there.
func TestWaits(t *testing.T) {
	for what, try := range map[string]func(c *icloud) error{
		"Write":  func(c *icloud) error { return c.Write("a.md", []byte("mine"), noted, []byte("one")) },
		"Remove": func(c *icloud) error { return c.Remove("a.md", []byte("one")) },
	} {
		c, _ := testCloud(t)
		put(t, c, "a.md", "one")
		release := holding(t, c, "a.md")
		done := make(chan error)
		go func() { done <- try(c) }()
		select {
		case err := <-done:
			t.Errorf("%s did not wait: %v", what, err)
			release(func() {})
			continue
		case <-time.After(300 * time.Millisecond):
		}
		release(func() { put(t, c, "a.md", "iCloud's") })
		wantErr(t, what, <-done, ErrChanged)
		is(t, c, "a.md", "iCloud's")
	}
}

// The wait for a file that another app never lets go of ends, with an
// error and the file as it was, and the next write goes through.
func TestWaitEnds(t *testing.T) {
	c, _ := testCloud(t)
	c.wait = 200 * time.Millisecond
	put(t, c, "a.md", "one")
	release := holding(t, c, "a.md")
	wantErr(t, "Write", c.Write("a.md", []byte("two"), noted, []byte("one")), errBusy)
	wantErr(t, "Remove", c.Remove("a.md", []byte("one")), errBusy)
	is(t, c, "a.md", "one")
	release(func() {})
	c.wait = patience
	do(t, c.Write("a.md", []byte("two"), noted, []byte("one")))
	is(t, c, "a.md", "two")
}

// A new file is not put over one that came at the last moment, from an app
// that does not coordinate.
func TestMoveNew(t *testing.T) {
	c, _ := testCloud(t)
	put(t, c, "from", "new")
	put(t, c, "a.md", "one")
	from, to := filepath.Join(c.root, "from"), filepath.Join(c.root, "a.md")
	wantErr(t, "over a file", move(from, to, true), ErrChanged)
	is(t, c, "a.md", "one")
	do(t, move(from, to, false))
	is(t, c, "a.md", "new")
}

// What iCloud said of a file is asked again after a change of the file, and
// after a while.
func TestSentAgain(t *testing.T) {
	c, _ := testCloud(t)
	put(t, c, "a.md", "one")
	now := time.Now()
	c.now = func() time.Time { return now }
	// Here iCloud answers that it does not have the file; that it did is
	// what List keeps.
	remember := func() {
		info, err := os.Lstat(filepath.Join(c.root, "a.md"))
		do(t, err)
		st := info.Sys().(*syscall.Stat_t)
		c.sent[""] = map[string]sentAs{"a.md": {st.Ino, st.Size, st.Ctimespec, now}}
	}
	sent := func() bool {
		items, err := c.List("")
		do(t, err)
		return items[0].Sent
	}
	remember()
	if !sent() || !sent() {
		t.Error("asked again at once")
	}
	do(t, os.Chtimes(filepath.Join(c.root, "a.md"), noted, noted))
	if sent() {
		t.Error("not asked after a change")
	}
	remember()
	now = now.Add(sentAgain)
	if sent() {
		t.Error("not asked after a while")
	}
}

// An upload that failed for want of room in iCloud says so, whichever part
// of macOS says it; that iCloud can't be reached is not a failure.
func TestUploadError(t *testing.T) {
	do(t, onThread(func() error {
		mk := func(domain string, code int, under objc.ID) objc.ID {
			info := objc.ID(objc.GetClass("NSMutableDictionary")).Send(objc.RegisterName("dictionary"))
			if under != 0 {
				info.Send(objc.RegisterName("setObject:forKey:"), under, nsString("NSUnderlyingError"))
			}
			return objc.ID(objc.GetClass("NSError")).Send(objc.RegisterName("errorWithDomain:code:userInfo:"), nsString(domain), code, info)
		}
		full := mk(fileProviderDomain, providerQuota, 0)
		for _, e := range []objc.ID{mk(cocoaDomain, cocoaQuota, 0), full, mk(cocoaDomain, 512, full)} {
			wantErr(t, "no room", uploadError(goError(e)), ErrFull)
		}
		if err := uploadError(goError(mk(cocoaDomain, cocoaServer, 0))); err != nil {
			t.Errorf("not reached: %v", err)
		}
		if err := uploadError(goError(mk(cocoaDomain, 512, 0))); err == nil || errors.Is(err, ErrFull) {
			t.Errorf("another error: %v", err)
		}
		return nil
	}))
}

// Conflicts reads the versions put aside, and Settle settles those, but
// not one that came since. macOS has no way to make a conflict without
// iCloud: here they are ordinary versions of a file.
func TestConflicts(t *testing.T) {
	c, _ := testCloud(t)
	c.versions = objc.RegisterName("otherVersionsOfItemAtURL:")
	put(t, c, "a.md", "here")
	add := func(text string) {
		from := filepath.Join(filepath.Dir(c.drive), "version")
		do(t, os.WriteFile(from, []byte(text), 0o600))
		do(t, os.Chtimes(from, noted, noted))
		do(t, onThread(func() error {
			var nserr objc.ID
			if mac.version.Send(objc.RegisterName("addVersionOfItemAtURL:withContentsOfURL:options:error:"),
				fileURL(filepath.Join(c.root, "a.md")), fileURL(from), uint(0), &nserr) == 0 {
				t.Skip("this disk keeps no versions: ", goError(nserr))
			}
			return nil
		}))
	}
	texts := func() (all []string) {
		vs, err := c.Conflicts("a.md")
		do(t, err)
		for _, v := range vs {
			all = append(all, string(v.Data))
			if d := v.Modified.Sub(noted); d < -time.Millisecond || d > time.Millisecond {
				t.Errorf("version of %v", v.Modified)
			}
		}
		slices.Sort(all)
		return all
	}
	if got := texts(); len(got) > 0 {
		t.Fatalf("versions of a new file: %q", got)
	}
	add("one")
	add("two")
	if got := texts(); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("versions %q", got)
	}
	add("since")
	do(t, c.Settle("a.md"))
	if got := texts(); !slices.Equal(got, []string{"since"}) {
		t.Errorf("after settling: %q", got)
	}
	do(t, c.Settle("a.md"))
	if got := texts(); len(got) > 0 {
		t.Errorf("after settling again: %q", got)
	}
	is(t, c, "a.md", "here")
}

// A version that has a place and is not there yet may still come: none is
// settled till then. One without a place is gone.
func TestConflictNotHereYet(t *testing.T) {
	c, _ := testCloud(t)
	c.versions = objc.RegisterName("otherVersionsOfItemAtURL:")
	put(t, c, "a.md", "here")
	do(t, onThread(func() error {
		var nserr objc.ID
		path := fileURL(filepath.Join(c.root, "a.md"))
		if mac.version.Send(objc.RegisterName("addVersionOfItemAtURL:withContentsOfURL:options:error:"), path, path, uint(0), &nserr) == 0 {
			t.Skip("this disk keeps no versions: ", goError(nserr))
		}
		return nil
	}))
	is := c.textAt
	c.textAt = func(objc.ID) string { return filepath.Join(c.root, "on its way") }
	_, err := c.Conflicts("a.md")
	wantErr(t, "Conflicts", err, ErrNotHere)
	do(t, c.Settle("a.md"))
	c.textAt = is
	if all, err := c.Conflicts("a.md"); err != nil || len(all) != 1 {
		t.Fatalf("%d versions, %v: settled unread", len(all), err)
	}
	c.textAt = func(objc.ID) string { return "" }
	if all, err := c.Conflicts("a.md"); err != nil || len(all) != 0 {
		t.Errorf("%d versions, %v", len(all), err)
	}
	do(t, c.Settle("a.md"))
	c.textAt = is
	if all, err := c.Conflicts("a.md"); err != nil || len(all) != 0 {
		t.Errorf("%d versions left, %v", len(all), err)
	}
}

// A file that iCloud has a newer text of is not here, and is neither written
// over nor removed.
func TestStale(t *testing.T) {
	c, _ := testCloud(t)
	put(t, c, "a.md", "one")
	stale := true
	c.stale = func(string) bool { return stale }
	items, err := c.List("")
	do(t, err)
	if len(items) != 1 || items[0].Here || !items[0].Stale {
		t.Errorf("%+v", items)
	}
	wantErr(t, "Write", c.Write("a.md", []byte("two"), noted, []byte("one")), ErrChanged, ErrNotHere)
	wantErr(t, "Remove", c.Remove("a.md", []byte("one")), ErrChanged, ErrNotHere)
	is(t, c, "a.md", "one")
	stale = false
	if items, err = c.List(""); err != nil || !items[0].Here {
		t.Errorf("%+v, %v", items, err)
	}
	do(t, c.Remove("a.md", []byte("one")))
}

// Who is signed in is known again from what the state keeps of it.
func TestAccount(t *testing.T) {
	c, _ := testCloud(t)
	as := "one"
	c.token = func() objc.ID { return nsString(as) }
	one, same := c.Account(nil)
	if len(one) == 0 || !same {
		t.Fatalf("%d bytes, %v", len(one), same)
	}
	if _, same = c.Account(one); !same {
		t.Error("the same account is another")
	}
	if _, same = c.Account([]byte("damaged")); !same {
		t.Error("one not known is another")
	}
	as = "two"
	if _, same = c.Account(one); same {
		t.Error("another account is the same")
	}
}

// BenchmarkList500 lists 500 notes, asking iCloud about each, and with its
// answers known.
func BenchmarkList500(b *testing.B) {
	dir := b.TempDir()
	c := newICloud(dir, "Gocast", filepath.Join(dir, "caches"))
	c.token = noToken
	if err := c.Open(true); err != nil {
		b.Fatal(err)
	}
	known := map[string]sentAs{}
	for i := range 500 {
		name := fmt.Sprintf("n%d.md", i)
		path := filepath.Join(c.root, name)
		if err := os.WriteFile(path, []byte("note"), 0o600); err != nil {
			b.Fatal(err)
		}
		info, _ := os.Lstat(path)
		st := info.Sys().(*syscall.Stat_t)
		known[name] = sentAs{st.Ino, st.Size, st.Ctimespec, time.Now()}
	}
	b.Run("asked", func(b *testing.B) {
		for b.Loop() {
			_, _ = c.List("")
		}
	})
	b.Run("known", func(b *testing.B) {
		for b.Loop() {
			c.sent[""] = known
			_, _ = c.List("")
		}
	})
}

func BenchmarkWrite(b *testing.B) {
	dir := b.TempDir()
	c := newICloud(dir, "Gocast", filepath.Join(dir, "caches"))
	c.token = noToken
	if err := c.Open(true); err != nil {
		b.Fatal(err)
	}
	var was []byte
	for i := 0; b.Loop(); i++ {
		data := fmt.Appendf(nil, "note %d", i)
		if err := c.Write("a.md", data, noted, was); err != nil {
			b.Fatal(err)
		}
		was = data
	}
}

func BenchmarkOnline(b *testing.B) {
	c := ICloud()
	for b.Loop() {
		c.Online()
	}
}
