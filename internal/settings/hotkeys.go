package settings

import (
	"maps"
	"slices"

	"gocast/internal/shortcut"
)

// Hotkey names what a hotkey of AppHotkeys, PresetHotkeys, ActionHotkeys,
// NoteHotkeys, GocastHotkeys or AwakeHotkeys opens or runs: an app by its
// bundle ID, a terminal preset by its ID, one of Gocast's actions by its
// ID, the notes window (NoteOpen, NoteNew, NoteSearch), another of
// Gocast's own items (OwnAddPreset, OwnSettings), or Keep Awake
// (AwakeToggle, or the minutes of a length): one of the six.
type Hotkey struct {
	App, Preset, Action, Note, Own, Awake string
}

// What the hotkeys of GocastHotkeys run (design.md 4.4): Add Preset, and
// Settings….
const (
	OwnAddPreset = "add-preset"
	OwnSettings  = "settings"
)

// OwnItems are Gocast's own items of GocastHotkeys, in the order of
// Settings › Search & Shortcuts.
var OwnItems = []string{OwnAddPreset, OwnSettings}

// AwakeToggle is the hotkey of Keep Awake itself, which starts it until
// stopped, or stops it (design.md 4.4); the others of AwakeHotkeys are
// by the minutes of a length: "30", "60", ...
const AwakeToggle = "toggle"

// What the hotkeys of the notes open (design.md 11.1): the notes window,
// a new note in it, and it with Browse Notes open.
const (
	NoteOpen   = "open"
	NoteNew    = "new"
	NoteSearch = "search"
)

// NoteItems are the notes' items that may have a hotkey, in the order of
// Settings › Shortcuts.
var NoteItems = []string{NoteOpen, NoteNew, NoteSearch}

// HotkeyKind is a kind of hotkeys: what goes before the ID in the sync's keys,
// where the settings have them, and where a Hotkey has the ID.
type HotkeyKind struct {
	Sync string
	Map  func(*Settings) *map[string]string
	ID   func(*Hotkey) *string
}

// HotkeyKinds are the kinds of hotkeys.
var HotkeyKinds = []HotkeyKind{
	{"hotkey/app/", func(s *Settings) *map[string]string { return &s.AppHotkeys }, func(h *Hotkey) *string { return &h.App }},
	{"hotkey/preset/", func(s *Settings) *map[string]string { return &s.PresetHotkeys }, func(h *Hotkey) *string { return &h.Preset }},
	{"hotkey/action/", func(s *Settings) *map[string]string { return &s.ActionHotkeys }, func(h *Hotkey) *string { return &h.Action }},
	{"hotkey/note/", func(s *Settings) *map[string]string { return &s.NoteHotkeys }, func(h *Hotkey) *string { return &h.Note }},
	{"hotkey/own/", func(s *Settings) *map[string]string { return &s.GocastHotkeys }, func(h *Hotkey) *string { return &h.Own }},
	{"hotkey/awake/", func(s *Settings) *map[string]string { return &s.AwakeHotkeys }, func(h *Hotkey) *string { return &h.Awake }},
}

// hotkeys is where the settings have the hotkey of h: its map, and its ID
// there, "" for none.
func (s *Settings) hotkeys(h Hotkey) (m *map[string]string, id string) {
	for _, k := range HotkeyKinds {
		if m, id = k.Map(s), *k.ID(&h); id != "" {
			break
		}
	}
	return m, id
}

// Hotkey is the hotkey of h, or "".
func (s Settings) Hotkey(h Hotkey) string {
	m, id := s.hotkeys(h)
	return (*m)[id]
}

// SetHotkey makes accel the hotkey of h; "" removes it. The maps are nil
// again once empty, which settings.json then leaves out.
func (s *Settings) SetHotkey(h Hotkey, accel string) {
	m, key := s.hotkeys(h)
	if key == "" {
		return
	}
	if accel == "" {
		delete(*m, key)
		if len(*m) == 0 {
			*m = nil
		}
		if h.App != "" {
			s.SetAppHotkeyName(h.App, "")
		}
		return
	}
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[key] = accel
}

// AppHotkeyName is the name the app with the bundle ID id had when its
// hotkey was set, or "" (none stored: set by an older build).
func (s Settings) AppHotkeyName(id string) string { return s.AppHotkeyNames[id] }

// SetAppHotkeyName stores name as the name of the app with the bundle ID
// id, which has a hotkey; "" removes it. The map is nil again once empty.
func (s *Settings) SetAppHotkeyName(id, name string) {
	if id == "" {
		return
	}
	if name == "" {
		delete(s.AppHotkeyNames, id)
		if len(s.AppHotkeyNames) == 0 {
			s.AppHotkeyNames = nil
		}
		return
	}
	if s.AppHotkeyNames == nil {
		s.AppHotkeyNames = map[string]string{}
	}
	s.AppHotkeyNames[id] = name
}

// RemoveHotkey removes the hotkey of h, and for an app the name stored
// with it.
func (s *Settings) RemoveHotkey(h Hotkey) { s.SetHotkey(h, "") }

// Hotkeys are the apps, presets, actions, notes' items, Gocast's other
// items and Keep Awake's rows with a hotkey, in that order, each by ID:
// always in the same order, for the first of two with the same hotkey
// (settings.json edited by hand) to be the one that has it.
func (s Settings) Hotkeys() []Hotkey {
	var hs []Hotkey
	for _, id := range slices.Sorted(maps.Keys(s.AppHotkeys)) {
		hs = append(hs, Hotkey{App: id})
	}
	for _, id := range slices.Sorted(maps.Keys(s.PresetHotkeys)) {
		hs = append(hs, Hotkey{Preset: id})
	}
	for _, id := range slices.Sorted(maps.Keys(s.ActionHotkeys)) {
		hs = append(hs, Hotkey{Action: id})
	}
	for _, id := range NoteItems {
		if s.NoteHotkeys[id] != "" {
			hs = append(hs, Hotkey{Note: id})
		}
	}
	for _, id := range OwnItems {
		if s.GocastHotkeys[id] != "" {
			hs = append(hs, Hotkey{Own: id})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.AwakeHotkeys)) {
		hs = append(hs, Hotkey{Awake: id})
	}
	return hs
}

// HotkeyOwner is the app, preset or action other than except whose hotkey is
// accel, however either is spelled ("Cmd+Alt+T" is "Alt+Cmd+T"); ok is
// false for none.
func (s Settings) HotkeyOwner(accel string, except Hotkey) (h Hotkey, ok bool) {
	for _, h := range s.Hotkeys() {
		if h != except && shortcut.Same(accel, s.Hotkey(h)) {
			return h, true
		}
	}
	return Hotkey{}, false
}

// PrunePresetHotkeys removes the hotkeys of the presets that are gone, as
// exists says; it reports whether it removed any.
func (s *Settings) PrunePresetHotkeys(exists func(id string) bool) bool {
	pruned := false
	for id := range s.PresetHotkeys {
		if !exists(id) {
			s.RemoveHotkey(Hotkey{Preset: id})
			pruned = true
		}
	}
	return pruned
}
