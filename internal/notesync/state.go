package notesync

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// stamp tells a file from the same file changed, without reading it.
type stamp struct {
	Size int64 `json:"size,omitempty"`
	Mod  int64 `json:"mod,omitempty"` // nanoseconds
}

func stampOf(size int64, mod time.Time) stamp { return stamp{size, mod.UnixNano()} }

func (s stamp) time() time.Time { return time.Unix(0, s.Mod) }

// known is a file's text by its sum, as of a stamp.
type known struct {
	stamp
	sum string
}

// record is what the sync knows of a note: what tells a change here from
// one elsewhere.
type record struct {
	// Base is the text both sides had last, and iCloud too: its sum.
	Base string `json:"base,omitempty"`
	// Sent is the text written to iCloud Drive that iCloud has not said it
	// has: another text found in its place was written without knowing it.
	Sent string `json:"sent,omitempty"`
	// Sum is the text of the file in iCloud Drive as of Stamp: it need not
	// be read again, nor downloaded.
	Sum   string `json:"sum,omitempty"`
	Stamp stamp  `json:"stamp,omitzero"`
	// Past are the texts the one here was made from, the last ones: one of
	// them iCloud puts aside is nothing anyone would miss.
	Past []string `json:"past,omitempty"`
}

// sending notes that sum is written to iCloud Drive.
func (r *record) sending(sum string) {
	r.had(r.Base, sum)
	r.had(r.Sent, sum)
	r.Sent = sum
}

// had notes that sum follows the text was.
func (r *record) had(was, sum string) {
	if was != "" && was != sum {
		r.Past = append(slices.DeleteFunc(r.Past, func(v string) bool { return v == was || v == sum }), was)
		r.Past = r.Past[max(0, len(r.Past)-past):]
	}
}

// took notes that the text here is what c, in iCloud, has.
func (r *record) took(c *side) {
	*r = record{Base: c.sum, Sum: c.sum, Stamp: c.stamp, Past: r.Past}
}

// state is what the sync keeps between runs, in a file on this Mac.
// Without it, the notes are merged as the first time: nothing is lost.
type state struct {
	Device string             `json:"device"`
	Notes  map[string]*record `json:"notes"`
	Mine   device             `json:"mine"`
	// Said is what this Mac's file in iCloud Drive has, and Saying what it
	// is about to: another text in it is another Mac's.
	Said   string `json:"said,omitempty"`
	Saying string `json:"saying,omitempty"`
	// Pinned are the notes pinned here as the sync left them: a list with
	// others is the user's doing.
	Pinned []string `json:"pinned,omitempty"`
	// Told are the other copies this Mac said it has.
	Told map[string]time.Time `json:"told,omitempty"`
	// Since is when this Mac began to sync: what was kept twice before is
	// nothing to tell it.
	Since time.Time `json:"since,omitzero"`
	// Merged: the notes both sides had at first are put together.
	Merged bool `json:"merged,omitempty"`
	// Paused for notes missing from iCloud (Missing).
	Paused bool `json:"paused,omitempty"`
}

// device is what a Mac says of its notes, in a file of its own in iCloud
// Drive: no two Macs write one file, so none is changed in two places.
type device struct {
	// Deleted are the notes deleted on it, and when.
	Deleted map[string]deletion `json:"deleted,omitempty"`
	Pins    map[string]pin      `json:"pins,omitempty"`
	// Copies are the other copies it kept.
	Copies map[string]copyOf `json:"copies,omitempty"`
}

// deletion is that a note was deleted, and with what text.
type deletion struct {
	At  time.Time `json:"at"`
	Sum string    `json:"sum,omitempty"`
}

// pin is that a note was pinned, or unpinned, and when.
type pin struct {
	On bool      `json:"on"`
	At time.Time `json:"at"`
}

// copyOf is that a note was kept, with the text Sum, as the other copy of
// the note Of.
type copyOf struct {
	Of  string    `json:"of"`
	At  time.Time `json:"at"`
	Sum string    `json:"sum"`
}

func (d *device) make() {
	if d.Deleted == nil {
		d.Deleted = map[string]deletion{}
	}
	if d.Pins == nil {
		d.Pins = map[string]pin{}
	}
	if d.Copies == nil {
		d.Copies = map[string]copyOf{}
	}
}

func (d *device) empty() bool { return len(d.Deleted)+len(d.Pins)+len(d.Copies) == 0 }

func (d *device) encode() ([]byte, error) {
	data, err := json.MarshalIndent(d, "", " ")
	return append(data, '\n'), err
}

func parseDevice(data []byte) (device, error) {
	var d device
	err := json.Unmarshal(data, &d)
	return d, err
}

// newDevice is a name for this Mac's file in iCloud Drive.
func newDevice() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func itoa(i int) string { return strconv.Itoa(i) }

// loadState reads the state of the file path; damaged or not there, a new
// one.
func loadState(path string) *state {
	st := &state{}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, st) != nil {
			st = &state{}
		}
	}
	if st.Device == "" {
		st.Device = newDevice()
	}
	if st.Notes == nil {
		st.Notes = map[string]*record{}
	}
	for id, r := range st.Notes {
		if r == nil {
			delete(st.Notes, id)
		}
	}
	if st.Told == nil {
		st.Told = map[string]time.Time{}
	}
	st.Mine.make()
	return st
}

// writeFile writes the file path whole or not at all.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
