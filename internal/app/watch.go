package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// All long-form sources supply content and actions to the same watch surface.
// Playback, network requests and the lifetime of a video stay with its source.
type watchPage struct {
	key, title, meta, description                string
	creator, byline, creatorLabel                string
	avatar, openCreator, follow, actions, notice func()
	stage, back                                  func()
	panel                                        func(width float32)
	open, initialized, expanded                  *bool
	full                                         *theaterDrawer
	scroll                                       *ui.ScrollState
}

var (
	iconHome       = strokeIcon(`<path d="m3 10 9-7.5 9 7.5v9a2 2 0 0 1-2 2h-4v-8H9v8H5a2 2 0 0 1-2-2z"/>`)
	iconWatchPanel = strokeIcon(`<rect x="2.5" y="4" width="19" height="16" rx="3"/><path d="M15 4v16"/>`)
	iconWatchShare = strokeIcon(`<path d="M12 15V2m-4 4 4-4 4 4M7 9H5a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-8a2 2 0 0 0-2-2h-2"/>`)
	iconWatchSave  = strokeIcon(`<path d="M5 5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16l-7-5-7 5Z"/>`)
)

// Run navigation after the view is built so a click in a theater overlay
// cannot release the player while its controls are still being drawn.
func (a *app) playerHomeButton(c *ui.Context, ink ui.Color) ui.Element {
	return iconButton(c.Key("player-home"), iconHome, 19, ink, "首页").
		Tooltip(tl("首页")).FocusRing(true).OnClick(a.playerHome)
}

func (a *app) playerHome() {
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
	switch a.mode {
	case modeDouyin, modeTikTok:
		home := onOff(a.isTikTok(), a.ttFeed, a.home)
		if home != nil {
			// The dock restores a root's saved subpages. Home always lands on the root.
			delete(a.stacks, home)
			a.root(home)
		}
	case modeHongguo:
		a.hgSelectRoot(hgRootOrbit)
	default:
		a.openVideos(a.mode)
	}
}

func (a *app) longVideoPlaying() bool {
	return a.biliPlaying() || a.ytPlaying() || a.rrPlaying() || a.tvPlaying() || a.tvLivePlaying()
}

func (a *app) watchView(c *ui.Context, v watchPage) {
	w, h := a.roomSize(c)
	if !*v.initialized {
		*v.open = v.full.start(a.theater, w >= minWinW || a.commentsBelow)
		*v.initialized = true
	}
	v.full.follow(a.theater, v.open)
	below := a.commentsBelow && *v.open
	side := sideW(w)
	if a.theater {
		if below {
			a.theaterBelow(c, "watch-below", v.stage, func() { v.panel(w - 32) })
			return
		}
		ui.Row(c.Key("watch-theater")).Fill().AlignItems(ui.Stretch).Children(func() {
			v.stage()
			if *v.open {
				a.theaterSide(c, "watch-side", side, func() { v.panel(side) })
			}
		})
		return
	}
	gutter := onOff(w >= 1200, float32(20), 14)
	ui.Column(c.Key("watch")).Fill().Children(func() {
		title := tvJoin(tl(onOff(a.tvLivePlaying(), "直播", "正在播放")), v.title)
		if a.watchToolbar(c, title, v.back, v.open) {
			return
		}
		main := func() {
			col := ui.Column(c.Key("watch-main")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
			col.Children(func() {
				v.stage()
				a.watchInfo(c, v, h, below)
			})
		}
		if below {
			ui.Column(c.Key("watch-stack")).Grow(1).MinHeight(0).Padding(0, gutter, 14, gutter).Children(func() {
				a.belowSplit(c, "watch-below", 340, main, func() { v.panel(w - 2*gutter) })
			})
			return
		}
		ui.Row(c.Key("watch-columns")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Padding(0, gutter, 16, gutter).Gap(gutter).Children(func() {
			main()
			if *v.open {
				if w < 820 {
					ui.Row(c.Key("watch-floating")).Absolute().Top(0).Right(gutter).Bottom(16).ZIndex(40).AlignItems(ui.Stretch).Children(func() { v.panel(side) })
				} else {
					v.panel(side)
				}
			}
		})
	})
}

// Return true when navigation dismissed the page, so its released media
// never gets another stage or subtitle overlay in the same frame.
func (a *app) watchToolbar(c *ui.Context, title string, back func(), open *bool) bool {
	leftPage := false
	right := float32(18)
	if !a.splitHorizontal() {
		right += windowTitleBarRight(c)
	}
	left := brandBarLeft()
	w, _ := a.roomSize(c)
	searchW := videoSearchWidth(w - 2*(max(right, left)+156))
	ui.Row(c.Key("watch-toolbar")).Height(topBarHeight).Padding(0, right, 0, left).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
		if iconButton(c.Key("watch-back"), iconBack, 19, pal.strong, "返回").Tooltip(tl("返回")).Clicked() {
			back()
			leftPage = true
			return
		}
		a.playerHomeButton(c, pal.strong)
		name := rawText(c, title).FontSize(15).FontWeight(700).TextColor(pal.strong).
			SingleLine().Shrink(1).MinWidth(0).Tooltip(rawStr(title))
		if searchW > 0 {
			// Give the name more room without losing search in a narrow split pane.
			searchW = min(searchW, max(videoSearchMinW, w-2*(left+240)))
			// Two 35px buttons and their gaps precede the title.
			name.MaxWidth((w-searchW)/2 - left - 2*(35+6) - topGap)
			a.videoSearch(c, w/2, searchW)
		}
		ui.Spacer(c)
		if iconButton(c.Key("watch-history"), iconHistory, 17, pal.muted, "历史").Tooltip(tl("观看历史")).Clicked() {
			a.openHubHistory()
		}
		a.watchAccount(c)
		if open != nil && !*open && iconButton(c.Key("watch-open"), iconWatchPanel, 18, pal.text, "展开侧栏").Tooltip(tl("展开侧栏")).Clicked() {
			*open = true
		}
		if iconButton(c.Key("watch-settings"), iconSettings, 17, pal.muted, "设置").Tooltip(tl("设置")).Clicked() {
			a.settingsOpen = true
		}
	})
	return leftPage
}

