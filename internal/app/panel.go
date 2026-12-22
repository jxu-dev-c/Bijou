package app

import (
	"cmp"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// The panel beside a video, 直播's and the AI chat's box are made of these
// parts. A panel has no card of its own: what it lists lies on the window, and
// its controls float over that as glass, a bar at the top (panelTabs) and one
// island at the bottom (island), which the list runs under and fades into.

const (
	panelBarH   float32 = 40
	panelPad    float32 = 8 // from the panel's edge to what floats
	panelRadius float32 = 24
	panelMaxW   float32 = 760 // of what is in the middle of a panel as wide as the window, under the video
	islandPad   float32 = 6
	roundSize   float32 = 32 // the buttons in an island

	panelPartsHead float32 = 36 // the line over 正片选集
)

// floatGlass has el float: glass and a soft shadow, without a line around it.
// The glass is frosted more than bijouApplyGlass's, as text scrolls under it.
func floatGlass(c *ui.Context, el ui.Element) ui.Element {
	return floating(c, el, false)
}

// floating is floatGlass, or solid where a native picture may be underneath,
// of which glass shows nothing.
func floating(c *ui.Context, el ui.Element, solid bool) ui.Element {
	solid = solid || c.Preferences().ReduceTransparency
	switch {
	case solid:
		el.Background(pal.popover)
	case pal.flat:
		watchFlat(el)
	default:
		el.Material(glass.Glass{Tint: pal.floatTint})
	}
	switch {
	case c.Preferences().HighContrast:
		el.Border(1, pal.muted)
	case !solid && !pal.dark: // the glass's rim is dark at its sides, as a line
		el.InsetShadow(0, 0, 0, 1.5, white.Alpha(0.9))
	}
	return el.Shadow(0, 12, 32, -10, pal.floatShadow).Shadow(0, 1, 4, 0, pal.floatEdge)
}

// panelInsets is how much of a list's top and bottom the floating parts take,
// and what a wide panel leaves at its sides. head is the end of top that a line
// without glass has, which nothing shows under, and right what the rail of tabs
// takes of its right.
type panelInsets struct{ top, bottom, side, head, right float32 }

// list has l, a list or a scroll, run under what floats over it: its content
// starts and ends clear of that, and fades as it goes under.
func (in panelInsets) list(l ui.Element, x float32) ui.Element {
	l.Grow(1).MinHeight(0).Padding(in.top, in.side+in.right+x, in.bottom, in.side+x).ScrollbarInsets(in.top, 0, in.bottom, 0)
	h := l.Bounds().H
	if h <= in.top+in.bottom {
		return l
	}
	at := func(y, alpha float32) ui.GradientStop {
		return ui.GradientStop{Color: ui.RGBA(0, 0, 0, alpha), At: y / h}
	}
	under := at(in.top*0.5, 0.12)
	if in.head > 0 {
		under = at(in.top-6, 0)
	}
	return l.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		at(0, 0), under, at(in.top, 1),
		at(h-in.bottom, 1), at(h-in.bottom*0.5, 0.12), at(h, 0),
	}})
}

type floatPanel struct {
	key        string
	width      float32
	over       bool // it is over the video, not beside it
	head       func()
	closeLabel string
	close      func()
	body       func(in panelInsets)
	foot       func() // nil for none
}

func (a *app) floatPanel(c *ui.Context, v floatPanel) {
	p := a.panelWidth(ui.Column(c.Key(v.key)), v.width).MinHeight(0).AlignItems(ui.Stretch)
	if v.over { // glass shows nothing of a native picture
		p.Radius(panelRadius).Clip().Background(pal.bg).Shadow(0, 18, 44, -10, pal.floatShadow)
	}
	footH := ui.Local(p, "foot", func() float32 { return 60 })
	side := max(0, (p.Bounds().W-panelMaxW)/2)
	p.Children(func() {
		in := panelInsets{top: 2*panelPad + panelBarH, bottom: panelPad, side: side}
		if v.foot != nil {
			in.bottom = *footH + panelPad
		}
		v.body(in)
		ui.Row(c.Key("panel-head")).Absolute().Top(0).Left(0).Right(0).Padding(panelPad).Gap(8).AlignItems(ui.Center).PassThrough().Children(func() {
			if side > panelBarH {
				ui.Box(c.Key("side")).Width(side - panelPad)
			}
			v.head()
			ui.Spacer(c)
			if roundGlass(c.Key("panel-close"), iconClose, v.closeLabel).Clicked() {
				v.close()
			}
		})
		if v.foot != nil {
			foot := ui.Column(c.Key("panel-foot")).Absolute().Left(0).Right(0).Bottom(0).Padding(panelPad).AlignItems(ui.Center).PassThrough()
			foot.Children(v.foot)
			if h := foot.Bounds().H; h > 0 {
				measured(c, footH, h)
			}
		}
	})
}

