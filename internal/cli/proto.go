package cli

import (
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Protocol is the version of the messages between the command and
// Gocast. It goes up only when an older side would misread a newer one:
// a field added is no reason, a request added is one. The fields protocol
// and version of both messages, and error of the reply, stay as they are
// in every version, for each side to tell that the other is of another.
const Protocol = 1

// The most the command sends as a note's text, and the most either side
// reads as a message: JSON writes a control character in six bytes.
const (
	MaxText    = 10 << 20
	maxMessage = 6*MaxText + 1<<20
)

// Op is what a request asks.
type Op string

const (
	OpAdd         Op = "note.new"
	OpAppend      Op = "note.append"
	OpList        Op = "note.list"
	OpSearch      Op = "note.search"
	OpShow        Op = "note.show"
	OpOpen        Op = "note.open"
	OpAwake       Op = "awake.start"
	OpAwakeStop   Op = "awake.stop"
	OpAwakeStatus Op = "awake.status"
)

// reads reports whether the request changes nothing, and can be sent
// again when no answer came.
func (o Op) reads() bool {
	switch o {
	case OpList, OpSearch, OpShow, OpAwakeStatus:
		return true
	}
	return false
}

// Request is what the command asks of Gocast: one JSON value, alone on
// its connection.
type Request struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version,omitempty"` // the command's
	Op       Op     `json:"op"`
	// Note is a note's ID or its full title.
	Note  string `json:"note,omitempty"`
	Text  string `json:"text,omitempty"`
	Query string `json:"query,omitempty"`
	// Minutes is how long to keep awake, 0 until stopped.
	Minutes int `json:"minutes,omitempty"`
}

// Code is what went wrong, in a reply.
type Code string

const (
	CodeProtocol  Code = "protocol"  // another version's protocol
	CodeNotFound  Code = "not_found" // no such note
	CodeAmbiguous Code = "ambiguous" // several notes: Reply.Notes
	CodeEmpty     Code = "empty"     // no text
	CodeNotText   Code = "not_text"  // the text isn't text
	CodeTooLong   Code = "too_long"  // over MaxText
	CodeSave      Code = "save"      // the note could not be written
	CodeAwake     Code = "awake"     // Keep Awake could not start
	CodeTimeout   Code = "timeout"   // Gocast took too long
)

// Reply answers a request: Error, or what the request asks for in the
// other fields.
type Reply struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version,omitempty"` // Gocast's
	// Locale is the language Gocast shows, which the command speaks.
	Locale string `json:"locale,omitempty"`
	Error  Code   `json:"error,omitempty"`
	// Begun alone is no answer yet: Gocast begins to do what the request
	// asks. A connection that ends without it did nothing.
	Begun bool `json:"begun,omitempty"`
	// Note is the note added, appended to, shown or opened; Notes those
	// listed, found, or of one title.
	Note  *Note  `json:"note,omitempty"`
	Notes []Note `json:"notes,omitempty"`
	Awake *Awake `json:"awake,omitempty"`
}

// Note is a note in a reply.
type Note struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"` // "" for none
	Modified time.Time `json:"modified"`
	Pinned   bool      `json:"pinned"`
	Snippet  string    `json:"snippet,omitempty"` // note.search
	Text     string    `json:"text,omitempty"`    // note.show
	Raw      []byte    `json:"raw,omitempty"`     // of note.show too: the text, where it isn't UTF-8
}

// Awake is Keep Awake as it is after the request.
type Awake struct {
	Active bool `json:"active"`
	// Ends is when it ends, nil for until stopped.
	Ends *time.Time `json:"ends,omitempty"`
	// Says is the sentence that says so (copy.md 18.2), in Gocast's
	// language and on the system's 12- or 24-hour clock; "" for off all
	// along.
	Says string `json:"says,omitempty"`
}

// writeMessage writes v, and nothing after it: a write that failed left
// the JSON value incomplete, and the other side never acts on it.
func writeMessage(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

var errProtocol = errors.New("cli: another version's protocol")

// readMessage reads a message into v; errProtocol for one of another
// protocol, which v is not read from.
func readMessage(r io.Reader, v any) error { return decodeMessage(messages(r), v) }

// messages reads the messages of r, one after another.
func messages(r io.Reader) *json.Decoder { return json.NewDecoder(io.LimitReader(r, maxMessage)) }

func decodeMessage(d *json.Decoder, v any) error {
	var raw json.RawMessage
	if err := d.Decode(&raw); err != nil {
		return err
	}
	var env struct {
		Protocol int `json:"protocol"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if env.Protocol != Protocol {
		return errProtocol
	}
	return json.Unmarshal(raw, v)
}
