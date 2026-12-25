package app

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io/fs"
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

// sysIconCheck runs work, the look at the cached icons' files, off the
// main thread, then what it returns on it: hundreds of files, some on
// network volumes, are not to be looked at as a window shows. Tests run
// both at once.
var sysIconCheck = func(work func() func()) {
	go func() {
		done := work()
		runOnMain(done)
	}()
}

// iconCache keeps the icons of files and apps, drawn once, by key (a path,
// with the size where there are several). A failure is not kept for good:
// it is asked for again the next time the window shows, or iconRetryAfter
// later. An icon is fetched again when its file changed (an app updated,
// reinstalled), and forgotten when its file is gone, which shown looks at
// as the window shows, off the main thread (sysIconCheck): what it finds
// applies once the look is done, at the latest the next showing.
type iconCache struct {
	entries  map[string]*iconEntry
	shows    int // the times shown was called
	now      func() time.Time
	checking bool // a look at the files is under way
	// changed tells the views showing the icons that some were dropped,
	// to be fetched again: they draw again. Nil: nothing to tell.
	changed func()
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
	s, _ := statIcon(path)
	return s
}

// statIcon is the stamp of the file at path, and whether it is gone; an
// icon of no file ("", the generic app icon) has none, and is not gone.
func statIcon(path string) (s iconStamp, gone bool) {
	if path == "" {
		return s, false
	}
	for i, p := range []string{path, filepath.Join(path, "Contents", "Info.plist"), filepath.Join(path, "Contents", "Resources")} {
		fi, err := os.Stat(p)
		switch {
		case err == nil:
			s[i] = fi.ModTime().UnixNano()
		case i == 0 && errors.Is(err, fs.ErrNotExist):
			return s, true
		}
	}
	return s, false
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
// asked for again at once; off the main thread, the files are looked at,
// and the icons of those changed since are dropped, to be fetched again
// as they draw, and those of files gone (had or not) forgotten. One look
// at a time: a showing during one adds none.
func (c *iconCache) shown() {
	c.shows++
	if c.checking {
		return
	}
	type look struct {
		key   string
		e     *iconEntry
		path  string
		stamp iconStamp
		had   bool
	}
	looks := make([]look, 0, len(c.entries))
	for key, e := range c.entries {
		if e.path != "" {
			looks = append(looks, look{key, e, e.path, e.stamp, e.bitmap != nil})
		}
	}
	if len(looks) == 0 {
		return
	}
	c.checking = true
	sysIconCheck(func() func() {
		var drop []look
		for _, l := range looks {
			s, gone := statIcon(l.path)
			if gone || (l.had && s != l.stamp) {
				drop = append(drop, l)
			}
		}
		return func() {
			c.checking = false
			for _, l := range drop {
				if c.entries[l.key] == l.e { // not fetched again meanwhile
					delete(c.entries, l.key)
				}
			}
			if len(drop) > 0 && c.changed != nil {
				c.changed()
			}
		}
	})
}

// decodeIcon is the icon of the file at path, size DIPs drawn for the
// sharpest display, from the system; nil if it has none or can't say.
func decodeIcon(path string, size int) *ui.Bitmap {
	data, err := sysFileIcon(path, int(float64(size)*sysMaxScale()))
	if err != nil {
		return nil
	}
	return iconBitmap(data)
}

// iconBitmap is the icon of the PNG data the system gave; nil if it is
// not one, or wholly transparent: the system's icon services, not ready
// yet (just after login, an app being installed), give a blank image,
// which, kept, would leave the row without an icon for good.
func iconBitmap(data []byte) *ui.Bitmap {
	if img, err := png.Decode(bytes.NewReader(data)); err == nil && blankImage(img) {
		return nil
	}
	b, _ := ui.DecodeBitmap(data)
	return b
}

// blankImage reports whether img is wholly transparent.
func blankImage(img image.Image) bool {
	var pix []byte
	switch m := img.(type) {
	case *image.NRGBA:
		pix = m.Pix
	case *image.RGBA:
		pix = m.Pix
	default:
		r := img.Bounds()
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
					return false
				}
			}
		}
		return true
	}
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0 {
			return false
		}
	}
	return true
}
