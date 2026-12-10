//go:build e2e && darwin

package app

// The e2e build's input method (notes_e2e.go): a script "#ime {json}"
// composes in the notes page as an input method does, through the web
// view's NSTextInputClient, the keyboard and the user's input methods
// untouched. {"op": "mark", "text": "ceshi", "sel": 5} sets the marked
// text, its caret at sel (setMarkedText:selectedRange:replacementRange:);
// "insert" commits text (insertText:replacementRange:); "unmark" commits
// the marked text as it is (unmarkText); "marked" tells whether there is
// marked text (hasMarkedText); "responder" names the class of the
// window's first responder, which has the keyboard.

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// nsRange is Foundation's NSRange.
type nsRange struct{ Location, Length uint }

// nsNotFound is Foundation's NSNotFound: no range to replace.
const nsNotFound = 1<<63 - 1

var (
	imeLoad   sync.Once
	imeErr    error
	msgMarked func(v objc.ID, sel objc.SEL, s objc.ID, selected, replaced nsRange)
	msgInsert func(v objc.ID, sel objc.SEL, s objc.ID, replaced nsRange)
	clsWK     objc.ID
	clsString objc.ID
)

func imeInit() error {
	imeLoad.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			imeErr = err
			return
		}
		send, err := purego.Dlsym(lib, "objc_msgSend")
		if err != nil {
			imeErr = err
			return
		}
		purego.RegisterFunc(&msgMarked, send)
		purego.RegisterFunc(&msgInsert, send)
		clsWK = objc.ID(objc.GetClass("WKWebView"))
		clsString = objc.ID(objc.GetClass("NSString"))
		if clsWK == 0 || clsString == 0 {
			imeErr = errors.New("no WKWebView")
		}
	})
	return imeErr
}

// findWK is the first WKWebView in view's tree.
func findWK(view objc.ID) objc.ID {
	if view == 0 {
		return 0
	}
	if objc.Send[bool](view, objc.RegisterName("isKindOfClass:"), clsWK) {
		return view
	}
	subs := view.Send(objc.RegisterName("subviews"))
	count := objc.Send[uint](subs, objc.RegisterName("count"))
	for i := uint(0); i < count; i++ {
		if wk := findWK(subs.Send(objc.RegisterName("objectAtIndex:"), i)); wk != 0 {
			return wk
		}
	}
	return 0
}

// notesIME runs an "#ime" script's command on the main thread.
func notesIME(n *notesWindow, cmd string) (any, error) {
	var c struct {
		Op   string `json:"op"`
		Text string `json:"text"`
		Sel  int    `json:"sel"`
	}
	if err := json.Unmarshal([]byte(cmd), &c); err != nil {
		return nil, err
	}
	if err := imeInit(); err != nil {
		return nil, err
	}
	var out any
	var err error
	mygo.RunOnMain(func() {
		wk := findWK(objc.ID(n.win.NativeHandle()).Send(objc.RegisterName("contentView")))
		if wk == 0 {
			err = errors.New("no web view in the window")
			return
		}
		str := func(s string) objc.ID { return clsString.Send(objc.RegisterName("stringWithUTF8String:"), s) }
		none := nsRange{Location: nsNotFound}
		switch c.Op {
		case "mark":
			msgMarked(wk, objc.RegisterName("setMarkedText:selectedRange:replacementRange:"), str(c.Text),
				nsRange{Location: uint(c.Sel)}, none)
		case "insert":
			msgInsert(wk, objc.RegisterName("insertText:replacementRange:"), str(c.Text), none)
		case "unmark":
			wk.Send(objc.RegisterName("unmarkText"))
		case "marked":
		case "responder":
			first := objc.ID(n.win.NativeHandle()).Send(objc.RegisterName("firstResponder"))
			out = objc.Send[string](first.Send(objc.RegisterName("className")), objc.RegisterName("UTF8String"))
			if first == wk {
				out = "WKWebView: " + out.(string)
			}
			return
		default:
			err = errors.New("unknown op " + c.Op)
			return
		}
		out = objc.Send[bool](wk, objc.RegisterName("hasMarkedText"))
	})
	return out, err
}
