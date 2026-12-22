package app

import (
	"cmp"
	"image"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// All long-form sources supply content and actions to the same watch surface.
// Playback, network requests and the lifetime of a video stay with its source.
type watchPage struct {
	key, title, meta, description                string
	creator, byline, creatorLabel                string
	avatar, openCreator, follow, actions, notice func()
	player                                       videoPlayer
	playing                                      bool
	cover                                        func() *image.RGBA // for ambient, until the video has a picture
	stage                                        func()
	tabs                                         func(width float32) []watchTab
	selected                                     *int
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
	a.pictureInset = 0
	w, h := a.roomSize(c)
	width := watchPanelW(w)
	switch {
	case a.commentsBelow:
		width = w - onOff[float32](a.theater, 32, 28)
	case a.theater:
		width = sideW(w)
	}
	tabs := a.chatTab(c, v.selected, v.tabs(width))
	at := slices.IndexFunc(tabs, func(t watchTab) bool { return t.id == *v.selected })
	// Wait for the default tab to have something to show. A different tab
	// (including AI) must never open just because the comments are empty.
	wide := w >= minWinW || a.commentsBelow
	if !*v.initialized && (at >= 0 || !wide) {
		*v.open = v.full.start(a.theater, wide)
		*v.initialized = true
	}
	v.full.follow(a.theater, v.open)
	if at < 0 && *v.open {
		// A refresh or episode change removed the tab. Keep the video
		// actions available and allow the list to return with its data.
		*v.open, *v.initialized = false, !wide
	}
	if !a.theater && !a.commentsBelow && at >= 0 && tabs[at].fit != nil {
		width = min(width, tabs[at].fit())
	}
	var panel func()
	if len(tabs) > 0 {
		panel = func() { a.watchPanel(c, width, v, tabs, at) }
	} else {
		a.railShown, a.railGlass, a.railHUD.overlayHovered = 0, nil, false
	}
	below := a.commentsBelow && *v.open
	if a.theater {
		switch {
		case a.fullScreen(): // the picture alone, its panel put away
			ui.Row(c.Key("watch-theater")).Fill().AlignItems(ui.Stretch).Children(v.stage)
		case below:
			a.theaterBelow(c, "watch-below", v.stage, panel)
		default:
			ui.Row(c.Key("watch-theater")).Fill().AlignItems(ui.Stretch).Children(func() {
				v.stage()
				if *v.open && at < 0 { // The theater toggle explicitly opened the panel.
					if len(tabs) == 0 {
						*v.open = false
						return
					}
					at, *v.selected = 0, tabs[0].id
					*v.initialized = true
				}
				if *v.open && !a.commentsBelow {
					a.theaterSide(c, "watch-side", width, panel)
				}
			})
		}
		return
	}
	if below {
		ui.Column(c.Key("watch")).Fill().Children(func() {
			a.belowSplit(c, "watch-below", 340, func() { a.watchRoom(c, v, w, h-a.commentsH-12, watchPanelW(w), true, panel) }, func() {
				ui.Row(c).Fill().Padding(0, 14, 14, 14).AlignItems(ui.Stretch).Children(panel)
			})
		})
		return
	}
	a.watchRoom(c, v, w, h, width, false, panel)
}

const (
	watchTop     float32 = 62 // over the picture: the window's buttons and what is beside them
	watchEdge    float32 = 28 // from the window's edge to the picture
	watchRailW   float32 = 44 // a button of the rail
	watchRailGap float32 = 14 // from it to the window's edge
	watchWide    float32 = watchRailW + watchRailGap + 10
	watchInfoGap float32 = 40
	watchInfoH   float32 = 118 // the title, who made it and a line about it
	watchBriefH  float32 = 52  // only who made it

	watchMinPanelW float32 = 136 // room for the rail and a short heading
	watchMaxPanelW float32 = 408

	// watchTitleShade is how much of the shade there is for text that the title
	// over the picture has, which has a shadow too: all of it is a dark band.
	watchTitleShade float32 = 0.35

	// The shapes a stage takes; a picture beyond them has black beside it.
	watchNarrow float32 = 0.4
	watchBroad  float32 = 4
)

// watchPanelW is the maximum width of the panel beside a video.
// Text-only lists can fit into less space.
func watchPanelW(w float32) float32 {
	switch {
	case w >= 1500:
		return watchMaxPanelW
	case w >= 1200:
		return 356
	}
	return 320
}

// Chapter and part lists are replaced with their video metadata. Measure
// each list once, including offscreen titles, in the heaviest (current) style
// so playback and scrolling never change the space left for the picture.
type watchIndexWidth[T any] struct {
	first   *T
	count   int
	english bool
	width   float32
}

func (m *watchIndexWidth[T]) measure(c *ui.Context, items []T, labels func(T) (string, string)) float32 {
	english := uiEnglish.Load()
	if len(items) == 0 {
		return 0
	}
	if m.first == &items[0] && m.count == len(items) && m.english == english {
		return m.width
	}
	// The list and each row have their own padding. Keep text clear of the rail.
	const padding = 2*(panelPad+8) + watchRailW + watchRailGap
	width := watchMinPanelW
	for _, item := range items {
		title, stamp := labels(item)
		titleW, _ := c.MeasureText(0, ui.Span{Text: tl(title), Size: 14, Weight: 600})
		timeW, _ := c.MeasureText(0, ui.Span{Text: stamp, Size: 12})
		width = max(width, padding+max(titleW, timeW))
		if width >= watchMaxPanelW {
			break
		}
	}
	m.width = float32(math.Ceil(float64(width)))
	m.first, m.count, m.english = &items[0], len(items), english
	return m.width
}

// watchPlace is where the parts of the page are.
type watchPlace struct {
	stage   ui.Rect // of the picture and what is over it: wider than a narrow picture
	inset   float32 // from the stage's sides to the picture
	left, w float32 // of the column the picture is in the middle of
	info    float32 // its top
}

// placeWatch lays the page out in a window w×h: the picture whole, in its own
// shape, as large as its column and what is under it leave room for, infoH of
// that what is told about the video. open is how far the panel beside it is
// out, info how far that shows and more how far it is unfolded, from 0 to 1.
func placeWatch(w, h, shape, infoH, panelW, open, info, more float32, rail bool) watchPlace {
	mix := func(from, to, t float32) float32 { return from + (to-from)*t }
	edge := onOff(rail, watchWide, watchEdge)
	right := mix(edge, panelW+4, open)
	p := watchPlace{left: float32(math.Round(float64(mix(edge, watchEdge, max(open, info)))))}
	p.w = float32(math.Round(float64(w - p.left - right)))
	under := mix(24, watchInfoGap+mix(infoH, max(infoH, h*0.42), more), info)
	room := max(120, h-watchTop-under)
	pw := float32(math.Round(float64(min(p.w, room*shape))))
	ph := float32(math.Round(float64(pw / shape)))
	p.inset = pictureInset(p.w, pw, ph)
	pw += 2 * p.inset
	p.stage = ui.Rect{X: p.left + float32(math.Round(float64(p.w-pw)/2)), Y: watchTop + float32(math.Round(float64((1-info)*max(0, room-ph)/2))), W: pw, H: ph}
	p.info = p.stage.Y + ph + watchInfoGap
	return p
}

// pictureInset is how far a stage in a column w wide goes on beside a picture
// pw×ph, so that the controls and the bullet comments of a narrow video have
// the room of a 16:9 one's.
func pictureInset(w, pw, ph float32) float32 {
	return float32(math.Round(float64(max(0, min(w, ph*16/9)-pw) / 2)))
}

// watchPicture is where the picture is in its stage, whose controls are the
// next elements.
func (a *app) watchPicture(c *ui.Context, vp videoPlayer) ui.Element {
	box := ui.Box(c.Key("watch-picture")).Absolute().Top(0).Bottom(0).Left(a.pictureInset).Right(a.pictureInset)
	if a.pictureInset > 0 && !nativePlayer(vp) {
		box.Background(ui.RGB(0, 0, 0))
	}
	return box
}

// watchShape is how wide the video is to its height: 16:9 until it is known.
func (a *app) watchShape(vp videoPlayer) float32 {
	if vp != nil && !a.pipOn {
		if vw, vh := vp.Size(); vw > 0 && vh > 0 {
			vw, vh = rotatedVideoSize(vw, vh, a.videoRotation.angle(vp))
			return min(watchBroad, max(watchNarrow, float32(vw)/float32(vh)))
		}
	}
	return 16. / 9
}

// watchCovers reports whether the picture fills a stage made to its shape,
// where fitting it in would leave black lines, a part of a pixel wide.
func (a *app) watchCovers(vp videoPlayer) bool {
	shape := a.watchShape(vp)
	return !a.theater && shape > watchNarrow && shape < watchBroad
}

// watchRoom is the page in a room w×h: the picture without a frame, what is
// around it made of it (ambient), and all else over that. The panel is beside
// it, unless below has it under the room.
func (a *app) watchRoom(c *ui.Context, v watchPage, w, h, panelW float32, below bool, panel func()) {
	root := ui.Box(c.Key("watch")).Fill().Clip()
	beside := *v.open && !below
	still := c.Preferences().ReduceMotion
	move := func(key string, to float32) float32 {
		if still {
			return to
		}
		return root.AnimateTo(key, to, smooth)
	}
	// Start the animation at the first real layout. Until comments arrive
	// there is no panel to slide out over the video.
	var open float32
	if *v.initialized {
		open = move("open", onOff[float32](beside, 1, 0))
	}
	// An empty panel takes no width, but only a deliberate close hides the
	// video details and toolbar along with it.
	details := *v.open || !*v.initialized
	info := move("info", onOff[float32](details, 1, 0))
	more := move("more", onOff[float32](details && *v.expanded && !below, 1, 0))
	// Over a panel there may be room for no more than a line of it.
	brief := below && h < 620
	at := placeWatch(w, h, move("shape", a.watchShape(v.player)), onOff(brief, watchBriefH, watchInfoH), panelW, open, info, more, panel != nil)
	root.Children(func() {
		if a.watchStrip(c, v, at, w, onOff(brief, 1, 1-info), beside, details) {
			return
		}
		stage := ui.Column(c.Key("watch-stage")).Absolute().Left(at.stage.X).Top(at.stage.Y).Size(at.stage.W, at.stage.H).AlignItems(ui.Stretch)
		a.pictureInset = at.inset
		if !a.fullScreen() { // which is black around the picture
			picture := ui.Box(c.Key("watch-ambient")).Absolute().Left(at.stage.X+at.inset).Top(at.stage.Y).Size(at.stage.W-2*at.inset, at.stage.H).PassThrough()
			a.mainVideo.ambient.show(v.key, picture, v.player, v.playing && !a.pipOn, [4]float32{1: watchTitleShade * onOff(brief, 1, 1-info), 2: open, 3: info}, v.cover)
		}
		stage.Children(v.stage)
		if details {
			a.watchInfo(c, v, at, h-at.info, info, brief)
		}
		a.followRail(c, root, v.key, *v.open)
		if !below && panel != nil {
			ui.Box(c.Key("watch-under-glass")).Fill().Absolute().Top(0).Left(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				a.mainVideo.ambient.paintUnder(p, r, a.mainVideo.turns, a.railGlass, a.railShown)
			})
			panel()
		}
	})
}