// Keep the active account reachable without adding a second navigation rail.
func (a *app) watchAccount(c *ui.Context) {
	var name string
	var signedIn bool
	var account *bool
	var login func()
	switch {
	case a.mode == modeBili && a.bili != nil:
		b := a.bili
		name, signedIn, account, login = b.account.Name, b.signedIn, &b.accountOpen, a.biliOpenLogin
	case a.mode == modeYouTube && a.yt != nil:
		y := a.yt
		name, signedIn, account, login = y.account.Name, y.signedIn, &y.accountOpen, a.ytOpenLogin
	case a.mode == modeRenren && a.rr != nil:
		r := a.rr
		name, signedIn, account, login = r.account.Nickname, r.signedIn, &r.accountOpen, a.rrOpenLogin
	default:
		return
	}
	label := onOff(signedIn, tvFirst(name, "已登录"), "登录")
	if iconButton(c.Key("watch-account"), iconUser, 17, pal.muted, label).Tooltip(tl(label)).Clicked() {
		if signedIn {
			*account = !*account
		} else {
			login()
		}
	}
}

func (a *app) watchInfo(c *ui.Context, v watchPage, h float32, below bool) {
	foot := ui.Scroll(c.Key("watch-info:"+v.key)).FillWidth().MinHeight(0).MaxHeight(max(228, watchFootMaxHeight(h, *v.expanded))).
		Shrink(onOff[float32](below, 1, 0)).TrackScroll(v.scroll).Padding(15, 1, 1, 1).Gap(12).AlignItems(ui.Stretch)
	narrow := foot.Bounds().W > 0 && foot.Bounds().W < 575
	foot.Children(func() {
		rawText(c, v.title).FontSize(onOff[float32](narrow, 18, 22)).FontWeight(700).LineHeight(1.22).
			TextColor(pal.strong).MaxLines(2).Tooltip(rawStr(v.title)).Selectable()
		if v.notice != nil {
			v.notice()
		}
		if v.creator != "" || v.actions != nil || v.follow != nil {
			row := ui.Row(c.Key("watch-byline")).Gap(10).AlignItems(ui.Center)
			if narrow {
				row.Wrap()
			}
			row.Children(func() {
				if v.creator != "" {
					var creator ui.Element
					if v.openCreator != nil {
						creator = ui.ButtonBase(c.Key("watch-profile")).Row().Label(tl(v.creatorLabel))
					} else {
						creator = ui.Row(c.Key("watch-creator"))
					}
					creator.AlignItems(ui.Center).Gap(10).Shrink(1).MinWidth(0).Children(func() {
						if v.avatar != nil {
							v.avatar()
						}
						ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
							rawText(c, v.creator).FontSize(14.5).FontWeight(600).TextColor(onOff(v.openCreator != nil && creator.Hovered(), pal.accent, pal.strong)).SingleLine()
							if v.byline != "" {
								ui.Text(c, tl(v.byline)).FontSize(12).TextColor(pal.muted).SingleLine()
							}
						})
					})
					if v.openCreator != nil && creator.Clicked() {
						v.openCreator()
					}
				}
				if v.follow != nil {
					v.follow()
				}
				if v.actions != nil {
					if !narrow && (v.creator != "" || v.follow != nil) {
						ui.Spacer(c)
					}
					ui.Row(c.Key("watch-actions")).Gap(8).Wrap().AlignItems(ui.Center).Children(v.actions)
				}
			})
		}
		desc := strings.TrimSpace(v.description)
		if desc == "" && v.meta == "" {
			return
		}
		ui.Column(c.Key("watch-summary")).Background(pal.raised).Radius(14).Padding(13, 16).Gap(6).AlignItems(ui.Stretch).Children(func() {
			if v.meta != "" {
				ui.Text(c, tl(v.meta)).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Tooltip(tl(v.meta))
			}
			if desc != "" {
				a.watchDesc(c, desc, v.expanded, v.scroll)
			}
		})
	})
}

