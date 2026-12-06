package rex

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// maxMessage bounds a message of the server in a terminal stream: one
// longer is not the server's, and is dropped.
const maxMessage = 1 << 20

// filter takes the server's own messages out of a terminal stream: APC
// sequences ESC _ rex1;<nonce>;<json> ESC \ carrying the channel's nonce.
// The program's bytes, look-alikes it printed included, go on in order.
// A message may be cut across reads: what may begin one is held until it
// does or does not.
type filter struct {
	prefix []byte // ESC _ rex1;<nonce>;
	k      int    // bytes of prefix matched, before the message's JSON
	in     bool   // in a message, after the prefix
	esc    bool   // in a message, the byte before was ESC
	msg    []byte // the message's JSON so far
}

func newFilter(nonce uint64) *filter {
	return &filter{prefix: []byte("\x1b_rex1;" + strconv.FormatUint(nonce, 10) + ";")}
}

// feed passes on b: the program's bytes to data, the messages it
// completes to msg, in the order they came. data gets bytes of its own.
func (f *filter) feed(b []byte, data, msg func([]byte)) {
	var out []byte
	flush := func() {
		if len(out) > 0 {
			data(out)
			out = nil
		}
	}
	defer flush()
	for len(b) > 0 {
		switch {
		case f.in:
			c := b[0]
			if f.esc && c != '\\' {
				// Not the end of an APC: not the server's, which writes
				// JSON, so no ESC, in its messages. Dropped; its ESC may
				// start another, c next.
				f.reset()
				f.k = 1
				continue
			}
			b = b[1:]
			switch {
			case f.esc:
				m := f.msg
				f.reset()
				flush()
				msg(m)
			case c == 0x1b:
				f.esc = true
			case len(f.msg) >= maxMessage:
				f.reset()
			default:
				f.msg = append(f.msg, c)
			}
		case f.k > 0:
			c := b[0]
			if c == f.prefix[f.k] {
				b = b[1:]
				f.k++
				if f.k == len(f.prefix) {
					f.k, f.in, f.msg = 0, true, nil
				}
				continue
			}
			// Not a message: what was held is the program's, and c
			// starts over (it may be an ESC).
			out = append(out, f.prefix[:f.k]...)
			f.k = 0
		default:
			i := bytes.IndexByte(b, 0x1b)
			if i < 0 {
				out = append(out, b...)
				return
			}
			out = append(out, b[:i]...)
			b = b[i+1:]
			f.k = 1
		}
	}
}

func (f *filter) reset() { f.k, f.in, f.esc, f.msg = 0, false, false, nil }

// StreamEvent is a message of the server in a terminal stream.
type StreamEvent struct {
	// Type is resize, theme or child_exited; another type is passed on
	// with Raw alone.
	Type string `json:"type"`

	// resize: the terminal's size, its cell's in pixels (0 unknown), and
	// the block's owner when it was set.
	Cols       int    `json:"cols,omitempty"`
	Rows       int    `json:"rows,omitempty"`
	CellWidth  int    `json:"cell_width_px,omitempty"`
	CellHeight int    `json:"cell_height_px,omitempty"`
	Owner      string `json:"owner,omitempty"`

	// theme: the terminal's default colors, RRGGBB or #RRGGBB, "" for the
	// built-in one; palette changes as index=RRGGBB; scheme light or dark.
	Theme

	// child_exited: the program's exit code.
	ExitCode int `json:"exit_code,omitempty"`

	Raw json.RawMessage `json:"-"`
}

func parseStreamEvent(b []byte) (StreamEvent, bool) {
	var ev StreamEvent
	if err := json.Unmarshal(b, &ev); err != nil || ev.Type == "" {
		return StreamEvent{}, false
	}
	ev.Raw = append(json.RawMessage(nil), b...)
	return ev, true
}
