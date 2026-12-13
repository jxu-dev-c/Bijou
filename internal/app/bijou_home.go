package app

import (
	"fmt"

	"douyin/internal/hub"

	"github.com/egoist/mygo/ui"
)

// bijouHeroCandidate selects the featured Up Next item for the Apple TV hero
// stage: the most recent unfinished item from local hub.json, falling back to
// the most recently watched item when everything is finished.
func bijouHeroCandidate(items []hub.Item) (hub.Item, bool) {
	if len(items) == 0 {
		return hub.Item{}, false
	}
	for _, it := range items {
		if hubItemUnfinished(it) {
			return it, true
		}
	}
	return items[0], true
}

func hubItemUnfinished(it hub.Item) bool {
	if it.Duration <= 0 || it.Progress <= 0 {
		return false
	}
	return it.Progress < it.Duration*95/100
}

func hubItemProgressFrac(it hub.Item) float32 {
	if it.Duration <= 0 || it.Progress <= 0 {
		return 0
	}
	f := float32(it.Progress) / float32(it.Duration)
	if f > 1 {
		return 1
	}
	return f
}

func hubSourceMode(src hub.Source) appMode {
	switch src {
	case hub.Hongguo:
		return modeHongguo
	case hub.TikTok:
		return modeTikTok
	case hub.Bili:
		return modeBili
	case hub.YouTube:
		return modeYouTube
	case hub.Renren:
		return modeRenren
	case hub.TVBox:
		return modeTVBox
	case hub.Fanqie:
		return modeFanqie
	default:
		return modeDouyin
	}
}

// bijouHomeView renders the Apple TV-inspired Up Next home experience using
// exclusively local hub.json history and locally fetched covers (zero network
// traffic to untouched channels).
func (a *app) bijouHomeView(c *ui.Context) {
	w, h := a.roomSize(c)
	a.mainVideo.background(c, pal.bg)

	// Render sidebar / rail and slim top-right chrome.
	a.renderSideNav(c, "bijou-home-dock", h, 4, 0, func(look dockLook) {
		if dockRow(c, "bh-dock:upnext", iconPlayNow, "继续观看", true, pal.accent, look, "") {
			a.bijouHomeOpen = true
		}
		if dockRow(c, "bh-dock:hist", iconHistory, "历史", false, pal.strong, look, "") {
			a.openHubHistory()
		}
		if dockRow(c, "bh-dock:downloads", iconDownload, "下载列表", false, pal.strong, look, "") {
			a.openActiveDownloads()
		}
	}, nil)
	a.topRight(c)

	if a.bijouHomeFocusSearch {
		a.bijouHomeFocusSearch = false
		c.Resolve(a.bijouHomeSearch).Focus()
	}

	var items []hub.Item
	if a.hub != nil {
		items = a.hub.Recent(40)
	}

	leftInset := a.pageLeft()
	gutter := bijouPageGutter(w - leftInset)

	ui.Column(c.Key("bijou-home-root")).Fill().Children(func() {
		// Top drag bar with centered macOS search field
		a.bijouHomeTopBar(c)

		// Main scrolling canvas
		ui.Scroll(c.Key("bijou-home-scroll")).TrackScroll(&a.homeScroll.body).Grow(1).MinHeight(0).
			Padding(8, gutter, 40, leftInset+max(0, gutter-16)).Gap(bijouShelfSpacing).Children(func() {
			// Cinematic Hero Stage
			hero, ok := bijouHeroCandidate(items)
			if ok {
				a.bijouHeroStage(c, hero, h)
			} else {
				a.bijouWelcomeHero(c, h)
			}

			// Up Next shelf (resumable items)
			var upNext, recent []hub.Item
			for _, it := range items {
				if ok && it.Source == hero.Source && it.ID == hero.ID {
					continue
				}
				if hubItemUnfinished(it) {
					upNext = append(upNext, it)
				} else {
					recent = append(recent, it)
				}
			}
			if len(upNext) > 0 {
				a.bijouMediaShelf(c, "shelf-upnext", "继续观看", upNext, true, &a.homeScroll.upNext, func() {
					a.hubUI.unfinished = true
					a.openHubHistory()
				})
			}
			if len(recent) > 0 {
				a.bijouMediaShelf(c, "shelf-recent", "最近看过", recent, false, &a.homeScroll.recent, func() {
					a.hubUI.unfinished = false
					a.openHubHistory()
				})
			}

			// Apple TV Channels shelf
			a.bijouChannelsShelf(c)
		})
	})
}

