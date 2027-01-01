package notesync

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ebitengine/purego/objc"
	"howett.net/plist"
)

const (
	// driveFolder is iCloud Drive's folder, below the user's.
	driveFolder = "Library/Mobile Documents/com~apple~CloudDocs"
	// cachesFolder is Gocast's folder in ~/Library/Caches, where a file is
	// written before it goes to iCloud Drive.
	cachesFolder = "com.hugo.gocast"

	// tmpPrefix begins the names of files being written, here and in the
	// notes' own folder.
	tmpPrefix = ".tmp-"

	// patience is how long a write waits for another app that is using the
	// file, iCloud's own among them.
	patience = 10 * time.Second

	// An answer of iCloud that it has a file is good for as long as the
	// file is the same, if it was not given right after a change (it may be
	// about the text before), but for sentAgain at most: a conflict may not
	// show in the file.
	sentSettles = time.Minute
	sentAgain   = 10 * time.Minute
)

// ICloud is the folder Gocast in iCloud Drive: an ordinary folder there,
// which the user sees in Finder and iCloud keeps the same on their devices.
func ICloud() Cloud {
	home, _ := os.UserHomeDir()
	caches, _ := os.UserCacheDir()
	return newICloud(filepath.Join(home, driveFolder), FolderName, filepath.Join(caches, cachesFolder))
}

// Folder is the folder in iCloud Drive.
func Folder() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, driveFolder, FolderName)
}

// Pretend is the folder dir as if it were in iCloud Drive, all of it sent:
// for trying Gocast with others on one Mac.
func Pretend(dir string) Cloud {
	c := newICloud(filepath.Dir(dir), filepath.Base(dir), filepath.Join(filepath.Dir(dir), tmpPrefix+"writing"))
	c.token = noToken
	c.pretend = true
	return c
}

// icloud is the Cloud of a folder in iCloud Drive. It keeps to its one
// caller's goroutine, so it has no lock.
type icloud struct {
	drive string // iCloud Drive's folder
	root  string // Gocast's folder in it
	tmp   string // where files are written first: the same volume, not synced

	// token is who is signed in to iCloud (ubiquityIdentityToken), 0 for no
	// one.
	token   func() objc.ID
	pretend bool          // Pretend: a file is sent once it is written
	wait    time.Duration // patience
	now     func() time.Time
	// evicted reports whether a file's or a folder's content is in iCloud
	// alone.
	evicted func(*syscall.Stat_t) bool
	// stale reports whether iCloud has a newer text of the file at path.
	stale func(path string) bool
	// textAt is where the text of an NSFileVersion is, "" for nowhere any
	// more.
	textAt func(version objc.ID) string
	// versions is what NSFileVersion is asked for the conflicts.
	versions objc.SEL

	// sent are the files iCloud said it has, by the folder listed and their
	// names.
	sent map[string]map[string]sentAs
	// told are the versions Conflicts gave of a file, by its name: their
	// persistentIdentifiers, retained. Settle settles only those.
	told map[string][]objc.ID
}

// sentAs is a file as it was when iCloud said that it has it. A change of
// any kind changes the time of its change.
type sentAs struct {
	inode   uint64
	size    int64
	changed syscall.Timespec
	asked   time.Time
}

// newICloud is the Cloud of the folder name in drive, which writes its files
// in tmp first.
func newICloud(drive, name, tmp string) *icloud {
	return &icloud{
		drive: drive,
		root:  filepath.Join(drive, name),
		tmp:   tmp,
		token: func() objc.ID { return mac.manager.Send(selManager).Send(selToken) },
		stale: func(path string) bool {
			values := fileURL(path).Send(selValues, mac.status, uintptr(0))
			if values == 0 {
				return false
			}
			v := values.Send(selFor, mac.keyStatus)
			return v != 0 && objc.Send[bool](v, selIsEqual, mac.downloaded)
		},
		textAt: func(version objc.ID) string {
			if url := version.Send(selURL); url != 0 {
				return goString(url.Send(selPath))
			}
			return ""
		},
		wait: patience,
		now:  time.Now,
		evicted: func(st *syscall.Stat_t) bool {
			const dataless = 0x40000000 // SF_DATALESS
			return st.Flags&dataless != 0
		},
		versions: selUnresolved,
		sent:     map[string]map[string]sentAs{},
		told:     map[string][]objc.ID{},
	}
}

