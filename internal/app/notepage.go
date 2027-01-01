package app

// The notes window's editing area (design.md 11.13): a web view of the
// page notesweb/ builds, CodeMirror 6 over the note's Markdown. It is made
// with the window, as Gocast starts, and kept while the window hides, so
// that the window shows it painted. The page calls NotesPage, bound for
// it: the text as it changes, the headings and the scroll, what it asks
// of Gocast. Gocast tells it through the notes.* events which note shows,
// how it looks, and what find looks for. The text is the page's, which
// Gocast writes to the note's file as it is, byte for byte.

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"

	"gocast/internal/notes"
	"gocast/locales"
)

// notesWeb is the page, built (internal/app/notesweb: npm run build).
//
//go:embed all:notesweb/dist
var notesWeb embed.FS

// The events of the page (notesweb/src/main.ts).
var (
	notesShowEvent   = mygo.NewEvent[pageShow]("notes.show")
	notesStyleEvent  = mygo.NewEvent[pageStyle]("notes.style")
	notesFindEvent   = mygo.NewEvent[pageFind]("notes.find")
	notesJumpEvent   = mygo.NewEvent[pageJump]("notes.jump")
	notesFocusEvent  = mygo.NewEvent[pageKey]("notes.focus")
	notesOfferEvent  = mygo.NewEvent[pageOffer]("notes.offer")
	notesForgetEvent = mygo.NewEvent[pageKey]("notes.forget")
)

// pageShow shows a note: its key, for the page to keep its undo, its
// selection and its scroll while another shows, and its text, as of base
// (noteDoc.base). The page keeps the text it had of the note unless the
// base changed: it may be newer than Gocast's, its last edits not come
// yet.
type pageShow struct {
	Key   int    `json:"key"`
	Base  uint64 `json:"base"`
	Text  string `json:"text"`
	Focus bool   `json:"focus"`
}

// pageOffer offers the page a text for the note Key in place of its own,
// to be of Base: it takes it if it has nothing of the note Gocast does not
// know, Seq being the last edit of it that came and no input method
// composing in it, the caret and the scroll kept where they were. It says
// which (NotesPage.Took).
type pageOffer struct {
	Key  int    `json:"key"`
	Seq  int    `json:"seq"`
	Base uint64 `json:"base"`
	Text string `json:"text"`
}

// pageNow is the text of the note showing as the page has it now, given
// as an edit (NotesPage.Edited): Gocast asks for it as it quits.
type pageNow struct {
	Key  int    `json:"key"`
	Seq  int    `json:"seq"`
	Base uint64 `json:"base"`
	Text string `json:"text"`
}

// sysPageNow asks the page for the text of the note showing, as Gocast
// quits; false when there is no page, or it did not answer at once.
// Tests set it.
var sysPageNow = func(n *notesWindow) (pageNow, bool) {
	if n.web == nil || !n.pageLoaded || n.cur == nil {
		return pageNow{}, false
	}
	// Eval runs the main loop as it waits on the main thread: the page's
	// answer comes in it.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	v, err := n.web.Page().EvalContext(ctx, "JSON.stringify(notesEditor.now())")
	s, _ := v.(string)
	var p pageNow
	if err == nil {
		err = json.Unmarshal([]byte(s), &p)
	}
	if err != nil {
		log.Printf("notes: the page's text as Gocast quits: %v", err)
		return pageNow{}, false
	}
	return p, p.Key > 0
}

// pageStyle is the page's look: the appearance, the zoom (1 for 100%),
// the colors as CSS variables, and what it names to a screen reader.
type pageStyle struct {
	Dark        bool              `json:"dark"`
	Zoom        float32           `json:"zoom"`
	Foot        float32           `json:"foot"` // room under the text, for what floats over its end
	Vars        map[string]string `json:"vars"`
	Placeholder string            `json:"placeholder"`
	Editor      string            `json:"editor"`
	TodoDone    string            `json:"todoDone"`
	TodoOpen    string            `json:"todoOpen"`
	Copy        string            `json:"copy"`
	Copied      string            `json:"copied"`
}

