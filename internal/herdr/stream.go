package herdr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	// helloTimeout bounds attaching, when the context doesn't say.
	helloTimeout = 5 * time.Second
	// maxQueued is how much of the screen may wait for Read before the
	// stream stops reading the connection: herdr then merges what
	// changes meanwhile into the next frame.
	maxQueued = 4 << 20
	// maxUnsent is how much may wait to be sent: more is refused.
	maxUnsent = 4 << 20
	// detachTimeout bounds telling herdr the stream closes.
	detachTimeout = time.Second
)

// pasteStart and pasteEnd bracket a paste: herdr takes an Input that is
// one bracketed paste for a paste, which it brackets for the program, or
// not, as the program asked (apply_terminal_attach_input).
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// ErrTooLarge is a paste larger than herdr takes at once, 1 MiB.
var ErrTooLarge = errors.New("herdr: paste too large")

// End is how a stream ended.
type End int

const (
	EndNone      End = iota // it goes on
	EndClosed               // Close closed it
	EndExited               // the pane's terminal ended: its program exited, or the pane closed
	EndTakenOver            // another client took the terminal over
	EndLost                 // the connection dropped, or herdr stopped
)

// StreamOptions are a Stream's.
type StreamOptions struct {
	// Cols and Rows, with the size of a cell in pixels, are the size the
	// terminal takes as the stream attaches: 80×24 when zero.
	Cols, Rows            int
	CellWidth, CellHeight int
	// Takeover takes the terminal from a client that controls it (herdr's
	// `terminal attach`, another Gocast), which ends; without, attaching
	// to one is ErrBusy.
	Takeover bool
}

// Stream is a pane's terminal, as a terminal.Options.Conn that
// ResizeByConn: Read gives what the terminal shows, as escape sequences
// herdr renders, at the size it shows it at, which goes to Bind's resize
// before the bytes laid out at it; Write types. The terminal takes the
// size Resize asks for. It doesn't continue itself: once it ends, Attach
// another (herdr sends the screen anew).
//
// herdr passes on, besides the screen, the keyboard protocol the program
// asked for (kitty's flags, modifyOtherKeys), which the stream sets in
// the terminal it feeds, for its keys to be encoded so; and whether the
// program reports the mouse (MouseCapture). It passes on no title (see
// Pane.TerminalTitle), bell, clipboard (OSC 52) or exit code.
type Stream struct {
	pane string
	conn net.Conn

	mu       sync.Mutex
	cond     *sync.Cond
	items    []item
	queued   int
	done     bool // no more items
	closed   bool // Close
	end      End
	err      error
	resize   func(cols, rows int)
	cols     int // of the last frame
	rows     int
	mouse    bool
	ready    chan struct{}
	readyOne sync.Once
	buf      []byte // Read's

	wmu    sync.Mutex
	wcond  *sync.Cond
	wq     [][]byte // frames to send
	wbytes int
	wdone  bool
	// connMu makes one write of the connection at a time: the writer's,
	// Close's detach.
	connMu sync.Mutex
}

type item struct {
	data       []byte
	resize     bool
	cols, rows int
}

// Attach attaches a stream to the pane's terminal.
func (s *Server) Attach(ctx context.Context, pane string, opts StreamOptions) (*Stream, error) {
	return Attach(ctx, s.ClientSocket(), pane, opts)
}

// Attach attaches a stream to the terminal of the pane (its ID, "w1:p2")
// on herdr's client socket sock. A server of another protocol is a
// *VersionError; a pane that doesn't exist ErrNoPane, one another client
// controls ErrBusy.
func Attach(ctx context.Context, sock, pane string, opts StreamOptions) (*Stream, error) {
	if opts.Cols <= 0 || opts.Rows <= 0 {
		opts.Cols, opts.Rows = 80, 24
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, helloTimeout)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, fmt.Errorf("herdr: %w", err)
	}
	st := &Stream{pane: pane, conn: conn, ready: make(chan struct{})}
	st.cond = sync.NewCond(&st.mu)
	st.wcond = sync.NewCond(&st.wmu)
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	err = st.hello(opts)
	if !stop() && err != nil {
		err = fmt.Errorf("herdr: attaching %s: %w", pane, ctx.Err())
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	go st.run()
	go st.writer()
	return st, nil
}

