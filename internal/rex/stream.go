package rex

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Data connection handshake (llms.txt, "Handshake Messages").
const (
	msgHello   = 0x01
	msgResume  = 0x02
	msgWelcome = 0x81
	msgReject  = 0x82

	welcomeLen = 32

	// statusBlockClosed closes a block's data connection as the block
	// closes; statusReconnect asks for a new stream, with a new ticket.
	statusBlockClosed = 4000
	statusReconnect   = 1013

	// maxQueued is how much of the stream may wait for Read before the
	// stream stops reading the connection: the server holds the rest.
	maxQueued = 4 << 20

	// maxUnsent is how much typing may wait while the client is out of
	// reach, sent once it is back; more is refused.
	maxUnsent = 1 << 20
	// maxWritePause is the longest wait before typing not sent, the
	// client out of reach, is tried again.
	maxWritePause = 500 * time.Millisecond
)

// RejectError is a data connection's refusal.
type RejectError struct{ Reason byte }

func (e RejectError) Error() string {
	return fmt.Sprintf("rex: data connection refused (reason %#x)", e.Reason)
}

// StreamOptions are a Stream's.
type StreamOptions struct {
	// Decoder decodes the stream's snapshot: GhosttyDecoder when nil.
	Decoder SnapshotDecoder
	// OnEvent gets the server's messages in the stream (resize, theme,
	// child_exited...) as Read meets them in the bytes, or before: on the
	// stream's goroutine, which it must not hold up.
	OnEvent func(StreamEvent)
}

// Stream is a terminal block's stream, as a terminal.Options.Conn that
// ResizeByConn: Read gives what the terminal shows, from a snapshot of
// it, at the size it shows it at, which goes to Bind's resize before the
// bytes laid out at it; Write types. The stream continues itself when
// its connection drops, from where it was, or anew from a snapshot.
type Stream struct {
	sess  *Session
	block string
	opts  StreamOptions

	// The stream's goroutine's.
	token    [16]byte
	received uint64 // bytes of the stream since its last HELLO
	snap     *snapReader
	filt     *filter

	mu       sync.Mutex
	cond     *sync.Cond
	conn     *websocket.Conn
	items    []item
	queued   int
	done     bool // no more items
	closed   bool // Close
	exited   bool // child_exited
	code     int
	blockEnd bool // the block closed
	lost     bool
	err      error
	resize   func(cols, rows int)

	ready     chan struct{}
	readyOnce sync.Once
	buf       []byte // Read's

	wmu    sync.Mutex
	wcond  *sync.Cond
	wq     []input
	wbytes int // in wq
	wdone  bool
}

type item struct {
	data       []byte
	resize     bool
	cols, rows int
}

type input struct {
	paste bool
	data  []byte
}

// Attach opens a stream of the terminal block. Its errors are ConnErrors
// (step StepData).
func (s *Session) Attach(ctx context.Context, blockID string, opts StreamOptions) (*Stream, error) {
	if opts.Decoder == nil {
		opts.Decoder = GhosttyDecoder{}
	}
	st := &Stream{sess: s, block: blockID, opts: opts, ready: make(chan struct{})}
	st.cond = sync.NewCond(&st.mu)
	st.wcond = sync.NewCond(&st.wmu)
	conn, err := st.hello(ctx)
	if err != nil {
		return nil, Wrap(StepData, err)
	}
	st.conn = conn
	go st.run(conn)
	go st.writer()
	return st, nil
}

// BlockID is the stream's block.
func (st *Stream) BlockID() string { return st.block }

// hello opens a new stream, from a snapshot.
func (st *Stream) hello(ctx context.Context) (*websocket.Conn, error) {
	var t struct {
		Ticket string `json:"ticket"`
	}
	err := st.sess.c.Call(ctx, "data.connect", st.sess.args(map[string]any{
		"block_id": st.block, "data_ref_id": "terminal", "subprotocol": dataProtocol,
	}), &t)
	if err != nil {
		return nil, err
	}
	ticket, err := base64.RawURLEncoding.DecodeString(t.Ticket)
	if err != nil || len(ticket) != 16 {
		return nil, errors.New("rex: data.connect gave a bad ticket")
	}
	conn, w, err := st.handshake(ctx, append([]byte{msgHello}, ticket...))
	if err != nil {
		return nil, err
	}
	copy(st.token[:], w[1:17])
	st.received = 0
	st.snap = &snapReader{dec: st.opts.Decoder}
	st.filt = newFilter(binary.LittleEndian.Uint64(w[24:32]))
	return conn, nil
}

// resume continues the stream from the bytes received.
func (st *Stream) resume(ctx context.Context) (*websocket.Conn, error) {
	msg := make([]byte, 25)
	msg[0] = msgResume
	copy(msg[1:17], st.token[:])
	binary.LittleEndian.PutUint64(msg[17:], st.received)
	conn, w, err := st.handshake(ctx, msg)
	if err != nil {
		return nil, err
	}
	copy(st.token[:], w[1:17])
	return conn, nil
}

