package app

import (
	"image"
	"strconv"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tocNote is a note of sections, each a heading over lines lines of
// text, before them lead lines of text.
func tocNote(lead, lines int, heads ...string) string {
	var b strings.Builder
	line := func(i int) { b.WriteString("Line " + strconv.Itoa(i) + " of the text here.\n") }
	for i := range lead {
		line(i)
	}
	for _, h := range heads {
		b.WriteString(h + "\n")
		for i := range lines {
			line(i)
		}
	}
	return b.String()
}

// atTop is the note shown from its top, the caret at its start.
func (nt *notesTest) atTop() {
	nt.cur.doc.SetSelection(0, 0)
	nt.cur.doc.ScrollToParagraph(0, s.Start)
	nt.frame()
}

// tocZone returns the middle of the dashes, in the window.
func (nt *notesTest) tocZone(t *testing.T) (float32, float32) {
	t.Helper()
	a, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, "+strconv.Itoa(len(nt.toc.heads))+" headings")
	if !ok {
		t.Fatal("no contents")
	}
	return a.Bounds.X + a.Bounds.W - tocRight - 3, a.Bounds.Y + tocZonePad + 1
}

// openTocCard rests the pointer on the dashes until the card opens.
func (nt *notesTest) openTocCard(t *testing.T) {
	t.Helper()
	x, y := nt.tocZone(t)
	nt.tt.Move(x, y)
	nt.frame()
	if nt.toc.open {
		t.Fatal("open before the pointer rested")
	}
	nt.fire()
	if !nt.toc.open {
		t.Fatal("the card did not open")
	}
	nt.tt.Advance(tocCardIn) // come in
}

// scrollPara scrolls paragraph i's top to y below the editor's.
func (nt *notesTest) scrollPara(t *testing.T, i int, y float32) {
	t.Helper()
	nt.cur.doc.ScrollToParagraph(i, s.Start)
	nt.frame()
	if top, ok := nt.paraTop(i); ok {
		nt.cur.doc.ScrollBy(top - y)
		nt.frame()
	}
	if top, ok := nt.paraTop(i); !ok || abs32(top-y) > 0.5 {
		t.Fatalf("paragraph %d at %v (%v), want %v", i, top, ok, y)
	}
}

// paraTop is paragraph i's top in the editor, if in view.
func (nt *notesTest) paraTop(i int) (float32, bool) {
	b, ok := boxOf(nt.cur.doc.VisibleParagraphs(), i)
	return b.Top, ok
}

func TestNotesContentsShown(t *testing.T) {
	// design.md 11.4a: two headings or more, the window 480 wide or more;
	// not over Browse Notes or the menu.
	nt := notesTester(t, tocNote(0, 3, "# One"))
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 1 heading"); ok {
		t.Error("contents for one heading")
	}
	nt = notesTester(t, tocNote(0, 3, "# One", "## Two"))
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); !ok {
		t.Fatal("no contents for two headings")
	}
	nt.tt.SetSize(tocMinWidth-1, notesHeight)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); ok {
		t.Error("contents in a window too narrow")
	}
	nt.tt.SetSize(tocMinWidth, notesHeight)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); !ok {
		t.Error("no contents at 480")
	}
	for _, key := range []ui.Key{ui.KeyP, ui.KeyK} {
		nt.key(ui.Cmd, key)
		if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); ok {
			t.Errorf("contents with ⌘%v's card open", key)
		}
		nt.key(0, ui.KeyEscape)
		if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); !ok {
			t.Errorf("no contents after ⌘%v's card closed", key)
		}
	}
}

