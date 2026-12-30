//go:build !darwin

package fswatch

import (
	"io/fs"
	"maps"
	"path/filepath"
	"time"
)

// every is how often watch looks.
const every = 2 * time.Second

// watch calls signal when what is at or below paths is no longer what it
// was when last looked at.
func watch(paths []string, _ time.Duration, signal func()) (func(), error) {
	done := make(chan struct{})
	was := look(paths)
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
			}
			if now := look(paths); !maps.Equal(was, now) {
				was = now
				signal()
			}
		}
	}()
	return func() { close(done) }, nil
}

// seen is what tells that a file changed.
type seen struct {
	size     int64
	modified int64
}

// look is every file and folder at or below paths; what can't be read is
// as if it were not there.
func look(paths []string) map[string]seen {
	all := map[string]seen{}
	for _, p := range paths {
		_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if info, err := d.Info(); err == nil {
				all[path] = seen{info.Size(), info.ModTime().UnixNano()}
			}
			return nil
		})
	}
	return all
}
