package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	dockLeft       = float32(16)
	dockCollapsedW = float32(58)
	dockExpandedW  = float32(124)
	dockRowH       = float32(42) // a dock entry, its name beside the icon
	dockStackedH   = float32(52) // a dock entry with its name under the icon (#151)
	// contentLeft is where a page's content starts, right of the dock at rest;
	// the dock, opened, goes over it.
	contentLeft = dockLeft + dockCollapsedW + 14
	// dockAwayLeft is where it starts while the dock is away (pageLeft), and
	// dockEdgeW the strip along the window's left edge that brings it back.
	dockAwayLeft = float32(16)
	dockEdgeW    = float32(10)
)

// dockAway reports whether 播放时隐藏侧栏 has the dock out of the way: a
// video plays, and the page takes the room the dock had (#331).
func (a *app) dockAway() bool { return a.dockAwayWhilePlaying && a.showsPlayer() }

// pageLeft is where a page's content starts: right of the expanded Apple TV
// sidebar, right of the compact rail at rest, or near the window edge while
// dockAway hides the rail during playback.
func (a *app) pageLeft() float32 {
	if a.sidebarExpanded() {
		return bijouSidebarPageLeft
	}
	return onOff(a.dockAway(), dockAwayLeft, contentLeft)
}

func (a *app) pinButton(c *ui.Context) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, pal.accent, pal.muted)
	b := ui.ButtonBase(c.Key("pin")).Size(32, 32).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))
	} else if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.ContextMenu(func(m *ui.Menu) { // 透明度 at a click, the keys' steps (#15)
		for _, v := range seeThroughSteps {
			if m.Item(seeThroughLabel(v)).Radio(a.seeThrough == v).Chosen() {
				a.pickSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 16) }).Tooltip(tl(label + " (" + pinKeyName + ")，右键调透明度"))
}