func TestNotesContentsDashes(t *testing.T) {
	// A dash each heading, 14, 10 and 6 long by level, right 8 from the
	// window's edge, the first 12 below the top bar, 8 apart.
	nt := notesTester(t, tocNote(0, 2, "# One", "## Two", "### Three", "## Four"))
	nt.atTop()
	nt.tt.Move(2, notesHeight-2)
	nt.frame()
	nt.tt.Advance(tocTypeFade) // faded in
	img := nt.tt.Image()
	want := []int{14, 10, 6, 10}
	for i, n := range want {
		y := notesBarHeight + tocTop + i*tocPitch + 1
		if got := inkRun(img, y, notesWidth-40, notesWidth-3); abs32(float32(got-n)) > 1 {
			t.Errorf("dash %d: %d long, want %d", i, got, n)
		}
		if got := inkRun(img, y+3, notesWidth-40, notesWidth-3); got != 0 {
			t.Errorf("ink %d below dash %d", got, i)
		}
	}
	if got := inkRun(img, notesBarHeight+tocTop+4*tocPitch+1, notesWidth-40, notesWidth-3); got != 0 {
		t.Errorf("a fifth dash, %d long", got)
	}
	// Too many: 4 apart at least, then only the first that fit.
	heads, shownAll := make([]string, 120), 0
	for i := range heads {
		heads[i] = "## H" + strconv.Itoa(i)
	}
	nt = notesTester(t, tocNote(0, 0, heads...))
	nt.atTop()
	room := float32(notesHeight) - tocRoomBelow - (notesBarHeight + tocTop) - tocDashH
	shownAll = int(room/tocPitchMin) + 1
	nt.tt.Advance(tocTypeFade)
	img = nt.tt.Image()
	dashes := 0
	for y := notesBarHeight + tocTop; y < notesHeight-tocRoomBelow; y++ {
		if inkRun(img, y, notesWidth-30, notesWidth-3) > 0 && inkRun(img, y-1, notesWidth-30, notesWidth-3) == 0 {
			dashes++
		}
	}
	if dashes != shownAll {
		t.Errorf("%d dashes, want %d", dashes, shownAll)
	}
}

// inkRun is how many pixels of row y, from x0 to x1, differ from the
// pixel at x1, between the first and the last that do.
func inkRun(img *image.RGBA, y, x0, x1 int) int {
	ref := img.RGBAAt(x1, y)
	first, last := -1, -1
	for x := x0; x < x1; x++ {
		p := img.RGBAAt(x, y)
		d := int(p.R) - int(ref.R) + int(p.G) - int(ref.G) + int(p.B) - int(ref.B)
		if d < 0 {
			d = -d
		}
		if d > 24 {
			if first < 0 {
				first = x
			}
			last = x
		}
	}
	if first < 0 {
		return 0
	}
	return last - first + 1
}

func TestNotesContentsCurrent(t *testing.T) {
	// The current section: the last heading above a line a quarter down
	// the editor; none while the first is below it; at the end, the last
	// in view.
	md := tocNote(12, 12, "# One", "## Two", "## Three", "### Four", "## Five")
	nt := notesTester(t, md)
	nt.atTop()
	heads := nt.toc.heads
	if len(heads) != 5 {
		t.Fatalf("%d headings", len(heads))
	}
	if got := nt.toc.current(); got != -1 {
		t.Errorf("at the top, current %d, want none", got)
	}
	line := nt.toc.ed.H / 4
	for i, h := range heads[:4] {
		// Just above the line, then just below it.
		nt.scrollPara(t, h.para, line-2)
		if got := nt.toc.current(); got != i {
			t.Errorf("heading %d just above the line: current %d", i, got)
		}
		nt.scrollPara(t, h.para, line+4)
		if got := nt.toc.current(); got != i-1 {
			t.Errorf("heading %d just below the line: current %d, want %d", i, got, i-1)
		}
	}
	// A heading scrolled out above stays current.
	nt.scrollPara(t, heads[1].para+8, 0)
	if got := nt.toc.current(); got != 1 {
		t.Errorf("heading 1 above the view: current %d", got)
	}
	// The last section to the end.
	nt.cur.doc.ScrollBy(1e6)
	nt.frame()
	if got := nt.toc.current(); got != 4 {
		t.Errorf("at the end: current %d, want 4", got)
	}
}

func TestNotesContentsCurrentAtEnd(t *testing.T) {
	// The last heading low in the last screen is current at the end.
	md := tocNote(20, 4, "# One", "## Two") + "Last.\n"
	nt := notesTester(t, md)
	nt.cur.doc.ScrollBy(1e6)
	nt.frame()
	two := nt.toc.heads[1].para
	top, ok := nt.paraTop(two)
	if !ok || top <= nt.toc.ed.H/4 {
		t.Fatalf("Two at %v, %v: want it below the line", top, ok)
	}
	if got := nt.toc.current(); got != 1 {
		t.Errorf("at the end: current %d, want 1", got)
	}
}

