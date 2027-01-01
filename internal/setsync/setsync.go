// Package setsync keeps the shortcuts, the settings and the terminal
// presets the same on the user's Macs, through the folder Gocast in iCloud
// Drive (notesync.Cloud).
//
// What is synced is a Doc: a flat map, one key for each thing the user can
// set on its own (keys.go). Each Mac keeps, for each key, the value and when
// it was set (Item), and writes all it knows in one file of its own, which
// no other Mac writes: iCloud never has a file changed in two places. To
// merge is to take, for each key, the item set last, in all the files: the
// same on every Mac, whatever comes first, and as often as it is done. So
// each file has everything, and none is needed.
//
// A key Gocast does not know, of a later version, is carried along as it is.
package setsync

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"strings"
)

// Doc is what is set, by its key: a key not in it is at its default.
type Doc map[string]json.RawMessage

func (d Doc) has(key string) bool { _, ok := d[key]; return ok }

// equal reports whether d and o have the same values.
func (d Doc) equal(o Doc) bool {
	return maps.EqualFunc(d, o, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })
}

// Item is what a key was set to, and when.
type Item struct {
	// Value is nil for a key put back to its default, or removed.
	Value json.RawMessage `json:"v,omitempty"`
	// At is when, in milliseconds since 1970 by the clock of that Mac, but
	// always after all it had seen by then: of two changes, one made knowing
	// the other is the later one, however wrong the clocks are.
	At int64 `json:"at"`
	// By is the Mac.
	By string `json:"by"`
	// First is a value that was there as the Mac began to sync: no one knows
	// since when. It gives way to any change, and to the first of a Mac that
	// began earlier.
	First bool `json:"first,omitempty"`
}

// over reports whether i takes the place of o: a total order.
func (i Item) over(o Item) bool {
	if i.First != o.First {
		return o.First
	}
	c := cmp.Or(cmp.Compare(i.At, o.At), strings.Compare(i.By, o.By))
	if i.First {
		c = -c
	}
	if c == 0 {
		// A shortcut taken away has the time of what took it (settle).
		c = cmp.Or(-cmp.Compare(len(i.Value), len(o.Value)), bytes.Compare(i.Value, o.Value))
	}
	return c > 0
}

// items are the items by their keys.
type items map[string]Item

// take merges o into it.
func (m items) take(o items) {
	for key, i := range o {
		if old, ok := m[key]; !ok || i.over(old) {
			m[key] = i
		}
	}
}

// last is the latest time in it.
func (m items) last() (at int64) {
	for _, i := range m {
		at = max(at, i.At)
	}
	return at
}

// doc are the values in it.
func (m items) doc() Doc {
	d := Doc{}
	for key, i := range m {
		if i.Value != nil {
			d[key] = i.Value
		}
	}
	return d
}

// format is the files' format. A later Gocast that needs another writes a
// higher number, and this one leaves the file alone.
const format = 1

// file is what a Mac writes to iCloud Drive.
type file struct {
	Format int   `json:"format"`
	Items  items `json:"items"`
}

func (f file) encode() ([]byte, error) {
	data, err := json.MarshalIndent(f, "", " ")
	return append(data, '\n'), err
}

// parseFile reads another Mac's file; ok is false for a later format.
func parseFile(data []byte) (m items, ok bool, err error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, false, err
	}
	if f.Format != format {
		return nil, f.Format > format, nil
	}
	for key, i := range f.Items {
		if i.Value = compact(i.Value); i.At <= 0 {
			delete(f.Items, key)
			continue
		}
		f.Items[key] = i
	}
	return f.Items, true, nil
}

// compact is v with no spaces, for values to be compared as they are; null
// is no value.
func compact(v json.RawMessage) json.RawMessage {
	if v == nil {
		return nil
	}
	var b bytes.Buffer
	if json.Compact(&b, v) != nil || b.String() == "null" {
		return nil
	}
	return b.Bytes()
}