func (a *app) windowTopControls(c *ui.Context, compact bool) {
	if !compact {
		a.updatePill(c)
	}
	themeIcon := onOff(pal.dark, iconSun, iconMoon)
	themeLabel := onOff(pal.dark, "切换浅色主题", "切换深色主题")
	if iconButton(c.Key("theme"), themeIcon, iconMD, pal.muted, themeLabel).Clicked() {
		a.toggleOrbitTheme()
	}
	if a.pinButton(c).Clicked() {
		a.toggleAlwaysOnTop()
	}
	ui.Box(c.Key("settings-wrap")).Children(func() {
		if iconButton(c.Key("settings"), iconSettings, iconMD, pal.muted, "设置").Clicked() {
			a.pushPage(pageSettings)
		}
		if a.upd.found != nil && (a.upd.dismissed || compact) && !a.upd.busy {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) topRight(c *ui.Context) {
	horizSplit := a.splitHorizontal()
	right := float32(18)
	if !horizSplit {
		right += windowTitleBarRight(c)
	} else {
		right = 14
	}
	row := ui.Row(c.Key("top-right")).Absolute().Top(11).Right(right).Gap(6).AlignItems(ui.Center).ZIndex(30)
	w, _ := a.roomSize(c)
	if b := row.Bounds(); b.W > 0 {
		measured(c, &a.topRightX, b.X)
	} else {
		measured(c, &a.topRightX, w-right)
	}
	nameW := onOff(w < 1100, float32(56), 100) // the search field's, in a narrow window
	row.Children(func() {
		sbExpanded := a.sidebarExpanded()
		if !horizSplit {
			a.updatePill(c)
			if !sbExpanded {
				themeIcon := onOff(pal.dark, iconSun, iconMoon)
				themeLabel := onOff(pal.dark, "切换浅色主题", "切换深色主题")
				if iconButton(c.Key("theme"), themeIcon, iconMD, pal.muted, themeLabel).Clicked() {
					a.toggleOrbitTheme()
				}
				if a.pinButton(c).Clicked() {
					a.toggleAlwaysOnTop()
				}
			}
		}
		if !a.bijouHomeOpen {
			if a.mode == modeBili && a.bili != nil {
				b := a.bili
				if b.signedIn {
					btn := ui.ButtonBase(c.Key("bili-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
						AlignItems(ui.Center).FocusRing(false).Label(tl(biliFirstNonEmpty(b.account.Name, "B站账号")))
					btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
						Border(1, onOff(b.account.IsVIP(), pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
						a.biliAvatar(c, b, b.account.Avatar, b.account.Name, 22)
						ui.Text(c, tl(biliFirstNonEmpty(b.account.Name, "已登录"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					})
					if btn.Clicked() {
						a.pushPage(pageBiliAccount)
					}
				} else if b.svc != nil {
					btn := ui.ButtonBase(c.Key("bili-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
						AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
					btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
						ui.Icon(c, iconUser).Size(iconSM, iconSM).TextColor(pal.text)
						ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
					})
					if btn.Clicked() {
						a.biliOpenLogin()
					}
				}
			} else if a.mode == modeYouTube && a.yt != nil {
				y := a.yt
				if y.signedIn {
					btn := ui.ButtonBase(c.Key("yt-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
						AlignItems(ui.Center).FocusRing(false).Label(tl(ytFirstNonEmpty(y.account.Name, "YouTube 账号")))
					btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
						Border(1, pal.pillBorder).Children(func() {
						a.ytAvatar(c, y, y.account.Avatar, y.account.Name, 22)
						ui.Text(c, tl(ytFirstNonEmpty(y.account.Name, "已登录"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					})
					if btn.Clicked() {
						a.pushPage(pageYTAccount)
					}
				} else if y.svc != nil {
					btn := ui.ButtonBase(c.Key("yt-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
						AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
					btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
						ui.Icon(c, iconUser).Size(iconSM, iconSM).TextColor(pal.text)
						ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
					})
					if btn.Clicked() {
						a.ytOpenLogin()
					}
				}
			}
		}
		if !horizSplit && !sbExpanded {
			ui.Box(c.Key("settings-wrap")).Children(func() {
				if iconButton(c.Key("settings"), iconSettings, iconMD, pal.muted, "设置").Clicked() {
					a.pushPage(pageSettings)
				}
				if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
					ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
						HitTest(func(float32, float32, ui.Rect) bool { return false })
				}
			})
		}
	})
}

// dockLook is how a dock's entries show their names: beside the icons as the
// pointer opens the dock, or always under them (设置 › 侧栏显示文字, #151),
// the dock then as narrow as at rest.
type dockLook struct {
	stacked    bool
	sidebar    bool
	labelAlpha float32
}

// dockFrame starts a mode's left dock of rows entries and divs dividers,
// centred down a window winH high, and tells its entries how to look.
func (a *app) dockFrame(c *ui.Context, key string, winH float32, rows, divs int) (ui.Element, dockLook) {
	look := dockLook{stacked: a.dockLabels}
	estH := 16 + float32(rows)*(onOff(look.stacked, dockStackedH, dockRowH)+5) + float32(divs)*9
	dock := ui.Column(c.Key(key)).Absolute().Left(dockLeft).Top(max(66, (winH-estH)/2)).
		Padding(8, 7).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	if a.dockAway() {
		// Away, it waits past the window's left edge: the pointer at that edge
		// brings it out over the page, until it leaves the dock.
		edge := ui.Box(c.Key(key + "-edge")).Absolute().Left(0).Top(topBarHeight).Bottom(0).ZIndex(34)
		out := edge.Hovered() || dock.Hovered()
		edge.Width(onOff(out, dockLeft+dockExpandedW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dock.Translate(-(dockLeft+dockExpandedW+40)*(1-shown), 0)
	}
	if look.stacked {
		return dock.Width(dockCollapsedW), look
	}
	progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
	look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
	open := onOff(uiEnglish.Load(), dockExpandedW+36, dockExpandedW) // room for New releases, Watch history
	return dock.Width(dockCollapsedW + (open-dockCollapsedW)*progress), look
}

// dockRow draws one entry of a mode's left dock and reports whether it was
// clicked. A dot, when named, marks something new behind the entry.
func dockRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, activeText ui.Color, look dockLook, dot string) bool {
	if look.sidebar {
		return sidebarSubRow(c, key, icon, label, on, dot)
	}
	b := ui.ButtonBase(c.Key(key)).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	if look.stacked {
		b.Column().Height(dockStackedH).Gap(3).Justify(ui.Center)
	} else {
		b.Row().Height(dockRowH).PaddingX(11).Gap(10).Justify(ui.Start)
	}
	bg, color := ui.Transparent, pal.muted
	switch {
	case on:
		bg, color = pal.dockActiveBg, activeText
	case b.Hovered():
		bg, color = pal.dockHoverBg, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(iconDock, iconDock).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Absolute().Top(onOff(look.stacked, float32(6), 8)).Left(27).Size(8, 8).Radius(4).
				Background(pal.accent).Label(tl(dot))
		}
		switch {
		case look.stacked && uiEnglish.Load(): // two short lines under the icon, the dock no wider
			size := float32(9.5)
			for _, w := range strings.Fields(tl(label)) { // a long word smaller, not broken: Downloads
				size = min(size, onOff(len(w) > 10, float32(7.5), onOff(len(w) > 8, float32(8.5), size)))
			}
			ui.Text(c, tl(label)).FontSize(size).LineHeight(1.05).FontWeight(onOff(on, 600, 500)).TextColor(color).
				MaxLines(2).TextAlign(ui.Center).MaxWidth(dockCollapsedW - 12)
		case look.stacked:
			ui.Text(c, tl(label)).FontSize(11).FontWeight(onOff(on, 600, 500)).TextColor(color).SingleLine()
		case look.labelAlpha > 0.01:
			ui.Text(c, tl(label)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).
				TextColor(color).SingleLine().Opacity(look.labelAlpha).
				AnimatePose(ui.Pose{X: (1 - look.labelAlpha) * -6}, ui.Snappy)
		}
	})
	return b.Clicked()
}
