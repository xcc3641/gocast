package app

import (
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
)

// iconRetryAfter is how long an icon that could not be had is not asked
// for again while a window stays open: an app being installed or updated
// has none for a while, and asking every frame would cost a broken app's
// icon a call to the system each time.
const iconRetryAfter = 5 * time.Second

// iconCache keeps the icons of files and apps, drawn once, by key (a path,
// with the size where there are several). A failure is not kept for good:
// it is asked for again the next time the window shows, or iconRetryAfter
// later. An icon is fetched again when its file changed (an app updated,
// reinstalled), which shown checks as the window shows, not every frame.
type iconCache struct {
	entries map[string]*iconEntry
	shows   int // the times shown was called
	now     func() time.Time
}

type iconEntry struct {
	bitmap *ui.Bitmap // nil: could not be had
	path   string
	stamp  iconStamp // of path as the icon was fetched
	shows  int       // the showing it was fetched in
	at     time.Time // when it was fetched
}

// iconStamp tells a file or an app bundle changed: the modification times
// of the path and, for a bundle, of its Info.plist and Resources folder
// (zero where missing), which an install or update touches.
type iconStamp [3]int64

func newIconCache() *iconCache {
	return &iconCache{entries: map[string]*iconEntry{}, now: time.Now}
}

func stampOf(path string) iconStamp {
	var s iconStamp
	for i, p := range []string{path, filepath.Join(path, "Contents", "Info.plist"), filepath.Join(path, "Contents", "Resources")} {
		if fi, err := os.Stat(p); err == nil {
			s[i] = fi.ModTime().UnixNano()
		}
	}
	return s
}

// get is the icon kept under key, else fetch's, of the file at path; nil
// while it can't be had.
func (c *iconCache) get(key, path string, fetch func() *ui.Bitmap) *ui.Bitmap {
	now := c.now()
	if e, ok := c.entries[key]; ok {
		if e.bitmap != nil || (e.shows == c.shows && now.Sub(e.at) < iconRetryAfter) {
			return e.bitmap
		}
	}
	e := &iconEntry{path: path, stamp: stampOf(path), shows: c.shows, at: now}
	e.bitmap = fetch()
	c.entries[key] = e
	return e.bitmap
}

// put keeps b as the icon under key, of the file at path (screenshots
// give icons the tests can't fetch).
func (c *iconCache) put(key, path string, b *ui.Bitmap) {
	c.entries[key] = &iconEntry{bitmap: b, path: path, stamp: stampOf(path), shows: c.shows, at: c.now()}
}

// shown is the window showing: the icons that could not be had may be
// asked for again, and those of files changed since are dropped, to be
// fetched again as they draw.
func (c *iconCache) shown() {
	c.shows++
	for key, e := range c.entries {
		if e.bitmap != nil && e.path != "" && stampOf(e.path) != e.stamp {
			delete(c.entries, key)
		}
	}
}

// decodeIcon is the icon of the file at path, size DIPs drawn for the
// sharpest display, from the system; nil if it has none or can't say.
func decodeIcon(path string, size int) *ui.Bitmap {
	data, err := sysFileIcon(path, int(float64(size)*sysMaxScale()))
	if err != nil {
		return nil
	}
	b, _ := ui.DecodeBitmap(data)
	return b
}