// pageFind is what the find bar looks for in the note key: the page
// finds it, and says how often (NotesPage.Found). Current is the match
// shown, scrolled to with Scroll; Select ends find, the match shown
// selected.
type pageFind struct {
	Key     int    `json:"key"`
	Query   string `json:"query"`
	Current int    `json:"current"`
	Scroll  bool   `json:"scroll"`
	Select  bool   `json:"select"`
}

// pageJump glides the text to its heading Index (design.md 11.4a).
type pageJump struct {
	Index int `json:"index"`
}

type pageKey struct {
	Key int `json:"key"`
}

// NotesReport is what the page reports as it lays the note out: its
// headings 1 to 3, the current one (-1 for none), whether the text is
// scrolled, and the text selected when it is on one line.
type NotesReport struct {
	Key      int         `json:"key"`
	Heads    []NotesHead `json:"heads"`
	Current  int         `json:"current"`
	Scrolled bool        `json:"scrolled"`
	Selected string      `json:"selected"`
}

// NotesHead is a heading of the note: its level and its text, plain.
type NotesHead struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

// NotesPage is what the notes page calls. The calls come on goroutines
// of their own; each goes on on the main thread.
type NotesPage struct {
	n *notesWindow
}

// Ready says the page loaded: it is told the note showing.
func (p *NotesPage) Ready() { p.n.post(p.n.pageReady) }

// Edited gives the text of the note key as it changed, the seq-th time,
// from the text of base Gocast showed it; typed when a key typed it.
func (p *NotesPage) Edited(key, seq int, base uint64, text string, typed bool) {
	p.n.post(func() { p.n.pageEdited(key, seq, base, text, typed) })
}

// Took says whether the page took the text offered for the note key, to be
// of base.
func (p *NotesPage) Took(key int, base uint64, taken bool) {
	p.n.post(func() { p.n.pageTook(key, base, taken) })
}

// Report gives the headings, the current one and the scroll.
func (p *NotesPage) Report(r NotesReport) { p.n.post(func() { p.n.pageReport(r) }) }

// Found says how often the page found query in the note key, and the
// match shown.
func (p *NotesPage) Found(key int, query string, count, current int) {
	p.n.post(func() { p.n.pageFound(key, query, count, current) })
}

// Clipboard is the clipboard's text, for ⌘L and ⇧⌘V.
func (p *NotesPage) Clipboard() string {
	got := make(chan string, 1)
	p.n.post(func() {
		text := ""
		if p.n.ctx != nil {
			text = p.n.ctx.Clipboard().Text()
		}
		got <- text
	})
	select {
	case s := <-got:
		return s
	case <-time.After(2 * time.Second):
		return ""
	}
}

// Ticked says ⌘↩ ticked a task (checked) or unticked it: read out, as
// the page's box is not where the focus is (design.md 11.10).
func (p *NotesPage) Ticked(checked bool) {
	p.n.post(func() {
		if checked {
			p.n.say = locales.NotesTodoDone()
		} else {
			p.n.say = locales.NotesTodoOpen()
		}
		p.n.redraw()
	})
}

// Copy puts a block's code on the clipboard (its Copy button), and says
// so.
func (p *NotesPage) Copy(text string) {
	p.n.post(func() {
		p.n.writeClipboard(text)
		p.n.say = locales.NotesCodeCopied()
		p.n.redraw()
	})
}

// OpenLink opens a link clicked with Command in the default browser
// (design.md 11.4): http, https and mailto alone.
func (p *NotesPage) OpenLink(href string) {
	if pageLink(href) == "" {
		return
	}
	p.n.post(func() {
		if p.n.ctx != nil {
			p.n.ctx.OpenURL(href)
		}
	})
}

// PointerMoved says the pointer moved over the page after a key typed:
// the contents show again (design.md 11.4a).
func (p *NotesPage) PointerMoved() {
	p.n.post(func() {
		if p.n.toc.typed {
			p.n.toc.typed = false
			p.n.redraw()
		}
	})
}

// pageLink is href when a link may open it, else "".
func pageLink(href string) string {
	h := strings.ToLower(strings.TrimSpace(href))
	for _, p := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(h, p) && len(h) > len(p) {
			return href
		}
	}
	return ""
}