func TestNotesContentsCard(t *testing.T) {
	// Resting 150 ms on the dashes opens the card: a row each heading,
	// read as copy.md 16.9b says, the empty one Untitled Heading; leaving
	// it closes it 200 ms later; Esc closes it.
	nt := notesTester(t, tocNote(0, 3, "# One", "## Two", "### Three"))
	nt.atTop()
	nt.cur.doc.SetSelection(nt.paraEnd(3), nt.paraEnd(3))
	nt.cur.doc.InsertText("\n")
	nt.cur.doc.SetHeading(2)
	nt.cur.doc.SetSelection(0, 0)
	nt.frame()
	nt.tt.Move(1, notesHeight-1) // the edit hid them, as typing
	nt.frame()
	if len(nt.toc.heads) != 4 || nt.toc.heads[1].text != "" {
		t.Fatalf("headings %+v", nt.toc.heads)
	}
	// A pass over the dashes opens nothing.
	x, y := nt.tocZone(t)
	nt.tt.Move(x, y)
	nt.frame()
	nt.tt.Move(x-100, y)
	nt.frame()
	nt.fire()
	if nt.toc.open {
		t.Fatal("opened as the pointer passed")
	}
	nt.openTocCard(t)
	card, ok := nt.tt.AccessByRole(ui.RoleGroup, "Contents, 4 headings")
	if !ok {
		t.Fatal("no card")
	}
	if r := card.Bounds; abs32(r.X+r.W-(notesWidth-tocRight)) > 1 || abs32(r.Y-(notesBarHeight+tocTop-tocCardPad)) > 1 || r.W < tocCardMinW-0.5 || r.W > tocCardMaxW {
		t.Errorf("card at %v", r)
	}
	labels := []string{
		"One, heading level 1, current",
		"Untitled Heading, heading level 2",
		"Two, heading level 2",
		"Three, heading level 3",
	}
	var rows []ui.Rect
	for _, l := range labels {
		a, ok := nt.tt.AccessByRole(ui.RoleButton, l)
		if !ok {
			t.Errorf("no row %q", l)
			continue
		}
		rows = append(rows, a.Bounds)
	}
	if len(rows) == 4 {
		if abs32(rows[0].H-tocRowH) > 0.1 {
			t.Errorf("row %v high", rows[0].H)
		}
		if abs32(rows[1].Y-rows[0].Y-tocRowH) > 0.1 {
			t.Errorf("rows %v apart", rows[1].Y-rows[0].Y)
		}
	}
	// To the card, then away: it closes 200 ms later.
	nt.tt.Move(card.Bounds.X+20, card.Bounds.Y+20)
	nt.frame()
	nt.fire()
	if !nt.toc.open {
		t.Fatal("closed with the pointer on the card")
	}
	nt.tt.Move(20, notesHeight-20)
	nt.frame()
	if !nt.toc.open {
		t.Fatal("closed at once")
	}
	nt.fire()
	if nt.toc.open {
		t.Fatal("open after the pointer left")
	}
	// Esc closes it, the window stays.
	nt.openTocCard(t)
	nt.key(0, ui.KeyEscape)
	if nt.toc.open || !nt.shown {
		t.Errorf("Esc: card %v, window %v", nt.toc.open, nt.shown)
	}
	// In Chinese.
	nt = notesTesterIn(t, "zh-Hans", tocNote(0, 3, "# 一", "## 二"))
	nt.atTop()
	a, ok := nt.tt.AccessByRole(ui.RoleButton, "目录，2 个标题")
	if !ok {
		t.Fatal("no contents in Chinese")
	}
	nt.tt.Move(a.Bounds.X+a.Bounds.W-tocRight-3, a.Bounds.Y+tocZonePad+1)
	nt.frame()
	nt.fire()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "一，标题 1，当前"); !ok {
		t.Error("no row 一，标题 1，当前")
	}
}

