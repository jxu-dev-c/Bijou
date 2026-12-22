package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// palette holds one appearance's semantic colors for the entire Bijou window:
// Apple TV-inspired surfaces, macOS vibrancy tint/fallbacks, glass overlays,
// cards, pills, and the unified Bijou Iris brand accent.
type palette struct {
	dark                bool
	flat                bool   // glass would show nothing of what is under it, which the system draws
	bgHex               string // native window fill while resizing
	bg, raised, popover ui.Color
	well                ui.Color // media poster/thumbnail placeholder fill
	text, muted, faint  ui.Color
	strong              ui.Color // high-emphasis ink
	hairline            ui.Color
	hover, press        ui.Color
	accent              ui.Color
	veil                []ui.GradientStop // Orbit home ambient backdrop

	// Apple TV macOS sidebar & glass surface tokens
	sidebarBg     ui.Color // opaque fallback when vibrancy is inactive
	sidebarTint   ui.Color // translucent wash over macOS VibrancySidebar
	sidebarBorder ui.Color
	sidebarActive ui.Color // neutral selection pill (white .12 dark / black .07 light)
	sidebarHover  ui.Color
	glassFallback ui.Color // fallback when Reduce Transparency is on
	glassBorder   ui.Color
	heroScrimEdge ui.Color
	heroScrimBase ui.Color

	searchTint, searchFocus, searchBorder, focusBorder, searchInset, searchShadow ui.Color
	dockTint, dockBorder, dockInset, dockShadow, dockActiveBg, dockHoverBg        ui.Color
	pillBg, pillHoverBg, pillBorder                                               ui.Color
	tabActiveBg, tabActiveBd, tabHoverBg                                          ui.Color
	cardBorder, cardHoverBd, cardShadow                                           ui.Color
	popoverBd, popoverHover                                                       ui.Color
	floatTint, floatShadow, floatEdge, floatFocus                                 ui.Color // what floats as glass
}

