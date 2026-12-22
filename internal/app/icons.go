package app

import "github.com/egoist/mygo/ui"

// The app's icons are one set, and this file is all of it. The rules, which
// TestIconRules holds every file to:
//
//   - Glyphs are Lucide's (ISC; lucide.dev), or drawn the way Lucide draws:
//     a 24-point grid and a 1.75-point stroke with round caps and joins.
//     strokeIcon and fillIcon are only called here, so no other file brings
//     in a glyph of another set.
//   - A glyph is outlined. A filled glyph is either the "on" twin of an
//     outlined one (iconHeart and iconHeartFill), drawn from the same path so
//     the two have one footprint, or a transport mark (play, pause, skip).
//   - An icon is drawn at one of the sizes below, never at a size of its own:
//     every ui.Icon and icon button takes a token, not a number.
//   - Brand badges (modeLogo and the *Logo bitmaps) are the platforms' own
//     app icons, shown as they are, rounded corners and all; see logo.go.
//     brandBadge draws them, at one of the badge sizes, and nothing else
//     crops or rounds them again.
//   - The AI's mark is gem, in gem.go: drawn, as its facets light up, and at
//     the sizes below.

// Icon sizes, in points.
const (
	iconXS float32 = 12 // in captions and on covers, beside 10–12 pt text
	iconSM float32 = 14 // in fields, chips, menus and dense rows
	iconMD float32 = 16 // the default: toolbars, navigation, dialogs
	iconLG float32 = 18 // page back buttons and every player control

	iconDock float32 = 22 // the floating dock's rows
	iconRail float32 = 20 // the round buttons at a video's right

	iconDisplay   float32 = 36 // the mark of an empty page; the play mark in the paused disc
	iconDisplayLG float32 = 56 // the large marks over a picture: the split pane play button
)

// Brand badge sizes, in points. A badge is a full tile where a glyph keeps
// some room inside its box, so a badge in a list of glyphs is one step larger
// to look the same size: badgeSM beside iconMD.
const (
	badgeXS   float32 = 12 // beside a caption
	badgeSM   float32 = 18 // in a row of a list or the sidebar
	badgeMD   float32 = 24 // in a toolbar or a sign-in header
	badgeLG   float32 = 28 // in a menu of sources
	badgeXL   float32 = 40 // on a card or a page header
	badgeHero float32 = 64 // the Bijou mark on the home page
)

// brandBadge shows a source's badge, or Bijou's, at size.
func brandBadge(c *ui.Context, b *ui.Bitmap, size float32) ui.Element {
	return ui.Image(c, b).Size(size, size)
}

const (
	iconRoot   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"`
	iconStroke = iconRoot + ` fill="none">`
	iconFill   = iconRoot + ` fill="currentColor">`
)

// strokeIcon is an outlined glyph in the color of the text.
func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(iconStroke + paths + `</svg>`))
}

// fillIcon is a solid glyph in the color of the text. It keeps the stroke, so
// the filled twin of an outline covers exactly what the outline does.
func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(iconFill + paths + `</svg>`))
}

