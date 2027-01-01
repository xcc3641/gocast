package setsync

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gocast/internal/clipboard"
	"gocast/internal/presets"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
)

// The keys synced. What is not here stays on its Mac: a new setting is not
// synced until it is added.
const (
	keyLauncher  = "shortcut/launcher"
	keyTerminal  = "shortcut/terminal"
	keyClipboard = "shortcut/clipboard"

	keySearchOnly = "search/fieldOnly"
	keyCalcOff    = "search/calculatorOff"
	keyFont       = "terminal/fontSize"
	keyLook       = "terminal/look"
	keyPosition   = "terminal/position"
	keyKeep       = "terminal/keepOnBlur"
	keyCopyOnly   = "clipboard/copyOnly"
	keyNotesZoom  = "notes/zoom"
	keyScreenOff  = "awake/screenOff"

	keyOrder   = "presets/order"
	keyDefault = "presets/default"

	// These go before an ID.
	underApp     = "hotkey/app/"
	underPreset  = "hotkey/preset/"
	underAction  = "hotkey/action/"
	underNote    = "hotkey/note/"
	underOwn     = "hotkey/own/"
	underAwake   = "hotkey/awake/"
	underName    = "appname/" // of the app of a hotkey
	underHidden  = "hidden/item/"
	underGroup   = "hidden/group/"
	underShown   = "hidden/shown/" // group/item
	underIgnored = "clipboard/ignored/"
	underOne     = "preset/"

	hiddenPreset = "preset:" // a preset's ID in the search (HiddenItems)
)

// wholeKeys and under are all the keys Gocast knows: one that is not known
// yet to the Mac's state is taken as at the first sync (Sync.join).
var (
	wholeKeys = []string{
		keyLauncher, keyTerminal, keyClipboard, keySearchOnly, keyCalcOff, keyFont, keyLook,
		keyPosition, keyKeep, keyCopyOnly, keyNotesZoom, keyScreenOff, keyOrder, keyDefault,
	}
	under = []string{
		underApp, underPreset, underAction, underNote, underOwn, underAwake, underName,
		underHidden, underGroup, underShown, underIgnored, underOne,
	}
)

// kindOf is the kind of key: itself, or what goes before its ID; "" for one
// not known.
func kindOf(key string) string {
	if slices.Contains(wholeKeys, key) {
		return key
	}
	for _, u := range under {
		if id, ok := strings.CutPrefix(key, u); ok && id != "" {
			return u
		}
	}
	return ""
}

func kinds() []string { return slices.Concat(wholeKeys, under) }

// many reports whether key is one of many the user added: such a one is
// kept as another Mac, which never had it, has it removed.
func many(key string) bool { return slices.Contains(under, kindOf(key)) }

// onePreset is a preset as it is synced: with the names of its environment
// variables, and never their values, which may be secrets.
type onePreset struct {
	Name    string   `json:"name"`
	Dir     string   `json:"dir,omitempty"` // with ~ for the home folder
	Command string   `json:"command,omitempty"`
	Env     []string `json:"env,omitempty"`
}

func value(v any) json.RawMessage {
	data, _ := json.Marshal(v) // of text, numbers and true alone
	return data
}

var yes = value(true)