// roundGlass is a round button of glass.
func roundGlass(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	b := iconButton(c, icon, iconMD, pal.muted, label).Size(panelBarH, panelBarH).Shrink(0).FocusRing(true).Tooltip(tl(label))
	if b.Hovered() {
		b.TextColor(pal.strong)
	}
	return floatGlass(c, b)
}

// panelTabs is the panel's tabs in a bar of glass, the chosen one's thumb
// sliding from one to the next. They are buttons, not a tab list's, as the
// arrows go on seeking the video after a click on one.
func panelTabs(c *ui.Context, tabs []watchTab, selected *int) {
	const pad = 4
	bar := ui.Row(c.Key("watch-tabs")).Role(ui.RoleTabList).Height(panelBarH).Padding(pad).Radius(panelBarH / 2).
		AlignItems(ui.Center).Shrink(1).MinWidth(0)
	floatGlass(c, bar)
	tight := uiEnglish.Load() && len(tabs) > 3 // its words are longer
	thumb := ui.Local(bar, "thumb", func() ui.Rect { return ui.Rect{} })
	bar.Children(func() {
		if thumb.W > 0 {
			t := ui.Box(c.Key("thumb")).Absolute().Top(pad).Height(panelBarH - 2*pad).Radius(panelBarH/2 - pad).PassThrough().ZIndex(-1).Background(pal.press)
			t.Left(t.AnimateTo("x", thumb.X, ui.Snappy)).Width(t.AnimateTo("w", thumb.W, ui.Snappy))
		}
		for _, tab := range tabs {
			on := *selected == tab.id
			b := ui.ButtonBase(c.Key(tab.id)).Role(ui.RoleTab).AccessSelected(on).Label(tl(tab.name())).FocusRing(true).
				Height(panelBarH - 2*pad).PaddingX(onOff[float32](tight, 7, 10)).Gap(5).Radius(panelBarH/2 - pad).AlignItems(ui.Center).Shrink(1).MinWidth(0)
			ink := b.AnimateColor("ink", onOff(on || b.Hovered(), pal.strong, pal.muted), ui.Animation{Duration: 160 * time.Millisecond})
			b.Children(func() {
				if tab.gem {
					gem(c, onOff(tight, iconXS, iconSM), on || b.Hovered(), tab.busy && !on) // its tab has its own at work
				}
				ui.Text(c, tl(tab.label)).FontSize(13).FontWeight(600).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
				if on && tab.count != "" && !tight {
					ui.Text(c, tl(tab.count)).FontSize(11.5).FontWeight(500).TextColor(pal.muted).SingleLine()
				}
			})
			if on {
				if r, out := b.Bounds(), bar.Bounds(); r.W > 0 {
					measured(c, &thumb.X, r.X-out.X)
					measured(c, &thumb.W, r.W)
				}
			}
			if b.Clicked() {
				*selected = tab.id
			}
		}
	})
}

// island is what floats at the bottom of a panel: a field, or what has taken
// its place, as a question of the agent's.
func island(c *ui.Context, key string, solid, focused bool, content func()) {
	box := ui.Column(c.Key(key)).FillWidth().MaxWidth(panelMaxW).Radius(panelRadius).Padding(islandPad).AlignItems(ui.Stretch)
	floating(c, box, solid)
	if focused {
		box.Shadow(0, 0, 0, 1, pal.floatFocus).Shadow(0, 0, 0, 4, pal.hover)
	}
	box.Children(content)
}

// composer is a field to write in and its send button: a comment's, 直播's or
// the AI chat's.
type composer struct {
	key, hint, label, send string
	draft                  *string
	field                  *ui.Handle
	focus                  *bool // set, the field takes the focus
	sending, solid         bool
	over                   func() // above the field
	lead                   func() // before it, on one line
	tools                  func() // in a row under it, before the button
	inline                 func() // or beside it
	idea                   string // shown in the empty field, which sends it
	submit                 func()
	stop                   func() // while there is an answer to stop, in the button's place
}