// A long description scrolls within the space below the stage.
func watchFootMaxHeight(winH float32, descOpen bool) float32 {
	if winH <= 0 {
		if descOpen {
			return 320
		}
		return 220
	}
	avail := max(float32(360), winH-76)
	if descOpen {
		return min(float32(400), max(float32(220), avail*0.45))
	}
	return min(float32(260), max(float32(170), avail*0.34))
}

func (a *app) watchDesc(c *ui.Context, desc string, open *bool, scroll *ui.ScrollState) {
	ui.Column(c.Key("watch-desc")).FillWidth().AlignItems(ui.Stretch).Gap(2).Label(tl("简介")).Children(func() {
		text := a.descRuns(c, desc, onOff(*open, 0, 2))
		// Explicit line breaks are known even before the first text layout.
		if (*open || text.Truncated() || strings.Count(desc, "\n") >= 2) && biliTextButton(c, "watch-desc:toggle", onOff(*open, "收起", "展开")) {
			*open = !*open
			scroll.Y = 0
		}
	})
}

func watchAction(c *ui.Context, key string, icon *ui.SVG, label, text string, active, busy bool) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(13).Gap(6).Radius(17).AlignItems(ui.Center).Disabled(busy).Label(tl(label)).Tooltip(tl(label))
	ink := onOff(active, pal.accent, pal.text)
	btn.Background(onOff(btn.Hovered() || btn.Pressed(), pal.press, pal.pillBg)).Children(func() {
		ui.Icon(c, icon).Size(17, 17).TextColor(ink)
		if text != "" {
			ui.Text(c, tl(text)).FontSize(13).FontWeight(600).TextColor(ink).SingleLine().MaxWidth(124)
		}
	})
	return btn
}

func (a *app) watchShare(c *ui.Context, link string) {
	if link != "" && watchAction(c, "watch-share", iconWatchShare, "分享", "分享", false, false).Clicked() {
		a.biliCopy(link, "已复制视频链接")
	}
}

type watchTab struct {
	id    int
	label string
}

func watchCommentsTab(id int, count string) watchTab {
	// Some sources return a localized sentence instead of the count.
	n := strings.FieldsFunc(count, func(r rune) bool { return !(r >= '0' && r <= '9' || strings.ContainsRune(".,万亿KkMm", r)) })
	for _, part := range n {
		if part[0] >= '0' && part[0] <= '9' {
			return watchTab{id, "评论 " + part}
		}
	}
	return watchTab{id, "评论"}
}

// The selected tab can disappear when an episode or its metadata changes.
func (a *app) watchPanel(c *ui.Context, width float32, open *bool, selected *int, tabs []watchTab, body func()) {
	valid := false
	for _, tab := range tabs {
		valid = valid || tab.id == *selected
	}
	if !valid {
		*selected = tabs[0].id
	}
	a.panelWidth(ui.Column(c.Key("watch-panel")), width).MinHeight(0).Radius(18).Clip().Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		ui.Row(c.Key("watch-tabs")).Height(54).Padding(0, 10, 0, 18).Gap(14).AlignItems(ui.Center).Children(func() {
			for _, tab := range tabs {
				on := *selected == tab.id
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("watch-tab:%d", tab.id))).Height(54).Center().Shrink(1).MinWidth(0).Label(tl(tab.label)).AccessSelected(on)
				btn.Children(func() {
					ui.Text(c, tl(tab.label)).FontSize(14).FontWeight(onOff(on, 650, 500)).TextColor(onOff(on || btn.Hovered(), pal.strong, pal.muted)).SingleLine().Shrink(1).MinWidth(0)
					if on && len(tabs) > 1 {
						ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(2.5).Radius(2).Background(pal.strong)
					}
				})
				if btn.Clicked() {
					*selected = tab.id
				}
			}
			ui.Spacer(c)
			if iconButton(c.Key("watch-close"), iconClose, 14, pal.muted, "收起侧栏").Tooltip(tl("收起侧栏")).Clicked() {
				*open = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)
		body()
	})
}

func watchComment(c *ui.Context, key string, avatar, content func()) {
	ui.Column(c.Key(key)).Padding(16, cmPadX, 0, cmPadX).Children(func() {
		ui.Row(c).Gap(cmGap).AlignItems(ui.Start).Children(func() {
			avatar()
			ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(content)
		})
		ui.Box(c).Height(1).Background(pal.hairline).Margin(14, 0, 0, cmAvatar+cmGap)
	})
}