// watchStrip is what is over the picture, beside the window's own buttons:
// with the panel closed the way back and the title alone. It returns true when
// navigation dismissed the page, so its released media never gets another stage
// or subtitle overlay in the same frame.
func (a *app) watchStrip(c *ui.Context, v watchPage, at watchPlace, w, title float32, beside, details bool) bool {
	leftPage := false
	left, right := brandBarLeft(), w-at.left-at.w
	if !beside {
		right = watchEdge
		if !a.splitHorizontal() {
			right += windowTitleBarRight(c)
		}
	}
	const icons = 3*(iconLG+16) + 2*2 + 8
	// The search is there where it leaves the title 200 points.
	searchW := min(320, videoSearchWidth(w-left-right-2*(panelBarH+8)-icons-8-onOff[float32](title > 0.5, 200, 24)))
	ui.Row(c.Key("watch-toolbar")).Absolute().Top(0).Left(0).Right(right).Height(topBarHeight).Padding(0, 0, 0, left).Gap(8).AlignItems(ui.Center).ZIndex(30).DragWindow().Children(func() {
		if roundGlass(c.Key("watch-back"), iconBack, "返回").Clicked() {
			a.videoBack(false)
			leftPage = true
			return
		}
		roundGlass(c.Key("player-home"), iconHome, "首页").OnClick(a.playerHome)
		if title > 0.01 {
			rawText(c, v.title).FontSize(16).FontWeight(600).TextColor(pal.strong).TextShadow(0, 1, 8, ui.RGBA(0, 0, 0, 0.45)).
				SingleLine().Shrink(1).MinWidth(0).Margin(0, 0, 0, 6).Opacity(title).Tooltip(rawStr(v.title))
		}
		if !details {
			return // the picture alone: no search, no links
		}
		ui.Spacer(c)
		if searchW > 0 {
			search := ui.Row(c.Key("video-search")).Shrink(0)
			a.videoSearchField(search, c, searchW)
			floatGlass(c, search.Height(panelBarH).Radius(panelBarH/2).Padding(0, 8)).Border(0, ui.Transparent)
		}
		floatGlass(c, ui.Row(c.Key("watch-links")).Height(panelBarH).Radius(panelBarH/2).PaddingX(4).Gap(2).Shrink(0).AlignItems(ui.Center)).Children(func() {
			if iconButton(c.Key("watch-history"), iconHistory, iconLG, pal.text, "历史").Tooltip(tl("观看历史")).Clicked() {
				a.openHubHistory()
			}
			a.watchAccount(c)
			if iconButton(c.Key("watch-settings"), iconSettings, iconLG, pal.text, "设置").Tooltip(tl("设置")).Clicked() {
				a.pushPage(pageSettings)
			}
		})
	})
	return leftPage
}

