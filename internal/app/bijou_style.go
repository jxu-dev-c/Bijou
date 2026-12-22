package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// Apple TV-inspired macOS design tokens on a 4-point grid.
const (
	// Type scale (SF Pro / system-ui on macOS)
	bijouTypeHero           float32 = 38
	bijouTypeLargeTitle     float32 = 28
	bijouTypeShelfHeader    float32 = 20
	bijouTypeHeadline       float32 = 13
	bijouTypeBody           float32 = 13
	bijouTypeCaption        float32 = 11
	bijouTypeSidebarSection float32 = 11
	bijouTypeSidebarItem    float32 = 13

	// Layout spacing and radii
	bijouGutterWide    float32 = 32
	bijouGutterNarrow  float32 = 24
	bijouShelfSpacing  float32 = 32
	bijouCardGapWide   float32 = 16
	bijouCardGapPoster float32 = 14
	bijouCardRadius    float32 = 10
	bijouPopoverRadius float32 = 12
	bijouSheetRadius   float32 = 16

	// Sidebar dimensions and responsive breakpoint
	bijouSidebarWidth      float32 = 220
	bijouSidebarBreakpoint float32 = 1180
	bijouSidebarPageLeft   float32 = bijouSidebarWidth + 16 // 236
)

// Fade outside the text and controls, keeping a dark backing even over
// a white frame. All channels use the same colors in both window themes.
var (
	mediaTopFade = ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, 0.82), At: 0},
		{Color: ui.RGBA(0, 0, 0, 0.70), At: 0.56},
		{Color: ui.Transparent, At: 1},
	}}
	mediaBottomFade = ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.Transparent, At: 0},
		{Color: ui.RGBA(0, 0, 0, 0.66), At: 0.25},
		{Color: ui.RGBA(0, 0, 0, 0.80), At: 1},
	}}
	mediaTrack    = ui.Hex("#75757d")
	mediaBuffered = ui.Hex("#b8b8c0")
	mediaProgress = ui.Hex("#e2d9ff")
)

// The springs of the whole app, over twice as fast as the toolkit's ui.Snappy
// and ui.Smooth, which take half a second: snappy for what answers the pointer,
// smooth for the parts of a page as they make room for each other.
var (
	snappy = ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.15}}
	smooth = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond}}
)

// bijouPageGutter returns the horizontal page gutter for the current width.
func bijouPageGutter(w float32) float32 {
	if w >= 1200 {
		return bijouGutterWide
	}
	return bijouGutterNarrow
}

// bijouCardPose returns a subtle Apple TV lift pose for hovered/pressed media
// cards while honoring macOS Reduce Motion.
func bijouCardPose(c *ui.Context, hovered, pressed bool) ui.Pose {
	if c.Preferences().ReduceMotion {
		return ui.Pose{}
	}
	switch {
	case pressed:
		return ui.Pose{Scale: 0.985}
	case hovered:
		return ui.Pose{Scale: 1.03}
	default:
		return ui.Pose{}
	}
}

// bijouApplyGlass applies a subtle Liquid Glass material on small floating HUD
// surfaces while falling back to a tinted translucent surface when Reduce
// Transparency is enabled.
func bijouApplyGlass(c *ui.Context, el ui.Element, dark bool) {
	if c.Preferences().ReduceTransparency {
		bg := pal.glassFallback
		if dark {
			bg = ui.RGBA(24, 24, 28, 0.88)
		}
		el.Background(bg).Border(0.5, pal.glassBorder)
		return
	}
	tint := ui.RGBA(28, 28, 32, 0.34)
	if !dark && !pal.dark {
		tint = ui.RGBA(255, 255, 255, 0.42)
	}
	el.Material(glass.Glass{Tint: tint})
}