// newNotesPage makes the window's web view and binds NotesPage for its
// page. The page never goes anywhere (design.md 11.13): no navigation,
// and its context menu has the system's Cut, Copy and Paste, Look Up and
// Translate alone.
func (n *notesWindow) newNotesPage() {
	web, err := fs.Sub(notesWeb, "notesweb/dist")
	if err != nil {
		log.Printf("notes: %v", err)
		return
	}
	mygo.SetFrontend(web)
	mygo.Bind(&NotesPage{n: n})
	v, err := n.win.NewWebView(mygo.WebViewOptions{URL: "/", Transparent: true})
	if err != nil {
		log.Printf("notes: %v", err)
		return
	}
	n.web = v
	page := v.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	page.OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if e.Menu != nil {
			trimPageMenu(e.Menu.Items())
		}
	})
	page.OnRenderProcessGone(func(reason string) {
		log.Printf("notes: the page's process is gone (%s): loading it again", reason)
		n.pageLoaded = false
		page.LoadURL("/")
	})
	notesE2E(n)
}

// pageMenuKeeps are the items of the page's context menu that stay.
var pageMenuKeeps = []string{
	mygo.ContextMenuCut, mygo.ContextMenuCopy, mygo.ContextMenuPaste,
	mygo.ContextMenuLookUp, "WKMenuItemIdentifierTranslateMenu",
}

// trimPageMenu hides the items of the page's context menu but those it
// keeps, a separator left between two of them where there was one.
func trimPageMenu(items []*mygo.MenuItem) {
	shown, gap := false, (*mygo.MenuItem)(nil)
	for _, it := range items {
		switch {
		case it.Type == mygo.MenuItemSeparator:
			it.Hidden = true
			if shown && gap == nil {
				gap = it
			}
		case it.ID != "" && slices.Contains(pageMenuKeeps, it.ID):
			it.Hidden = false
			if gap != nil {
				gap.Hidden, gap = false, nil
			}
			shown = true
		default:
			it.Hidden = true
		}
	}
}

// toPage sends the page an event; tests keep what is sent.
func toPage[T any](n *notesWindow, e *mygo.Event[T], payload T) {
	if n.sent != nil {
		n.sent(e.Name(), payload)
	}
	if n.web == nil || !n.pageLoaded {
		return
	}
	if err := e.EmitPage(n.web.Page(), payload); err != nil {
		log.Printf("notes: %s: %v", e.Name(), err)
	}
}

// pageReady follows the page loaded: it learns the look and the note.
// A page loaded again (its process gone) counts its edits from 1 again.
func (n *notesWindow) pageReady() {
	for _, d := range n.byKey {
		d.seq = 0
		if d.offer != nil {
			n.refused(d) // the page asked is gone
		}
		d.unanswered = nil
	}
	n.pageLoaded = true
	n.styled = pageStyle{}
	n.restyle()
	n.showOnPage()
	n.waited = false
	n.showWaiting()
	n.redraw()
}

// showOnPage shows the note showing on the page.
func (n *notesWindow) showOnPage() {
	if d := n.cur; d != nil {
		toPage(n, notesShowEvent, pageShow{Key: d.key, Base: d.base, Text: d.text, Focus: n.focusText})
	}
}

// pageTook takes the page's answer to the text offered for the note key.
func (n *notesWindow) pageTook(key int, base uint64, taken bool) {
	d := n.byKey[key]
	if d == nil {
		return
	}
	o := d.offerOf(base)
	switch {
	case o == nil:
		return
	case taken:
		n.took(d, o)
	case o == d.offer:
		n.refused(d)
	default: // said late, as was taken for granted
		d.unanswered = slices.DeleteFunc(d.unanswered, func(u *textOffer) bool { return u == o })
	}
	n.redraw()
}

