package notesync

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// stamp tells a file from the same file changed, without reading it.
type stamp struct {
	Size    int64 `json:"size,omitempty"`
	Mod     int64 `json:"mod,omitempty"` // nanoseconds, 0 for not known
	Changed int64 `json:"changed,omitempty"`
}

func stampOf(size int64, mod time.Time) stamp {
	if mod.IsZero() {
		return stamp{Size: size}
	}
	return stamp{Size: size, Mod: mod.UnixNano()}
}

func (s stamp) time() time.Time { return time.Unix(0, s.Mod) }

// known is a file's text by its sum, as of a stamp.
type known struct {
	stamp
	info fs.FileInfo
	sum  string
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
	// Theirs is the last text that came from elsewhere: it may have been seen
	// by no one on this Mac, whatever is written over it.
	Theirs string `json:"theirs,omitempty"`
	// Past are the texts the one here was made from, the last ones: one of
	// them iCloud puts aside is nothing anyone would miss.
	Past []string `json:"past,omitempty"`
	// Seen are all the texts the note had here (brief): one of them come
	// again, with its old time, is no change.
	Seen []string `json:"seen,omitempty"`
	// Gone: it went from iCloud Drive with no one saying why. What has its
	// name there next need not be made from the text here.
	Gone bool `json:"gone,omitempty"`
	// Met are when other Macs deleted the note, of the deletions it came
	// back after, and Answered those it was sent back after.
	Met      []time.Time `json:"met,omitempty"`
	Answered []time.Time `json:"answered,omitempty"`
	// Came are the lines the note has from elsewhere (lineSum): the others
	// were typed here.
	Came []uint64 `json:"came,omitempty"`
}

// brief is enough of a sum to know a text a note had.
func brief(sum string) string { return sum[:min(len(sum), 16)] }

// saw notes that the note had the text sum.
func (r *record) saw(sum string) {
	if sum = brief(sum); sum != "" {
		r.Seen = append(slices.DeleteFunc(r.Seen, func(v string) bool { return v == sum }), sum)
		r.Seen = r.Seen[max(0, len(r.Seen)-seen):]
	}
}

// knew reports whether the note had the text sum.
func (r *record) knew(sum string) bool { return slices.Contains(r.Seen, brief(sum)) }

// unsure is the record of a note whose text in iCloud Drive is not known
// to be made from the one here, or the other way round.
func (r *record) unsure() *record {
	r.saw(r.Base)
	r.saw(r.Sent)
	return &record{Theirs: r.Theirs, Past: r.Past, Seen: r.Seen, Met: r.Met, Answered: r.Answered, Came: r.Came}
}

func (r *record) clone() *record {
	c := *r
	c.Past, c.Seen = slices.Clone(r.Past), slices.Clone(r.Seen)
	return &c
}

// deletion is that the note is deleted, with what it had.
func (r *record) deletion(at time.Time, sum string) deletion {
	r.saw(r.Base)
	r.saw(r.Sent)
	return deletion{At: at, Sum: sum, Seen: slices.Clone(r.Seen)}
}

// knows reports whether the file c is as it was when its text was read.
func (r *record) knows(c *side, now time.Time) bool {
	switch {
	case r.Sum == "" || r.Stamp.Size != c.Size || c.item.Stale:
		return false
	case c.item.Here:
		return r.Stamp == c.stamp
	case r.Stamp == c.stamp:
		return true
	case c.Mod != 0:
		// Written just now, it may be another of the same size and second.
		return r.Stamp.Mod == c.Mod && now.Sub(c.time()) >= lately
	}
	// What stands in for it now (macOS 13) says its size alone: taken off
	// the Mac to save room, or changed elsewhere to a text as long.
	return false
}

// sending notes that sum is written to iCloud Drive.
func (r *record) sending(sum string) {
	r.had(r.Base, sum)
	r.had(r.Sent, sum)
	r.Sent, r.Gone = sum, false
}

// had notes that sum follows the text was.
func (r *record) had(was, sum string) {
	if was != "" && was != sum {
		r.saw(was)
		r.Past = append(slices.DeleteFunc(r.Past, func(v string) bool { return v == was || v == sum }), was)
		r.Past = r.Past[max(0, len(r.Past)-past):]
	}
}

// took notes that the text here is what c, in iCloud, has.
func (r *record) took(c *side) {
	u := r.unsure()
	*r = *u
	r.Base, r.Sum, r.Stamp = c.sum, c.sum, c.stamp
}