// watchBarButton is an icon button of the watch bar: an iconLG glyph and its padding.
const watchBarButton = iconLG + 16

// watchToolbar is the bar over a creator's page, as what is over a video has.
// It returns true when navigation dismissed the page.
func (a *app) watchToolbar(c *ui.Context, title string) bool {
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
	if iconButton(c.Key("watch-account"), iconUser, iconLG, pal.text, label).Tooltip(tl(label)).Clicked() {
		if signedIn {
			a.pushPage(account)
		} else {
			login()
		}
	}
}

// watchInfo is what is told about the video, under its controls: h of it shows.
func (a *app) watchInfo(c *ui.Context, v watchPage, at watchPlace, h, alpha float32, brief bool) {
	foot := ui.Scroll(c.Key("watch-info:"+v.key)).Absolute().Left(at.left-watchInfoPad).Top(at.info-2).Width(at.w+2*watchInfoPad).Height(max(0, h+2)).
		TrackScroll(v.scroll).Padding(2, watchInfoPad, 14, watchInfoPad).Gap(8).AlignItems(ui.Stretch).Opacity(alpha)
	narrow := at.w < 575
	foot.Children(func() {
		if brief {
			a.watchByline(c, v, narrow)
			return
		}
		ui.Row(c.Key("watch-title")).Gap(16).AlignItems(ui.Center).MinHeight(32).Children(func() {
			rawText(c, v.title).FontSize(onOff[float32](narrow, 18, 21)).FontWeight(600).TextColor(pal.strong).TextShadow(0, 1, 8, watchTextShadow).
				SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(rawStr(v.title)).Selectable()
		})
		if v.notice != nil {
			v.notice()
		}
		a.watchByline(c, v, narrow)
		a.watchDesc(c, v)
	})
}