func (a *app) bijouHomeTopBar(c *ui.Context) {
	ui.Row(c.Key("bijou-home-topbar")).Height(topBarHeight).Padding(0, 8, 0, a.contentBarLeft()).Gap(8).
		AlignItems(ui.Center).DragWindow().Children(func() {
		if a.sidebarExpanded() {
			a.topLeftEnd = a.contentBarLeft() // the sidebar already names this page
		} else {
			a.topLeft(c, "bijou-home-top-left", func() { a.channelHeaderControl(c) })
		}

		left, fieldW := a.searchField(c)
		if src := a.hubUI.searchSource; src != "" && a.modes.hidden[hubSourceMode(src)] {
			a.hubUI.searchSource = ""
		}
		focused := c.Focused(a.bijouHomeSearch)
		field := ui.Row(c.Key("bijou-home-search-field")).Absolute().Top(12).Left(left).Width(fieldW).Height(32).
			Radius(8).Padding(0, 4, 0, 11).Gap(7).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder))
		field.Children(func() {
			ui.Icon(c, iconSearch).Size(iconSM, iconSM).TextColor(onOff(focused, pal.text, pal.muted))
			placeholder, label := "搜索全部来源…", "在全部来源中搜索"
			if src := a.hubUI.searchSource; src != "" {
				placeholder, label = "搜索…", "在 "+sourceLabel(hubSourceMode(src))+" 里搜索"
			}
			in := ui.TextInputBase(c.Key("bijou-home-search-in"), &a.bijouHomeQuery).Bind(&a.bijouHomeSearch).
				Grow(1).Shrink(1).MinWidth(0).Placeholder(tl(placeholder)).FontSize(13).Label(tl(label))
			if in.Submitted() {
				a.openHubSearch(a.bijouHomeQuery)
			}
			if a.bijouHomeQuery != "" {
				if iconButton(c.Key("bijou-home-search-clear"), iconClose, iconXS, pal.muted, "清空搜索").Clicked() {
					a.bijouHomeQuery = ""
				}
			}
			ui.Box(c).Size(1, 16).Background(pal.hairline)
			a.hubSourceSelect(c, "搜索来源", a.bijouHomeQuery, fieldW < searchIconW)
		})
	})
}