func (st *Stream) handshake(ctx context.Context, msg []byte) (*websocket.Conn, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws://localhost/api/data", &websocket.DialOptions{
		HTTPClient:   st.sess.c.http,
		Subprotocols: []string{dataProtocol},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("rex: data connection: %w", err)
	}
	conn.SetReadLimit(readLimit)
	if err := conn.Write(ctx, websocket.MessageBinary, msg); err != nil {
		conn.CloseNow()
		return nil, nil, fmt.Errorf("rex: data connection: %w", err)
	}
	_, w, err := conn.Read(ctx)
	switch {
	case err != nil:
		conn.CloseNow()
		return nil, nil, fmt.Errorf("rex: data connection: %w", err)
	case len(w) >= 2 && w[0] == msgReject:
		conn.CloseNow()
		return nil, nil, RejectError{w[1]}
	case len(w) != welcomeLen || w[0] != msgWelcome:
		conn.CloseNow()
		return nil, nil, errors.New("rex: data connection: no welcome")
	}
	return conn, w, nil
}

// run reads the stream's connections.
func (st *Stream) run(conn *websocket.Conn) {
	for {
		_, b, err := conn.Read(context.Background())
		if err != nil {
			conn.CloseNow()
			if conn = st.reconnect(err); conn == nil {
				return
			}
			continue
		}
		st.received += uint64(len(b))
		if err := st.process(b); err != nil {
			conn.CloseNow()
			st.end(func() { st.err = err })
			return
		}
	}
}

// reconnect continues the stream after its connection failed with err,
// for as long as the server keeps it: resumed, or anew. It returns nil
// when the stream ended.
func (st *Stream) reconnect(err error) *websocket.Conn {
	st.mu.Lock()
	closed, done := st.closed, st.done
	st.mu.Unlock()
	if done { // ended already (stop)
		return nil
	}
	if closed {
		st.end(nil)
		return nil
	}
	switch websocket.CloseStatus(err) {
	case statusBlockClosed:
		st.end(func() { st.blockEnd = true })
		return nil
	case websocket.StatusNormalClosure:
		st.end(nil)
		return nil
	case websocket.StatusPolicyViolation:
		st.end(func() { st.err = err })
		return nil
	}
	fresh := websocket.CloseStatus(err) == statusReconnect
	deadline := time.Now().Add(defaultRejoin)
	pause := 100 * time.Millisecond
	for {
		var conn *websocket.Conn
		var err error
		if !fresh {
			conn, err = st.resume(context.Background())
			var rej RejectError
			if errors.As(err, &rej) {
				fresh = true
			}
		}
		if fresh {
			conn, err = st.hello(context.Background())
			if err == nil {
				// The new snapshot restores the terminal from a reset one.
				st.push(item{data: []byte("\x1bc")})
			} else if IsNotFound(err) {
				st.end(func() { st.blockEnd = true })
				return nil
			}
		}
		if err == nil {
			st.mu.Lock()
			if st.closed {
				st.mu.Unlock()
				conn.CloseNow()
				st.end(nil)
				return nil
			}
			st.conn = conn
			st.mu.Unlock()
			return conn
		}
		if time.Now().Add(pause).After(deadline) {
			st.end(func() { st.lost = true })
			return nil
		}
		time.Sleep(pause)
		pause = min(pause*2, maxRejoinPause)
		st.mu.Lock()
		closed := st.closed
		st.mu.Unlock()
		if closed {
			st.end(nil)
			return nil
		}
	}
}

// process takes a message of the stream: the snapshot until it is whole,
// then the program's bytes and the server's messages.
func (st *Stream) process(b []byte) error {
	if st.snap != nil {
		snap, rest, done, err := st.snap.feed(b)
		if err != nil || !done {
			return err
		}
		st.snap = nil
		if snap.Cols > 0 && snap.Rows > 0 {
			st.push(item{resize: true, cols: snap.Cols, rows: snap.Rows})
		}
		st.push(item{data: snap.VT})
		b = rest
	}
	st.filt.feed(b, func(d []byte) { st.push(item{data: d}) }, st.message)
	return nil
}

func (st *Stream) message(b []byte) {
	ev, ok := parseStreamEvent(b)
	if !ok {
		return
	}
	switch ev.Type {
	case "resize":
		if ev.Cols > 0 && ev.Rows > 0 {
			st.push(item{resize: true, cols: ev.Cols, rows: ev.Rows})
		}
	case "child_exited":
		st.mu.Lock()
		st.exited, st.code = true, ev.ExitCode
		st.mu.Unlock()
	}
	if st.opts.OnEvent != nil {
		st.opts.OnEvent(ev)
	}
}