// noToken is a token for a folder that is not in iCloud Drive.
func noToken() objc.ID { return nsString("no one") }

func (c *icloud) signedIn() bool { return c.token() != 0 }

func (c *icloud) Account(was []byte) (now []byte, same bool) {
	same = true
	err := onThread(func() error {
		token := c.token()
		now = archived(token)
		// Apple has the token compared by isEqual:, not by what it is as
		// data. One that can't be read any more says nothing.
		if old := unarchived(was); old != 0 && token != 0 {
			same = objc.Send[bool](old, selIsEqual, token)
		}
		return nil
	})
	return now, same || err != nil
}

func (c *icloud) Open(create bool) error {
	return onThread(func() error {
		if !c.signedIn() {
			return ErrNoDrive
		}
		// The first look may ask the user, and waits for the answer.
		if _, err := os.Lstat(c.drive); errors.Is(err, fs.ErrNotExist) {
			return ErrNoDrive
		} else if err != nil {
			return c.denied(err)
		}
		f, err := c.stat(c.root)
		if errors.Is(err, fs.ErrNotExist) {
			if !create {
				return ErrNoFolder
			}
			if err := os.Mkdir(c.root, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return c.denied(err)
			}
			f, err = c.stat(c.root)
		}
		if err != nil {
			return c.denied(err)
		}
		if !f.IsDir() {
			return fmt.Errorf("%s is not a folder", c.root)
		}
		if !f.here {
			return nil // List has it fetched.
		}
		// Seeing the folder is not reading it.
		if err := readable(c.root); err != nil {
			return c.denied(err)
		}
		return nil
	})
}

// readable tries to read the folder at path.
func readable(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err := d.Readdirnames(1); err != nil && err != io.EOF {
		return err
	}
	return nil
}

// denied is err as Open gives it: the user's no is ErrNoPermission.
func (c *icloud) denied(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%w: %w", ErrNoPermission, err)
	}
	return notHere(err)
}

// problem is err of a file as the other methods give it. The user's no is
// about the whole folder: where that can be read, it is something of the
// file (locked in Finder, say).
func (c *icloud) problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrPermission):
		if rerr := readable(c.root); rerr != nil {
			return c.denied(fmt.Errorf("%w; the folder: %w", err, rerr))
		}
		return err
	case errors.Is(err, fs.ErrNotExist):
		// Without the folder, the file is not known to be gone.
		if _, rerr := os.Lstat(c.root); errors.Is(rerr, fs.ErrNotExist) {
			return ErrNoFolder
		}
		return err
	}
	return notHere(err)
}

// notHere makes ErrNotHere of the error of reading what is only in iCloud,
// on a thread that must not download it.
func notHere(err error) error {
	if errors.Is(err, syscall.EDEADLK) {
		return fmt.Errorf("%w: %w", ErrNotHere, err)
	}
	return err
}

// path is where the file name is. The names come from files other Macs
// wrote too: none may lead out of the folder.
func (c *icloud) path(name string) (string, error) {
	if name == "." || !filepath.IsLocal(name) {
		return "", fmt.Errorf("not a name in the folder: %q", name)
	}
	return filepath.Join(c.root, name), nil
}

// file is a file or folder as it is on the disk.
type file struct {
	fs.FileInfo
	// here is false for one whose content is only in iCloud. From macOS 14
	// on it is still there, without its content. On macOS 13, the file
	// ".name.icloud" stands for it: FileInfo is that one's, at stub.
	here bool
	stub string
}

// stat is the file at path.
func (c *icloud) stat(path string) (file, error) {
	info, err := os.Lstat(path)
	if err == nil {
		return file{FileInfo: info, here: !c.evicted(info.Sys().(*syscall.Stat_t))}, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		stub := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".icloud")
		if info, serr := os.Lstat(stub); serr == nil {
			return file{FileInfo: info, stub: stub}, nil
		}
	}
	return file{}, err
}

// stubbed is the name of the file that the file name stands for on macOS 13,
// or name.
func stubbed(name string) string {
	if real, ok := strings.CutSuffix(name, ".icloud"); ok && len(real) > 1 && real[0] == '.' {
		return real[1:]
	}
	return name
}

// stubSize is the size of the file that the one at path stands for, 0 when
// it doesn't say.
func stubSize(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var stub struct {
		Size int64 `plist:"NSURLFileSizeKey"`
	}
	_, _ = plist.Unmarshal(data, &stub)
	return stub.Size
}