// watchByline is who made the video and what can be done with it.
func (a *app) watchByline(c *ui.Context, v watchPage, narrow bool) {
	if v.creator == "" && v.actions == nil && v.follow == nil {
		return
	}
	row := ui.Row(c.Key("watch-byline")).Gap(10).MinHeight(40).AlignItems(ui.Center)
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
				ui.Column(c).Gap(1).Shrink(1).MinWidth(0).Children(func() {
					rawText(c, v.creator).FontSize(14.5).FontWeight(600).TextColor(onOff(v.openCreator != nil && creator.Hovered(), white, pal.strong)).TextShadow(0, 1, 8, watchTextShadow).SingleLine()
					if v.byline != "" {
						ui.Text(c, tl(v.byline)).FontSize(12.5).TextColor(pal.muted).TextShadow(0, 1, 8, watchTextShadow).SingleLine()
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

// watchInfoPad keeps focus rings and shadows of what is in the column whole.
const watchInfoPad float32 = 6

var watchTextShadow = ui.RGBA(0, 0, 0, 0.4)

// watchDesc is a line about the video, which 展开 shows whole, the picture
// making room.
func (a *app) watchDesc(c *ui.Context, v watchPage) {
	desc, open := strings.TrimSpace(v.description), v.expanded
	if desc == "" && v.meta == "" {
		return
	}
	ui.Column(c.Key("watch-desc")).Gap(6).AlignItems(ui.Stretch).Label(tl("简介")).Children(func() {
		toggle := func() ui.Element {
			b := quietButton(c.Key("watch-desc:toggle"), nil, onOff(*open, "收起", "展开"), onOff(*open, "收起", "展开"), pal.strong).Shrink(0)
			if b.Clicked() {
				*open = !*open
				v.scroll.Y = 0
			}
			return b
		}
		if *open && desc != "" {
			if v.meta != "" {
				ui.Text(c, tl(v.meta)).FontSize(13).LineHeight(1.6).FontWeight(600).TextColor(pal.text).SingleLine()
			}
			a.descRuns(c, desc, 0)
			toggle().AlignSelf(ui.Start).Margin(0, 0, 0, -8)
			return
		}
		ui.Row(c.Key("watch-summary")).Gap(14).MinHeight(24).AlignItems(ui.Center).Children(func() {
			if v.meta != "" {
				ui.Text(c, tl(v.meta)).FontSize(13).TextColor(pal.text).TextShadow(0, 1, 8, watchTextShadow).SingleLine().Shrink(onOff[float32](desc == "", 1, 0)).MinWidth(0)
			}
			if desc == "" {
				return
			}
			text := a.descRuns(c, strings.Join(strings.Fields(desc), " "), 1).Shrink(1).MinWidth(0)
			ui.Spacer(c)
			if text.Truncated() || strings.Contains(desc, "\n") {
				toggle().Margin(0, -8, 0, 0)
			}
		})
	})
}

func watchAction(c *ui.Context, key string, icon *ui.SVG, label, text string, active, busy bool) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).Height(32).PaddingX(13).Gap(6).Radius(16).AlignItems(ui.Center).Disabled(busy).Label(tl(label)).Tooltip(tl(label))
	ink := pal.strong // what is on is filled
	btn.Background(onOff(btn.Hovered() || btn.Pressed(), pal.pillHoverBg, pal.pillBg)).Children(func() {
		ui.Icon(c, icon).Size(iconMD, iconMD).TextColor(ink)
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

// A watch tab supplies the list and, optionally, a composer below it.
type watchTab struct {
	id           int
	icon         *ui.SVG // on the rail; the AI's is its gem
	label, count string
	gem, busy    bool           // the AI's, and at work
	fit          func() float32 // preferred width of a text-only side panel
	body         func(in panelInsets)
	foot         func()
}

func (t watchTab) name() string { return strings.TrimSpace(t.label + " " + t.count) }

// watchCount is the number in a count of comments: some sources return a
// localized sentence instead.
func watchCount(count string) string {
	n := strings.FieldsFunc(count, func(r rune) bool { return !(r >= '0' && r <= '9' || strings.ContainsRune(".,万亿KkMm", r)) })
	for _, part := range n {
		if part[0] >= '0' && part[0] <= '9' {
			return part
		}
	}
	return ""
}

// watchPanel is the panel of a watch page. Beside the video it has no frame of
// its own: its list lies on what is around the picture, from the window's top
// to its bottom, and its tabs are the rail over it, which stays when the panel
// is closed. Under the video, and in a window the video fills, it is a
// floatPanel. The selected tab can disappear when an episode or its metadata
// changes.
func (a *app) watchPanel(c *ui.Context, width float32, v watchPage, tabs []watchTab, at int) {
	open, selected := v.open, v.selected
	defer func() { a.chat.open = *open && *selected == chatTabID }()
	w, h := a.roomSize(c)
	if *open && at >= 0 && (a.theater || a.commentsBelow) {
		tab := tabs[at]
		a.floatPanel(c, floatPanel{
			key: "watch-panel", width: width,
			over:       a.theater && !a.commentsBelow && !panelBeside(w, width),
			head:       func() { panelTabs(c, tabs, selected) },
			closeLabel: "收起侧栏",
			close:      func() { *open = false },
			body:       tab.body,
			foot:       tab.foot,
		})
		return
	}
	if *open && at >= 0 {
		tab := tabs[at]
		panel := ui.Column(c.Key("watch-panel")).Absolute().Top(0).Right(0).Bottom(0).Width(width).MinHeight(0).AlignItems(ui.Stretch).
			Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, X: 24}, Exit: &ui.Motion{Opacity: 0, X: 24}}).
			HandleInput(func(ev ui.InputEvent) bool { a.railScroll.under(ev, a.clockNow()); return false })
		footH := ui.Local(panel, "foot", func() float32 { return 60 })
		panel.Children(func() {
			in := panelInsets{top: 14, bottom: 16}
			if !a.splitHorizontal() && windowTitleBarRight(c) > 0 {
				in.top = topBarHeight
			}
			if tab.foot != nil {
				in.bottom = *footH + panelPad
			}
			ui.Column(c.Key(tab.id)).Fill().MinHeight(0).AlignItems(ui.Stretch).Children(func() { tab.body(in) })
			if tab.foot != nil {
				foot := ui.Column(c.Key("panel-foot")).Absolute().Left(0).Right(0).Bottom(0).Padding(panelPad, 14, 14, panelPad).AlignItems(ui.Center).PassThrough()
				foot.Children(tab.foot)
				if h := foot.Bounds().H; h > 0 {
					measured(c, footH, h)
				}
			}
		})
	}
	a.watchRail(c, h, tabs, open, selected)
}

const (
	// watchRailBack is how long after the panel was last scrolled its rail
	// comes back.
	watchRailBack = 450 * time.Millisecond
	// watchRailStays is how long it is scrolled before the rail goes, and
	// watchRailCalls how far the pointer moves to have it back meanwhile.
	watchRailStays = 500 * time.Millisecond
	watchRailCalls = 12

	watchRailGapY float32 = 10
	watchLabelMax float32 = 400 // more than a tab's name takes
)

// watchRail is the panel's tabs as round buttons of glass at the window's right
// edge, over what the panel lists,
// each unfolding to its name under the pointer. The chosen one closes the
// panel, any other opens it. With the panel closed it comes and goes with the
// controls (followRail).
func (a *app) watchRail(c *ui.Context, h float32, tabs []watchTab, open *bool, selected *int) {
	n := float32(len(tabs))
	height := n*watchRailW + (n-1)*watchRailGapY
	top := max(watchTop, min(h*0.43-height/2, h-height-120))
	rail := ui.Column(c.Key("watch-rail")).Role(ui.RoleTabList).Absolute().Right(watchRailGap).Top(top).Gap(watchRailGapY).AlignItems(ui.End).ZIndex(35)
	away := !*open && a.railIdle
	if left := a.railScroll.away.Sub(a.clockNow()); *open && left > 0 {
		away = true
		c.After(left)
	}
	shown := rail.AnimateTo("shown", onOff[float32](away, 0, 1), ui.Animation{Duration: 160 * time.Millisecond})
	rail.Opacity(shown)
	if !c.Preferences().ReduceMotion {
		rail.Translate(28*(1-shown), 0)
	}
	if away {
		rail.PassThrough() // and its buttons: what is scrolled is under them
	} else if *open {
		rail.HandleInput(func(ev ui.InputEvent) bool { return a.railScroll.on(ev, a.clockNow()) })
	}
	a.railShown, a.railGlass = shown, a.railGlass[:0]
	held := rail.Hovered()
	rail.Children(func() {
		for _, tab := range tabs {
			b := railButton(c.Key(tab.id), tab, *open && *selected == tab.id, railEnd)
			if away {
				b.PassThrough()
			}
			held = held || b.FocusVisible()
			a.railGlass = append(a.railGlass, b)
			if b.Clicked() {
				if *open && *selected == tab.id {
					*open = false
				} else {
					*open, *selected = true, tab.id
				}
				if *open && tab.id == chatTabID {
					a.chatLook()
					a.chat.focus = true
				}
			}
		}
	})
	if a.railHUD.overlayHovered && !held {
		c.After(controlsHideAfter)
	}
	a.railHUD.overlayHovered = held
}

// railScroll has the rail make way for what is scrolled under it: not at once,
// as who scrolls a little may be about to press a button, and no longer once
// the pointer goes for one, though what was scrolled may still glide.
type railScroll struct {
	since, last time.Time // of the scrolling: when it began and went on
	away        time.Time // until when the rail is
	x, y        float32   // where the pointer was as it began
	placed      bool      // it is known
}

// under is told of the input to what is under the rail.
func (s *railScroll) under(ev ui.InputEvent, now time.Time) {
	if ev.Kind != ui.InputScroll || ev.DY == 0 {
		return
	}
	if now.Sub(s.last) > watchRailBack {
		s.since, s.placed = now, false
	}
	s.last = now
	if now.Sub(s.since) >= watchRailStays {
		s.away = now.Add(watchRailBack)
	}
}

// on is told of the input to the rail, and whether it is to have it: scrolled
// from there, what is under it is meant, which has the rest once the rail is
// away, but for the glide of what was scrolled before the pointer came.
func (s *railScroll) on(ev ui.InputEvent, now time.Time) bool {
	if ev.Kind != ui.InputScroll || ev.DY == 0 {
		return false
	}
	if !ev.Momentum {
		*s = railScroll{since: now.Add(-watchRailStays), last: now, away: now.Add(watchRailBack)}
	}
	return true
}

// follow has the rail back as the pointer moves, while there is scrolling.
func (s *railScroll) follow(page ui.Element, now time.Time) {
	if s.last.IsZero() || now.Sub(s.last) > watchRailBack {
		return
	}
	x, y, _ := page.PointerPosition()
	if !s.placed {
		s.x, s.y, s.placed = x, y, true
	}
	if math.Hypot(float64(x-s.x), float64(y-s.y)) >= watchRailCalls {
		s.x, s.y, s.since, s.away = x, y, now, time.Time{}
	}
}

// followRail hides the rail of a closed panel once the pointer has rested, by
// the rule of the controls (stageHUD) but for all of the page: the rail is off
// the picture, whose controls go as the pointer leaves it. It stays while they
// do, as when paused, and under the pointer or the keyboard's focus.
func (a *app) followRail(c *ui.Context, page ui.Element, key string, open bool) {
	if open {
		a.railHUD, a.railIdle = stageHUD{}, false
		a.railScroll.follow(page, a.clockNow())
		return
	}
	x, y, over := page.PointerPosition()
	show, hideIn := a.railHUD.want(key, c.Now(), x, y, over, a.railHUD.overlayHovered || a.chat.stage.alpha > 0.99)
	if hideIn > 0 {
		c.After(hideIn)
	}
	a.railIdle = !show
}

// railSide is the edge of the window that a rail is at. Its buttons unfold away
// from it.
type railSide uint8

const (
	railEnd railSide = iota
	railStart
)

// railButton is a round button of glass over what a page lists, beside a video
// and on the home page. It unfolds to its name under the pointer.
func railButton(c *ui.Context, tab watchTab, on bool, side railSide) ui.Element {
	b := ui.ButtonBase(c).Role(ui.RoleTab).AccessSelected(on).Label(tl(tab.name())).FocusRing(true).
		Row().Height(watchRailW).MinWidth(watchRailW).Radius(watchRailW / 2).Justify(onOff(side == railEnd, ui.End, ui.Start)).AlignItems(ui.Center)
	out := b.Hovered() || b.FocusVisible()
	fill, tint := watchOnFill, watchRailGlass
	ink := onOff(on, watchOnInk, pal.strong)
	if !pal.dark { // the home page's: a video's page is always dark
		fill, tint = pal.strong, pal.floatTint
		ink = onOff(on, pal.bg, pal.strong)
	}
	if c.Preferences().ReduceTransparency {
		b.Background(onOff(on, fill, pal.popover))
	} else {
		b.Material(glass.Glass{Style: glass.Clear, Tint: onOff(on, fill, tint)})
	}
	b.Shadow(0, 0, 0, 1, watchGlow.Alpha(0.16)).Shadow(0, 0, 14, 0, watchGlow.Alpha(onOff[float32](out, 0.4, 0.2))).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, 0.28))
	labelW := ui.Local(b, "label", func() float32 { return float32(len([]rune(tab.name())))*15 + 4 })
	room := b.AnimateTo("out", onOff(out, *labelW+18, 0), snappy)
	name := func() {
		if room <= 0.5 {
			return
		}
		ui.Box(c.Key("label")).Width(room).Height(watchRailW).Clip().PassThrough().Children(func() {
			// Whole in a room of its own: cut to what is unfolded so far, its
			// width would hold back what the button unfolds to.
			whole := ui.Row(c.Key("whole")).Absolute().Top(0).Width(watchLabelMax).PassThrough()
			if side == railEnd {
				whole.Right(0).Justify(ui.End)
			} else {
				whole.Left(0)
			}
			whole.Children(func() {
				text := ui.Text(c, tl(tab.name())).Shrink(0).Height(watchRailW).LineHeight(watchRailW / 14).FontSize(14).FontWeight(600).TextColor(ink).SingleLine().Opacity(min(1, room / *labelW))
				if w := text.Bounds().W; w > 0 {
					measured(c, labelW, w)
				}
			})
		})
	}
	return b.Children(func() {
		if side == railEnd {
			name()
		}
		ui.Box(c.Key("icon")).Size(watchRailW, watchRailW).Shrink(0).Center().PassThrough().Children(func() {
			if tab.gem {
				gem(c, iconRail, on || out, tab.busy && !on)
				return
			}
			pressedIcon(c, b, tab.icon, iconRail).TextColor(ink)
		})
		if side == railStart {
			name()
		}
	})
}

