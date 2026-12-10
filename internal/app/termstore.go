package app

import (
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gocast/internal/termhost"
)

// blockStore is the meta Gocast keeps of its terminals in a backend that
// keeps none of Gocast's (Rex's blocks, herdr's panes), by terminal, as
// the terminal host keeps its terminals' (tabMeta), in a file: safe for
// the host's goroutine and the main thread.
type blockStore struct {
	path string
	name string // the backend's, for the log

	mu sync.Mutex
	st blockState
}

type blockState struct {
	Meta map[string]json.RawMessage `json:"meta,omitempty"`
	// Labels are the labels Gocast gave its windows (herdr's tabs), by
	// window: one the backend shows otherwise is the user's, which the
	// tab shows.
	Labels map[string]string `json:"labels,omitempty"`
	// Active is the terminal the user last had, "" when the tab last
	// shown was another backend's.
	Active string `json:"active,omitempty"`
	// Closing are the terminals the user closed that the backend's view
	// still had when last read: the close may not have reached it (out of
	// reach then), and is made again as Gocast connects; till a view no
	// longer has them, they make no tabs.
	Closing map[string]bool `json:"closing,omitempty"`
	// Workspace is the backend's place of Gocast's tabs: herdr's
	// workspace, by its ID.
	Workspace string `json:"workspace,omitempty"`
}

// loadBlockStore reads the store of the file path, of the backend name,
// empty when there is none or it can't be read.
func loadBlockStore(path, name string) *blockStore {
	s := &blockStore{path: path, name: name}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s.st); err != nil {
			log.Printf("%s: %s: %v", name, path, err)
		}
	}
	return s
}

// save writes the store, its lock held.
func (s *blockStore) save() {
	if s.path == "" {
		return
	}
	b, err := json.Marshal(s.st)
	if err == nil {
		tmp := s.path + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, s.path)
		}
	}
	if err != nil {
		log.Printf("%s: saving %s: %v", s.name, filepath.Base(s.path), err)
	}
}

// used reports whether the store keeps a terminal: Gocast had tabs in the
// backend.
func (s *blockStore) used() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.st.Meta) > 0
}

func (s *blockStore) meta(id string) json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Meta[id]
}

func (s *blockStore) setMeta(id string, meta json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Meta == nil {
		s.st.Meta = map[string]json.RawMessage{}
	}
	s.st.Meta[id] = meta
	s.save()
}

func (s *blockStore) active() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Active
}

// activeBlock is the terminal the user last had, if the store still
// keeps it: "" when the tab last shown was another backend's.
func (s *blockStore) activeBlock() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Meta[s.st.Active]; !ok {
		return ""
	}
	return s.st.Active
}

func (s *blockStore) setActive(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Active != id {
		s.st.Active = id
		s.save()
	}
}

func (s *blockStore) label(win string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Labels[win]
}

func (s *blockStore) setLabel(win, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Labels == nil {
		s.st.Labels = map[string]string{}
	}
	s.st.Labels[win] = label
	s.save()
}

func (s *blockStore) workspace() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Workspace
}

func (s *blockStore) setWorkspace(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Workspace != id {
		s.st.Workspace = id
		s.save()
	}
}

// drop forgets the terminal id.
func (s *blockStore) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Meta[id]; ok {
		delete(s.st.Meta, id)
		s.save()
	}
}

// closing forgets the terminal id, which the user closed, and notes it
// closing till a view no longer has it (settleWhere).
func (s *blockStore) closing(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Closing == nil {
		s.st.Closing = map[string]bool{}
	}
	delete(s.st.Meta, id)
	s.st.Closing[id] = true
	s.save()
}

// isClosing reports whether the terminal id is closing.
func (s *blockStore) isClosing(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Closing[id]
}

// closingIDs are the terminals closing, to close again.
func (s *blockStore) closingIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.st.Closing))
}

// settleWhere forgets the terminals closing that a view no longer has
// (gone): closed.
func (s *blockStore) settleWhere(gone func(id string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.st.Closing) == 0 {
		return
	}
	n := len(s.st.Closing)
	maps.DeleteFunc(s.st.Closing, func(id string, _ bool) bool { return gone(id) })
	if len(s.st.Closing) != n {
		s.save()
	}
}

// moveTerminal has the terminal to go on as from: its meta, changed by
// fix, where the store has none of to's already, the tab last had, and
// closing.
func (s *blockStore) moveTerminal(from, to string, fix func(json.RawMessage) json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if raw, ok := s.st.Meta[from]; ok {
		delete(s.st.Meta, from)
		if _, had := s.st.Meta[to]; !had {
			s.st.Meta[to] = fix(raw)
		}
		changed = true
	}
	if s.st.Active == from {
		s.st.Active, changed = to, true
	}
	if s.st.Closing[from] {
		delete(s.st.Closing, from)
		s.st.Closing[to], changed = true, true
	}
	if changed {
		s.save()
	}
}

// ids are the terminals the store knows of: those it keeps the meta of,
// those closing, the one last had.
func (s *blockStore) ids() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := slices.Collect(maps.Keys(s.st.Meta))
	ids = append(ids, slices.Collect(maps.Keys(s.st.Closing))...)
	if s.st.Active != "" {
		ids = append(ids, s.st.Active)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// keepOnly forgets every terminal but those of blocks, and the labels of
// the windows not in wins.
func (s *blockStore) keepOnly(blocks, wins map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.st.Meta) + len(s.st.Labels)
	maps.DeleteFunc(s.st.Meta, func(id string, _ json.RawMessage) bool { return !blocks[id] })
	maps.DeleteFunc(s.st.Labels, func(id string, _ string) bool { return !wins[id] })
	if len(s.st.Meta)+len(s.st.Labels) != n {
		s.save()
	}
}

// clear forgets every terminal, but those closing, and the workspace.
func (s *blockStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = blockState{Closing: s.st.Closing}
	s.save()
}

// stored are the terminals the store keeps, as the host would list them,
// in their tabs' order: what Gocast shows of them while the backend is
// out of reach.
func (s *blockStore) stored() (list []termhost.Session, active string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type entry struct {
		id  string
		seq int
		raw json.RawMessage
	}
	var es []entry
	for id, raw := range s.st.Meta {
		es = append(es, entry{id, readMeta(raw).Seq, raw})
	}
	slices.SortFunc(es, func(a, b entry) int {
		if a.seq != b.seq {
			return a.seq - b.seq
		}
		return strings.Compare(a.id, b.id)
	})
	for _, e := range es {
		list = append(list, termhost.Session{ID: e.id, Meta: e.raw})
	}
	return list, s.st.Active
}

// storeOf is the store of the backend h, Rex's or herdr's, which keep no
// meta of Gocast's; nil for the terminal host, which keeps it itself.
func (p *termPanel) storeOf(h *termHost) *blockStore {
	switch {
	case p.isRex(h) && p.g.rexStore != nil:
		return p.g.rexStore.blockStore
	case p.isHerdr(h) && p.g.herdrStore != nil:
		return p.g.herdrStore.blockStore
	}
	return nil
}