// Use a predictable surface behind the label, including over bright covers
// and on the light video library's Load More button.
func bijouCapsuleButton(c *ui.Context, key string, icon *ui.SVG, label string, primary bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Row().Height(40).PaddingX(20).Gap(8).Radius(999).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(true).Label(tl(label))
	hot := b.Hovered() || b.FocusVisible()
	if primary {
		bg := white
		if hot {
			bg = ui.RGBA(255, 255, 255, 0.90)
		}
		b.Background(bg).Shadow(0, 8, 24, -6, ui.RGBA(0, 0, 0, 0.45))
	} else {
		b.Background(onOff(hot, ui.Hex("#48484f"), ui.Hex("#29292f"))).
			Border(1, white.Alpha(onOff[float32](hot, 0.85, 0.56)))
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if b.Pressed() {
			pose.Scale = 0.97
		}
		b.AnimatePose(pose, snappy)
	}
	ink := white
	if primary {
		ink = ui.Hex("#111114")
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(iconMD, iconMD).TextColor(ink)
		}
		ui.Text(c, tl(label)).FontSize(14).FontWeight(600).TextColor(ink).SingleLine()
	})
	return b
}

// bijouGlassCircle renders a circular frosted glass icon button (used for shelf
// scroll chevrons and cinematic overlays).
func bijouGlassCircle(c *ui.Context, key string, icon *ui.SVG, diameter, iconSize float32, label string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(diameter, diameter).Radius(999).Center().FocusRing(false).Label(tl(label))
	if c.Preferences().ReduceTransparency {
		bg := ui.RGBA(32, 32, 36, 0.84)
		if b.Hovered() {
			bg = ui.RGBA(48, 48, 54, 0.92)
		}
		b.Background(bg).Border(0.5, ui.RGBA(255, 255, 255, 0.16))
	} else {
		tint := ui.RGBA(28, 28, 32, 0.42)
		if b.Hovered() {
			tint = ui.RGBA(44, 44, 50, 0.56)
		}
		b.Material(glass.Glass{Tint: tint, Interactive: true})
	}
	b.Shadow(0, 6, 18, -4, ui.RGBA(0, 0, 0, 0.35))
	b.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(white)
	})
	return b
}

// bijouProgressHairline renders a 3px Apple TV watch-progress bar pinned to the
// bottom of a media card.
func bijouProgressHairline(c *ui.Context, frac float32) {
	if frac <= 0 {
		return
	}
	if frac > 1 {
		frac = 1
	}
	ui.Row(c).Absolute().Left(8).Right(8).Bottom(7).Height(3).Radius(2).Clip().
		Background(mediaTrack).Children(func() {
		ui.Box(c).Grow(frac).Height(3).Radius(2).Background(white)
		if rem := 1 - frac; rem > 0 {
			ui.Box(c).Grow(rem).Height(3)
		}
	})
}

// bijouShelfHeader renders an Apple TV shelf title row with optional trailing
// chevron and action click handler.
func bijouShelfHeader(c *ui.Context, key, title, actionLabel string, onAction func()) {
	ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(6).Children(func() {
		if onAction != nil {
			btn := ui.ButtonBase(c.Key(key+"-btn")).Row().Gap(4).Padding(2, 6, 2, 0).Radius(8).
				AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(actionLabel != "", actionLabel, title)))
			btn.Children(func() {
				ui.Text(c, tl(title)).FontSize(bijouTypeShelfHeader).FontWeight(700).
					TextColor(onOff(btn.Hovered(), pal.accent, pal.strong)).SingleLine()
				ui.Icon(c, iconNext).Size(iconMD, iconMD).TextColor(onOff(btn.Hovered(), pal.accent, pal.muted))
			})
			if btn.Clicked() {
				onAction()
			}
			return
		}
		ui.Text(c, tl(title)).FontSize(bijouTypeShelfHeader).FontWeight(700).TextColor(pal.strong).SingleLine()
	})
}

// bijouHoverColor smoothly animates a subtle macOS hover background fill.
func bijouHoverColor(el ui.Element, target ui.Color) ui.Color {
	return el.AnimateColor("bg", target, ui.Animation{Duration: 120 * time.Millisecond})
}