func (a *app) bijouHeroStage(c *ui.Context, it hub.Item, winH float32) {
	heroH := min(float32(460), max(float32(310), winH*0.46))
	mode := hubSourceMode(it.Source)
	var cover *ui.Bitmap
	if it.Cover != "" {
		cover = a.hubCover(it.Source, it.Cover, 960)
	}

	ui.Box(c.Key("bijou-hero")).Height(heroH).Radius(14).Clip().Background(ui.Hex("#141418")).
		Shadow(0, 18, 42, -12, pal.cardShadow).Children(func() {
		// Full-bleed backdrop artwork
		if cover != nil {
			ui.Image(c, cover).Fill().Fit(ui.Cover)
		} else {
			ui.Box(c).Fill().LinearGradient(ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: ui.Hex("#241d4e"), At: 0},
					{Color: ui.Hex("#131222"), At: 0.55},
					{Color: ui.Hex("#0e0e10"), At: 1},
				},
			})
		}

		// The fades must overlay the cover, not follow it in normal flow.
		// Keep the entire text column protected, even on a narrow white cover.
		const inset, copyWidth = 32, 680
		const fadeWidth = inset + copyWidth + 320
		ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(fadeWidth).PassThrough().
			LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: pal.heroScrimEdge, At: 0},
				{Color: ui.RGBA(10, 10, 14, 0.56), At: float32(inset+copyWidth) / fadeWidth},
				{Color: ui.Transparent, At: 1},
			}})
		ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Right(0).PassThrough().
			Gradient(ui.Transparent, ui.RGBA(10, 10, 14, 0.72), 180)

		ui.Column(c.Key("bijou-hero-content")).Absolute().Left(inset).Right(inset).MaxWidth(copyWidth).Bottom(28).Gap(10).Children(func() {
			// Channel identity badge
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				brandBadge(c, modeLogo(mode), badgeSM)
				ui.Text(c, tl(sourceLabel(mode))).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
				if it.Author != "" && it.Author != sourceLabel(mode) {
					ui.Text(c, "·").FontSize(12).TextColor(vid.text)
					rawText(c, it.Author).FontSize(12.5).FontWeight(500).TextColor(vid.text).SingleLine().Shrink(1).MinWidth(0)
				}
			})

			rawText(c, it.Title).FontSize(34).FontWeight(800).LineHeight(1.14).
				TextColor(white).MaxLines(2).Role(ui.RoleHeading).Level(1).Tooltip(rawStr(it.Title))

			// Meta + progress line
			if meta := formatHubRemaining(it); meta != "" {
				ui.Text(c, tl(meta)).FontSize(13).FontWeight(500).FontFeatures("tnum").
					TextColor(vid.text).SingleLine()
			}
			if frac := hubItemProgressFrac(it); frac > 0 {
				ui.Row(c).Width(240).Height(4).Radius(2).Clip().Background(mediaTrack).
					Role(ui.RoleProgress).Label(tl("进度")).Range(0, 1, float64(frac)).Children(func() {
					ui.Box(c).Grow(frac).Height(4).Radius(2).Background(mediaProgress)
					if rem := 1 - frac; rem > 0 {
						ui.Box(c).Grow(rem).Height(4)
					}
				})
			}

			// Action capsules
			ui.Row(c).PaddingTop(6).Gap(12).AlignItems(ui.Center).Children(func() {
				playLabel := "继续播放"
				if it.Episode > 0 {
					playLabel = fmt.Sprintf("继续播放 第%d集", it.Episode)
				}
				if bijouCapsuleButton(c, "hero-resume", iconPlay, playLabel, true).Clicked() {
					a.bijouHomeOpen = false
					a.hubOpenItem(it)
				}
				if it.Progress > 0 {
					if bijouCapsuleButton(c, "hero-restart", iconRestart, "从头播放", false).Clicked() {
						fresh := it
						fresh.Progress = 0
						a.bijouHomeOpen = false
						a.hubOpenItem(fresh)
					}
				}
			})
		})
	})
}

func (a *app) bijouWelcomeHero(c *ui.Context, winH float32) {
	heroH := min(float32(360), max(float32(280), winH*0.38))
	ui.Box(c.Key("bijou-welcome-hero")).Height(heroH).Radius(14).Clip().
		LinearGradient(ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: ui.Hex("#231c54"), At: 0},
				{Color: ui.Hex("#15132b"), At: 0.52},
				{Color: ui.Hex("#0e0e12"), At: 1},
			},
		}).Shadow(0, 18, 42, -12, pal.cardShadow).Children(func() {
		ui.Column(c).Fill().Center().Padding(32).Gap(14).Children(func() {
			brandBadge(c, logo, badgeHero)
			ui.Text(c, tl(brandName)).FontSize(bijouTypeLargeTitle).FontWeight(800).TextColor(white).SingleLine()
			ui.Text(c, tl("从任意频道开始观看，你的观看进度将自动汇聚在这里")).FontSize(14).
				TextColor(ui.RGBA(255, 255, 255, 0.72)).TextAlign(ui.Center).MaxWidth(480)
			ui.Box(c).Height(4)
			if bijouCapsuleButton(c, "welcome-explore", iconPlay, "探索频道", true).Clicked() {
				a.bijouHomeOpen = false
				if shown := a.modes.shown(); len(shown) > 0 {
					a.openChannel(shown[0])
				}
			}
		})
	})
}

func (a *app) bijouMediaShelf(c *ui.Context, key, title string, items []hub.Item, showProgress bool, scroll *ui.ScrollState, onHeader func()) {
	ui.Column(c.Key(key)).Gap(14).Children(func() {
		bijouShelfHeader(c, key+"-head", title, title, onHeader)
		ui.ScrollHorizontal(c.Key(key+"-row")).TrackScroll(scroll).Padding(4, 4, 14, 2).Gap(bijouCardGapWide).Children(func() {
			limit := min(len(items), 16)
			for i := 0; i < limit; i++ {
				a.bijouShelfCard(c, fmt.Sprintf("%s-%d", key, i), items[i], showProgress)
			}
		})
	})
}

