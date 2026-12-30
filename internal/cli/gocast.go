package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"syscall"
	"time"
)

// BackgroundFlag is the argument Gocast is opened with for a command: it
// shows no panel and no window.
const BackgroundFlag = "--opened-by-command"

// How long the command waits.
const (
	openWait   = 15 * time.Second // for a Gocast to answer, opened or not
	answerWait = 10 * time.Second // for its answer
	// oldSilent is how long a Gocast that opened a while ago (oldAge) may
	// take no command before it counts as one of before the command:
	// updated on the disk, not relaunched. One quitting is gone sooner.
	oldSilent = 3 * time.Second
	oldAge    = 20 * time.Second
	reopen    = 5 * time.Second // before opening it once more
	openTries = 3               // failures of open before giving up
	poll      = 50 * time.Millisecond
	openLimit = 10 * time.Second // for /usr/bin/open itself
)

var (
	errCantOpen = errors.New("cli: Gocast can't be opened")
	errNoAnswer = errors.New("cli: Gocast didn't answer")
	errUpdated  = errors.New("cli: Gocast was updated and not relaunched")
	// errNotSent: the request didn't reach Gocast whole, so it did
	// nothing of it.
	errNotSent = errors.New("cli: not sent")
	// errNotBegun: Gocast was gone before it did anything of it.
	errNotBegun = errors.New("cli: not begun")
)

// Gocast is the Gocast a command asks.
type Gocast struct {
	// Path is its socket (SocketPath), Lock the folder locked while a
	// command opens it: the one its data folder goes in, which is there
	// before Gocast first makes that.
	Path, Lock string
	// Version is the command's.
	Version string
	// Running reports whether it runs, and since when, as far as the
	// system tells; nil for none to look for: a development build, which
	// a command doesn't open.
	Running func() (running bool, since time.Time)
	// Open opens it in the background.
	Open func() error

	// The clock, the system's when nil.
	Now   func() time.Time
	Sleep func(time.Duration)
	// answer is how long an answer may take, answerWait when 0.
	answer time.Duration
}

func (g *Gocast) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Gocast) sleep(d time.Duration) {
	if g.Sleep != nil {
		g.Sleep(d)
		return
	}
	time.Sleep(d)
}

// Ask sends the request and returns the reply, opening Gocast when none
// runs. errNoAnswer: Gocast began what the request asks and did not
// answer; it may have done it.
func (g *Gocast) Ask(req Request) (Reply, error) {
	req.Protocol, req.Version = Protocol, g.Version
	deadline := g.now().Add(openWait)
	for {
		c, err := g.connect(deadline)
		if err != nil {
			return Reply{}, err
		}
		rep, err := g.exchange(c, req)
		c.Close()
		// Gone as the command came, as it quits or relaunches: asked
		// again when nothing was done of it, or there is nothing to do.
		again := errors.Is(err, errNotSent) || errors.Is(err, errNotBegun) || errors.Is(err, io.EOF) && req.Op.reads()
		if again && g.now().Before(deadline) {
			g.sleep(poll)
			continue
		}
		switch {
		case errors.Is(err, errProtocol):
			err = errUpdated
		case errors.Is(err, errNotSent), errors.Is(err, errNotBegun):
			err = errCantOpen
		case err != nil:
			err = errNoAnswer
		}
		return rep, err
	}
}

// exchange sends the request on c and reads the reply.
func (g *Gocast) exchange(c net.Conn, req Request) (Reply, error) {
	wait := g.answer
	if wait == 0 {
		wait = answerWait
	}
	_ = c.SetDeadline(time.Now().Add(wait))
	if err := writeMessage(c, req); err != nil {
		return Reply{}, errNotSent
	}
	in := messages(c)
	begun := false
	for {
		var rep Reply
		err := decodeMessage(in, &rep)
		if errors.Is(err, syscall.ECONNRESET) {
			err = io.EOF
		}
		switch {
		case err == nil && rep.Begun:
			begun = true
			continue
		case errors.Is(err, io.EOF) && !begun:
			err = errNotBegun
		}
		return rep, err
	}
}

// connect connects to Gocast, opening it when none runs, until deadline:
// one that starts, quits or relaunches to update takes a while.
func (g *Gocast) connect(deadline time.Time) (net.Conn, error) {
	var silent time.Time // since when it runs and takes no command
	var opened time.Time
	missing, failures := 0, 0
	for {
		c, err := dial(g.Path)
		if err == nil {
			return c, nil
		}
		if errors.Is(err, errForeign) || g.Running == nil {
			return nil, errCantOpen
		}
		now := g.now()
		if !now.Before(deadline) {
			return nil, errCantOpen
		}
		running, since := g.Running()
		switch {
		case relaunching(g.Path, now): // it goes, and opens itself, updated
			silent, missing = time.Time{}, 0
		case running:
			missing = 0
			if silent.IsZero() {
				silent = now
			}
			if now.Sub(silent) >= oldSilent && now.Sub(since) >= oldAge {
				return nil, errUpdated
			}
		default:
			silent = time.Time{}
			// Twice in a row: one that quits is no longer among the
			// apps running a little before an update replaces it.
			if missing++; missing < 2 || !opened.IsZero() && now.Sub(opened) < reopen {
				break
			}
			// Another command that opens it holds the lock: this one
			// waits for the same Gocast.
			held := opening != nil
			if !g.lock() {
				break
			}
			if !held && opening != nil {
				// Looked at again: the one that had the lock may have
				// opened Gocast meanwhile and be done. Opened twice, it
				// shows the search panel, as for the user.
				continue
			}
			if err := g.Open(); err != nil {
				if failures++; failures == openTries {
					return nil, errCantOpen
				}
				g.sleep(time.Second)
				break
			}
			opened, missing = now, 0
		}
		g.sleep(poll)
	}
}

// opening is the folder locked, held until the command exits.
var opening *os.File

// lock takes the lock of who opens Gocast, false while another command
// has it. When there is nothing to lock, each opens it.
func (g *Gocast) lock() bool {
	if opening != nil {
		return true
	}
	f, err := os.Open(g.Lock)
	if err != nil {
		return true
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false
	}
	opening = f
	return true
}

// OpenBundle opens the app bundle in the background, for a command. Only
// -g: with -j too the app would start hidden, and the floating terminal,
// which comes up without making Gocast the active app, would stay
// invisible. open gives the app the environment it has itself, which
// would go on to every terminal: a script's tokens are not for them.
func OpenBundle(bundle string) error {
	ctx, cancel := context.WithTimeout(context.Background(), openLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/open", "-g", bundle, "--args", BackgroundFlag)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"} // the system adds the rest
	for _, name := range []string{"HOME", "USER", "LOGNAME"} {
		if v := os.Getenv(name); v != "" {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}
	return cmd.Run()
}

// OwnHome reports whether HOME is the user's home folder. With another,
// as a test sets one, a command talks to the Gocast started with it and
// opens none: open would start one with the user's own data. Nor does
// root.
func OwnHome() bool {
	if os.Getuid() == 0 {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	u, err := user.Current()
	if err != nil {
		return false
	}
	return sameFile(home, u.HomeDir)
}

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	fa, erra := os.Stat(a)
	fb, errb := os.Stat(b)
	return erra == nil && errb == nil && os.SameFile(fa, fb)
}