var (
	// Transport and player.
	iconPlay          = fillIcon(`<polygon points="6 3 20 12 6 21 6 3"/>`)
	iconPause         = fillIcon(`<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>`)
	iconNormalSpeed   = strokeIcon(`<path d="M3.5 7l4-3.5v17M13 10l7.5 7.5m0-7.5-7.5 7.5"/>`)
	iconBack          = strokeIcon(`<path d="m15 18-6-6 6-6"/>`)
	iconNext          = strokeIcon(`<path d="m9 18 6-6-6-6"/>`)
	iconChevronDown   = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	iconChevronUp     = strokeIcon(`<path d="m18 15-6-6-6 6"/>`)
	iconVolume        = strokeIcon(`<path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"/><path d="M16 9a5 5 0 0 1 0 6"/><path d="M19.364 18.364a9 9 0 0 0 0-12.728"/>`)
	iconMuted         = strokeIcon(`<path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"/><line x1="22" x2="16" y1="9" y2="15"/><line x1="16" x2="22" y1="9" y2="15"/>`)
	iconExpand        = strokeIcon(`<path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/>`)
	iconShrink        = strokeIcon(`<path d="M8 3v3a2 2 0 0 1-2 2H3"/><path d="M21 8h-3a2 2 0 0 1-2-2V3"/><path d="M3 16h3a2 2 0 0 1 2 2v3"/><path d="M16 21v-3a2 2 0 0 1 2-2h3"/>`)
	iconTheater       = strokeIcon(`<rect x="2" y="6" width="20" height="12" rx="2"/>`) // as YouTube's: the wide frame
	iconTheaterExit   = strokeIcon(`<rect x="5" y="7" width="14" height="10" rx="2"/>`) // back to the default frame
	iconPip           = strokeIcon(`<path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect width="10" height="7" x="12" y="13" rx="2"/>`)
	iconPipBack       = strokeIcon(`<path d="M21 9V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10c0 1.1.9 2 2 2h4"/><rect x="12" y="13" width="10" height="7" rx="2"/><path d="m11 11-5-5"/><path d="M6 10V6h4"/>`)
	iconFitVideo      = strokeIcon(`<path d="M3 4v16M21 4v16"/><path d="M7 12h4m-2-2 2 2-2 2"/><path d="M17 12h-4m2-2-2 2 2 2"/>`)
	iconRotateVideo   = strokeIcon(`<rect x="4" y="8" width="12" height="12" rx="2"/><path d="M10 4h5a5 5 0 0 1 5 5v3m-3-3 3 3 3-3"/>`)
	iconWatchCaptions = strokeIcon(`<rect width="18" height="14" x="3" y="5" rx="2" ry="2"/><path d="M7 15h4M15 15h2M7 11h2M13 11h4"/>`)
	iconWatchPanel    = strokeIcon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>`)
	iconWatchRelated  = strokeIcon(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path fill="currentColor" d="m10 9 5 3-5 3z"/>`)
	iconWatchComments = strokeIcon(`<path d="M7.9 20A9 9 0 1 0 4 16.100L2 22Z"/>`)
	iconWatchParts    = strokeIcon(`<path d="M9 6h12"/><path d="M9 12h12"/><path d="M9 18h12"/><path d="M4 6h.01"/><path d="M4 12h.01"/><path d="M4 18h.01"/>`)
	iconWatchChapters = strokeIcon(`<path d="M12 7v14"/><path d="M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z"/>`)
	iconSidebar       = strokeIcon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/>`)
	iconLayers        = strokeIcon(`<path d="m16.02 12 5.48 3.13a1 1 0 0 1 0 1.74L13 21.74a2 2 0 0 1-2 0l-8.5-4.87a1 1 0 0 1 0-1.74L7.98 12"/><path d="M13 13.74a2 2 0 0 1-2 0L2.5 8.87a1 1 0 0 1 0-1.74L11 2.26a2 2 0 0 1 2 0l8.5 4.87a1 1 0 0 1 0 1.74Z"/>`)

	// Actions.
	iconSearch     = strokeIcon(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`)
	iconClose      = strokeIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	iconCheck      = strokeIcon(`<path d="M20 6 9 17l-5-5"/>`)
	iconDownload   = strokeIcon(`<path d="M12 17V3"/><path d="m6 11 6 6 6-6"/><path d="M19 21H5"/>`)
	iconRefresh    = strokeIcon(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`)
	iconRestart    = strokeIcon(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>`)
	iconCopy       = strokeIcon(`<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	iconWatchShare = strokeIcon(`<path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8"/><polyline points="16 6 12 2 8 6"/><line x1="12" x2="12" y1="2" y2="15"/>`)
	iconSend       = strokeIcon(`<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>`)
	iconMore       = fillIcon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	iconStop       = fillIcon(`<rect width="12" height="12" x="6" y="6" rx="2"/>`)
	iconCompose    = strokeIcon(`<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>`)
	iconLogout     = strokeIcon(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/>`)
	iconZoomIn     = strokeIcon(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="11" x2="11" y1="8" y2="14"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	iconZoomOut    = strokeIcon(`<circle cx="11" cy="11" r="8"/><line x1="21" x2="16.65" y1="21" y2="16.65"/><line x1="8" x2="14" y1="11" y2="11"/>`)
	iconShuffle    = strokeIcon(`<path d="m18 14 4 4-4 4"/><path d="m18 2 4 4-4 4"/><path d="M2 18h1.973a4 4 0 0 0 3.3-1.7l5.454-8.6a4 4 0 0 1 3.3-1.7H22"/><path d="M2 6h1.972a4 4 0 0 1 3.6 2.2"/><path d="M22 18h-6.041a4 4 0 0 1-3.3-1.8l-.359-.45"/>`)

	// Toggles: outline when off, the filled twin when on.
	iconHeart        = strokeIcon(`<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>`)
	iconHeartFill    = fillIcon(`<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>`)
	iconThumb        = strokeIcon(`<path d="M7 10v12"/><path d="M15 5.88 14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22H4a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2h2.76a2 2 0 0 0 1.79-1.11L12 2a3.13 3.13 0 0 1 3 3.88Z"/>`)
	iconThumbFill    = fillIcon(`<path d="M2.5 12a2 2 0 0 1 2-2H5v11.5h-.5a2 2 0 0 1-2-2z"/><path d="M8.5 21.5V9.6L12 2a3.13 3.13 0 0 1 3 3.88L14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22z"/>`)
	iconBookmark     = strokeIcon(`<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>`)
	iconBookmarkFill = fillIcon(`<path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>`)
	iconPin          = strokeIcon(`<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>`)
	iconPinFilled    = fillIcon(`<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>`)

	// Places and things.
	iconHome          = strokeIcon(`<path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/><path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	iconPlayNow       = strokeIcon(`<circle cx="12" cy="12" r="10"/><path fill="currentColor" d="m10 8.5 5.5 3.5-5.5 3.5z"/>`)
	iconHistory       = strokeIcon(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/>`)
	iconCompass       = strokeIcon(`<path d="m16.24 7.76-1.804 5.411a2 2 0 0 1-1.265 1.265L7.76 16.24l1.804-5.411a2 2 0 0 1 1.265-1.265z"/><circle cx="12" cy="12" r="10"/>`)
	iconSpark         = strokeIcon(`<path d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"/><path d="M20 3v4"/><path d="M22 5h-4"/><path d="M4 17v2"/><path d="M5 18H3"/>`)
	iconTrend         = strokeIcon(`<polyline points="22 7 13.5 15.5 8.5 10.5 2 17"/><polyline points="16 7 22 7 22 13"/>`)
	iconLive          = strokeIcon(`<path d="M4.9 19.1C1 15.2 1 8.8 4.9 4.9"/><path d="M7.8 16.2c-2.3-2.3-2.3-6.1 0-8.5"/><circle cx="12" cy="12" r="2"/><path d="M16.2 7.8c2.3 2.3 2.3 6.1 0 8.5"/><path d="M19.1 4.9C23 8.8 23 15.1 19.1 19"/>`)
	iconBangumi       = strokeIcon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="m9 8 6 4-6 4Z"/>`)
	iconGlobe         = strokeIcon(`<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>`)
	iconSettings      = strokeIcon(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`)
	iconSun           = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	iconMoon          = strokeIcon(`<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>`)
	iconSettingsWatch = strokeIcon(`<polygon points="6 3 20 12 6 21 6 3"/>`)
	iconSettingsLook  = strokeIcon(`<rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" x2="16" y1="21" y2="21"/><line x1="12" x2="12" y1="17" y2="21"/>`)
	iconSettingsKeys  = strokeIcon(`<path d="M10 8h.01"/><path d="M12 12h.01"/><path d="M14 8h.01"/><path d="M16 12h.01"/><path d="M18 8h.01"/><path d="M6 8h.01"/><path d="M7 16h10"/><path d="M8 12h.01"/><rect width="20" height="16" x="2" y="4" rx="2"/>`)

	// People.
	iconUser   = strokeIcon(`<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>`)
	iconFollow = strokeIcon(`<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><polyline points="16 11 18 13 22 9"/>`)

	// Layouts.
	iconGrid        = strokeIcon(`<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>`)
	iconGridMedium  = strokeIcon(`<rect x="2" y="4" width="5" height="6.5" rx="1"/><rect x="9.5" y="4" width="5" height="6.5" rx="1"/><rect x="17" y="4" width="5" height="6.5" rx="1"/><rect x="2" y="13.5" width="5" height="6.5" rx="1"/><rect x="9.5" y="13.5" width="5" height="6.5" rx="1"/><rect x="17" y="13.5" width="5" height="6.5" rx="1"/>`)
	iconGridCompact = strokeIcon(`<rect x="2.5" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="17" y="2.5" width="4.5" height="4.5" rx="1"/><rect x="2.5" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="17" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="2.5" y="17" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="17" width="4.5" height="4.5" rx="1"/><rect x="17" y="17" width="4.5" height="4.5" rx="1"/>`)
)
