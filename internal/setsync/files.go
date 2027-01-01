package setsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gocast/internal/presets"
)

const (
	// keepFor is how long what the sync took the place of is kept.
	keepFor = 30 * 24 * time.Hour
	day     = 24 * time.Hour
	// keptFolder has the presets deleted or replaced, a file for each.
	keptFolder = "settings-kept"
	// backupPrefix begins the names of the folders with the files as they
	// were before this Mac began to sync; the date follows. halfBackup
	// begins that of one being made.
	backupPrefix = "settings-backup-"
	halfBackup   = ".settings-backup-"
)

var backupName = regexp.MustCompile(`^` + backupPrefix + `(\d{4}-\d\d-\d\d)(-\d+)?$`)

// backUp copies the files, those that are there, into a folder of its own in
// dir, and returns it: "" with nothing to copy. A folder under its name is
// whole.
func backUp(dir string, files []string, now time.Time) (string, error) {
	halves, _ := filepath.Glob(filepath.Join(dir, halfBackup+"*"))
	for _, half := range halves { // Gocast quit as it made it
		_ = os.RemoveAll(half)
	}
	half, err := os.MkdirTemp(dir, halfBackup+"*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(half) // once renamed, nothing
	some := false
	for _, f := range files {
		data, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(half, filepath.Base(f)), data, 0o600)
		}
		if err != nil {
			return "", err
		}
		some = true
	}
	if !some {
		return "", nil
	}
	base := filepath.Join(dir, backupPrefix+now.Format("2006-01-02"))
	to := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			return to, os.Rename(half, to)
		} else if err != nil {
			return "", err
		}
		to = fmt.Sprintf("%s-%d", base, i)
	}
}

// Kept is a preset that was deleted, on this Mac or another, or that is
// another now, as it was: with the values of its environment variables, so
// it never leaves this Mac.
type Kept struct {
	Preset  presets.Preset `json:"preset"`
	Here    HerePreset     `json:"here"`
	At      time.Time      `json:"at"`
	Deleted bool           `json:"deleted,omitempty"` // and not replaced

	file string
}

// DaysLeft is how many days it is still kept, 1 on its last.
func (k Kept) DaysLeft(now time.Time) int {
	return min(max(int((keepFor-now.Sub(k.At)+day-1)/day), 1), int(keepFor/day))
}

// Keep writes k into dir, Gocast's own folder.
func Keep(dir string, k Kept) error {
	folder := filepath.Join(dir, keptFolder)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(folder, ".tmp-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // once renamed, nothing
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	base := filepath.Join(folder, k.At.Format("2006-01-02-150405"))
	for i := 1; ; i++ {
		to := fmt.Sprintf("%s-%d.json", base, i)
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			return os.Rename(f.Name(), to)
		} else if err != nil {
			return err
		}
	}
}

// KeptIn are the presets kept in dir, the last first.
func KeptIn(dir string, now time.Time) []Kept {
	files, _ := filepath.Glob(filepath.Join(dir, keptFolder, "*.json"))
	var all []Kept
	for _, file := range files {
		data, err := os.ReadFile(file)
		k := Kept{file: file}
		if err == nil && json.Unmarshal(data, &k) == nil && k.Preset.Name != "" && now.Sub(k.At) < keepFor {
			all = append(all, k)
		}
	}
	slices.SortFunc(all, func(a, b Kept) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(b.file, a.file)
	})
	return all
}

// Forget removes k, which is back among the presets.
func (k Kept) Forget() error { return os.Remove(k.file) }

// Purge removes from dir what was kept long enough.
func Purge(dir string, now time.Time) {
	files, _ := filepath.Glob(filepath.Join(dir, keptFolder, "*.json"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		var k Kept
		if err == nil && json.Unmarshal(data, &k) == nil && now.Sub(k.At) >= keepFor {
			_ = os.Remove(file)
		}
	}
	_ = os.Remove(filepath.Join(dir, keptFolder)) // empty, it goes
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if m := backupName.FindStringSubmatch(e.Name()); m != nil && e.IsDir() {
			if at, err := time.ParseInLocation("2006-01-02", m[1], now.Location()); err == nil && now.Sub(at) >= keepFor+day {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
}