func (c *icloud) List(sub string) (items []Item, err error) {
	err = onThread(func() error {
		items, err = c.list(sub)
		return err
	})
	return items, err
}

func (c *icloud) list(sub string) ([]Item, error) {
	dir := c.root
	if sub != "" {
		var err error
		if dir, err = c.path(sub); err != nil {
			return nil, err
		}
	}
	d, err := c.stat(dir)
	if errors.Is(err, fs.ErrNotExist) && sub != "" {
		if err = c.problem(err); errors.Is(err, fs.ErrNotExist) {
			return nil, nil // Nothing is in it yet.
		}
	}
	if err != nil {
		return nil, c.problem(err)
	}
	if !d.here {
		// iCloud has not said yet what is in the folder: not that nothing
		// is.
		_ = c.download(dir)
		return nil, ErrNotHere
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, c.problem(err)
	}
	now := c.now()
	was, sent := c.sent[sub], map[string]sentAs{}
	items := make([]Item, 0, len(entries))
	listed := make(map[string]bool, len(entries))
	for _, e := range entries {
		name := stubbed(e.Name())
		if listed[name] || name == ".DS_Store" || strings.HasPrefix(name, tmpPrefix) {
			continue
		}
		listed[name] = true
		path := filepath.Join(dir, name)
		f, err := c.stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // gone since
		}
		if err != nil {
			return nil, c.problem(err)
		}
		if !f.Mode().IsRegular() {
			if !strings.HasPrefix(name, ".") {
				items = append(items, Item{Name: name, Folder: true})
			}
			continue
		}
		st := f.Sys().(*syscall.Stat_t)
		it := Item{Name: name, Size: f.Size(), Modified: f.ModTime(), Changed: st.Ctimespec.Nano(), Here: f.here}
		if !f.here {
			// What is only in iCloud is in iCloud.
			it.Sent = true
			if f.stub != "" {
				it.Size, it.Modified = stubSize(f.stub), time.Time{}
			}
			items = append(items, it)
			continue
		}
		// Asking iCloud about a file asks another process: only when the
		// answer may be new.
		as := sentAs{st.Ino, st.Size, st.Ctimespec, now}
		if a, ok := was[name]; ok && a.inode == as.inode && a.size == as.size && a.changed == as.changed &&
			now.Sub(a.asked) >= 0 && now.Sub(a.asked) < sentAgain {
			it.Sent = true
			sent[name] = a
		} else {
			ask(path, &it)
			it.Sent = it.Sent || c.pretend
			it.Stale = c.stale(path)
			it.Here = !it.Stale
			if it.Sent && it.Here && it.Err == nil && !it.Conflicts && now.Sub(time.Unix(st.Ctimespec.Unix())) > sentSettles {
				sent[name] = as
			}
		}
		items = append(items, it)
	}
	c.sent[sub] = sent
	return items, nil
}

// ask fills in what iCloud says of the file at path; a file that is not in
// iCloud Drive has none of it.
func ask(path string, it *Item) {
	values := fileURL(path).Send(selValues, mac.keys, uintptr(0))
	if values == 0 {
		return
	}
	is := func(key objc.ID) bool {
		v := values.Send(selFor, key)
		return v != 0 && objc.Send[bool](v, selBool)
	}
	it.Sent = is(mac.keyUploaded)
	it.Conflicts = is(mac.keyConflicts)
	if e := goError(values.Send(selFor, mac.keyUploadError)); e != nil {
		it.Err = uploadError(e)
	}
}

// uploadError is why a file could not be sent.
func uploadError(e *nsError) error {
	switch {
	case e.is(cocoaDomain, cocoaQuota), e.is(fileProviderDomain, providerQuota):
		return fmt.Errorf("%w: %w", ErrFull, e)
	case e.is(cocoaDomain, cocoaServer), e.is(fileProviderDomain, providerServer):
		// iCloud can't be reached. Every file has this right after a write
		// too, till it is sent: it is not sent yet, no more.
		return nil
	}
	return e
}

func (c *icloud) Read(name string) (data []byte, mod time.Time, err error) {
	err = onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		data, mod, err = c.read(path)
		return c.problem(err)
	})
	return data, mod, err
}

