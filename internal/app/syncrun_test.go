package app

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"gocast/internal/notesync"
)

// What is put into the Trash beside a note deleted says what it is, and of
// when each part (copy.md 25.8).
func TestReplacedNote(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the dates are the system's")
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 30, h, m, 0, 0, time.Local) }
	texts := []notesync.Replaced{{At: at(19, 46), Text: "周会\n要点\n"}, {At: at(9, 5), Text: "- 一行\n- 又一行"}}
	id, text := replacedNote("zh-Hans", "2026-12-30-194600", "周会", texts)
	if id != "2026-12-30-194600 被换掉的内容" {
		t.Errorf("%q", id)
	}
	if want := `“周会”里被换掉的内容

这篇笔记同步时，有些内容被别处的改动换掉了。笔记删掉后，Gocast 把换掉的内容放在这里，方便你找回。用不上就不用管，清倒废纸篓时，这个文件会一起删掉。

---

**2026年12月30日 19:46，最全的一份**

周会
要点

---

**2026年12月30日 09:05，上面没有的几行**

- 一行
- 又一行
`; strings.ReplaceAll(text, "\u202f", " ") != want {
		t.Errorf("%s", text)
	}
	id, text = replacedNote("en", "2026-12-30-194600", "", texts[:1])
	if id != "2026-12-30-194600 replaced text" {
		t.Errorf("%q", id)
	}
	if want := `Text replaced in “Untitled”

While this note was syncing, changes from elsewhere replaced some of its text. When the note was deleted, Gocast put that text here in case you want it back. If you don’t need it, you can ignore this file. It’s removed when you empty the Trash.

---

**December 30, 2026 at 7:46 PM**

周会
要点
`; strings.ReplaceAll(text, "\u202f", " ") != want {
		t.Errorf("%s", text)
	}
}
