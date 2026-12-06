package rex

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"syscall"

	"github.com/coder/websocket"
)

// Step is where connecting to Rex stopped, as the diagnostics name it
// (copy.md 21.5).
type Step string

const (
	StepFindSocket Step = "find socket" // the server's socket
	StepConnect    Step = "connect"     // the control connection, the server's version
	StepAuth       Step = "auth"        // the hello and the welcome
	StepAttach     Step = "attach"      // Gocast's session, its windows
	StepData       Step = "data stream" // a block's stream
)

// Kind is why connecting to Rex failed, one reason sentence each
// (copy.md 21.5).
type Kind int

const (
	KindOther     Kind = iota
	KindNotFound       // no server: no socket, or no one listening on it
	KindRefused        // the server turned the client away
	KindVersion        // no API revision in common
	KindServerOld      // a server version known not to work (deniedVersions)
	KindTimeout        // no answer in time
	KindLost           // the connection dropped
)

func (k Kind) String() string {
	switch k {
	case KindNotFound:
		return "notFound"
	case KindRefused:
		return "refused"
	case KindVersion:
		return "version"
	case KindServerOld:
		return "serverOld"
	case KindTimeout:
		return "timeout"
	case KindLost:
		return "lost"
	}
	return "other"
}

// ConnError is an error connecting to Rex, or of a connection to it: the
// step it stopped at, and why. Its message is its Err's. (Error is the
// server's answer to a request, which a ConnError may wrap.)
type ConnError struct {
	Step Step
	Kind Kind
	Err  error
}

func (e *ConnError) Error() string { return e.Err.Error() }
func (e *ConnError) Unwrap() error { return e.Err }

// Wrap is err as a ConnError of the step: classified (Classify), unless
// it is one already, which keeps its own step; nil for nil.
func Wrap(step Step, err error) error {
	if err == nil {
		return nil
	}
	var ce *ConnError
	if errors.As(err, &ce) {
		return err
	}
	return &ConnError{Step: step, Kind: Classify(err), Err: err}
}

// AsConnError is err as a ConnError: the one it wraps, or one of the
// step made of it.
func AsConnError(step Step, err error) *ConnError {
	if err == nil {
		return nil
	}
	var ce *ConnError
	if errors.As(Wrap(step, err), &ce) {
		return ce
	}
	return &ConnError{Step: step, Kind: KindOther, Err: err}
}

// errRefused and errVersion mark the server turning the client away, and
// sharing no API revision with it.
var (
	errRefused = errors.New("rex: the server refused the client")
	errVersion = errors.New("rex: no API revision in common")
)

// Classify is why err happened.
func Classify(err error) Kind {
	var ce *ConnError
	var se *Error
	var re RejectError
	var ne net.Error
	switch {
	case err == nil:
		return KindOther
	case errors.As(err, &ce):
		return ce.Kind
	case errors.Is(err, errVersion):
		return KindVersion
	case errors.Is(err, errRefused):
		return KindRefused
	case errors.As(err, &re):
		switch re.Reason {
		case 0x01, 0x02, 0x07:
			return KindRefused
		case 0x03:
			return KindLost
		}
		return KindOther
	case errors.As(err, &se):
		if se.Status == 401 || se.Status == 403 || se.Code == "unauthorized" || se.Code == "forbidden" || se.Code == "permission_denied" {
			return KindRefused
		}
		return KindOther
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return KindTimeout
	case errors.Is(err, syscall.ENOENT), errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
		return KindNotFound
	}
	switch websocket.CloseStatus(err) {
	case -1:
	case websocket.StatusPolicyViolation:
		if strings.Contains(strings.ToLower(err.Error()), "revision") {
			return KindVersion
		}
		return KindRefused
	default:
		return KindLost
	}
	if errors.Is(err, ErrLost) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed) {
		return KindLost
	}
	return KindOther
}

// deniedVersions are the versions of Rex Server known not to work with
// this package, which Connect turns down (KindServerOld) rather than let
// fail later in a way nobody can tell: an entry is a version, or a
// prefix ending in "*". None is known yet; versions not listed, newer
// ones too, are tried.
var deniedVersions []string

// versionDenied reports whether the server's version v is denied.
func versionDenied(v string) bool {
	for _, d := range deniedVersions {
		if p, ok := strings.CutSuffix(d, "*"); ok && strings.HasPrefix(v, p) || v == d {
			return true
		}
	}
	return false
}

// What Scrub hides: the values of fields that are secrets (tokens,
// tickets, keys), the IDs of sessions, windows, blocks and clients, and
// long runs of hex or base64 that may be either.
var (
	scrubSecret = regexp.MustCompile(`(?i)\b((?:reconnect_token|token|ticket|secret|password|api_key|key)"?\s*[:=]\s*"?)[^"\s,}&]+`)
	scrubID     = regexp.MustCompile(`\b(session|window|block|client|layer):[0-9a-fA-F-]{8,}`)
	scrubLong   = regexp.MustCompile(`[A-Za-z0-9+/_=-]{32,}`)
)

// Scrub is the text s of an error with what must not leave the Mac, in
// the diagnostics or the log, taken out.
func Scrub(s string) string {
	s = scrubSecret.ReplaceAllString(s, "${1}<redacted>")
	s = scrubID.ReplaceAllString(s, "${1}:<id>")
	return scrubLong.ReplaceAllStringFunc(s, func(m string) string {
		if strings.Contains(m, "/") && !strings.ContainsAny(m, "+=") {
			return m // a path
		}
		return "<redacted>"
	})
}