// read reads the file at path, if it is here.
func (c *icloud) read(path string) ([]byte, time.Time, error) {
	f, err := c.stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !f.here {
		return nil, time.Time{}, ErrNotHere
	}
	if !f.Mode().IsRegular() {
		return nil, time.Time{}, fmt.Errorf("%s is not a file", path)
	}
	r, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer r.Close()
	info, err := r.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, time.Time{}, err
	}
	return data, info.ModTime(), nil
}

// still is nil when the file at path is was, nil for not there, and
// ErrChanged when not. Of a file not downloaded it can't be known, which is
// ErrChanged too, and ErrNotHere as well.
func (c *icloud) still(path string, was []byte) error {
	data, _, err := c.read(path)
	switch err = c.problem(err); {
	case errors.Is(err, ErrNotHere):
		return fmt.Errorf("%w: %w", ErrChanged, err)
	case errors.Is(err, fs.ErrNotExist):
		if was == nil {
			return nil
		}
		return ErrChanged
	case err != nil:
		return err
	case was == nil || !bytes.Equal(data, was):
		return ErrChanged
	case c.stale(path):
		// iCloud has another text already, which this would do away with.
		_ = c.download(path)
		return fmt.Errorf("%w: %w", ErrChanged, ErrNotHere)
	}
	return nil
}

func (c *icloud) Write(name string, data []byte, mod time.Time, was []byte) error {
	return onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		// Before the wait: a coordinated write would download the file.
		if err := c.still(path, was); err != nil {
			return err
		}
		if err := c.makeFolders(filepath.Dir(name)); err != nil {
			return c.problem(err)
		}
		if err := os.MkdirAll(c.tmp, 0o700); err != nil {
			return err
		}
		tmp, err := tempFile(c.tmp, data, mod)
		if err != nil {
			return err
		}
		defer os.Remove(tmp) // after the rename, nothing
		// Apple wants ForReplacing for a new file, whatever is in its way,
		// and not for new content of the same one: an app that has the note
		// open would close it.
		how := writingContent
		if was == nil {
			how = writingForReplacing
		}
		return c.coordinate(path, how, func() error {
			if err := c.still(path, was); err != nil {
				return err
			}
			err := move(tmp, path, was == nil)
			if errors.Is(err, syscall.EXDEV) {
				// The caches are on another disk: the file is written next
				// to its place, under a name that List leaves out.
				near, terr := tempFile(filepath.Dir(path), data, mod)
				if terr != nil {
					return c.problem(terr)
				}
				defer os.Remove(near)
				err = move(near, path, was == nil)
			}
			return c.problem(err)
		})
	})
}

// makeFolders makes the folder sub in the folder, and those it is in: never
// the folder itself, which is gone when it is not there.
func (c *icloud) makeFolders(sub string) error {
	if sub == "." {
		return nil
	}
	if err := c.makeFolders(filepath.Dir(sub)); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(c.root, sub), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// move renames from to to; for a file that is new, never over another.
func move(from, to string, isNew bool) error {
	if !isNew {
		return os.Rename(from, to)
	}
	switch err := renameNew(from, to); {
	case errors.Is(err, syscall.EEXIST):
		return ErrChanged
	case errors.Is(err, syscall.ENOTSUP), errors.Is(err, syscall.EINVAL):
		return os.Rename(from, to) // a disk that can't tell
	default:
		return err
	}
}

// tempFile writes data to a file of its own in dir (0600), modified at mod.
// It is on the disk before it takes a note's place: a note that lost its
// text with the power would be taken for one emptied.
func tempFile(dir string, data []byte, mod time.Time) (string, error) {
	f, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chtimes(f.Name(), mod, mod)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (c *icloud) Remove(name string, was []byte) error {
	return onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		if was == nil {
			return errors.New("remove: no text to compare with")
		}
		if err := c.still(path, was); err != nil {
			return err
		}
		return c.coordinate(path, writingForDeleting, func() error {
			if err := c.still(path, was); err != nil {
				return err
			}
			return c.problem(os.Remove(path))
		})
	})
}

// NSFileCoordinatorWritingOptions.
const (
	writingContent      uint = 0
	writingForDeleting  uint = 1 << 0
	writingForReplacing uint = 1 << 3
)

// errBusy is a file another app keeps for itself: for now.
var errBusy = errors.New("another app is using the file")