// watchFlat is el as glass over what the system draws around a picture, which
// is blurred already: tinted, and lit at its rim.
func watchFlat(el ui.Element) ui.Element {
	return el.Background(watchRailTint).InsetShadow(0, 1, 1, 0, white.Alpha(0.3)).InsetShadow(0, 0, 0, 1, white.Alpha(0.1))
}

// What floats over what is around a picture, whatever colors that has.
var (
	watchOnFill   = ui.Hex("#f1f3f6")
	watchOnInk    = ui.Hex("#14161a")
	watchRailTint = ui.RGBA(26, 28, 38, 0.58)
	// Clearer: what the panel lists goes on under the rail.
	watchRailGlass = ui.RGBA(26, 28, 38, 0.5)
	watchGlow      = ui.RGB(150, 165, 255)
)

func watchComment(c *ui.Context, key string, avatar, content func()) {
	ui.Row(c.Key(key)).Padding(11, cmPadX).Gap(cmGap).AlignItems(ui.Start).Children(func() {
		avatar()
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(content)
	})
}

// watchThread is the replies under a comment.
func watchThread(c *ui.Context, key string, replies func()) {
	ui.Column(c.Key(key)).Margin(4, 0, 0, 0).Padding(12, 12, 6, 12).Gap(12).Radius(16).Background(pal.hover).Children(replies)
}

