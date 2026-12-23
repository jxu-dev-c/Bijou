package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// A site's tabs take the place of the library tabs, in the same position.
// Back belongs to a pushed page, while Home always leads to the library.
func (a *app) channelNested() bool {
	if a.mode == modeBili {
		return a.bili.top() != nil
	}
	return a.yt.top() != nil
}

func (a *app) channelNav(c *ui.Context, h float32) {
	if a.sidebarCollapsed {
		if railButton(c.Key("channel-show"), watchTab{icon: iconSidebar, label: "显示侧栏"}, false, railStart).
			Role(ui.RoleButton).Absolute().Left(watchRailGap).Top((h - watchRailW) / 2).ZIndex(35).Clicked() {
			a.toggleSidebar()
		}
		return
	}
	side := onOff(a.dockLabels, railStacked, railStart)
	if a.mode == modeBili {
		b := a.bili
		icons := [...]*ui.SVG{
			biliRootHome: iconCompass, biliRootDynamic: iconFollow, biliRootPopular: iconSpark,
			biliRootRank: iconTrend, biliRootPGC: iconBangumi, biliRootLive: iconLive, biliRootMine: iconUser,
		}
		homeRail(c.Key("bili"), h, len(icons), func() {
			for i, icon := range icons {
				root := biliRootKind(i)
				if railButton(c.Key(i), watchTab{icon: icon, label: root.title()}, b.top() == nil && b.root == root, side).Clicked() {
					a.home.search = homeNone
					a.videos.active = false
					a.biliSelectRoot(root)
				}
			}
		})
		return
	}
	y := a.yt
	icons := [...]*ui.SVG{ytRootHome: iconCompass, ytRootExplore: iconSpark, ytRootSubs: iconFollow, ytRootLive: iconLive, ytRootMine: iconUser}
	homeRail(c.Key("yt"), h, len(icons), func() {
		for i, icon := range icons {
			root := ytRootKind(i)
			active := y.top() == nil && y.root == root
			if railButton(c.Key(i), watchTab{icon: icon, label: root.title()}, active, side).Clicked() {
				a.home.search = homeNone
				a.videos.active = false
				if active {
					a.ytRefreshRoot(y)
				} else {
					a.ytSelectRoot(root)
				}
			}
		}
	})
}

// The source and filters can shrink when search unfolds or a window update
// appears. Neither the window buttons nor the grid take part in that layout.
func (a *app) channelTools(c *ui.Context, room float32) {
	compact := room < 900 || a.showUpdatePill() || a.homeSearching(homeChannel) && room < 1050
	if a.splitSources {
		shown := a.modes.shown()
		floatGlass(c, ui.Row(c.Key("sources")).Height(panelBarH).Padding(3).Gap(2).Radius(panelBarH/2).AlignItems(ui.Center).Shrink(0)).Children(func() {
			for _, m := range shown {
				b := ui.ButtonBase(c.Key(m)).Size(34, 30).Radius(15).Center().FocusRing(true).AccessSelected(m == a.mode).
					Label(tl("切换到 " + modeTitle(m))).Tooltip(tl(sourceLabel(m) + " (" + modeKeyName(m) + ")"))
				if m == a.mode || b.Hovered() {
					b.Background(pal.press)
				}
				b.Children(func() { brandBadge(c, modeLogo(m), badgeSM) })
				if len(shown) > 1 {
					a.channelContext(b, m)
				}
				if b.Clicked() {
					a.openChannel(m)
					return
				}
			}
		})
	} else {
		b := ui.ButtonBase(c.Key("source")).Row().Height(panelBarH).PaddingX(10).Gap(6).Radius(panelBarH / 2).AlignItems(ui.Center).
			FocusRing(true).Label(tl("切换模式")).Tooltip(tl(sourceLabel(a.mode))).Shrink(0)
		floatGlass(c, b).Children(func() {
			brandBadge(c, a.brandLogo(), badgeSM)
			if !compact && !a.channelNested() {
				ui.Text(c, tl(a.navigationTitle())).FontSize(13).FontWeight(600).TextColor(pal.strong).SingleLine()
			}
			ui.Icon(c, iconChevronDown).Size(iconXS, iconXS).TextColor(pal.text)
		})
		if b.Clicked() {
			a.brandMenuOpen = !a.brandMenuOpen
		}
	}
	if a.mode == modeBili {
		a.biliFilters(c, a.bili, compact)
	} else {
		a.ytFilters(c, a.yt, compact)
	}
}

