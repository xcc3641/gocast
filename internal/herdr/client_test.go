package herdr

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// A request gets herdr's result, or its error as an *Error; the paths,
// labels and environments left empty go unsent, since herdr turns down a
// null map.
func TestCall(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	f.api["tab.create"] = func(json.RawMessage) (any, *Error) {
		return map[string]any{
			"type": "tab_created",
			"tab":  map[string]any{"tab_id": "w1:t2", "workspace_id": "w1", "label": "x"},
			"root_pane": map[string]any{
				"pane_id": "w1:p3", "terminal_id": "term_1", "workspace_id": "w1", "tab_id": "w1:t2",
			},
		}, nil
	}
	f.api["pane.close"] = func(json.RawMessage) (any, *Error) {
		return nil, &Error{Code: "pane_not_found", Message: "pane w1:p9 not found"}
	}
	c := f.server().Client()

	tab, pane, err := c.CreateTab(ctxT(t), "w1", NewPane{Label: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.ID != "w1:t2" || pane.ID != "w1:p3" || pane.TabID != "w1:t2" {
		t.Fatalf("tab %+v, pane %+v", tab, pane)
	}
	f.mu.Lock()
	params := f.requests[len(f.requests)-1].Params
	f.mu.Unlock()
	if _, ok := params["env"]; ok {
		t.Errorf("env sent: %v", params)
	}
	if _, ok := params["cwd"]; ok {
		t.Errorf("cwd sent: %v", params)
	}
	if params["workspace_id"] != "w1" || params["label"] != "x" || params["focus"] != false {
		t.Errorf("params %v", params)
	}

	err = c.ClosePane(ctxT(t), "w1:p9")
	var he *Error
	if !errors.As(err, &he) || he.Method != "pane.close" || !IsNotFound(err) {
		t.Fatalf("error %#v", err)
	}
}

// A subscription gets herdr's events in order, till it is closed, or
// herdr goes, which it tells.
func TestSubscribe(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	c := f.server().Client()
	got := make(chan Event, 8)
	s, err := c.Subscribe(ctxT(t), SyncEvents, func(ev Event) { got <- ev })
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	subs := f.requests[len(f.requests)-1].Params["subscriptions"].([]any)
	f.mu.Unlock()
	if len(subs) != len(SyncEvents) || subs[0].(map[string]any)["type"] != SyncEvents[0] {
		t.Fatalf("subscriptions %v", subs)
	}

	f.emit("tab_renamed", map[string]any{"tab_id": "w1:t2", "workspace_id": "w1", "label": "logs"})
	f.emit("pane_exited", map[string]any{"pane_id": "w1:p3", "workspace_id": "w1"})
	for _, want := range []string{"tab_renamed", "pane_exited"} {
		select {
		case ev := <-got:
			if ev.Type != want {
				t.Fatalf("event %s, want %s", ev.Type, want)
			}
			if tab, ok := TabOf(ev); want == "tab_renamed" && (!ok || tab.ID != "w1:t2" || tab.Label != "logs") {
				t.Fatalf("tab %+v", tab)
			}
			if p, ok := PaneOf(ev); want == "pane_exited" && (!ok || p.ID != "w1:p3") {
				t.Fatalf("pane %+v", p)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s", want)
		}
	}

	f.stop()
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("not done")
	}
	if !errors.Is(s.Err(), ErrLost) {
		t.Fatalf("err %v", s.Err())
	}

	f2 := newFakeHerdr(t)
	f2.listen(t)
	s, err = f2.server().Client().Subscribe(ctxT(t), SyncEvents, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	<-s.Done()
	if s.Err() != nil {
		t.Fatalf("closed: %v", s.Err())
	}
}
