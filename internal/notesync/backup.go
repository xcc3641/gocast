package notesync

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// backupPrefix begins the name of the notes' copies, which stand beside
	// their folder; the date follows.
	backupPrefix = "notes-backup-"
	// halfBackup begins the name of one being made.
	halfBackup = ".notes-backup-"
)

// backUp copies the notes' folder, all of it, beside it, before the sync
// changes anything for the first time. A copy under its name is a whole one.
// It goes 30 days after the notes were all in iCloud (purge).
func (s *Sync) backUp() error {
	dir := s.local.Dir()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	empty := true
	for _, e := range entries {
		empty = empty && strings.HasPrefix(e.Name(), ".")
	}
	if !empty {
		name, err := s.copyNotes(dir, filepath.Dir(dir))
		if err != nil {
			return err
		}
		s.st.Backups = append(s.st.Backups, name)
	}
	s.fresh = false
	s.save() // from now on there is a state: no other copy
	return nil
}

// copyNotes copies the folder dir into the folder in, and returns the copy's
// name.
func (s *Sync) copyNotes(dir, in string) (string, error) {
	if halves, err := filepath.Glob(filepath.Join(in, halfBackup+"*")); err == nil {
		for _, half := range halves { // Gocast quit as it made it
			_ = os.RemoveAll(half)
		}
	}
	half, err := os.MkdirTemp(in, halfBackup+"*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(half) // once renamed, nothing
	if err := copyFolder(dir, half); err != nil {
		return "", err
	}
	base := filepath.Join(in, backupPrefix+s.now().Format("2006-01-02"))
	to := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			return filepath.Base(to), os.Rename(half, to)
		} else if err != nil {
			return "", err
		}
		to = base + "-" + itoa(i)
	}
}

// backups are the copies backUp made.
func (s *Sync) backups() (paths []string) {
	in := filepath.Dir(s.local.Dir())
	entries, err := os.ReadDir(in)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() && backupName.MatchString(e.Name()) {
			paths = append(paths, filepath.Join(in, e.Name()))
		}
	}
	return paths
}

// backupName matches the name of a copy backUp made, and no other.
var backupName = regexp.MustCompile(`^` + backupPrefix + `\d{4}-\d\d-\d\d(-\d+)?$`)

// copyFolder copies what is in the folder from into the folder to, there
// already: files (0600), folders (0700) and links, with their times.
func copyFolder(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			continue // being written
		}
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // gone meanwhile
		}
		if err != nil {
			return err
		}
		switch mode := info.Mode(); {
		case mode.IsDir():
			if err = os.Mkdir(dst, 0o700); err == nil {
				err = copyFolder(src, dst)
			}
		case mode&fs.ModeSymlink != 0:
			var at string
			if at, err = os.Readlink(src); err == nil {
				err = os.Symlink(at, dst)
			}
			if err == nil {
				continue // its time is not the note's
			}
		case mode.IsRegular():
			err = copyFile(src, dst)
		default:
			continue
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.Chtimes(dst, info.ModTime(), info.ModTime())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}