func channelQueryButton(c *ui.Context, query string, width float32) ui.Element {
	b := ui.ButtonBase(c.Key("query")).Height(watchRailW).PaddingX(14).Gap(8).Radius(watchRailW / 2).AlignItems(ui.Center).
		MinWidth(watchRailW).MaxWidth(width).Shrink(1).FocusRing(true).Label(tl("搜索")).Value(rawStr(query)).Tooltip(rawStr(query))
	return floatGlass(c, b).Children(func() {
		ui.Icon(c, iconSearch).Size(iconMD, iconMD).TextColor(pal.strong).Shrink(0)
		rawText(c, query).FontSize(13).FontWeight(600).TextColor(pal.strong).SingleLine().MinWidth(0).Shrink(1)
	})
}

// A few choices fit in the same sliding glass switch as the player's tabs.
// Longer lists and narrow windows use a single button with the selection.
func channelTabs(c *ui.Context, label string, current int, names []string, compact bool) int {
	if compact {
		return channelPicker(c, label, current, len(names), func(i int) string { return names[i] }, nil)
	}
	tabs := make([]watchTab, len(names))
	for i, name := range names {
		tabs[i] = watchTab{id: i, label: name}
	}
	panelTabs(c.Key(label), tabs, &current)
	return current
}

func channelPicker(c *ui.Context, label string, current, n int, name func(int) string, leading func(int)) int {
	if n == 0 {
		return current
	}
	sel := ui.SelectBase(c.Key(label), &current)
	shown := tl(name(current))
	b := sel.Trigger.Row().Height(panelBarH).PaddingX(12).Gap(7).Radius(panelBarH / 2).AlignItems(ui.Center).
		FocusRing(true).Label(tl(label)).Value(shown).Tooltip(rawStr(shown)).MinWidth(onOff[float32](uiEnglish.Load(), 88, 68)).MaxWidth(180).Shrink(1)
	floatGlass(c, b).Children(func() {
		if leading != nil {
			leading(current)
		}
		rawText(c, shown).FontSize(13).FontWeight(600).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
		ui.Icon(c, iconChevronDown).Size(iconXS, iconXS).TextColor(pal.text).Shrink(0)
	})
	sel.Popup(func(panel ui.Element) {
		floatGlass(c, panel.Width(228).Padding(6).Radius(20).Margin(6, 0, 0, 0))
		ui.Scroll(c).MaxHeight(360).Children(func() {
			for i := range n {
				title := tl(name(i))
				row := sel.Item(i).Label(rawStr(title)).Height(36).PaddingX(10).Gap(8).AlignItems(ui.Center).Radius(14)
				if row.Highlighted() {
					row.Background(pal.press)
				}
				row.Children(func() {
					if leading != nil {
						leading(i)
					}
					rawText(c, title).Grow(1).Shrink(1).MinWidth(0).FontSize(13).FontWeight(onOff(i == current, 600, 500)).TextColor(pal.strong).SingleLine()
					if i == current {
						ui.Icon(c, iconCheck).Size(iconSM, iconSM).TextColor(pal.strong)
					}
				})
			}
		})
	})
	return current
}

func channelRefresh(c *ui.Context, label string, refresh func()) {
	if railButton(c.Key("refresh"), watchTab{icon: iconRefresh, label: label}, false, railEnd).Role(ui.RoleButton).
		Absolute().Right(watchRailGap).Bottom(homeBottom).ZIndex(35).Clicked() {
		refresh()
	}
}