var (
	// Unified Bijou Iris brand accent (Apple TV-inspired jewel violet).
	bijouAccentDark  = ui.Hex("#8E7CFF")
	bijouAccentLight = ui.Hex("#5B4BDB")

	lightPal = palette{
		bgHex:         "#ffffff",
		bg:            ui.Hex("#ffffff"),
		raised:        ui.Hex("#f5f5f7"),
		popover:       ui.Hex("#ffffff"),
		well:          ui.Hex("#ebebf0"),
		text:          ui.RGBA(29, 29, 31, 0.95),
		muted:         ui.RGBA(40, 40, 46, 0.68),
		faint:         ui.RGBA(29, 29, 31, 0.44),
		strong:        ui.Hex("#1d1d1f"),
		hairline:      ui.RGBA(0, 0, 0, 0.08),
		hover:         ui.RGBA(0, 0, 0, 0.045),
		press:         ui.RGBA(0, 0, 0, 0.08),
		accent:        bijouAccentLight,
		sidebarBg:     ui.Hex("#f2f2f5"),
		sidebarTint:   ui.RGBA(242, 242, 245, 0.62),
		sidebarBorder: ui.RGBA(0, 0, 0, 0.08),
		sidebarActive: ui.RGBA(0, 0, 0, 0.07),
		sidebarHover:  ui.RGBA(0, 0, 0, 0.04),
		glassFallback: ui.RGBA(248, 248, 250, 0.92),
		glassBorder:   ui.RGBA(0, 0, 0, 0.10),
		heroScrimEdge: ui.RGBA(14, 14, 18, 0.72),
		heroScrimBase: ui.RGBA(255, 255, 255, 1.0),
		veil: []ui.GradientStop{
			{Color: ui.Hex("#ffffff"), At: 0},
			{Color: ui.Hex("#fafafe"), At: 0.36},
			{Color: ui.Hex("#f3f3f8"), At: 0.72},
			{Color: ui.Hex("#ececf4"), At: 1},
		},
		searchTint:   ui.RGBA(0, 0, 0, 0.045),
		searchFocus:  ui.Hex("#ffffff"),
		searchBorder: ui.RGBA(0, 0, 0, 0.08),
		focusBorder:  bijouAccentLight.Alpha(0.55),
		searchInset:  ui.RGBA(255, 255, 255, 0.9),
		searchShadow: ui.RGBA(15, 23, 42, 0.07),
		dockTint:     ui.RGBA(246, 246, 249, 0.92),
		dockBorder:   ui.RGBA(0, 0, 0, 0.08),
		dockInset:    ui.RGBA(255, 255, 255, 0.95),
		dockShadow:   ui.RGBA(15, 23, 42, 0.10),
		dockActiveBg: ui.RGBA(0, 0, 0, 0.075),
		dockHoverBg:  ui.RGBA(0, 0, 0, 0.045),
		pillBg:       ui.RGBA(0, 0, 0, 0.045),
		pillHoverBg:  ui.RGBA(0, 0, 0, 0.08),
		pillBorder:   ui.RGBA(0, 0, 0, 0.07),
		tabActiveBg:  ui.Hex("#ffffff"),
		tabActiveBd:  ui.RGBA(0, 0, 0, 0.09),
		tabHoverBg:   ui.RGBA(0, 0, 0, 0.04),
		cardBorder:   ui.RGBA(0, 0, 0, 0.06),
		cardHoverBd:  ui.RGBA(0, 0, 0, 0.16),
		cardShadow:   ui.RGBA(15, 23, 42, 0.18),
		popoverBd:    ui.RGBA(0, 0, 0, 0.10),
		popoverHover: ui.RGBA(0, 0, 0, 0.05),
		floatTint:    ui.RGBA(255, 255, 255, 0.78),
		floatShadow:  ui.RGBA(15, 23, 42, 0.20),
		floatEdge:    ui.RGBA(15, 23, 42, 0.10),
		floatFocus:   ui.RGBA(0, 0, 0, 0.24),
	}

	darkPal = palette{
		dark:          true,
		bgHex:         "#0e0e10",
		bg:            ui.Hex("#0e0e10"),
		raised:        ui.Hex("#1c1c1e"),
		popover:       ui.Hex("#2c2c2e"),
		well:          ui.Hex("#232326"),
		text:          ui.RGBA(255, 255, 255, 0.92),
		muted:         ui.RGBA(255, 255, 255, 0.58),
		faint:         ui.RGBA(255, 255, 255, 0.34),
		strong:        white,
		hairline:      ui.RGBA(255, 255, 255, 0.08),
		hover:         ui.RGBA(255, 255, 255, 0.065),
		press:         ui.RGBA(255, 255, 255, 0.12),
		accent:        bijouAccentDark,
		sidebarBg:     ui.Hex("#1c1c1e"),
		sidebarTint:   ui.RGBA(28, 28, 30, 0.55),
		sidebarBorder: ui.RGBA(255, 255, 255, 0.08),
		sidebarActive: ui.RGBA(255, 255, 255, 0.12),
		sidebarHover:  ui.RGBA(255, 255, 255, 0.065),
		glassFallback: ui.RGBA(32, 32, 36, 0.84),
		glassBorder:   ui.RGBA(255, 255, 255, 0.14),
		heroScrimEdge: ui.RGBA(14, 14, 16, 0.88),
		heroScrimBase: ui.Hex("#0e0e10"),
		veil: []ui.GradientStop{
			{Color: ui.Hex("#0e0e10"), At: 0},
			{Color: ui.Hex("#0e0e10"), At: 0.22},
			{Color: ui.RGBA(142, 124, 255, 0.09), At: 0.40},
			{Color: ui.RGBA(56, 50, 96, 0.05), At: 0.58},
			{Color: ui.Hex("#0e0e10"), At: 0.88},
			{Color: ui.Hex("#0e0e10"), At: 1},
		},
		searchTint:   ui.RGBA(255, 255, 255, 0.06),
		searchFocus:  ui.Hex("#1e1e22"),
		searchBorder: ui.RGBA(255, 255, 255, 0.10),
		focusBorder:  bijouAccentDark.Alpha(0.65),
		searchInset:  ui.RGBA(255, 255, 255, 0.06),
		searchShadow: ui.RGBA(0, 0, 0, 0.36),
		dockTint:     ui.RGBA(28, 28, 30, 0.90),
		dockBorder:   ui.RGBA(255, 255, 255, 0.09),
		dockInset:    ui.RGBA(255, 255, 255, 0.07),
		dockShadow:   ui.RGBA(0, 0, 0, 0.72),
		dockActiveBg: ui.RGBA(255, 255, 255, 0.12),
		dockHoverBg:  ui.RGBA(255, 255, 255, 0.07),
		pillBg:       ui.RGBA(255, 255, 255, 0.07),
		pillHoverBg:  ui.RGBA(255, 255, 255, 0.13),
		pillBorder:   ui.RGBA(255, 255, 255, 0.09),
		tabActiveBg:  ui.RGBA(255, 255, 255, 0.13),
		tabActiveBd:  ui.RGBA(255, 255, 255, 0.18),
		tabHoverBg:   ui.RGBA(255, 255, 255, 0.07),
		cardBorder:   ui.RGBA(255, 255, 255, 0.06),
		cardHoverBd:  ui.RGBA(255, 255, 255, 0.24),
		cardShadow:   ui.RGBA(0, 0, 0, 0.62),
		popoverBd:    ui.RGBA(255, 255, 255, 0.12),
		popoverHover: ui.RGBA(255, 255, 255, 0.08),
		floatTint:    ui.RGBA(46, 46, 50, 0.78),
		floatShadow:  ui.RGBA(0, 0, 0, 0.62),
		floatEdge:    ui.RGBA(0, 0, 0, 0.34),
		floatFocus:   ui.RGBA(255, 255, 255, 0.28),
	}
)

// Per-channel badge colors retained exclusively for source identity pills and
// platform-specific tags (such as Bilibili UP/VIP tags or YouTube LIVE badges).
var (
	biliAccent    = ui.Hex("#fb7299")
	youtubeAccent = ui.Hex("#ff0033")
)

// ink is the fill of a primary button in a panel, whose text is bg: color is
// for what asks for attention, not for what is always there.
func (p *palette) ink(hot bool) ui.Color { return onOff(hot, p.strong.Mix(p.bg, 0.18), p.strong) }

// bijouAccent returns the unified brand accent color for the current appearance.
func bijouAccent(dark bool) ui.Color {
	return onOff(dark, bijouAccentDark, bijouAccentLight)
}

// paletteFor returns the window palette for the given appearance without
// mutating lightPal or darkPal. Every channel shares one ground and one unified
// Bijou Iris brand accent so switching channels feels like one cohesive app.
func paletteFor(dark bool, _ appMode) palette {
	p := onOff(dark, darkPal, lightPal)
	p.accent = bijouAccent(dark)
	return p
}

// orbitIsDark reports whether the window is dark: as chosen, or as the system is.
func (a *app) orbitIsDark() bool {
	switch a.theme {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a.win == nil {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

// applyThemeSource has the native parts (menus, scroll bars) follow the choice.
func (a *app) applyThemeSource() {
	if a.win == nil {
		return
	}
	switch a.theme {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (a *app) toggleOrbitTheme() {
	a.theme = onOff(a.orbitIsDark(), "light", "dark")
	a.applyThemeSource()
}
