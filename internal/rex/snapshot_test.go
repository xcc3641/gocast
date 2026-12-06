package rex

import (
	"encoding/binary"
	"testing"
)

// record is a snapshot record: tag, payload length, a CRC (not checked
// here), payload.
func record(tag uint16, payload string) []byte {
	b := binary.LittleEndian.AppendUint16(nil, tag)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(payload)))
	b = binary.LittleEndian.AppendUint32(b, 0)
	return append(b, payload...)
}

// fakeDecoder takes a snapshot that has two empty records, as READY and
// FINISH, and counts its decodes.
type fakeDecoder struct{ calls int }

func (d *fakeDecoder) Decode(b []byte) (Snapshot, int, error) {
	d.calls++
	empty, at := 0, snapEnvelope
	for at+snapRecordHdr <= len(b) {
		n := int(binary.LittleEndian.Uint32(b[at+2:]))
		at += snapRecordHdr + n
		if n == 0 {
			if empty++; empty == 2 {
				return Snapshot{VT: []byte("restored"), Cols: 80, Rows: 24}, at, nil
			}
		}
	}
	return Snapshot{}, 0, ErrIncomplete
}

// The snapshot is gathered across the stream's messages, however they
// cut it, decoded only at its empty records, and the bytes after it are
// the program's.
func TestSnapReader(t *testing.T) {
	snap := []byte(snapMagic + "\x01\x00")
	snap = append(snap, record(1, "terminal")...)
	snap = append(snap, record(3, "page rows")...)
	snap = append(snap, record(5, "")...) // READY
	snap = append(snap, record(4, "history")...)
	snap = append(snap, record(6, "")...) // FINISH
	stream := append(append([]byte(nil), snap...), "$ prompt"...)
	for n := 1; n <= len(stream); n++ {
		dec := &fakeDecoder{}
		r := &snapReader{dec: dec}
		var got Snapshot
		var rest []byte
		done := false
		for b := stream; len(b) > 0 && !done; {
			k := min(n, len(b))
			var err error
			var more []byte
			got, more, done, err = r.feed(b[:k])
			if err != nil {
				t.Fatalf("pieces of %d: %v", n, err)
			}
			b = b[k:]
			if done {
				rest = append(more, b...)
			}
		}
		if !done || string(got.VT) != "restored" || string(rest) != "$ prompt" || dec.calls != 2 {
			t.Fatalf("pieces of %d: done %v, %q, rest %q, %d decodes", n, done, got.VT, rest, dec.calls)
		}
	}
}

// A stream that does not start with a snapshot fails at once.
func TestSnapReaderRejectsOtherStreams(t *testing.T) {
	r := &snapReader{dec: &fakeDecoder{}}
	if _, _, _, err := r.feed([]byte("GHOST")); err != nil {
		t.Fatalf("a snapshot's start: %v", err)
	}
	if _, _, _, err := r.feed([]byte("XX")); err == nil {
		t.Error("not a snapshot: no error")
	}
}