// text, number and is read a value: "", 0 and false where it is not one.
func text(v json.RawMessage) (s string) {
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

func number(v json.RawMessage) (n int) {
	if json.Unmarshal(v, &n) != nil {
		return 0
	}
	return n
}

func is(v json.RawMessage) (b bool) { return json.Unmarshal(v, &b) == nil && b }

func list(v json.RawMessage) (l []string) {
	if json.Unmarshal(v, &l) != nil {
		return nil
	}
	return l
}

// accelOf is the shortcut an item gives, "" for none.
func accelOf(key string, v json.RawMessage) string {
	if v == nil || !strings.HasPrefix(key, "hotkey/") && !strings.HasPrefix(key, "shortcut/") || kindOf(key) == "" {
		return ""
	}
	a, _ := shortcut.Normalize(text(v))
	return a
}

// clean is v as this Gocast writes it, nil for what it can make nothing of
// (a later one's, or a file edited by hand).
func clean(key string, v json.RawMessage) json.RawMessage {
	switch kind := kindOf(key); kind {
	case "":
		return nil
	case keyLauncher, keyTerminal, keyClipboard, underApp, underPreset, underAction, underNote, underOwn, underAwake:
		if a := accelOf(key, v); a != "" && shortcut.Valid(a) {
			return value(a)
		}
	case keySearchOnly, keyCalcOff, keyKeep, keyCopyOnly, keyScreenOff, underHidden, underGroup:
		if is(v) {
			return yes
		}
	case underShown:
		if group, id, ok := strings.Cut(strings.TrimPrefix(key, underShown), "/"); ok && group != "" && id != "" && is(v) {
			return yes
		}
	case underIgnored:
		var on bool
		if json.Unmarshal(v, &on) == nil {
			return value(on)
		}
	case keyFont, keyNotesZoom:
		if n := number(v); n > 0 && n < 1000 {
			return value(n)
		}
	case keyLook:
		if t := text(v); slices.Contains(settings.TerminalLooks, t) {
			return value(t)
		}
	case keyPosition:
		if t := text(v); slices.Contains(settings.TerminalPositions, t) {
			return value(t)
		}
	case keyDefault, underName:
		if t := text(v); t != "" {
			return value(t)
		}
	case keyOrder:
		if l := list(v); len(l) > 0 {
			return value(l)
		}
	case underOne:
		var p onePreset
		if json.Unmarshal(v, &p) == nil && strings.TrimSpace(p.Name) != "" {
			p.Env = sorted(p.Env)
			return value(p)
		}
	}
	return nil
}

// carry is v, a new value of key, with what a later Gocast added to the old
// one, which this one does not know.
func carry(key string, old, v json.RawMessage) json.RawMessage {
	if kindOf(key) != underOne || old == nil || v == nil {
		return v
	}
	var was, now map[string]json.RawMessage
	if json.Unmarshal(old, &was) != nil || json.Unmarshal(v, &now) != nil {
		return v
	}
	more := false
	for field, x := range was {
		if !slices.Contains([]string{"name", "dir", "command", "env"}, field) {
			now[field], more = x, true
		}
	}
	if !more {
		return v
	}
	return value(now)
}

// sameButEnv reports whether v is the preset a or b but for the names of its
// variables, which are in another file than the rest of it here.
func sameButEnv(key string, v, a, b json.RawMessage) bool {
	var p onePreset
	if kindOf(key) != underOne || v == nil || json.Unmarshal(v, &p) != nil {
		return false
	}
	return slices.ContainsFunc([]json.RawMessage{a, b}, func(o json.RawMessage) bool {
		var q onePreset
		return o != nil && json.Unmarshal(o, &q) == nil && p.Name == q.Name && p.Dir == q.Dir && p.Command == q.Command
	})
}

// cleaned is d as this Gocast can have it: what it knows, the order having
// all the presets, and the default one of them.
func cleaned(d Doc) Doc {
	c := Doc{}
	var ids []string
	for key, v := range d {
		if v = clean(key, v); v != nil {
			c[key] = v
			if kindOf(key) == underOne {
				ids = append(ids, strings.TrimPrefix(key, underOne))
			}
		}
	}
	slices.Sort(ids)
	var order []string
	for _, id := range slices.Concat(list(c[keyOrder]), ids) {
		if slices.Contains(ids, id) && !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	delete(c, keyOrder)
	if len(order) > 0 {
		c[keyOrder] = value(order)
	}
	if !slices.Contains(ids, text(c[keyDefault])) {
		delete(c, keyDefault)
	}
	for key := range c {
		if id, ok := strings.CutPrefix(key, underPreset); ok && !slices.Contains(ids, id) {
			delete(c, key)
		}
		if id, ok := strings.CutPrefix(key, underName); ok && !c.has(underApp+id) {
			delete(c, key)
		}
	}
	return c
}

func sorted(l []string) []string {
	l = slices.Clone(l)
	slices.Sort(l)
	return slices.Compact(l)
}

// Here is what this Mac alone knows of the presets synced, by their IDs, in
// a file of its own beside presets.json.
type Here map[string]HerePreset

type HerePreset struct {
	// Dir is the folder the user chose here, as the preset's is not on this
	// Mac.
	Dir string `json:"dir,omitempty"`
	// Missing are the variables the preset came with, whose values are to be
	// given here.
	Missing []string `json:"missing,omitempty"`
	// Names are the variables' names as synced, and Keys those that had a
	// value here then: what the user adds and removes here since is synced,
	// and not that one has no value here.
	Names []string `json:"names,omitempty"`
	Keys  []string `json:"keys,omitempty"`
}

// All is all of what is synced, as Gocast has it, with what is not: Settings
// has more than that.
type All struct {
	Settings settings.Settings
	Presets  []presets.Preset
	Here     Here
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// named are the names of env that may leave this Mac. presets.ParseEnv takes
// a line without = for a name, as all but the first of a secret of several
// lines are, or one pasted alone; and the padding such a one ends with for
// its value.
func named(env map[string]string) []string {
	var names []string
	for n, v := range env {
		if envName.MatchString(n) && strings.Trim(v, "=") != "" {
			names = append(names, n)
		}
	}
	return sorted(names)
}

// envNames are the names of p's variables to sync.
func (h Here) envNames(p presets.Preset) []string {
	keys := named(p.Env)
	was, ok := h[p.ID]
	if !ok {
		return keys
	}
	var names []string
	for _, n := range was.Names {
		if _, has := p.Env[n]; has || !slices.Contains(was.Keys, n) || slices.Contains(was.Missing, n) {
			names = append(names, n)
		}
	}
	for _, n := range keys {
		if !slices.Contains(was.Keys, n) {
			names = append(names, n)
		}
	}
	return sorted(names)
}

// Doc is what is synced of a.
func (a All) Doc() Doc {
	d, s := Doc{}, a.Settings
	put := func(key string, v any) {
		if v = clean(key, value(v)); len(v.(json.RawMessage)) > 0 {
			d[key] = v.(json.RawMessage)
		}
	}
	put(keyLauncher, s.LauncherShortcut)
	put(keyTerminal, s.TerminalShortcut)
	put(keyClipboard, s.ClipboardShortcut)
	put(keySearchOnly, s.SearchOnly)
	put(keyCalcOff, s.CalculatorOff)
	put(keyFont, s.FontSize)
	put(keyLook, s.TerminalLook)
	put(keyPosition, s.TerminalPosition)
	put(keyKeep, s.KeepTerminalOnBlur)
	put(keyCopyOnly, s.ClipboardCopyOnly)
	put(keyNotesZoom, s.NotesZoom)
	put(keyScreenOff, s.AwakeScreenOff)
	for u, m := range hotkeyMaps(&s) {
		for id, accel := range *m {
			put(u+id, accel)
		}
	}
	for id, name := range s.AppHotkeyNames {
		put(underName+id, name)
	}
	for _, id := range s.HiddenItems {
		put(underHidden+id, true)
	}
	for _, g := range s.HiddenGroups {
		put(underGroup+g, true)
	}
	for g, ids := range s.ShownItems {
		for _, id := range ids {
			put(underShown+g+"/"+id, true)
		}
	}
	if s.ClipboardIgnoredApps != nil {
		for _, id := range *s.ClipboardIgnoredApps {
			if !slices.Contains(clipboard.DefaultIgnoredApps, id) {
				put(underIgnored+id, true)
			}
		}
		for _, id := range clipboard.DefaultIgnoredApps {
			if !slices.Contains(*s.ClipboardIgnoredApps, id) {
				put(underIgnored+id, false)
			}
		}
	}
	var order []string
	for _, p := range a.Presets {
		one := onePreset{Name: p.Name, Command: p.Command, Env: a.Here.envNames(p)}
		if p.HasDir() {
			one.Dir = p.ShortDir()
		}
		put(underOne+p.ID, one)
		order = append(order, p.ID)
		if p.Default {
			put(keyDefault, p.ID)
		}
	}
	put(keyOrder, order)
	return cleaned(d)
}

func hotkeyMaps(s *settings.Settings) map[string]*map[string]string {
	return map[string]*map[string]string{
		underApp: &s.AppHotkeys, underPreset: &s.PresetHotkeys, underAction: &s.ActionHotkeys,
		underNote: &s.NoteHotkeys, underOwn: &s.GocastHotkeys, underAwake: &s.AwakeHotkeys,
	}
}

// With is a with d in place of what is synced of it, and gone the presets
// that are in it no more, or are others now, as they were. renamed are the
// presets that took another Mac's ID (Join). a is left as it is.
func (a All) With(d Doc, renamed map[string]string) (b All, gone []presets.Preset) {
	d = cleaned(d)
	b = a
	s := &b.Settings
	str := func(p *string, key, unset string) {
		v := text(d[key])
		if was, ok := shortcut.Normalize(*p); v != "" && ok && was == v || v == "" && *p == unset {
			return // as the user spelled it
		}
		*p = v
	}
	str(&s.LauncherShortcut, keyLauncher, "")
	str(&s.TerminalShortcut, keyTerminal, "")
	str(&s.ClipboardShortcut, keyClipboard, "")
	s.TerminalLook, s.TerminalPosition = text(d[keyLook]), text(d[keyPosition])
	s.SearchOnly, s.CalculatorOff = is(d[keySearchOnly]), is(d[keyCalcOff])
	s.KeepTerminalOnBlur, s.ClipboardCopyOnly = is(d[keyKeep]), is(d[keyCopyOnly])
	s.AwakeScreenOff = is(d[keyScreenOff])
	s.FontSize, s.NotesZoom = number(d[keyFont]), number(d[keyNotesZoom])
	for u, m := range hotkeyMaps(s) {
		*m = d.under(u, *m)
	}
	s.AppHotkeyNames = d.under(underName, nil)
	s.HiddenItems = d.on(underHidden, s.HiddenItems)
	s.HiddenGroups = d.on(underGroup, s.HiddenGroups)
	shown := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(d)) {
		if at, ok := strings.CutPrefix(key, underShown); ok {
			g, _, _ := strings.Cut(at, "/")
			if _, done := shown[g]; !done {
				shown[g] = d.on(underShown+g+"/", a.Settings.ShownItems[g])
			}
		}
	}
	if s.ShownItems = shown; len(shown) == 0 {
		s.ShownItems = nil
	}
	ignored := []string{}
	for _, id := range a.Settings.IgnoredApps(clipboard.DefaultIgnoredApps) {
		v, set := d[underIgnored+id]
		if is(v) || !set && slices.Contains(clipboard.DefaultIgnoredApps, id) {
			ignored = append(ignored, id)
		}
	}
	for _, id := range clipboard.DefaultIgnoredApps {
		if !d.has(underIgnored+id) && !slices.Contains(ignored, id) {
			ignored = append(ignored, id)
		}
	}
	for _, id := range d.on(underIgnored, nil) {
		if !slices.Contains(ignored, id) {
			ignored = append(ignored, id)
		}
	}
	s.SetIgnoredApps(ignored, clipboard.DefaultIgnoredApps)

	b.Here = Here{}
	b.Presets = nil
	left := slices.Clone(a.Presets)
	for i := range left {
		if to := renamed[left[i].ID]; to != "" && presets.Find(left, to) < 0 {
			left[i].ID = to
		}
	}
	here := maps.Clone(a.Here)
	for from, to := range renamed {
		if h, ok := here[from]; ok && here[to].Names == nil {
			here[to] = h
		}
	}
	for _, id := range list(d[keyOrder]) {
		var one onePreset
		_ = json.Unmarshal(d[underOne+id], &one)
		p := presets.Preset{ID: id, Name: one.Name, Dir: one.Dir, Command: one.Command}
		if i := presets.Find(left, id); i >= 0 {
			was := left[i]
			left = slices.Delete(left, i, i+1)
			p.Env = was.Env
			if was.HasDir() && was.ShortDir() == p.Dir {
				p.Dir = was.Dir // as it was written here
			}
			if was.Name != p.Name || was.Dir != p.Dir || was.Command != p.Command {
				gone = append(gone, was)
			}
		}
		p.Default = text(d[keyDefault]) == id
		b.Presets = append(b.Presets, p)
		b.Here[id] = here[id].with(one.Env, p)
	}
	return b, append(gone, left...)
}

// with is h as the preset p has the variables names.
func (h HerePreset) with(names []string, p presets.Preset) HerePreset {
	keys := named(p.Env)
	var missing []string
	for _, n := range names {
		v, has := p.Env[n]
		asked := slices.Contains(h.Missing, n) // and a blank is no answer
		if !has && !slices.Contains(h.Names, n) || asked && strings.TrimSpace(v) == "" {
			missing = append(missing, n)
		}
	}
	return HerePreset{Dir: h.Dir, Missing: missing, Names: names, Keys: keys}
}

// Settled is a.Here as the presets are now: what was missing and has a
// value is no more, and the presets gone are left out.
func (a All) Settled() Here {
	h := Here{}
	for _, p := range a.Presets {
		h[p.ID] = a.Here[p.ID].with(a.Here.envNames(p), p)
	}
	return h
}

// giveBack gives the presets that are new here, and were here before, what
// this Mac alone had of them: the values of their variables and their
// folder, which were never synced. kept are those kept, the last first, and
// was and renamed what With made a of.
func (a All) giveBack(kept []Kept, was All, renamed map[string]string) {
	for i := range a.Presets {
		p := &a.Presets[i]
		if presets.Find(was.Presets, p.ID) >= 0 || slices.Contains(slices.Collect(maps.Values(renamed)), p.ID) {
			continue
		}
		if k := slices.IndexFunc(kept, func(k Kept) bool { return k.Preset.ID == p.ID }); k >= 0 {
			p.Env = maps.Clone(kept[k].Preset.Env)
			a.Here[p.ID] = HerePreset{Dir: kept[k].Here.Dir}.with(a.Here[p.ID].Names, *p)
		}
	}
}

// KeyOf is the key of the shortcut of h, or, with row 1 to 3, of Gocast's
// own: the search panel's, the floating terminal's, the clipboard history's.
func KeyOf(row int, h settings.Hotkey) string {
	switch {
	case row > 0 && row <= len(ownKeys):
		return ownKeys[row-1]
	case h.App != "":
		return underApp + h.App
	case h.Preset != "":
		return underPreset + h.Preset
	case h.Action != "":
		return underAction + h.Action
	case h.Note != "":
		return underNote + h.Note
	case h.Own != "":
		return underOwn + h.Own
	case h.Awake != "":
		return underAwake + h.Awake
	}
	return ""
}

var ownKeys = []string{keyLauncher, keyTerminal, keyClipboard}

// ShortcutOf is what the shortcut of key opens, as KeyOf takes it; ok is
// false for a key that is no shortcut's.
func ShortcutOf(key string) (row int, h settings.Hotkey, ok bool) {
	if i := slices.Index(ownKeys, key); i >= 0 {
		return i + 1, h, true
	}
	kind := kindOf(key)
	id := strings.TrimPrefix(key, kind)
	switch kind {
	case underApp:
		h.App = id
	case underPreset:
		h.Preset = id
	case underAction:
		h.Action = id
	case underNote:
		h.Note = id
	case underOwn:
		h.Own = id
	case underAwake:
		h.Awake = id
	default:
		return 0, h, false
	}
	return 0, h, true
}

// under are the values below u, spelled as in was where they are the same;
// nil for none.
func (d Doc) under(u string, was map[string]string) map[string]string {
	var m map[string]string
	for key, v := range d {
		if id, ok := strings.CutPrefix(key, u); ok {
			if m == nil {
				m = map[string]string{}
			}
			if m[id] = text(v); shortcut.Same(was[id], m[id]) {
				m[id] = was[id]
			}
		}
	}
	return m
}

// on are the IDs below u that are true, in the order they have in was, the
// others after them; nil for none.
func (d Doc) on(u string, was []string) (ids []string) {
	for _, id := range was {
		if is(d[u+id]) {
			ids = append(ids, id)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(d)) {
		if id, ok := strings.CutPrefix(key, u); ok && is(d[key]) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// join is mine, which was never synced, as it goes together with theirs. The
// presets that are the same as one of theirs but for their IDs take its ID
// (renamed). sure are the keys that are set by it, whatever theirs has: what
// was removed there before this Mac had a say, the presets' order, and a
// preset that got more variables.
func join(mine Doc, theirs items) (d Doc, renamed map[string]string, sure []string) {
	d, renamed = maps.Clone(mine), map[string]string{}
	have := theirs.doc()
	taken := map[string]bool{}
	mineIDs := list(mine[keyOrder])
	for _, id := range mineIDs {
		if have.has(underOne + id) {
			taken[id] = true
		}
	}
	for _, id := range mineIDs {
		if have.has(underOne + id) {
			continue
		}
		var a onePreset
		_ = json.Unmarshal(mine[underOne+id], &a)
		for _, key := range slices.Sorted(maps.Keys(have)) {
			to, ok := strings.CutPrefix(key, underOne)
			var b onePreset
			if !ok || taken[to] || json.Unmarshal(have[key], &b) != nil {
				continue
			}
			if strings.TrimSpace(a.Name) == strings.TrimSpace(b.Name) && a.Dir == b.Dir && a.Command == b.Command {
				taken[to] = true
				renamed[id] = to
				break
			}
		}
	}
	move := func(from, to string) {
		if v, ok := d[from]; ok {
			delete(d, from)
			d[to] = v
		}
	}
	for from, to := range renamed {
		move(underOne+from, underOne+to)
		move(underPreset+from, underPreset+to)
		move(underHidden+hiddenPreset+from, underHidden+hiddenPreset+to)
		shown := underShown + settings.GroupPresets + "/" + hiddenPreset
		move(shown+from, shown+to)
		if text(d[keyDefault]) == from {
			d[keyDefault] = value(to)
		}
	}
	for _, key := range keysOf(d) {
		// The same preset has the variables of both.
		var a, b onePreset
		if kindOf(key) != underOne || json.Unmarshal(d[key], &a) != nil || json.Unmarshal(have[key], &b) != nil ||
			a.Name != b.Name || a.Dir != b.Dir || a.Command != b.Command {
			continue
		}
		names := sorted(slices.Concat(a.Env, b.Env))
		if more := !slices.Equal(names, sorted(b.Env)); more {
			a.Env = names
			d[key] = carry(key, have[key], value(a))
			sure = append(sure, key)
		}
	}
	order := list(have[keyOrder])
	for _, id := range mineIDs {
		if to := renamed[id]; to != "" {
			id = to
		}
		if !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	if len(order) > 0 {
		d[keyOrder] = value(order)
	}
	for key := range d {
		i, ok := theirs[key]
		if ok && i.Value == nil && many(key) || key == keyOrder && ok && string(i.Value) != string(d[key]) {
			sure = append(sure, key)
		}
	}
	return d, renamed, sure
}