// state is what the sync keeps between runs, in a file on this Mac.
// Without it, the notes are merged as the first time: nothing is lost.
type state struct {
	Device string             `json:"device"`
	Notes  map[string]*record `json:"notes"`
	Mine   device             `json:"mine"`
	// Whose: the records say what came from elsewhere (Theirs). An earlier
	// Gocast's do not.
	Whose bool `json:"whose,omitempty"`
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
	// Whole is when all the notes were first the same here and in iCloud.
	Whole time.Time `json:"whole,omitzero"`
	// Backups are the names of the notes' copies made before (backUp): another
	// build, with a state of its own, may have made some beside them.
	Backups []string `json:"backups,omitempty"`
	// Merging are the notes about to give way to another of the same text.
	Merging map[string]string `json:"merging,omitempty"`
	// Paused for notes missing from iCloud (Missing). Asked is when the user
	// said last what to do.
	Paused bool      `json:"paused,omitempty"`
	Asked  time.Time `json:"asked,omitzero"`
	// Doubts are the notes moved to the Trash with no Mac saying it deleted
	// them: one may say yet that it deleted another text.
	Doubts map[string]doubt `json:"doubts,omitempty"`
	// Account is whose iCloud Drive it is (Cloud.Account).
	Account []byte `json:"account,omitempty"`
	// Kept are the texts in keptDir, the last one last.
	Kept []*keptText `json:"kept,omitempty"`
}

// doubt is a note moved to the Trash, to be put back whole.
type doubt struct {
	ID       string      `json:"id"`
	Text     []byte      `json:"text"`
	Mod      int64       `json:"mod"`
	At       time.Time   `json:"at"`
	Answered []time.Time `json:"answered,omitempty"`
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

// deletion is that a note was deleted, with what text, and which it had
// before (brief): a Mac with another one keeps the note.
type deletion struct {
	At   time.Time `json:"at"`
	Sum  string    `json:"sum,omitempty"`
	Seen []string  `json:"seen,omitempty"`
	// Back is the text the note came back with there, "" for none yet:
	// another Mac's need not be what others have of it.
	Back string `json:"back,omitempty"`
}

func (d deletion) of(sum string) bool { return d.Sum == sum || slices.Contains(d.Seen, brief(sum)) }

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

// deleted reports whether the note id is deleted on the Mac, with what.
func (d *device) deleted(id string) (deletion, bool) {
	v, ok := d.Deleted[id]
	return v, ok && v.Back == ""
}

// back notes that the note id is there again, with the text sum.
func (d *device) back(id, sum string) {
	if v, ok := d.deleted(id); ok && sum != "" {
		v.Back = sum
		d.Deleted[id] = v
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
	d.keys()
	return d, err
}

// keys has all the notes by their keys: an earlier Gocast wrote their
// names as they are.
func (d *device) keys() {
	d.Deleted, d.Pins, d.Copies = byKey(d.Deleted), byKey(d.Pins), byKey(d.Copies)
	for other, v := range d.Copies {
		v.Of = key(v.Of)
		d.Copies[other] = v
	}
}

func byKey[V any](m map[string]V) map[string]V {
	all := make(map[string]V, len(m))
	for id, v := range m {
		all[key(id)] = v
	}
	return all
}

// newDevice is a name for this Mac's file in iCloud Drive.
func newDevice() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func itoa(i int) string { return strconv.Itoa(i) }

// loadState reads the state of the file path; damaged or not there, a new
// one, which it says.
func loadState(path string) (st *state, fresh bool) {
	st = &state{}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, st) != nil {
		st, fresh = &state{}, true
	}
	if st.Device == "" {
		st.Device = newDevice()
	}
	st.Notes, st.Told = byKey(st.Notes), byKey(st.Told)
	for i, id := range st.Pinned {
		st.Pinned[i] = key(id)
	}
	for id, r := range st.Notes {
		if r == nil {
			delete(st.Notes, id)
		} else if !st.Whose && r.Theirs == "" {
			r.Theirs = r.Base // it may be
		}
	}
	st.Whose = true
	if st.Merging == nil {
		st.Merging = map[string]string{}
	}
	if st.Doubts == nil {
		st.Doubts = map[string]doubt{}
	}
	st.Mine.keys()
	return st, fresh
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