// watchReply is one of them.
func watchReply(c *ui.Context, key string, avatar, content func()) {
	ui.Row(c.Key(key)).Gap(10).AlignItems(ui.Start).Children(func() {
		avatar()
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(content)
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
	if quietButton(c.Key(key), nil, "回复评论", "回复", pal.muted).Disabled(cc.cmSending).Clicked() {
		cc.cmReplyRoot, cc.cmReplyParent, cc.cmReplyToName = root, parent, author
		cc.cmWantFocus = true
	}
}

func (cc *commentComposer[ID]) drawComposer(c *ui.Context, key string, post func()) {
	var zero ID
	v := composer{
		key: key, hint: "发一条友善的评论…", label: "评论输入框", send: "发布",
		draft: &cc.cmDraft, field: &cc.cmInputBox, focus: &cc.cmWantFocus, sending: cc.cmSending, submit: post,
	}
	if cc.cmReplyRoot != zero {
		v.hint = "写下回复内容…"
		v.over = func() {
			ui.Row(c.Key("reply")).Padding(0, 0, 0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				name := cmp.Or(strings.TrimPrefix(cc.cmReplyToName, "@"), "用户")
				ui.Text(c, tl("回复 @"+name)).FontSize(12).FontWeight(600).TextColor(pal.accent).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("cancel"), iconClose, iconXS, pal.muted, "取消回复").FocusRing(true).Disabled(cc.cmSending).Clicked() {
					cc.cancelReply()
				}
			})
		}
	}
	v.draw(c)
}
