package app

import (
	"cmp"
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
	stage                                        func()
	panel                                        func(width float32)
	open, initialized, expanded                  *bool
	full                                         *theaterDrawer
	scroll                                       *ui.ScrollState
}

// Run navigation after the view is built so a click in a theater overlay
// cannot release the player while its controls are still being drawn.
func (a *app) playerHomeButton(c *ui.Context, ink ui.Color) ui.Element {
	return iconButton(c.Key("player-home"), iconHome, iconLG, ink, "首页").
		Tooltip(tl("首页")).FocusRing(true).OnClick(a.playerHome)
}

func (a *app) playerHome() {
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
	a.openVideos(a.mode)
}

func (a *app) longVideoPlaying() bool {
	return a.biliPlaying() || a.ytPlaying()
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
		if a.watchToolbar(c, v.title, v.open) {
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

// watchBarButton is an icon button of the watch bar: an iconLG glyph and its padding.
const watchBarButton = iconLG + 16

// Return true when navigation dismissed the page, so its released media
// never gets another stage or subtitle overlay in the same frame.
func (a *app) watchToolbar(c *ui.Context, title string, open *bool) bool {
	leftPage := false
	right := float32(18)
	if !a.splitHorizontal() {
		right += windowTitleBarRight(c)
	}
	left := brandBarLeft()
	w, _ := a.roomSize(c)
	// The search docks against the buttons at the right (at most four) and
	// leaves the title at least 240 points, else it gives way.
	searchW := videoSearchWidth(w - left - right - 2*(watchBarButton+6) - 240 - 4*(watchBarButton+6) - 12)
	ui.Row(c.Key("watch-toolbar")).Height(topBarHeight).Padding(0, right, 0, left).Gap(6).AlignItems(ui.Center).DragWindow().Children(func() {
		if iconButton(c.Key("watch-back"), iconBack, iconLG, pal.strong, "返回").Tooltip(tl("返回")).Clicked() {
			a.videoBack(false)
			leftPage = true
			return
		}
		a.playerHomeButton(c, pal.strong)
		rawText(c, title).FontSize(15).FontWeight(700).TextColor(pal.strong).
			SingleLine().Shrink(1).MinWidth(0).Tooltip(rawStr(title))
		ui.Spacer(c)
		if searchW > 0 {
			a.videoSearchField(ui.Row(c.Key("video-search")).Shrink(0).Margin(0, 6, 0, 12), c, searchW)
		}
		if iconButton(c.Key("watch-history"), iconHistory, iconLG, pal.muted, "历史").Tooltip(tl("观看历史")).Clicked() {
			a.openHubHistory()
		}
		a.watchAccount(c)
		if open != nil && !*open && iconButton(c.Key("watch-open"), iconWatchPanel, iconLG, pal.text, "展开侧栏").Tooltip(tl("展开侧栏")).Clicked() {
			*open = true
		}
		if iconButton(c.Key("watch-settings"), iconSettings, iconLG, pal.muted, "设置").Tooltip(tl("设置")).Clicked() {
			a.pushPage(pageSettings)
		}
	})
	return leftPage
}

// Keep the active account reachable without adding a second navigation rail.
func (a *app) watchAccount(c *ui.Context) {
	var name string
	var signedIn bool
	var account secondaryPage
	var login func()
	switch {
	case a.mode == modeBili && a.bili != nil:
		b := a.bili
		name, signedIn, account, login = b.account.Name, b.signedIn, pageBiliAccount, a.biliOpenLogin
	case a.mode == modeYouTube && a.yt != nil:
		y := a.yt
		name, signedIn, account, login = y.account.Name, y.signedIn, pageYTAccount, a.ytOpenLogin
	default:
		return
	}
	label := onOff(signedIn, cmp.Or(name, "已登录"), "登录")
	if iconButton(c.Key("watch-account"), iconUser, iconLG, pal.muted, label).Tooltip(tl(label)).Clicked() {
		if signedIn {
			a.pushPage(account)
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
		ui.Icon(c, icon).Size(iconLG, iconLG).TextColor(ink)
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
	tabs = a.chatTab(selected, tabs)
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
			if *selected == chatTabID {
				ui.Row(c.Key("watch-chat")).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() { a.chatButtons(c) })
			}
			if iconButton(c.Key("watch-close"), iconClose, iconSM, pal.muted, "收起侧栏").Tooltip(tl("收起侧栏")).Clicked() {
				*open = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)
		if *selected == chatTabID {
			a.chatPanel(c)
			return
		}
		body()
	})
	a.chat.open = *open && *selected == chatTabID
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

// commentComposer lives with the player so a draft stays with its video.
// Bilibili uses numeric comment IDs and YouTube uses strings.
type commentComposer[ID comparable] struct {
	cmDraft       string
	cmInputBox    ui.Handle
	cmSending     bool
	cmReplyRoot   ID
	cmReplyParent ID
	cmReplyToName string
	cmWantFocus   bool
}

func (cc *commentComposer[ID]) cancelReply() {
	var zero ID
	cc.cmReplyRoot, cc.cmReplyParent, cc.cmReplyToName = zero, zero, ""
}

func (cc *commentComposer[ID]) replyButton(c *ui.Context, key string, root, parent ID, author string) {
	rb := ui.ButtonBase(c.Key(key)).PaddingX(6).Height(26).Radius(6).Center().
		FocusRing(false).Label(tl("回复评论")).Disabled(cc.cmSending)
	rb.Children(func() {
		ui.Text(c, tl("回复")).FontSize(cmSmall).TextColor(onOff(rb.Hovered(), pal.text, pal.faint))
	})
	if rb.Clicked() {
		cc.cmReplyRoot, cc.cmReplyParent, cc.cmReplyToName = root, parent, author
		cc.cmWantFocus = true
	}
}

func (cc *commentComposer[ID]) drawComposer(c *ui.Context, key string, post func()) {
	var zero ID
	ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
	ui.Column(c.Key(key+"-composer")).Padding(10, 14, 12, 14).Gap(5).Children(func() {
		if cc.cmReplyRoot != zero {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				name := cmp.Or(strings.TrimPrefix(cc.cmReplyToName, "@"), "用户")
				ui.Text(c, tl("回复 @"+name)).FontSize(11).FontWeight(600).TextColor(pal.accent).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key(key+"-reply-cancel"), iconClose, iconXS, pal.muted, "取消回复").Disabled(cc.cmSending).Clicked() {
					cc.cancelReply()
				}
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ph := onOff(cc.cmReplyRoot != zero, "写下回复内容…", "发一条友善的评论…")
			in := ui.TextInput(c.Key(key+"-input"), &cc.cmDraft).Bind(&cc.cmInputBox).Grow(1).Height(36).
				Placeholder(tl(ph)).FontSize(13.5).Label(tl("评论输入框")).Disabled(cc.cmSending)
			if cc.cmWantFocus {
				in.Focus()
				cc.cmWantFocus = false
			}
			send := ui.Button(c.Key(key+"-send"), tl(onOff(cc.cmSending, "…", "发布"))).
				Disabled(cc.cmSending || strings.TrimSpace(cc.cmDraft) == "")
			if in.Submitted() || send.Clicked() {
				post()
			}
		})
	})
}