func (v composer) draw(c *ui.Context) {
	island(c, v.key, v.solid, c.Focused(*v.field), func() {
		if v.over != nil {
			v.over()
		}
		ready := func() bool { return strings.TrimSpace(*v.draft) != "" || *v.draft == "" && v.idea != "" }
		can := !v.sending && v.stop == nil && ready()
		field := func() {
			in := ui.TextAreaBase(c.Key("field"), v.draft).Bind(v.field).Lines(1, 6).Grow(1).Shrink(1).MinWidth(0).Padding(5, 4, 7, 10).
				FontSize(14).TextColor(pal.text).Placeholder(tl(cmp.Or(v.idea, v.hint))).Label(tl(v.label)).Disabled(v.sending).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter || k.Mods != 0 {
						return false
					}
					*v.draft = k.Text()
					if v.stop == nil && ready() {
						v.submit()
						k.SetText(*v.draft)
					}
					return true
				})
			if *v.focus {
				*v.focus = false
				in.Focus()
			}
		}
		button := func() {
			if v.stop != nil {
				if roundButton(c.Key("stop"), iconStop, "停止", true, true).Clicked() {
					v.stop()
				}
			} else if roundButton(c.Key("send"), iconSend, v.send, can && *v.draft != "", can).Clicked() {
				v.submit()
			}
		}
		if v.tools == nil {
			ui.Row(c.Key("line")).Gap(4).AlignItems(ui.End).Children(func() {
				if v.lead != nil {
					ui.Row(c.Key("lead")).AlignSelf(ui.Start).Height(roundSize).Padding(0, 0, 0, 10).AlignItems(ui.Center).Children(v.lead)
				}
				field()
				if v.inline != nil {
					ui.Row(c.Key("inline")).Height(roundSize).Gap(4).AlignItems(ui.Center).Children(v.inline)
				}
				button()
			})
			return
		}
		ui.Row(c.Key("line")).Children(field)
		ui.Row(c.Key("tools")).Gap(2).AlignItems(ui.Center).Children(func() {
			v.tools()
			ui.Spacer(c)
			button()
		})
	})
}

// roundButton is an island's own button, filled once there is something to do,
// and quiet while it can but offer to.
func roundButton(c *ui.Context, icon *ui.SVG, label string, on, can bool) ui.Element {
	b := ui.ButtonBase(c).Size(roundSize, roundSize).Radius(roundSize / 2).Center().Shrink(0).Label(tl(label)).Tooltip(tl(label)).FocusRing(true).Disabled(!can)
	b.Background(b.AnimateColor("bg", onOff(on, pal.ink(b.Hovered()), onOff(can && b.Hovered(), pal.pillHoverBg, pal.pillBg)), ui.Animation{Duration: 140 * time.Millisecond}))
	return b.Children(func() {
		pressedIcon(c, b, icon, iconMD).TextColor(onOff(on, pal.bg, onOff(can, pal.text, pal.faint)))
	})
}

// panelPill is a small button of a panel: a suggestion, a switch of view.
// Afloat, it is glass, and else a tint of what it lies on.
func panelPill(c *ui.Context, label string, afloat bool) ui.Element {
	b := ui.ButtonBase(c).Row().Height(onOff[float32](afloat, 34, 28)).PaddingX(onOff[float32](afloat, 14, 10)).Radius(999).
		AlignItems(ui.Center).FocusRing(true).Label(tl(label)).Shrink(1).MinWidth(0)
	hot := b.Hovered() || b.Pressed()
	if afloat {
		floatGlass(c, b)
	} else {
		b.Background(bijouHoverColor(b, onOff(hot, pal.pillHoverBg, pal.pillBg)))
	}
	ink := onOff(hot, pal.strong, pal.text)
	return b.Children(func() {
		ui.Text(c, tl(label)).FontSize(onOff[float32](afloat, 13, 12)).FontWeight(500).TextColor(ink).SingleLine().Shrink(1).MinWidth(0)
	})
}

// panelNote stands where there is nothing to list, or not yet.
func panelNote(c *ui.Context, title, hint string, busy bool) {
	ui.Column(c.Key("panel-note")).Padding(18, 24).Gap(6).AlignItems(ui.Center).Children(func() {
		if busy {
			ui.Spinner(c).Size(iconMD, iconMD)
		}
		ui.Text(c, tl(title)).FontSize(12.5).TextColor(pal.muted).TextAlign(ui.Center)
		if hint != "" {
			ui.Text(c, tl(hint)).FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)
		}
	})
}

// panelBlank is panelNote in the middle of an empty panel.
func panelBlank(c *ui.Context, in panelInsets, title, hint string, busy bool) {
	ui.Column(c.Key("panel-blank")).Grow(1).MinHeight(0).Padding(in.top, in.right, in.bottom, 0).Center().Children(func() {
		panelNote(c, title, hint, busy)
	})
}

// quietButton is words, or an icon and a count, that act as a button: 回复,
// a comment's likes, 展开.
func quietButton(c *ui.Context, icon *ui.SVG, label, text string, ink ui.Color) ui.Element {
	b := ui.ButtonBase(c).Row().Height(26).PaddingX(8).Gap(4).Radius(13).AlignItems(ui.Center).FocusRing(true).Label(tl(label))
	b.Background(bijouHoverColor(b, onOff(b.Hovered(), pal.hover, ui.Transparent)))
	if b.Hovered() {
		ink = hoverLinkInk(ink, true)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(iconSM, iconSM).TextColor(ink)
		}
		if text != "" {
			ui.Text(c, tl(text)).FontSize(cmSmall).FontWeight(500).TextColor(ink).SingleLine()
		}
	})
}
