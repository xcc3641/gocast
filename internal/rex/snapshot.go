package rex

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// A terminal stream starts with a snapshot of the terminal in Ghostty's
// format (libghostty-vt's snapshot.h): an envelope, "GHOSTSNP" and a
// version, then records, each a tag (u16), a payload length (u32), a
// CRC32C (u32) and the payload. Its empty READY and FINISH records end
// what renders and the whole; the program's bytes follow.
const (
	snapMagic     = "GHOSTSNP"
	snapEnvelope  = 10
	snapRecordHdr = 10
	// maxSnapshot bounds a snapshot: past it, the stream is not one.
	maxSnapshot = 512 << 20
)

// Snapshot is a terminal's snapshot as escape sequences: VT, fed to a
// terminal of Cols×Rows, shows what the snapshot's showed, scrollback
// included.
type Snapshot struct {
	VT         []byte
	Cols, Rows int
}

// SnapshotDecoder decodes a terminal snapshot. Decode gets a buffer that
// may hold the whole snapshot, then more: it returns the snapshot and the
// bytes it took, or ErrIncomplete when the snapshot goes on past b.
type SnapshotDecoder interface {
	Decode(b []byte) (snap Snapshot, n int, err error)
}

// ErrIncomplete is a SnapshotDecoder's error for a snapshot cut short.
var ErrIncomplete = errors.New("rex: snapshot incomplete")

// snapReader gathers a stream's snapshot as it arrives, and decodes it
// once it may be whole: at the end of each empty record, as READY and
// FINISH are, which only the last decode, at FINISH, takes. It reads the
// records' framing, not their tags, which the format's version may change.
type snapReader struct {
	dec   SnapshotDecoder
	buf   []byte
	next  int // where the next record starts in buf
	tries int // decodes that found the snapshot cut short
}

// maxSnapTries bounds the decodes of a snapshot: it has few empty records
// (READY, FINISH, a ground CONTINUATION), and one it never takes is bad.
const maxSnapTries = 16

// feed adds b. Once the snapshot is whole it returns it, done, and the
// bytes after it, the program's.
func (r *snapReader) feed(b []byte) (snap Snapshot, rest []byte, done bool, err error) {
	r.buf = append(r.buf, b...)
	if r.next == 0 {
		if len(r.buf) < snapEnvelope {
			if !bytes.HasPrefix([]byte(snapMagic), r.buf[:min(len(r.buf), len(snapMagic))]) {
				return Snapshot{}, nil, false, errors.New("rex: the stream does not start with a snapshot")
			}
			return Snapshot{}, nil, false, nil
		}
		if string(r.buf[:len(snapMagic)]) != snapMagic {
			return Snapshot{}, nil, false, errors.New("rex: the stream does not start with a snapshot")
		}
		r.next = snapEnvelope
	}
	for len(r.buf)-r.next >= snapRecordHdr {
		n := int(binary.LittleEndian.Uint32(r.buf[r.next+2:]))
		end := r.next + snapRecordHdr + n
		if n > maxSnapshot || end > maxSnapshot {
			return Snapshot{}, nil, false, fmt.Errorf("rex: snapshot over %d bytes", maxSnapshot)
		}
		if end > len(r.buf) {
			break
		}
		r.next = end
		if n != 0 {
			continue
		}
		snap, used, err := r.dec.Decode(r.buf[:end])
		if errors.Is(err, ErrIncomplete) {
			if r.tries++; r.tries >= maxSnapTries {
				return Snapshot{}, nil, false, errors.New("rex: the stream's snapshot does not decode")
			}
			continue
		}
		if err != nil {
			return Snapshot{}, nil, false, err
		}
		rest = append([]byte(nil), r.buf[used:]...)
		r.buf = nil
		return snap, rest, true, nil
	}
	return Snapshot{}, nil, false, nil
}