// push queues it for Read, waiting while too much waits already.
func (st *Stream) push(it item) {
	if !it.resize && len(it.data) == 0 {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for st.queued > maxQueued && !st.closed {
		st.cond.Wait()
	}
	if st.closed {
		return
	}
	st.items = append(st.items, it)
	st.queued += len(it.data)
	st.cond.Broadcast()
}

// end ends the stream, as f says why: Read returns io.EOF once it read
// what was queued.
func (st *Stream) end(f func()) {
	st.mu.Lock()
	if f != nil {
		f()
	}
	st.done = true
	st.conn = nil
	st.cond.Broadcast()
	st.mu.Unlock()
	st.wmu.Lock()
	st.wdone = true
	st.wcond.Broadcast()
	st.wmu.Unlock()
}

// Bind gives the stream what resizes the terminal it feeds; Read waits
// for it.
func (st *Stream) Bind(resize func(cols, rows int)) {
	st.mu.Lock()
	st.resize = resize
	st.mu.Unlock()
	st.readyOnce.Do(func() { close(st.ready) })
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

// Write types p in the terminal, after what was written before: p is
// queued, and sent once the server took what was before it.
func (st *Stream) Write(p []byte) (int, error) {
	return len(p), st.queue(input{data: append([]byte(nil), p...)})
}

// Paste pastes text in the terminal, after what was written before:
// bracketed, if its program asks.
func (st *Stream) Paste(text string) error {
	return st.queue(input{paste: true, data: []byte(text)})
}

func (st *Stream) queue(in input) error {
	st.wmu.Lock()
	defer st.wmu.Unlock()
	if st.wdone {
		return io.ErrClosedPipe
	}
	if st.wbytes+len(in.data) > maxUnsent {
		return ErrLost
	}
	st.wq = append(st.wq, in)
	st.wbytes += len(in.data)
	st.wcond.Signal()
	return nil
}

// writer sends what is typed, one request at a time: the server may run
// requests it has at once in any order. Typing queued meanwhile goes in
// the next. Typing the client could not send, out of reach, waits for it
// to be back (up to maxUnsent); the client closed, the stream ends.
func (st *Stream) writer() {
	pause := 50 * time.Millisecond
	for {
		st.wmu.Lock()
		for len(st.wq) == 0 && !st.wdone {
			st.wcond.Wait()
		}
		if st.wdone {
			st.wmu.Unlock()
			return
		}
		in := st.wq[0]
		in.data = slices.Clone(in.data)
		n := 1
		if !in.paste {
			for n < len(st.wq) && !st.wq[n].paste {
				in.data = append(in.data, st.wq[n].data...)
				n++
			}
		}
		st.wmu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		var err error
		if in.paste {
			err = st.sess.Paste(ctx, st.block, string(in.data))
		} else {
			err = st.sess.Write(ctx, st.block, in.data)
		}
		cancel()
		switch {
		case errors.Is(err, errUnsent):
			// Kept, with what came meanwhile, for when the client is back.
			time.Sleep(pause)
			pause = min(pause*2, maxWritePause)
			continue
		case errors.Is(err, ErrClosed):
			st.stop(err)
			return
		}
		pause = 50 * time.Millisecond
		st.wmu.Lock()
		for _, q := range st.wq[:n] {
			st.wbytes -= len(q.data)
		}
		st.wq = st.wq[n:]
		st.wmu.Unlock()
	}
}

// stop ends the stream, which can't go on (its client closed), with err.
func (st *Stream) stop(err error) {
	st.mu.Lock()
	conn := st.conn
	st.mu.Unlock()
	st.end(func() { st.err = err })
	if conn != nil {
		conn.CloseNow()
	}
}

// Resize asks for the terminal's size, with its cell's in pixels: see
// Session.Resize.
func (st *Stream) Resize(size Size) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return st.sess.Resize(ctx, st.block, size)
}

// Ended tells how the stream ended, once Read returned io.EOF: the
// program exited with code (as the server said); blockClosed, the block
// closed; lost, the stream could not be continued; err, it broke.
func (st *Stream) Ended() (exited bool, code int, blockClosed, lost bool, err error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.exited, st.code, st.blockEnd, st.lost, st.err
}

// Close closes the stream: the terminal goes on. It never waits for the
// server (closeConn).
func (st *Stream) Close() error {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return nil
	}
	st.closed = true
	conn := st.conn
	st.cond.Broadcast()
	st.mu.Unlock()
	st.readyOnce.Do(func() { close(st.ready) })
	st.wmu.Lock()
	st.wdone = true
	st.wcond.Broadcast()
	st.wmu.Unlock()
	if conn != nil {
		closeConn(conn)
	}
	return nil
}