func (a *app) bijouShelfCard(c *ui.Context, key string, it hub.Item, showProgress bool) {
	const cardW float32 = 248
	const thumbH float32 = 140
	mode := hubSourceMode(it.Source)
	var cover *ui.Bitmap
	if it.Cover != "" {
		cover = a.hubCover(it.Source, it.Cover, 480)
	}

	b := ui.ButtonBase(c.Key(key)).Column().Width(cardW).Gap(8).AlignItems(ui.Stretch).
		FocusRing(false).Label(rawStr(it.Title)).Description(tl(sourceLabel(mode)))
	hovered := b.Hovered()
	b.Children(func() {
		thumb := ui.Box(c.Key(key+"-thumb")).Width(cardW).Height(thumbH).Radius(bijouCardRadius).Clip().
			Background(pal.well).AnimatePose(bijouCardPose(c, hovered, b.Pressed()), ui.Snappy)
		if hovered {
			thumb.Shadow(0, 14, 28, -8, pal.cardShadow)
		}
		thumb.Children(func() {
			if cover != nil {
				ui.Image(c, cover).Fill().Fit(ui.Cover)
			} else {
				ui.Box(c).Fill().Center().Children(func() {
					brandBadge(c, modeLogo(mode), badgeXL).Opacity(0.5)
				})
			}
			// Bottom subtle gradient for progress bar and channel pill legibility
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(44).LinearGradient(ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: ui.RGBA(0, 0, 0, 0), At: 0},
					{Color: ui.RGBA(0, 0, 0, 0.72), At: 1},
				},
			})
			// The channel's logo alone in the corner; the card's description names it.
			brandBadge(c, modeLogo(mode), badgeXS).Absolute().Top(6).Left(6).
				Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.35)).Tooltip(tl(sourceLabel(mode)))
			if showProgress {
				bijouProgressHairline(c, hubItemProgressFrac(it))
			}
		})

		ui.Column(c).Gap(2).PaddingX(2).Children(func() {
			rawText(c, it.Title).FontSize(bijouTypeHeadline).FontWeight(600).
				TextColor(onOff(hovered, pal.strong, pal.text)).MaxLines(1)
			if meta := formatHubRemaining(it); meta != "" {
				ui.Text(c, tl(meta)).FontSize(bijouTypeCaption).FontWeight(500).FontFeatures("tnum").
					TextColor(pal.muted).SingleLine()
			}
		})
	})
	if b.Clicked() {
		a.bijouHomeOpen = false
		a.hubOpenItem(it)
	}
}

func (a *app) bijouChannelsShelf(c *ui.Context) {
	shown := a.navigationModes()
	ui.Column(c.Key("shelf-channels")).Gap(14).Children(func() {
		bijouShelfHeader(c, "shelf-channels-head", "按频道浏览", "", nil)
		ui.ScrollHorizontal(c.Key("shelf-channels-row")).TrackScroll(&a.homeScroll.channels).Padding(4, 4, 14, 2).Gap(14).Children(func() {
			for _, m := range shown {
				name, sub, badge := sourceLabel(m), modeAbout[m].sub, modeLogo(m)
				videos := longVideoMode(m) && !a.split.on
				if videos {
					name, sub, badge = "长视频", "影片与剧集", logo
				}
				b := ui.ButtonBase(c.Key("ch-tile:"+m.String())).Row().Width(210).Height(74).
					Padding(12, 14).Gap(12).Radius(12).AlignItems(ui.Center).FocusRing(false).
					Label(tl(name)).Drag(modeDrag{mode: m})
				hovered := b.Hovered()
				b.Background(onOff(hovered, pal.popover, pal.raised)).
					Border(1, onOff(hovered, pal.cardHoverBd, pal.hairline)).
					AnimatePose(bijouCardPose(c, hovered, b.Pressed()), ui.Snappy)
				if hovered {
					b.Shadow(0, 10, 24, -8, pal.cardShadow)
				}
				b.Children(func() {
					brandBadge(c, badge, badgeXL)
					ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, tl(name)).FontSize(14).FontWeight(600).TextColor(pal.strong).SingleLine()
						ui.Text(c, tl(sub)).FontSize(11).TextColor(pal.muted).SingleLine()
					})
				})
				if b.Clicked() {
					a.bijouHomeOpen = false
					a.openChannel(m)
				}
			}
		})
	})
}
