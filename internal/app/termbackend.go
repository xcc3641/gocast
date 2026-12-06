package app

import (
	"encoding/json"
	"io"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"

	"gocast/internal/termhost"
)

// termBackend is a connection to where the floating terminal's programs
// run, outliving Gocast: Gocast's own terminal host (package termhost),
// the default. Its requests take a while, and run off the main thread,
// in order (termHost); one that finds it gone returns errTermLost.
type termBackend interface {
	// List returns its terminals, in the order they were made, and the
	// ID SetActive last set.
	List() (sessions []termhost.Session, active string, err error)
	// Create starts a terminal and returns its ID.
	Create(req termhost.CreateRequest) (string, error)
	// CloseTerminal ends a terminal: its program is hung up.
	CloseTerminal(id string) error
	// CloseAll ends every terminal: the backend's next request may find
	// it gone, and a new one start.
	CloseAll() error
	// SetMeta keeps meta with the terminal, for List to return.
	SetMeta(id string, meta json.RawMessage) error
	// SetActive keeps the terminal showing, for List to return.
	SetActive(id string) error
	// Attach opens a stream of the terminal, from what it shows now.
	Attach(id string) (termStream, error)
	// Lost reports whether a request found the backend gone, for the
	// next to connect anew.
	Lost() bool
	// Close closes the connection: the terminals go on.
	Close() error
}

// termStream is a terminal of the backend as a terminal.Options.Conn,
// which ResizeByConn: Read gives what the terminal shows, and the size
// it shows it at goes to Bind's resize; Write sends what is typed, and
// Close leaves the terminal running.
type termStream interface {
	io.ReadWriteCloser
	// Bind gives the stream what resizes the terminal it feeds; Read
	// waits for it.
	Bind(resize func(cols, rows int))
	// ResizePixels asks for the size the view fits.
	ResizePixels(cols, rows, cellWidth, cellHeight int) error
	// UseTheme tells the colors the view shows, which programs ask.
	UseTheme(theme *terminal.Theme) error
	// Paste pastes d in the terminal, reporting false when the backend
	// cannot: the view's terminal pastes it then, as typed.
	Paste(d transfer.Data) bool
	// Clear has the terminal clear, as the user asked, reporting false
	// when the backend cannot.
	Clear() bool
	// SetVisible tells whether the terminal shows.
	SetVisible(visible bool)
	// Ended tells how the stream ended, once Read returned io.EOF: the
	// program exited with code; or else, lost, the backend went away,
	// unless Close closed it.
	Ended() (exited bool, code int, lost bool)
}

// cursorStream is a termStream that knows where its terminal's cursor is
// (termhost.Stream.Cursor); one that doesn't tells none (sessionCursor).
type cursorStream interface {
	Cursor() termhost.Cursor
}

// errTermLost is the error of a request to a backend that went away.
var errTermLost = termhost.ErrLost

// builtinBackend is Gocast's own terminal host of the folder dir as a
// termBackend, started when spawn is set and none runs (sysTermHost).
func builtinBackend(dir string, spawn bool) (termBackend, error) {
	c, err := sysTermHost(dir, spawn)
	if err != nil {
		return nil, err
	}
	return hostBackend{c}, nil
}

// hostBackend is a termhost.Client as a termBackend.
type hostBackend struct{ *termhost.Client }

func (b hostBackend) Attach(id string) (termStream, error) {
	st, err := b.Client.Attach(id)
	if err != nil {
		return nil, err
	}
	return st, nil
}