func channelLogin(c *ui.Context, logo *ui.Bitmap, title, hint, label string, login func()) {
	ui.Column(c.Key("channel-login")).Grow(1).Center().Padding(0, 90).Gap(12).Children(func() {
		brandBadge(c, logo, badgeXL)
		ui.Text(c, tl(title)).FontSize(17).FontWeight(600).TextColor(pal.strong).TextAlign(ui.Center)
		ui.Text(c, tl(hint)).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center).MaxWidth(440)
		if panelPill(c.Key("login"), label, true).Margin(6, 0, 0, 0).Clicked() {
			login()
		}
	})
}

// Keep failed requests actionable, including when the same message is
// shown over a native video during playback.
func (a *app) channelError(c *ui.Context, key, msg string, retry func()) {
	if msg == "" {
		return
	}
	row := ui.Row(c.Key("error:"+key)).MaxWidth(panelMaxW).Padding(12, 16).Gap(10).Radius(panelRadius).AlignItems(ui.Center)
	floating(c, row, a.showsPlayer()).Children(func() {
		ui.Text(c, tl(msg)).FontSize(13).TextColor(pal.text).MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
		if a.mode == modeYouTube && panelPill(c.Key("proxy"), "代理设置", false).Shrink(0).Clicked() {
			a.openSettings(settingsGeneral)
		}
		if retry != nil && panelPill(c.Key("retry"), "重试", false).Shrink(0).Clicked() {
			retry()
		}
	})
}

// A channel keeps its native video for playback and prefetch. The cover,
// title and byline use the home layout, with separate hit targets for
// opening the video, visiting its creator and any quick action.
type channelVideo struct {
	item                 hub.Item
	end, tip             string
	short                bool
	open, creator, hover func()
	overlay              func(hovered bool)
	quick                func() ui.Element
}

func (a *app) channelCard(c *ui.Context, v channelVideo) ui.Element {
	it := v.item
	title := hubItemTitle(it)
	wrap := ui.Column(c).AlignItems(ui.Stretch).Gap(3)
	return wrap.Children(func() {
		ui.Row(c.Key("main")).Children(func() {
			b := homeCardButton(c.Key("open"), title).Description(tl(sourceLabel(hubSourceMode(it.Source))))
			if v.tip != "" && (v.creator == nil || it.Author == "") {
				b.Tooltip(rawStr(v.tip))
			}
			if b.Hovered() && v.hover != nil {
				v.hover()
			}
			b.Children(func() {
				a.homeCover(c, b, it, v.short, func() {
					if v.overlay != nil {
						v.overlay(b.Hovered() || b.FocusVisible())
					} else {
						videoCardSource(c, it.Source)
					}
				})
				homeCardTitle(c, title)
			})
			if b.Clicked() {
				v.open()
			}
			if v.quick != nil && (wrap.Hovered() || wrap.FocusWithin()) {
				// The top edge of the first row is under the window controls.
				// Keep the action midway down the cover, clear of both bars.
				action := v.quick()
				action.Absolute().Right(8).Top(max(8, (b.Bounds().W*9/16-panelBarH)/2)).
					Opacity(onOff[float32](wrap.Hovered() || b.FocusVisible() || action.FocusVisible(), 1, 0))
			}
		})
		if it.Author == "" && v.end == "" {
			return
		}
		if v.creator == nil || it.Author == "" {
			homeCardMeta(c, it.Author, v.end, pal.muted)
			return
		}
		by := ui.ButtonBase(c.Key("creator")).Column().AlignItems(ui.Stretch).FocusRing(true).Label(rawStr(it.Author)).Radius(6)
		if v.tip != "" {
			by.Tooltip(rawStr(v.tip))
		}
		by.Children(func() { homeCardMeta(c, it.Author, v.end, onOff(by.Hovered(), pal.strong, pal.muted)) })
		if by.Clicked() {
			v.creator()
		}
	})
}
