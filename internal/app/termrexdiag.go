package app

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/locales"
)

// What the panel says when Rex can't be reached, beyond that it can't
// (copy.md 21.5, design.md 4.4): why, Copy Diagnostics, and Gocast
// trying again by itself.

// rexCopiedFor is how long Copy Diagnostics says Copied.
const rexCopiedFor = 2 * time.Second

// What the diagnostics and the automatic retries ask the system, which
// tests replace.
var (
	// sysMacOSVersion is the version of macOS, as 15.1.
	sysMacOSVersion = func() string {
		v, err := syscall.Sysctl("kern.osproductversion")
		if err != nil {
			return "unknown"
		}
		return v
	}
	// sysCopyTransient puts text on the pasteboard, never in the
	// clipboard history (clipService.copyTransient).
	sysCopyTransient = func(g *gocast, text string) error {
		if g.clip == nil {
			mygo.Clipboard.WriteText(text)
			return nil
		}
		return g.clip.copyTransient(text)
	}
	// sysAfterFunc calls f on a goroutine of its own after d, unless
	// stopped first.
	sysAfterFunc = func(d time.Duration, f func()) (stop func() bool) { return time.AfterFunc(d, f).Stop }
	// rexNow is the time, for the automatic retries.
	rexNow = time.Now
)

// rexKnownVersion is the version of Rex Server that Gocast last
// connected to, for the diagnostics of a later failure.
var rexKnownVersion atomic.Value // string

func knownRexVersion() string {
	v, _ := rexKnownVersion.Load().(string)
	return v
}

// rexReason is the sentence that says why Rex can't be reached (copy.md
// 21.5), "" with no failure known.
func rexReason(e *rex.ConnError) string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case rex.KindNotFound:
		return locales.TermRexReasonNotFound()
	case rex.KindRefused:
		return locales.TermRexReasonRefused()
	case rex.KindVersion:
		return locales.TermRexReasonVersion()
	case rex.KindServerOld:
		return locales.TermRexReasonServerOld()
	case rex.KindTimeout:
		return locales.TermRexReasonTimeout()
	case rex.KindLost:
		return locales.TermRexReasonLost()
	}
	return locales.TermRexReasonOther(firstLines(rex.Scrub(e.Error()), 1))
}

// firstLines is s's first n lines that have text, trimmed.
func firstLines(s string, n int) string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
			if len(out) == n {
				break
			}
		}
	}
	return strings.Join(out, "\n")
}

// rexDiagnostics is what Copy Diagnostics copies (copy.md 21.5): plain
// English for the developer, with no tickets, tokens, keys, IDs or
// anything a tab shows. rexVersion is the server's version, "" unknown.
func rexDiagnostics(e *rex.ConnError, at time.Time, gocastVersion, macVersion, rexVersion, sock string) string {
	rexLine := "Rex " + rexVersion
	switch {
	case e != nil && e.Kind == rex.KindNotFound:
		rexLine = "Rex not found"
	case rexVersion == "":
		rexLine = "Rex unknown"
	}
	step, text := "", ""
	if e != nil {
		step, text = string(e.Step), firstLines(rex.Scrub(e.Error()), 2)
	}
	return fmt.Sprintf("Gocast %s · macOS %s\n%s\nSocket: %s\nStep: %s\nError: %s\nTime: %s",
		gocastVersion, macVersion, rexLine, sock, step, text, at.Format(time.RFC3339))
}

// noteRexErr keeps err as the last failure to reach Rex, a ConnError of
// the step unless it is one already, and logs it, scrubbed.
func (p *termPanel) noteRexErr(step rex.Step, err error) {
	if err == nil {
		return
	}
	ce := rex.AsConnError(step, err)
	p.rexErr, p.rexErrAt = ce, rexNow()
	log.Printf("rex: %s failed (%s): %s", ce.Step, ce.Kind, firstLines(rex.Scrub(ce.Error()), 2))
}

// copyRexDiagnostics is Copy Diagnostics: the diagnostics on the
// pasteboard, out of the history, and the button says Copied for
// rexCopiedFor.
func (p *termPanel) copyRexDiagnostics(now time.Time) {
	at := p.rexErrAt
	if at.IsZero() {
		at = now
	}
	text := rexDiagnostics(p.rexErr, at, appVersion(), sysMacOSVersion(), knownRexVersion(), rex.SocketPath())
	if err := sysCopyTransient(p.g, text); err != nil {
		log.Printf("rex: copy diagnostics: %v", err)
		return
	}
	p.rexCopied = now.Add(rexCopiedFor)
	p.rexCopiedSay = true
	if p.win != nil {
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		p.win.Invalidate()
	}
}

