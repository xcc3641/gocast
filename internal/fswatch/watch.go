// Package fswatch tells when something changes in folders of the disk: on
// macOS with FSEvents, which costs nothing while nothing changes, and
// elsewhere by looking every two seconds.
package fswatch

import (
	"errors"
	"sync"
	"time"
)

// Watch calls changed when something changed at or below one of paths: a
// file written, made, moved or removed, or its attributes changed, as
// iCloud does once it has sent one. It does not say what: the caller
// looks. Changes within latency come as one call, and those during a call
// as one more after it; the calls are made one at a time, on a goroutine of
// their own. The caller's own changes count as well.
//
// A path that is not there yet is reported once it appears; one that goes
// because a folder above it is moved away is not. Watch looks
// the paths up, so for a folder in iCloud Drive it waits as long as the
// system asks the user for permission: call it once that is given.
//
// stop ends the watch; no call begins after it returns, but one may still
// be running. It may be called more than once, and from changed.
func Watch(paths []string, latency time.Duration, changed func()) (stop func(), err error) {
	if len(paths) == 0 {
		return nil, errors.New("fswatch: nothing to watch")
	}
	// wake holds one signal: more while it waits are the same news.
	wake := make(chan struct{}, 1)
	end, err := watch(paths, latency, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	stopped := false
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-wake:
			}
			mu.Lock()
			off := stopped
			mu.Unlock()
			if off {
				return
			}
			changed()
		}
	}()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return
		}
		stopped = true
		close(done)
		end()
	}, nil
}