// hello says hello, controls the pane's terminal, and reads till its
// first screen.
func (st *Stream) hello(opts StreamOptions) error {
	if _, err := st.conn.Write(helloMsg(opts.Cols, opts.Rows, opts.CellWidth, opts.CellHeight)); err != nil {
		return fmt.Errorf("herdr: %w", err)
	}
	m, err := readMsg(st.conn)
	switch {
	case err != nil:
		return fmt.Errorf("herdr: %w", err)
	case m.kind != smWelcome:
		return fmt.Errorf("herdr: message %d before the welcome", m.kind)
	case m.version != ProtocolVersion:
		ve := &VersionError{Server: int(m.version)}
		if m.err != nil {
			ve.Message = *m.err
		}
		return ve
	case m.err != nil:
		// At Gocast's protocol, a refusal for another reason.
		return fmt.Errorf("herdr: welcome: %s", *m.err)
	case m.encoding != encodingTerminalAnsi:
		return fmt.Errorf("herdr: encoding %d, not ANSI", m.encoding)
	}
	if _, err := st.conn.Write(controlMsg(st.pane, opts.Takeover)); err != nil {
		return fmt.Errorf("herdr: %w", err)
	}
	for {
		m, err := readMsg(st.conn)
		if err != nil {
			return fmt.Errorf("herdr: %w", err)
		}
		if m.kind == smServerShutdown {
			return attachError(reason(m))
		}
		st.message(m)
		if m.kind == smTerminal {
			return nil
		}
	}
}

func reason(m *serverMsg) string {
	if m.reason == nil {
		return ""
	}
	return *m.reason
}

// attachError is the error of herdr's refusal to attach, which says why.
func attachError(reason string) error {
	switch {
	case strings.Contains(reason, "already has an attached client"):
		return fmt.Errorf("%w: %s", ErrBusy, reason)
	case strings.Contains(reason, "not found"):
		return fmt.Errorf("%w: %s", ErrNoPane, reason)
	}
	return fmt.Errorf("herdr: %s", reason)
}

// run reads the connection till it ends.
func (st *Stream) run() {
	for {
		m, err := readMsg(st.conn)
		if err != nil {
			st.stop(EndLost, fmt.Errorf("%w: %v", ErrLost, err))
			return
		}
		if m.kind == smServerShutdown {
			r := reason(m)
			switch {
			case r == "detached":
				st.stop(EndClosed, nil)
			case strings.HasSuffix(r, " exited"), strings.Contains(r, "not found"):
				// "terminal … exited" as its program exits, or its pane
				// closes; "terminal attach ended: terminal … not found"
				// as pane.close closes it.
				st.stop(EndExited, nil)
			case strings.Contains(r, "taken over"):
				st.stop(EndTakenOver, nil)
			default:
				st.stop(EndLost, fmt.Errorf("%w: %s", ErrLost, r))
			}
			return
		}
		st.message(m)
	}
}

// message queues what a message of the server shows.
func (st *Stream) message(m *serverMsg) {
	switch m.kind {
	case smTerminal:
		if m.width > 0 && m.height > 0 && (m.width != st.cols || m.height != st.rows) {
			st.cols, st.rows = m.width, m.height
			st.push(item{resize: true, cols: m.width, rows: m.height})
		}
		st.push(item{data: m.data})
	case smMouseCapture:
		st.mu.Lock()
		st.mouse = m.enabled
		st.mu.Unlock()
	case smDirectTerminalKeyboardProtocol:
		// The kitty keyboard flags, set (CSI = flags ; 1 u), and the
		// modifyOtherKeys level (CSI > 4 ; n m), for the terminal fed to
		// encode keys as the program asked.
		st.push(item{data: fmt.Appendf(nil, "\x1b[=%d;1u\x1b[>4;%dm", m.flags, m.modifyOtherKeys)})
	}
}