// rexCopyButton is Copy Diagnostics (design.md 4.4): a text button in
// the accent, underlined under the pointer; Copied, with a check, while
// copied.
func (p *termPanel) rexCopyButton(k tokens, now time.Time, copied bool) {
	c := ui.Current()
	label, symbol := locales.TermRexCopyDiagnostics(), "doc.on.doc"
	if copied {
		label, symbol = locales.TermRexCopied(), "checkmark"
	}
	accent := style.Palette.Accent
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("rex-copy")
	b := ui.ButtonBase().Style(style.Gap(4), style.Padding(2, 4), style.Margin(12, 0, 0, 0), style.Cursor(style.CursorPointer)).Label(label).
		OnClick(func() { p.copyRexDiagnostics(now) })
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hot := b.Hovered()
	b.Children(func() {
		sfsymbols.Symbol(symbol).Size(12).Color(accent)
		t := ui.Text(label).Style(style.FontSize(12), style.TextColor(accent), style.SingleLine(true)).AccessHidden(true)
		if hot {
			// TODO(mygo 1.0): .Underline is an attribute now: put s.Underline(true) in the element's Style, given a signal or a function of the state
			t.Underline()
		}
	})
}

// --- Trying again by itself ---

// rexBackoff is the wait before automatic retry n, 0 the first: 2 s, 5 s,
// 10 s, then every 30 s.
func rexBackoff(n int) time.Duration {
	steps := []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}
	if n < len(steps) {
		return steps[n]
	}
	return 30 * time.Second
}

// rexRetry is when the panel tries to reach Rex again by itself: on
// since Rex went out of reach, n retries made, the next at next.
type rexRetry struct {
	on   bool
	n    int
	next time.Time
}

func (r *rexRetry) start(now time.Time) {
	if !r.on {
		*r = rexRetry{on: true, next: now.Add(rexBackoff(0))}
	}
}

func (r *rexRetry) due(now time.Time) bool { return r.on && !now.Before(r.next) }

func (r *rexRetry) tried(now time.Time) {
	r.n++
	r.next = now.Add(rexBackoff(r.n))
}

// retrying reports whether the panel says it is reconnecting: since its
// first retry by itself.
func (r *rexRetry) retrying() bool { return r.on && r.n > 0 }

// rexNeedsRetry reports whether a tab of Rex's waits for it, Rex still
// chosen in Settings.
func (p *termPanel) rexNeedsRetry() bool {
	if p.g == nil || p.g.rexHost == nil || p.g.settings.TermBackend() != settings.BackendRex {
		return false
	}
	return slices.ContainsFunc(p.tabs, func(t *tab) bool {
		return p.isRexTab(t) && (p.rexDown || slices.ContainsFunc(t.panes(), func(s *session) bool { return s.rexOff }))
	})
}

// rexSchedule has the panel try again by itself when the next retry is
// due, as long as a tab of Rex's needs it; stops it otherwise.
func (p *termPanel) rexSchedule() {
	if !p.rexNeedsRetry() {
		p.rexStopRetry()
		return
	}
	now := rexNow()
	p.rexAuto.start(now)
	if p.rexTimer != nil {
		p.rexTimer()
	}
	p.rexTimer = sysAfterFunc(p.rexAuto.next.Sub(now), func() { p.onMain(p.rexTick) })
}

// rexTick tries again, the retry due, through Try Again's way (never
// starting Rex), and schedules the next.
func (p *termPanel) rexTick() {
	if !p.rexNeedsRetry() {
		p.rexStopRetry()
		return
	}
	if now := rexNow(); p.rexAuto.due(now) {
		p.rexAuto.tried(now)
		if p.win != nil {
			// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
			p.win.Invalidate() // reconnecting, from the first
		}
		if !p.rexTrying {
			p.retryRex() // which schedules the next, failing
			return
		}
	}
	p.rexSchedule()
}

// onMain runs fn on the main thread, from the host's goroutine; at once
// with no window (tests).
func (p *termPanel) onMain(fn func()) {
	if p.win != nil {
		p.win.Update(fn)
		return
	}
	fn()
}

// rexStopRetry stops trying by itself.
func (p *termPanel) rexStopRetry() {
	if p.rexTimer != nil {
		p.rexTimer()
		p.rexTimer = nil
	}
	p.rexAuto = rexRetry{}
}