func TestNotesContentsJump(t *testing.T) {
	// A click on a row glides the text 220 ms for the heading to be 12
	// below the top bar; the caret stays; the heading flashes.
	for _, reduce := range []bool{false, true} {
		md := tocNote(0, 14, "# One", "## Two", "## Three") + "## Four\nThe end.\n"
		nt := notesTester(t, md)
		nt.tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
		nt.atTop()
		a0, c0 := nt.cur.doc.Selection()
		nt.openTocCard(t)
		row, ok := nt.tt.AccessByRole(ui.RoleButton, "Three, heading level 2")
		if !ok {
			t.Fatal("no row Three")
		}
		three := nt.toc.heads[2].para
		nt.tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
		nt.frame()
		if nt.toc.open {
			t.Error("the card open after the click")
		}
		if !reduce {
			if top, ok := nt.paraTop(three); ok && abs32(top-tocTop) < 1 {
				t.Error("there at once, not gliding")
			}
			nt.tt.Advance(tocGlideFor / 2)
			if !nt.toc.glide.on {
				t.Error("not gliding halfway")
			}
			nt.tt.Advance(tocGlideFor)
		}
		top, ok := nt.paraTop(three)
		if !ok || abs32(top-tocTop) > 1 {
			t.Errorf("reduce %v: Three at %v (%v), want %v", reduce, top, ok, tocTop)
		}
		if a, c := nt.cur.doc.Selection(); a != a0 || c != c0 {
			t.Errorf("the caret moved: %d-%d, was %d-%d", a, c, a0, c0)
		}
		if nt.toc.flash != three+1 {
			t.Errorf("reduce %v: flash %d, want %d", reduce, nt.toc.flash, three+1)
		}
		if got := nt.toc.current(); got != 2 {
			t.Errorf("current %d after the jump", got)
		}
		// The flash shows behind the heading, left of its text.
		ed := nt.toc.ed
		b, _ := boxOf(nt.cur.doc.VisibleParagraphs(), three)
		fx, fy := int(ed.X+nt.toc.padX-2), int(ed.Y+b.Top+b.Height/2)
		flashed := nt.tt.Image().RGBAAt(fx, fy)
		nt.fire()
		if nt.toc.flash != 0 {
			t.Error("still flashing")
		}
		nt.tt.Advance(tocFlashFade)
		if after := nt.tt.Image().RGBAAt(fx, fy); after == flashed {
			t.Errorf("reduce %v: no flash at (%d, %d): %v", reduce, fx, fy, after)
		}
		// The last heading: the text ends before it can be at the top.
		nt.openTocCard(t)
		row, _ = nt.tt.AccessByRole(ui.RoleButton, "Four, heading level 2")
		nt.tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
		nt.frame()
		nt.tt.Advance(2 * tocGlideFor)
		if top, ok := nt.paraTop(nt.toc.heads[3].para); !ok || top < tocTop-1 {
			t.Errorf("Four at %v (%v)", top, ok)
		}
		if nt.cur.doc.ScrollBy(1) {
			t.Error("not at the end")
		}
	}
}

func TestNotesContentsTypingHides(t *testing.T) {
	// Typing hides the dashes and closes the card; the pointer moving
	// brings them back.
	nt := notesTester(t, tocNote(0, 3, "# One", "## Two"))
	nt.atTop()
	nt.openTocCard(t)
	x, y := nt.tocZone(t)
	nt.typ("x")
	if nt.toc.open {
		t.Error("the card open while typing")
	}
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); ok {
		t.Error("the dashes while typing")
	}
	nt.fire()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); ok {
		t.Error("the dashes back with the pointer still")
	}
	nt.tt.Move(x-200, y+100)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Contents, 2 headings"); !ok {
		t.Error("no dashes after the pointer moved")
	}
}

func TestNotesContentsCardScrolls(t *testing.T) {
	// More headings than the card holds: it scrolls, no taller than the
	// window less 56 and 16, and opens at the current one.
	heads := make([]string, 40)
	for i := range heads {
		heads[i] = "## H" + strconv.Itoa(i)
	}
	nt := notesTester(t, tocNote(0, 2, heads...))
	nt.atTop()
	nt.scrollPara(t, nt.toc.heads[30].para, 0)
	nt.tt.Move(1, notesHeight-1)
	nt.frame()
	nt.openTocCard(t)
	card, ok := nt.tt.AccessByRole(ui.RoleGroup, "Contents, 40 headings")
	if !ok {
		t.Fatal("no card")
	}
	if maxH := float32(notesHeight) - (notesBarHeight + tocTop) - tocCardBelow; card.Bounds.H > maxH+1 {
		t.Errorf("card %v high, want at most %v", card.Bounds.H, maxH)
	}
	row, ok := nt.tt.AccessByRole(ui.RoleButton, "H30, heading level 2, current")
	if !ok {
		t.Fatal("no current row")
	}
	if r, c := row.Bounds, card.Bounds; r.Y < c.Y || r.Y+r.H > c.Y+c.H+0.5 {
		t.Errorf("current row at %v, out of the card %v", r, c)
	}
}