// coordinate runs fn, on this thread, while no other app that coordinates,
// as iCloud does, reads or writes the file at path. It waits for them c.wait
// at most.
func (c *icloud) coordinate(path string, how uint, fn func() error) error {
	co := mac.coordinator.Send(selAlloc).Send(selPresenter, uintptr(0))
	if co == 0 {
		return errors.New("no file coordinator")
	}
	defer co.Send(selRelease)
	ran, result := false, error(nil)
	// The block's URL is the file's new one, had it been moved while this
	// waited. fn is about the name, and finds out by itself.
	block := objc.NewBlock(func(objc.Block, objc.ID) {
		ran, result = true, fn()
	})
	defer block.Release()

	cancelled := make(chan struct{})
	timer := time.AfterFunc(c.wait, func() {
		defer close(cancelled)
		_ = onThread(func() error {
			co.Send(selCancel)
			return nil
		})
	})
	var nserr objc.ID
	co.Send(selCoordinate, fileURL(path), how, &nserr, block)
	if !timer.Stop() {
		<-cancelled // it uses co
	}
	if ran {
		return result
	}
	e := goError(nserr)
	switch {
	case e == nil, e.is(cocoaDomain, cocoaCancelled):
		return errBusy
	case e.is(cocoaDomain, cocoaNoRead, cocoaNoWrite) && readable(c.root) != nil:
		return fmt.Errorf("%w: %w", ErrNoPermission, e)
	}
	return c.problem(e)
}

func (c *icloud) Fetch(name string) error {
	return onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		f, err := c.stat(path)
		if err != nil {
			return c.problem(err)
		}
		if f.here && !c.stale(path) {
			return nil
		}
		return c.problem(c.download(path))
	})
}

// download asks iCloud for the file or folder at path, and does not wait.
func (c *icloud) download(path string) error {
	var nserr objc.ID
	if objc.Send[bool](mac.manager.Send(selManager), selDownload, fileURL(path), &nserr) {
		return nil
	}
	if e := goError(nserr); e != nil {
		return e
	}
	return errors.New("iCloud does not download the file")
}

func (c *icloud) Conflicts(name string) (all []Version, err error) {
	err = onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		c.forget(name)
		var told []objc.ID
		each(mac.version.Send(c.versions, fileURL(path)), func(v objc.ID) {
			if err != nil {
				return
			}
			// Without a place its text is gone: nothing to keep of it, and it
			// is settled with the others.
			if at := c.textAt(v); at != "" {
				data, _, rerr := c.read(at)
				if rerr = notHere(rerr); errors.Is(rerr, fs.ErrNotExist) {
					rerr = ErrNotHere // it has one, and may still come
				}
				if errors.Is(rerr, ErrNotHere) {
					_ = c.download(at)
				}
				if err = rerr; err != nil {
					return
				}
				all = append(all, Version{Data: data, Modified: goTime(v.Send(selModified))})
			}
			told = append(told, v.Send(selIdentifier).Send(selRetain))
		})
		if err != nil {
			for _, id := range told {
				id.Send(selRelease)
			}
			all = nil
			return err
		}
		if len(told) > 0 {
			c.told[name] = told
		}
		return nil
	})
	return all, err
}

// forget lets go of the versions Conflicts gave of the file name.
func (c *icloud) forget(name string) {
	for _, id := range c.told[name] {
		id.Send(selRelease)
	}
	delete(c.told, name)
}

// Settle settles the versions that Conflicts gave last, and leaves one that
// came since: no one has read its text yet.
func (c *icloud) Settle(name string) error {
	return onThread(func() error {
		path, err := c.path(name)
		if err != nil {
			return err
		}
		told := c.told[name]
		if len(told) == 0 {
			return nil
		}
		// A coordinated write would download the file.
		if f, err := c.stat(path); err != nil {
			return c.problem(err)
		} else if !f.here {
			return ErrNotHere
		}
		err = c.coordinate(path, writingContent, func() error {
			each(mac.version.Send(c.versions, fileURL(path)), func(v objc.ID) {
				id := v.Send(selIdentifier)
				for _, t := range told {
					if objc.Send[bool](id, selIsEqual, t) {
						v.Send(selSetResolved, true)
						// Resolved, it is no conflict any more. That it goes
						// too only saves its room.
						v.Send(selRemove, uintptr(0))
						break
					}
				}
			})
			return nil
		})
		if err == nil {
			c.forget(name)
		}
		return err
	})
}

func (c *icloud) Online() bool { return reachable()() }