// pageEdited takes the text of the note key, the seq-th the page sent
// (they come on goroutines of their own: one sent before is dropped), of
// the text of base; one of another base was made before the page was
// shown another text, and is dropped.
func (n *notesWindow) pageEdited(key, seq int, base uint64, text string, typed bool) {
	d := n.byKey[key]
	if d == nil {
		return
	}
	if o := d.offerOf(base); o != nil {
		n.took(d, o) // an edit of the text offered, come before the answer
	}
	if base != d.base || seq <= d.seq {
		return
	}
	d.seq = seq
	if text == d.text {
		return
	}
	d.text = text
	d.edited = n.now()
	d.ver++
	if d.gone && n.docs[d.id] == nil {
		// Deleted on another device as this was typed: it stays.
		d.gone = false
		n.docs[d.id] = d
	}
	if d != n.cur {
		n.save(d) // left already: written now
		return
	}
	if typed {
		// Typing hides the contents until the pointer moves (11.4a).
		t := &n.toc
		t.typed, t.px, t.py = true, n.pointerX, n.pointerY
		n.closeToc()
	}
	n.edited()
	n.redraw()
}

// pageReport takes what the page laid out of the note showing.
func (n *notesWindow) pageReport(r NotesReport) {
	if n.cur == nil || r.Key != n.cur.key {
		return
	}
	t := &n.toc
	t.key, t.heads, t.cur = r.Key, r.Heads, r.Current
	n.scrolled = r.Scrolled
	n.selected = r.Selected
	n.redraw()
}

// pageFound takes how often the page found query.
func (n *notesWindow) pageFound(key int, query string, count, current int) {
	f := &n.find
	if n.cur == nil || key != n.cur.key || query != f.query.Peek() {
		return
	}
	f.count, f.match, f.counted = count, max(current, 0), true
	n.redraw()
}

// restyle tells the page its look when it changed: the appearance, the
// accent, the zoom, and the names it reads out.
func (n *notesWindow) restyle() {
	if !n.pageLoaded {
		return
	}
	d := n.design
	k := d.k
	link, quote, copyFill, bar := style.Hex("#0068DA"), style.RGBA(0, 0, 0, 0.15), style.RGBA(255, 255, 255, 0.85), style.RGBA(0, 0, 0, 0.32)
	if d.dark {
		link, quote, copyFill, bar = style.Hex("#419CFF"), style.RGBA(255, 255, 255, 0.22), style.RGBA(255, 255, 255, 0.10), style.RGBA(255, 255, 255, 0.35)
	}
	s := pageStyle{
		Dark: d.dark,
		Zoom: d.zoom,
		Foot: d.foot,
		Vars: map[string]string{
			"text":          cssColor(k.text),
			"secondary":     cssColor(k.textSecondary),
			"onglass":       cssColor(k.textOnGlass),
			"hairline":      cssColor(k.hairline),
			"keycap":        cssColor(k.keycap),
			"link":          cssColor(link),
			"quote":         cssColor(quote),
			"accent":        cssColor(d.accent),
			"accent-select": cssColor(d.accent.Alpha(0.28)),
			"accent-flash":  cssColor(d.accent.Alpha(0.18)),
			"copy":          cssColor(copyFill),
			"bar":           cssColor(bar),
			"glass":         cssColor(d.glass),
		},
		Placeholder: locales.NotesPlaceholder(),
		Editor:      locales.NotesEditorLabel(n.title()),
		TodoDone:    locales.NotesTodoDone(),
		TodoOpen:    locales.NotesTodoOpen(),
		Copy:        locales.NotesCopyCode(),
		Copied:      locales.NotesCodeCopied(),
	}
	if sameStyle(s, n.styled) {
		return
	}
	n.styled = s
	toPage(n, notesStyleEvent, s)
}

func sameStyle(a, b pageStyle) bool {
	if a.Dark != b.Dark || a.Zoom != b.Zoom || a.Foot != b.Foot || a.Placeholder != b.Placeholder || a.Editor != b.Editor ||
		a.TodoDone != b.TodoDone || a.TodoOpen != b.TodoOpen || a.Copy != b.Copy || a.Copied != b.Copied ||
		len(a.Vars) != len(b.Vars) {
		return false
	}
	for k, v := range a.Vars {
		if b.Vars[k] != v {
			return false
		}
	}
	return true
}

// cssColor is c as CSS writes it.
func cssColor(c style.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %.3f)", c.R, c.G, c.B, float32(c.A)/255)
}

// noteTitle is a note's title as the top bar shows it: its first line,
// without its marks (copy.md 16.2), as Browse Notes shows it.
func noteTitle(text string) string {
	lines := notes.Plain(text)
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}
