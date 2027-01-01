package app

import (
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tokens are design.md's colors (1.2), for the theme's appearance, shared
// by the search panel, the floating terminal and Settings. The components
// drawn with them are in kit.go.
type tokens struct {
	text, textSecondary, textOnGlass s.Color
	selection, hairline, keycap      s.Color
	surface, groupFill               s.Color
	// cardFill is the calculator's card, not chosen (design.md 2.3a), and
	// the small boxes of Settings, its search field and paths (4.3).
	cardFill s.Color
	// hover is a Settings tab under the pointer (design.md 4.2).
	hover s.Color
	// glassTint is laid over the system's glass by both glass windows,
	// at their own alpha (searchTint, terminalTint): the glass turns
	// mid-gray over a dark desktop in light mode (and over a light one in
	// dark mode), too close to textSecondaryOnGlass; the tint keeps it
	// light, or dark (design.md 1.2). Opaque here.
	glassTint s.Color
	// panelBorder outlines the glass windows, capsuleBorder the capsules
	// floating in them; panelShadow is the windows' shadow.
	panelBorder, capsuleBorder, panelShadow s.Color
	danger, warning                         s.Color
	// destructive is the system's red, for an action that can't be undone
	// in a menu (the search panel's Uninstall…, design.md 2.5c).
	destructive s.Color
	success     s.Color // the system's green
	// scrim dims the panel under a card that asks (the clipboard view's
	// clear confirmation): thicker in dark mode, where 0.12 doesn't show.
	scrim s.Color
	// keycapText is the label of a keycap: textOnGlass, but on the
	// floating terminal's Ghostty look (design.md 3.3b).
	keycapText s.Color
	// overlay, where set, fills the capsules, cards and popup menus
	// floating over a window, opaque, instead of the glass: the floating
	// terminal's Ghostty look (design.md 3.3b, overlaid). Unset elsewhere.
	overlay s.Color

	// Settings' own (settings-design.md 1), all its windows' are made of;
	// its view has them in place of those above too (setTokens).
	setGround  s.Color // the whole window
	setCard    s.Color // what lies flat on it: cards, tiles not chosen
	setRaise   s.Color // what is chosen, buttons, fields
	setCap     s.Color // keycaps
	setText2   s.Color // notes, icons not chosen
	setFill    s.Color // under the pointer; a segmented control's ground
	setFill2   s.Color // pressed; the squares of symbols
	setLine    s.Color // between rows
	setRing    s.Color // around what is raised, 0.5 outside it
	setKeyEdge s.Color // a keycap's thick lower edge
	setOff     s.Color // a switch that is off, a slider's rest
	setWarn    s.Color
	setDanger  s.Color
	// setTileRing is around what lies flat and can be chosen: with more
	// contrast alone.
	setTileRing s.Color
	// setRaiseHover and setRaisePress are setRaise under the pointer, and
	// pressed: setFill and setFill2 over it; setCardPress a tile pressed.
	setRaiseHover, setRaisePress, setCardPress s.Color
	// setIconRing is around the app's icon: on the dark ground alone.
	setIconRing s.Color
	// The shadows' blacks: sh1's, and sh2's near and far (raised, lifted).
	setShade1, setShade2, setShade3 s.Color
}

// The alpha of glassTint over each glass window (design.md 1.2): the
// terminal's is thicker, for long reading of dense text; the same color,
// so that both look one material.
const (
	searchTint   = 0.72
	terminalTint = 0.88
)

// tokensFor returns the tokens of the window's view: each a color of
// style.LightDark, of the light and the dark appearance, which follows the
// window's theme as it paints, without a binding. More contrast changes
// them: the view showing them is made again then (kitView).
func tokensFor() tokens {
	return kitOf(ui.Current().Preferences().HighContrast)
}

func tokensOf(dark, highContrast bool) tokens {
	var k tokens
	if dark {
		k = tokens{
			text: s.Hex("#F5F5F7"), textSecondary: s.Hex("#A1A1A6"), textOnGlass: s.Hex("#AEAEB2"),
			selection: s.RGBA(255, 255, 255, 0.10), hairline: s.RGBA(255, 255, 255, 0.10), keycap: s.RGBA(255, 255, 255, 0.10),
			surface: s.Hex("#1C1C1E"), groupFill: s.Hex("#2C2C2E"), cardFill: s.RGBA(255, 255, 255, 0.05),
			hover:       s.RGBA(255, 255, 255, 0.06),
			glassTint:   s.Hex("#1C1C1E"),
			panelBorder: s.RGBA(255, 255, 255, 0.18), capsuleBorder: s.RGBA(255, 255, 255, 0.12),
			panelShadow: s.RGBA(0, 0, 0, 0.55),
			danger:      s.Hex("#FF6961"), warning: s.Hex("#FFB340"), success: s.Hex("#30D158"),
			destructive: s.Hex("#FF453A"),
			scrim:       s.RGBA(0, 0, 0, 0.30),
			setGround:   s.Hex("#1D1D1F"), setCard: s.Hex("#28282A"), setRaise: s.Hex("#3C3C3F"), setCap: s.Hex("#4A4A4E"),
			setText2: s.Hex("#A8A8AD"), setFill: s.RGBA(255, 255, 255, 0.06), setFill2: s.RGBA(255, 255, 255, 0.11),
			setLine: s.RGBA(255, 255, 255, 0.08), setRing: s.RGBA(255, 255, 255, 0.18), setKeyEdge: s.RGBA(0, 0, 0, 0.50),
			setOff: s.Hex("#56565B"), setWarn: s.Hex("#FFB340"), setDanger: s.Hex("#FF8078"),
			setTileRing: s.Transparent, setIconRing: s.RGBA(255, 255, 255, 0.30),
			setShade1: s.RGBA(0, 0, 0, 0.25), setShade2: s.RGBA(0, 0, 0, 0.30), setShade3: s.RGBA(0, 0, 0, 0.26),
		}
	} else {
		k = tokens{
			text: s.Hex("#1D1D1F"), textSecondary: s.Hex("#6E6E73"), textOnGlass: s.Hex("#505054"),
			selection: s.RGBA(0, 0, 0, 0.08), hairline: s.RGBA(0, 0, 0, 0.10), keycap: s.RGBA(0, 0, 0, 0.06),
			surface: s.Hex("#FFFFFF"), groupFill: s.Hex("#F5F5F7"), cardFill: s.RGBA(0, 0, 0, 0.04),
			hover:       s.RGBA(0, 0, 0, 0.04),
			glassTint:   s.Hex("#F6F6F8"),
			panelBorder: s.RGBA(0, 0, 0, 0.18), capsuleBorder: s.RGBA(0, 0, 0, 0.08),
			panelShadow: s.RGBA(0, 0, 0, 0.30),
			danger:      s.Hex("#D70015"), warning: s.Hex("#A05A00"), success: s.Hex("#34C759"),
			destructive: s.Hex("#FF3B30"),
			scrim:       s.RGBA(0, 0, 0, 0.12),
			setGround:   s.Hex("#EDEDEF"), setCard: s.Hex("#F7F7F8"), setRaise: s.Hex("#FFFFFF"), setCap: s.Hex("#FFFFFF"),
			setText2: s.Hex("#626267"), setFill: s.RGBA(0, 0, 0, 0.05), setFill2: s.RGBA(0, 0, 0, 0.10),
			setLine: s.RGBA(0, 0, 0, 0.075), setRing: s.RGBA(0, 0, 0, 0.15), setKeyEdge: s.RGBA(0, 0, 0, 0.14),
			setOff: s.Hex("#C9C9CE"), setWarn: s.Hex("#945300"), setDanger: s.Hex("#D70015"),
			setTileRing: s.Transparent, setIconRing: s.Transparent,
			setShade1: s.RGBA(0, 0, 0, 0.07), setShade2: s.RGBA(0, 0, 0, 0.07), setShade3: s.RGBA(0, 0, 0, 0.08),
		}
	}
	k.setRaiseHover, k.setRaisePress = k.setFill.Over(k.setRaise), k.setFill2.Over(k.setRaise)
	k.setCardPress = k.setFill.Over(k.setCard)
	k.keycapText = k.textOnGlass
	if highContrast {
		k.selection = k.selection.Alpha(1.5)
		if dark {
			k.hairline = s.RGBA(255, 255, 255, 0.25)
			k.setRing, k.setLine = s.RGBA(255, 255, 255, 0.45), s.RGBA(255, 255, 255, 0.25)
		} else {
			k.hairline = s.RGBA(0, 0, 0, 0.25)
			k.setRing, k.setLine = s.RGBA(0, 0, 0, 0.45), s.RGBA(0, 0, 0, 0.25)
		}
		k.setTileRing = k.setRing
	}
	return k
}

// kits are the tokens of kitOf, made once for each contrast: LightDark
// tells apart a few hundred pairs in a program.
var kits [2]*tokens

// kitOf returns the tokens following the theme, with more contrast or not.
func kitOf(highContrast bool) tokens {
	i := b2i(highContrast)
	if kits[i] == nil {
		k := pairTokens(tokensOf(false, highContrast), tokensOf(true, highContrast))
		kits[i] = &k
	}
	return *kits[i]
}

// pairTokens returns the tokens showing as light's in a light theme and
// as dark's in a dark one (style.LightDark). A color neither has stays
// unset.
func pairTokens(light, dark tokens) tokens {
	pair := func(l, d s.Color) s.Color {
		if !l.IsSet() && !d.IsSet() {
			return s.Color{}
		}
		return s.LightDark(l, d)
	}
	return tokens{
		text: pair(light.text, dark.text), textSecondary: pair(light.textSecondary, dark.textSecondary),
		textOnGlass: pair(light.textOnGlass, dark.textOnGlass),
		selection:   pair(light.selection, dark.selection), hairline: pair(light.hairline, dark.hairline),
		keycap: pair(light.keycap, dark.keycap), surface: pair(light.surface, dark.surface),
		groupFill: pair(light.groupFill, dark.groupFill), cardFill: pair(light.cardFill, dark.cardFill),
		hover: pair(light.hover, dark.hover), glassTint: pair(light.glassTint, dark.glassTint),
		panelBorder: pair(light.panelBorder, dark.panelBorder), capsuleBorder: pair(light.capsuleBorder, dark.capsuleBorder),
		panelShadow: pair(light.panelShadow, dark.panelShadow),
		danger:      pair(light.danger, dark.danger), warning: pair(light.warning, dark.warning),
		destructive: pair(light.destructive, dark.destructive), success: pair(light.success, dark.success),
		scrim: pair(light.scrim, dark.scrim), keycapText: pair(light.keycapText, dark.keycapText),
		overlay: pair(light.overlay, dark.overlay),

		setGround:     pair(light.setGround, dark.setGround),
		setCard:       pair(light.setCard, dark.setCard),
		setRaise:      pair(light.setRaise, dark.setRaise),
		setCap:        pair(light.setCap, dark.setCap),
		setText2:      pair(light.setText2, dark.setText2),
		setFill:       pair(light.setFill, dark.setFill),
		setFill2:      pair(light.setFill2, dark.setFill2),
		setLine:       pair(light.setLine, dark.setLine),
		setRing:       pair(light.setRing, dark.setRing),
		setKeyEdge:    pair(light.setKeyEdge, dark.setKeyEdge),
		setOff:        pair(light.setOff, dark.setOff),
		setWarn:       pair(light.setWarn, dark.setWarn),
		setDanger:     pair(light.setDanger, dark.setDanger),
		setTileRing:   pair(light.setTileRing, dark.setTileRing),
		setRaiseHover: pair(light.setRaiseHover, dark.setRaiseHover),
		setRaisePress: pair(light.setRaisePress, dark.setRaisePress),
		setCardPress:  pair(light.setCardPress, dark.setCardPress),
		setIconRing:   pair(light.setIconRing, dark.setIconRing),
		setShade1:     pair(light.setShade1, dark.setShade1),
		setShade2:     pair(light.setShade2, dark.setShade2),
		setShade3:     pair(light.setShade3, dark.setShade3),
	}
}

// alpha is c.Alpha(a) for a of more than 1 too, which a pair of
// LightDark (whose alpha is a factor of its colors') takes on each side.
func alpha(c s.Color, a float32) s.Color {
	if l, d, ok := c.Pair(); ok {
		f := float32(c.A) / 255
		return s.LightDark(l.Alpha(a*f), d.Alpha(a*f))
	}
	return c.Alpha(a)
}

// kitView makes body with the window's tokens, again as the system's
// contrast changes (the tokens follow light and dark by themselves), and
// keeps the window's themes as theme makes them for each appearance, the
// system's accent and contrast followed.
func kitView(theme func(dark bool, p ui.Preferences) *ui.Theme, body func(k tokens)) {
	c := ui.Current()
	followThemes(theme)
	ui.DynamicOn(func() bool { return c.Preferences().HighContrast }, func(hc bool) {
		body(kitOf(hc))
	})
}

// followThemes gives the window theme's light and dark themes, made again
// as the system's preferences change.
func followThemes(theme func(dark bool, p ui.Preferences) *ui.Theme) {
	c := ui.Current()
	ui.Effect(func() {
		p := c.Preferences()
		c.SetThemes(theme(false, p), theme(true, p))
	})
}

// themed is the theme of a window in an appearance: MyGo's, with
// design.md's colors where MyGo's differ (TextMuted, Danger, Warning),
// following the system's accent and contrast.
func themed(dark bool, p ui.Preferences) *ui.Theme {
	return themedWith(dark, tokensOf(dark, p.HighContrast), p)
}

// themedWith is themed with the colors of k: the floating terminal's
// look's (termLook.setTheme).
func themedWith(dark bool, k tokens, p ui.Preferences) *ui.Theme {
	t := *ui.LightTheme()
	if dark {
		t = *ui.DarkTheme()
	}
	t.Text = k.text
	t.TextMuted = k.textSecondary
	t.Danger = k.danger
	t.Warning = k.warning
	return t.WithPreferences(p)
}

// listTheme is the theme of lists in the selection gray: rows chosen in
// the neutral selection color with their text unchanged, as Raycast's,
// and no hover; the search results. It follows the
// window's theme.
func listTheme(k tokens) func() *ui.Theme {
	return listThemeWith(k, func(t *ui.Theme) {})
}

// listThemeWith is listTheme, changed by edit.
func listThemeWith(k tokens, edit func(t *ui.Theme)) func() *ui.Theme {
	c := ui.Current()
	return func() *ui.Theme {
		t := *c.Theme()
		t.Accent = k.selection
		t.InactiveAccent = k.selection
		t.AccentText = k.text
		t.SurfaceHover = s.Transparent
		t.Radius = 8
		edit(&t)
		return &t
	}
}

// setTokens are the tokens of Settings' view: k, Settings' own colors in
// place of the other windows' (settings-design.md 1), for what is drawn in
// both to take them.
func setTokens(k tokens) tokens {
	k.textSecondary, k.danger, k.warning = k.setText2, k.setDanger, k.setWarn
	k.surface, k.groupFill, k.cardFill = k.setCard, k.setCard, k.setRaise
	k.hairline, k.keycap = k.setLine, k.setFill2
	k.hover, k.selection = k.setFill, k.setFill2
	return k
}

// setTheme is Settings' theme: MyGo's controls in Settings' colors, and
// its ring of the keyboard's focus (settings-design.md 3).
func setTheme(dark bool, p ui.Preferences) *ui.Theme {
	k := setTokens(tokensOf(dark, p.HighContrast))
	t := *themedWith(dark, k, p)
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = k.setGround, k.setRaise, k.setRaiseHover, k.setRaisePress
	t.Border = k.setRing
	t.FocusRingWidth, t.FocusRingOffset = 2.5, 2
	return &t
}

// searchListTheme is the search panel's list's: its rows draw their own
// selection (listRow), for the calculator's card to draw its own, 4 short
// of its row and rounder (design.md 2.3a).
func searchListTheme(k tokens) func() *ui.Theme {
	return listThemeWith(k, func(t *ui.Theme) { t.Accent, t.InactiveAccent = s.Transparent, s.Transparent })
}

// --- The terminal's colors (design.md 3.3a) ---

// The 16 colors of programs, light and dark: the system's hues, a step
// darker in light mode, where white and bright white are grays.
var (
	lightPalette = [16]string{
		"#1D1D1F", "#C4150F", "#1F7A35", "#8F5A00", "#0A4FD1", "#8A3FB5", "#0B6F8F", "#6E6E73",
		"#5E5E63", "#E0281E", "#248A3D", "#A86A00", "#2563EB", "#A24FD0", "#0B7FA3", "#8E8E93",
	}
	darkPalette = [16]string{
		"#48484A", "#FF6961", "#30D158", "#FFD60A", "#5AA9FF", "#D18CFF", "#64D2FF", "#D1D1D6",
		"#8E8E93", "#FF8A80", "#5BE07F", "#FFE45C", "#8CC4FF", "#E2B0FF", "#A0E6FF", "#FFFFFF",
	}
)

// terminalContrast is the least contrast of a program's text with the
// glass (Options.MinimumContrast): colors short of it darken or lighten
// as little as reaches it.
const terminalContrast = 4.5

// terminalTheme is the terminal's colors on the tinted glass, for the
// accent of that appearance: the text's color, the accent's cursor and
// selection. Its background is the tint, opaque, which the glass shows
// through (the terminal is Transparent); the text under a block cursor
// and the minimum contrast take it.
func terminalTheme(dark bool, accent s.Color) *terminal.Theme {
	k := tokensOf(dark, false)
	pal := lightPalette
	if dark {
		pal = darkPalette
	}
	th := &terminal.Theme{
		Foreground: k.text, Background: k.glassTint,
		Cursor: accent, CursorText: k.glassTint,
		Selection: accent.Alpha(0.28),
	}
	for i, h := range pal {
		th.Palette[i] = s.Hex(h)
	}
	return th
}

// terminalThemes are the light and dark themes of the terminal for the
// user's accent color.
func terminalThemes(p ui.Preferences) (light, dark *terminal.Theme) {
	return terminalTheme(false, ui.LightTheme().WithPreferences(p).Accent),
		terminalTheme(true, ui.DarkTheme().WithPreferences(p).Accent)
}