// push queues it for Read, waiting while too much waits already. The
// stream ended meanwhile (its writer lost the connection, or Close), it
// drops it: what Read gives ends where the stream did.
func (st *Stream) push(it item) {
	if !it.resize && len(it.data) == 0 {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for st.queued > maxQueued && !st.closed && !st.done {
		st.cond.Wait()
	}
	if st.closed || st.done {
		return
	}
	st.items = append(st.items, it)
	st.queued += len(it.data)
	st.cond.Broadcast()
}

// stop ends the stream, as end and err say: Read returns io.EOF once it
// read what was queued.
func (st *Stream) stop(end End, err error) {
	st.mu.Lock()
	if st.end == EndNone {
		st.end, st.err = end, err
	}
	st.done = true
	st.cond.Broadcast()
	st.mu.Unlock()
	st.wmu.Lock()
	st.wdone = true
	st.wcond.Broadcast()
	st.wmu.Unlock()
	st.conn.Close()
}

// Pane is the pane the stream shows.
func (st *Stream) Pane() string { return st.pane }

// Bind gives the stream what resizes the terminal it feeds; Read waits
// for it.
func (st *Stream) Bind(resize func(cols, rows int)) {
	st.mu.Lock()
	st.resize = resize
	st.mu.Unlock()
	st.readyOne.Do(func() { close(st.ready) })
}

// Read reads what the terminal shows.
func (st *Stream) Read(p []byte) (int, error) {
	<-st.ready
	for len(st.buf) == 0 {
		st.mu.Lock()
		for len(st.items) == 0 && !st.done && !st.closed {
			st.cond.Wait()
		}
		if len(st.items) == 0 || st.closed {
			st.mu.Unlock()
			return 0, io.EOF
		}
		it := st.items[0]
		st.items = st.items[1:]
		st.queued -= len(it.data)
		resize := st.resize
		st.cond.Broadcast()
		st.mu.Unlock()
		if it.resize {
			if resize != nil {
				resize(it.cols, it.rows)
			}
			continue
		}
		st.buf = it.data
	}
	n := copy(p, st.buf)
	st.buf = st.buf[n:]
	return n, nil
}

// Write types p, as it is.
func (st *Stream) Write(p []byte) (int, error) {
	var msgs [][]byte
	for b := p; len(b) > 0; {
		n := min(len(b), maxInput)
		msgs = append(msgs, inputMsg(b[:n]))
		b = b[n:]
	}
	return len(p), st.send(msgs...)
}

// Paste pastes text, after what was typed before: bracketed, if the
// program asked, its controls left out (pasteText).
func (st *Stream) Paste(text string) error {
	text = pasteText(text)
	if len(pasteStart)+len(text)+len(pasteEnd) > maxInput {
		return ErrTooLarge
	}
	return st.send(inputMsg([]byte(pasteStart + text + pasteEnd)))
}

// pasteText is text as a paste may give it to the program: valid UTF-8,
// without the controls but tab, newline and carriage return. A paste is
// text, and its controls, ESC above all, would be the program's input:
// "\x1b[201~" in it would end the bracketed paste early, and what
// follows would run as typed.
func pasteText(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return r
		case r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f: // C0, DEL, C1
			return -1
		}
		return r
	}, text)
}

// Resize asks for the terminal's size, with its cell's in pixels: the
// frames that follow come at it.
func (st *Stream) Resize(cols, rows, cellWidth, cellHeight int) error {
	return st.send(resizeMsg(cols, rows, cellWidth, cellHeight))
}

// Scroll scrolls the terminal lines up or down, as the mouse wheel
// would: herdr's scrollback, which the frames then show, or the
// program's, which gets the wheel, when it asked.
func (st *Stream) Scroll(up bool, lines int) error {
	return st.send(scrollMsg(up, lines))
}

// MouseCapture reports whether the program asked for the mouse.
func (st *Stream) MouseCapture() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.mouse
}

func (st *Stream) send(msgs ...[]byte) error {
	st.wmu.Lock()
	defer st.wmu.Unlock()
	if st.wdone {
		return io.ErrClosedPipe
	}
	n := 0
	for _, m := range msgs {
		n += len(m)
	}
	if st.wbytes+n > maxUnsent {
		return ErrLost
	}
	st.wq = append(st.wq, msgs...)
	st.wbytes += n
	st.wcond.Signal()
	return nil
}

// writer sends what is queued, in order, off the caller's thread.
func (st *Stream) writer() {
	for {
		st.wmu.Lock()
		for len(st.wq) == 0 && !st.wdone {
			st.wcond.Wait()
		}
		if st.wdone {
			st.wmu.Unlock()
			return
		}
		var b []byte
		for _, m := range st.wq {
			b = append(b, m...)
		}
		st.wq, st.wbytes = nil, 0
		st.wmu.Unlock()
		st.connMu.Lock()
		_, err := st.conn.Write(b)
		st.connMu.Unlock()
		if err != nil {
			st.stop(EndLost, fmt.Errorf("%w: %v", ErrLost, err))
			return
		}
	}
}

// Ended tells how the stream ended, once Read returned io.EOF (EndNone
// before), and the error of a stream lost.
func (st *Stream) Ended() (End, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.end, st.err
}

// Close closes the stream, leaving the terminal running at the size it
// has. It doesn't wait for herdr.
func (st *Stream) Close() error {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return nil
	}
	st.closed = true
	if st.end == EndNone {
		st.end = EndClosed
	}
	st.cond.Broadcast()
	st.mu.Unlock()
	st.readyOne.Do(func() { close(st.ready) })
	st.wmu.Lock()
	st.wdone = true
	st.wcond.Broadcast()
	st.wmu.Unlock()
	go func() {
		st.conn.SetWriteDeadline(time.Now().Add(detachTimeout))
		st.connMu.Lock()
		st.conn.Write(detachMsg())
		st.connMu.Unlock()
		st.conn.Close()
	}()
	return nil
}
