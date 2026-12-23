package app

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// The library and each site's own pages lay their lists under the same
// floating controls. Only the provider owns its navigation stack and feeds.

const (
	homeInset   float32 = 20 // from the window's edges to the covers
	homeSearchW float32 = 380
	homeBottom  float32 = 24 // under what floats at the bottom
	// homeRoom is what a list leaves under its last row for the AI's gem.
	homeRoom = homeBottom + watchRailW + 16
)

type homeTab uint8

const (
	homeNone homeTab = iota
	homeFeed
	homeSaved
	homeHistory
	homeDownloads
	homeResults
	homeChannel // a site's own feeds, search and creators
)

// homeState is of the home page's own controls. Each tab's list and query are
// with what they show.
type homeState struct {
	search    homeTab // the tab whose search button is unfolded
	focus     bool    // its field takes the focus
	filter    ui.Handle
	source    ui.Handle // anchor for the platform menu
	searchBox ui.Handle // outside of the unfolded field, for its suggestions
	downloads ui.ListState
}

// homeTab is the tab on show, homeNone away from the home page.
func (a *app) homeTab() homeTab {
	if a.contentPage() == 0 && !a.bijouHomeOpen && !a.videoRoot() && !a.showsPlayer() && !a.theater {
		return homeChannel
	}
	if a.splitSources {
		return homeNone
	}
	switch a.contentPage() {
	case pageYTDownloads:
		return homeDownloads
	case pageHub:
		return onOff(a.hubUI.mode == hubPanelHistory, homeHistory, homeResults)
	case 0:
		switch {
		case a.favoritesOpen():
			return homeSaved
		case a.videoRoot():
			return homeFeed
		}
	}
	return homeNone
}

// homeTitle names the page that the first entry of every navigation opens.
func (a *app) homeTitle() string {
	return onOff(a.splitSources, "继续观看", "主页")
}

func (a *app) homeIcon() *ui.SVG {
	return onOff(a.splitSources, iconPlayNow, iconHome)
}

// openHome goes to the feed, or to Up Next while sources are separate.
func (a *app) openHome() {
	if a.splitSources {
		a.openBijouHome()
		return
	}
	a.hubCheckpointActive()
	a.leaveLibraryPage()
	a.closeFavorites()
	if !a.videoRoot() {
		a.openVideos(a.mode)
	}
}

func (a *app) closeFavorites() {
	if a.favoritesOpen() {
		a.bijouHomeOpen, a.hubUI.favorites.open = false, false
	}
}

// homeQuery is the text that narrows tab's list in place; nil for the feed,
// whose search asks the sites.
func (a *app) homeQuery(tab homeTab) *string {
	switch tab {
	case homeSaved:
		return &a.hubUI.favorites.query
	case homeHistory:
		return &a.hubUI.historyQuery
	}
	return nil
}

// homeSearching reports whether the search shows. A list that is narrowed
// always says by what.
func (a *app) homeSearching(tab homeTab) bool {
	q := a.homeQuery(tab)
	return a.home.search == tab || q != nil && *q != ""
}

func (a *app) homeCloseSearch(tab homeTab) {
	a.home.search = homeNone
	q := &a.query // of the feed's, which a video's page would show too
	if local := a.homeQuery(tab); local != nil {
		q = local
	}
	*q = ""
}

func (a *app) homeView(c *ui.Context, tab homeTab) {
	w, h := c.Size()
	a.mainVideo.background(c, pal.bg)
	ui.Column(c.Key("home")).Fill().Background(pal.bg).Children(func() {
		switch tab {
		case homeChannel:
			if a.mode == modeBili {
				a.biliBrowse(c, a.ensureBili())
			} else {
				a.ytBrowse(c, a.ensureYT())
			}
		case homeResults:
			a.hubResults(c, w)
		case homeFeed:
			a.homeFeedList(c, w)
		case homeSaved:
			a.homeSavedList(c, w)
		case homeHistory:
			a.homeHistoryList(c, w)
		case homeDownloads:
			a.homeDownloadsList(c, w)
		}
	})
	// A card can already have left the list and released its search state.
	if a.homeTab() != tab {
		return
	}
	a.homeTop(c, tab, w)
	if a.homeTab() == tab {
		a.homeNav(c, tab, h)
	}
}

func homeWindow(c *ui.Context) {
	// The covers reach the top edge: a strip of it still moves the window.
	ui.Box(c.Key("home-drag")).Absolute().Top(0).Left(0).Right(0).Height(watchRailGap).ZIndex(33).DragWindow()
	if at := homeLights(c); at.W > 0 {
		floatGlass(c, ui.Box(c.Key("home-lights")).Absolute().Left(at.X).Top(at.Y).Width(at.W).Height(at.H).Radius(at.H/2).ZIndex(33).DragWindow())
	}
}

// homeTop is what floats along the window's top edge.
func (a *app) homeTop(c *ui.Context, tab homeTab, w float32) {
	homeWindow(c)
	right := watchRailGap + windowTitleBarRight(c)
	left := homeLeft(c)
	// At large zoom the row would extend above the window. Fit it to the
	// native controls, keeping both ends anchored and the focus ring visible.
	line := homeLine(c)
	scale := min(1, (line-2/c.Zoom())/(watchRailW/2))
	room := (w - left - right) / scale
	tight := a.showUpdatePill() && room < 900
	ui.Row(c.Key("home-top")).Absolute().Top(line-watchRailW/2).Left(left).Width(room).Height(watchRailW).
		TransformOrigin(0, 0.5).Scale(scale, scale).Gap(railButtonGap).
		AlignItems(ui.Center).ZIndex(35).PassThrough().Children(func() {
		if tab == homeResults || tab == homeChannel && a.channelNested() || tab != homeChannel && a.homeOverPlayer() {
			if roundGlass(c.Key("home-back"), iconBack, "返回").Clicked() {
				switch {
				case tab == homeChannel:
					a.videoBack(false)
				case a.currentPage() != 0:
					a.backPage()
				default:
					a.closeFavorites()
				}
				return
			}
		}
		if tab == homeChannel {
			if roundGlass(c.Key("channel-home"), a.homeIcon(), a.homeTitle()).Clicked() {
				a.openHome()
				return
			}
			a.channelTools(c, room)
		}
		if tab == homeResults {
			a.hubOrder(c)
		}
		ui.Spacer(c)
		if a.showUpdatePill() {
			floatGlass(c, ui.Box(c.Key("home-update")).Radius(16).Shrink(0)).Children(func() { a.updatePill(c) })
		}
		switch {
		case tab == homeDownloads:
		case tab == homeResults:
			a.hubResultField(c, min(homeSearchW, room*0.52))
		case a.homeSearching(tab):
			width := min(homeSearchW, room)
			if tab == homeChannel {
				width = min(width, room*onOff[float32](tight, 0.31, 0.40))
			}
			a.homeSearch(c, tab, width)
		default:
			if tab == homeChannel {
				a.watchLinks(c)
				if q := a.channelQuery(); q != "" {
					if channelQueryButton(c, q, onOff[float32](tight, 120, 200)).Clicked() {
						a.query, a.home.search, a.home.focus = q, tab, true
					}
					return
				}
			}
			if railButton(c.Key("home-search-button"), watchTab{icon: iconSearch, label: "搜索"}, false, railEnd).Role(ui.RoleButton).Shrink(0).Clicked() {
				a.home.search, a.home.focus = tab, true
			}
		}
	})
}

// AppKit insets the 14-point traffic lights equally from the top and
// left. The controls and the sharing badge keep their size at any zoom.
func homeLights(c *ui.Context) ui.Rect {
	bar := c.TitleBar()
	diameter, pad := 14/c.Zoom(), 6/c.Zoom()
	if bar.Left <= 0 || bar.Bottom < diameter {
		return ui.Rect{}
	}
	inset := bar.Bottom - diameter - pad
	return ui.Rect{X: inset, Y: inset, W: bar.Left + pad - inset, H: diameter + 2*pad}
}

// A row starting at the window's top centers on the native buttons.
// In full screen and with right-hand caption buttons keep its usual height.
func windowBarHeight(c *ui.Context, fallback float32) float32 {
	if at := homeLights(c); at.W > 0 {
		return 2*at.Y + at.H
	}
	return fallback
}

func homeLine(c *ui.Context) float32 {
	return windowBarHeight(c, 2*watchRailGap+watchRailW) / 2
}

// homeLeft is where the window's top edge is free, right of its buttons.
func homeLeft(c *ui.Context) float32 {
	if at := homeLights(c); at.W > 0 {
		return at.X + at.W + railButtonGap
	}
	return homeInset
}

// homeOverPlayer reports whether a tab was opened over what plays, which a
// button then leads back to.
func (a *app) homeOverPlayer() bool { return a.longVideoPlaying() || a.biliLivePlaying() }

// homeSearch is the field that the search button unfolds into, to the left:
// the feed's asks the sites, any other tab's narrows its list.
func (a *app) homeSearch(c *ui.Context, tab homeTab, width float32) {
	shell := ui.Row(c.Key("home-search")).Shrink(0).Height(watchRailW).Radius(watchRailW/2).Clip().Padding(0, 6).AlignItems(ui.Center)
	if a.home.focus && shell.Bounds().W == 0 {
		shell.Jump("w", watchRailW)
	}
	floatGlass(c, shell.Width(shell.AnimateTo("w", width, snappy))).Children(func() {
		const closeW = iconMD + 16
		row, input := ui.Row(c.Key("field")).Shrink(1), &a.videos.search
		if q := a.homeQuery(tab); q != nil {
			input = &a.home.filter
			was := *q
			libraryFilterField(c, row.Width(width-12-closeW), q, onOff(tab == homeSaved, "搜索收藏", "搜索观看历史")).Bind(input)
			if was != "" && *q == "" {
				a.home.search = tab // emptied, it stays for what is typed next
			}
		} else if tab == homeChannel {
			shell.Bind(&a.home.searchBox)
			a.channelSearchField(c, row, width-12-closeW)
		} else {
			a.videoSearchField(row, c, width-12-closeW)
		}
		row.Background(ui.Transparent).Border(0, ui.Transparent)
		if iconButton(c.Key("home-search-close"), iconNext, iconMD, pal.muted, "收起搜索").Shrink(0).FocusRing(true).Tooltip(tl("收起搜索")).Clicked() {
			a.homeCloseSearch(tab)
		}
		if a.home.focus {
			a.home.focus = false
			c.Resolve(*input).Focus()
		}
	})
}

// homeRail leaves the gaps between buttons open to the covers underneath.
func homeRail(c *ui.Context, h float32, count int, buttons func()) {
	n := float32(count)
	gap := min(railButtonGap, max(2, (h-2*homeRoom-n*watchRailW)/max(1, n-1)))
	height := n*watchRailW + (n-1)*gap
	ui.Column(c).Role(ui.RoleTabList).Absolute().Left(watchRailGap).Top((h - height) / 2).Gap(gap).
		AlignItems(ui.Start).ZIndex(35).PassThrough().Children(buttons)
}

func (a *app) homeNav(c *ui.Context, tab homeTab, h float32) {
	if tab == homeChannel {
		a.channelNav(c, h)
	} else {
		tabs := []struct {
			tab   homeTab
			icon  *ui.SVG
			label string
			open  func()
		}{
			{homeFeed, iconHome, "主页", a.openHome},
			{homeSaved, iconBookmark, favoritesTitle(), a.openFavorites},
			{homeHistory, iconHistory, "历史", a.openHubHistory},
			{homeDownloads, iconDownload, onOff(uiEnglish.Load(), "Downloads", "下载"), a.openActiveDownloads},
		}
		homeRail(c.Key("home-nav"), h, len(tabs), func() {
			for i, t := range tabs {
				if !railButton(c.Key(i), watchTab{icon: t.icon, label: t.label}, tab == t.tab, railStart).Clicked() {
					continue
				}
				if tab == t.tab {
					a.homeAgain(tab)
					continue
				}
				a.home.search = homeNone
				t.open()
			}
		})
	}
	more := railButton(c.Key("home-more"), watchTab{icon: iconMore, label: "更多"}, false, railStart).Role(ui.RoleButton).
		Absolute().Left(watchRailGap).Bottom(homeBottom).ZIndex(35)
	more.Menu(func(m *ui.Menu) { a.homeMenu(m, tab) })
	if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
		ui.Box(c.Key("home-more-dot")).Absolute().Left(watchRailGap+watchRailW-11).Bottom(homeBottom+watchRailW-11).Size(8, 8).Radius(4).
			Background(pal.accent).ZIndex(36).PassThrough()
	}
}

// homeAgain is a press on the tab already on show: back to its first row, and
// from there, for what the sites tell, the latest.
func (a *app) homeAgain(tab homeTab) {
	switch tab {
	case homeFeed:
		a.videos.list = ui.ListState{}
		a.videos.refresh = true
	case homeSaved:
		a.hubUI.favorites.list = ui.ListState{}
	case homeHistory:
		a.hubUI.list = ui.ListState{}
	}
}

func (a *app) homeMenu(m *ui.Menu, tab homeTab) {
	switch tab {
	case homeChannel:
		if m.Item(tl(favoritesTitle())).Chosen() {
			a.openFavorites()
		}
		if m.Item(tl("下载列表")).Chosen() {
			a.openActiveDownloads()
		}
		if m.Item(tl(onOff(a.sidebarCollapsed, "显示侧栏", "隐藏侧栏"))).Chosen() {
			a.toggleSidebar()
		}
		m.Separator()
	case homeFeed:
		if m.Item(tl("刷新")).Chosen() {
			a.homeAgain(homeFeed)
		}
		m.Separator()
	case homeHistory:
		if m.Item(tl("刷新历史")).Chosen() {
			a.refreshHubHistory()
		}
		m.Separator()
	}
	for _, ch := range a.modes.shown() {
		if m.Item(tl(sourceLabel(ch))).Chosen() {
			a.bijouHomeOpen = false
			a.openChannel(ch)
		}
	}
	m.Separator()
	if m.Item(tl(onOff(pal.dark, "切换浅色主题", "切换深色主题"))).Chosen() {
		a.toggleOrbitTheme()
	}
	if m.Item(tl(onOff(a.alwaysOnTop, "取消置顶", "窗口置顶"))).Chosen() {
		a.toggleAlwaysOnTop()
	}
	m.Submenu(tl("窗口透明度"), a.opacityMenu)
	if m.Item(tl("设置")).Chosen() {
		a.pushPage(pageSettings)
	}
}

// homeGrid is the covers' columns, five in a window of the default width.
func homeGrid(width float32) pageGrid {
	return homeGridSize(width, 212, 8)
}

func homeGridSize(width, minCard float32, limit int) pageGrid {
	inset := max(homeInset, (width-2400)/2)
	cols := int((width - 2*inset + gridGap) / (minCard + gridGap))
	return pageGrid{cols: max(1, min(limit, cols)), inset: inset, full: true}
}

// homeList is a list that fills the window, under all that floats over it.
func homeList(l ui.Element, top float32) ui.Element {
	return l.Grow(1).MinHeight(0).Padding(top, 0, homeRoom, 0).ScrollbarInsets(watchRailGap+watchRailW, 0, homeRoom, 0)
}

func (a *app) homeFeedList(c *ui.Context, w float32) {
	refresh := a.videos.refresh
	a.videos.refresh = false
	batch := a.videoFeed(refresh)
	g := homeGrid(w)
	a.videoGridIn(c, batch, &a.videos.list, g)
}

// Keep the same rows in place while the first page is loading.
func (g pageGrid) loading(c *ui.Context, ratio float32) {
	_, h := c.Size()
	top := onOff(g.head == nil, homeInset, watchRailGap)
	ui.Column(c.Key("home-loading")).Grow(1).MinHeight(0).Clip().Padding(top, 0, 0, 0).Role(ui.RoleStatus).Label(tl("正在载入…")).Children(func() {
		if g.head != nil {
			g.head()
		}
		for row := range int(h/160) + 1 {
			g.row(c, row*g.cols, (row+1)*g.cols, func(i int) ui.Element {
				return ui.Column(c.Key(i)).AlignItems(ui.Stretch).Gap(9).Children(func() {
					ui.Box(c).AspectRatio(ratio).Radius(12).Background(pal.well)
					ui.Box(c).Height(9).Radius(4).Background(pal.well)
					ui.Box(c).Height(9).Radius(4).Background(pal.well).WidthPercent(58)
				})
			})
		}
	})
}

// homeCard is a video of the home page: its cover, and under it the title and
// a line with who made it and how long it is.
func (a *app) homeCard(c *ui.Context, it hub.Item) ui.Element {
	return a.homeCardSaying(c, it, hubItemSub(it))
}

func (a *app) homeCardSaying(c *ui.Context, it hub.Item, sub string) ui.Element {
	it = a.withProgress(it)
	title := hubItemTitle(it)
	b := homeCardButton(c, title).Description(tl(sourceLabel(hubSourceMode(it.Source))))
	if b.Hovered() && it.Source == hub.Bili && !it.Live && a.bili != nil {
		a.bili.hoverVideo(c, it.ID, it.Ref)
	}
	b.Children(func() {
		a.homeCover(c, b, it, false, func() { videoCardSource(c, it.Source) })
		homeCardText(c, title, sub, cardDuration(it))
	})
	if b.Clicked() {
		a.hubOpenItem(it)
	}
	return b
}

func cardDuration(it hub.Item) string {
	if it.Live {
		return "直播"
	}
	if it.Duration > 0 {
		return formatClock(it.Duration)
	}
	return ""
}

func homeCardButton(c *ui.Context, title string) ui.Element {
	return ui.ButtonBase(c).Column().Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Gap(9).Radius(12).FocusRing(true).Label(rawStr(title))
}

func homePicture(c *ui.Context, b ui.Element, ratio float32) ui.Element {
	return ui.Box(c.Key("cover")).AspectRatio(ratio).Radius(12).Clip().Background(pal.well).
		AnimatePose(bijouCardPose(c, b.Hovered(), b.Pressed()), snappy)
}

func homeCoverURL(src hub.Source, url string) string {
	if src == hub.Bili {
		return bili.ResizeImageURL(url, 672, 378)
	}
	return url
}

// A related video or season may already be on screen in a different size.
func (b *biliApp) poster(url string) *picture {
	if b == nil || b.img == nil || url == "" {
		return nil
	}
	card := homeCoverURL(hub.Bili, url)
	for _, key := range []string{card, url, bili.ResizeImageURL(url, 384, 216), bili.ResizeImageURL(url, 360, 480)} {
		if p := b.img.m[key]; p != nil && p.bmp != nil {
			return b.img.picture(key, key, coverEdge, false)
		}
	}
	return b.img.picture(card, card, coverEdge, false)
}

func (a *app) homeCover(c *ui.Context, b ui.Element, it hub.Item, short bool, over func()) {
	cover := homePicture(c, b, 16.0/9.0)
	if short {
		cover.Background(ui.RGB(0, 0, 0))
	}
	cover.Children(func() {
		// Use the same thumbnail when a video moves between Home, its
		// channel and search. Keep the original URL on the playback item.
		url := homeCoverURL(it.Source, it.Cover)
		if bmp := a.hubCover(it.Source, url, coverEdge); bmp != nil {
			ui.Image(c, bmp).Fill().Fit(onOff(short, ui.Contain, ui.Cover)).Transition(coverFade)
		}
		over()
		if seen := hubItemProgressFrac(it); seen > 0 && !it.Live {
			ui.Row(c.Key("seen")).Absolute().Left(0).Right(0).Bottom(0).Height(4).Background(ui.RGBA(0, 0, 0, 0.5)).Children(func() {
				ui.Box(c).Grow(seen).Height(4).Background(onOff(pal.dark, watchOnFill, pal.accent))
				if seen < 1 {
					ui.Box(c).Grow(1 - seen).Height(4)
				}
			})
		}
	})
}

func homeCardText(c *ui.Context, title, sub, end string) {
	ui.Column(c.Key("text")).Gap(3).AlignItems(ui.Stretch).Children(func() {
		homeCardTitle(c, title)
		if sub != "" || end != "" {
			homeCardMeta(c, sub, end, pal.muted)
		}
	})
}

func homeCardTitle(c *ui.Context, title string) {
	rawText(c, title).FontSize(13).LineHeight(18.0 / 13).FontWeight(600).TextColor(pal.strong).MaxLines(2)
}

func homeCardMeta(c *ui.Context, sub, end string, ink ui.Color) {
	ui.Row(c).Gap(8).MinHeight(18).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(sub)).FontSize(12).TextColor(ink).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ui.Text(c, tl(end)).FontSize(12).FontFeatures("tnum").TextColor(pal.muted).SingleLine().Shrink(0)
	})
}

// homeRemovable is a card with a button to take it off its list, which shows
// under the pointer or the keyboard's focus.
func (a *app) homeRemovable(c *ui.Context, it hub.Item, sub, label, tip string, remove func(hub.Item)) ui.Element {
	wrap := ui.Row(c).AlignItems(ui.Start)
	return wrap.Children(func() {
		a.homeCardSaying(c.Key("card"), it, sub)
		x := iconButton(c.Key("remove"), iconClose, iconSM, white, label).Absolute().Top(8).Right(8).FocusRing(true).Tooltip(tl(tip))
		x.Background(ui.RGBA(0, 0, 0, onOff[float32](x.Hovered(), 0.86, 0.64))).
			Opacity(onOff[float32](wrap.Hovered() || x.FocusVisible(), 1, 0))
		if x.Clicked() {
			remove(it)
		}
	})
}

// homeHead is the line at the top of a list, between the window's buttons and
// the search button, that scrolls away with it.
func (a *app) homeHead(c *ui.Context, children func()) {
	left := homeLeft(c)
	if a.homeOverPlayer() {
		left += panelBarH + railButtonGap
	}
	below := 2 * (watchRailGap + watchRailW/2 - homeLine(c)) // to be in line with the window's buttons
	ui.Row(c.Key("home-head")).Height(watchRailW).Padding(0, windowTitleBarRight(c)+watchRailGap+watchRailW+railButtonGap, below, left).
		Gap(6).AlignItems(ui.Center).DragWindow().Children(children)
}

// homeNothing is a list without a row, under its head.
func (a *app) homeNothing(c *ui.Context, head func(), icon *ui.SVG, title, hint string) {
	ui.Column(c.Key("home-nothing")).Fill().Padding(watchRailGap, 0, 0, 0).Children(func() {
		a.homeHead(c, head)
		homeEmpty(c, icon, title, hint)
	})
}

// homeRows is a list of g's rows under a line of controls.
func (a *app) homeRows(c *ui.Context, key string, list *ui.ListState, g pageGrid, count int, head func(), card func(int) ui.Element) {
	g.head = func() { a.homeHead(c, head) }
	g.list(c, key, list, count, card, nil, nil)
}

func homeEmpty(c *ui.Context, icon *ui.SVG, title, hint string) {
	ui.Column(c.Key("home-empty")).Grow(1).Center().Gap(10).Padding(0, 90).Children(func() {
		ui.Icon(c, icon).Size(iconDisplay, iconDisplay).TextColor(pal.faint)
		ui.Text(c, tl(title)).FontSize(17).FontWeight(600).TextColor(pal.strong).TextAlign(ui.Center)
		if hint != "" {
			ui.Text(c, tl(hint)).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center).MaxWidth(440)
		}
	})
}

func (a *app) homeSavedList(c *ui.Context, w float32) {
	rows, err := a.favorites.List()
	if len(rows) == 0 {
		homeEmpty(c, iconBookmark, onOff(err != nil, "无法读取收藏", "暂无收藏"), onOff(err != nil, "", "点击视频下方的「收藏」，就能在这里找到它。"))
		return
	}
	v := &a.hubUI.favorites
	indices := v.match(rows)
	head := func() { v.chips(c) }
	if len(indices) == 0 {
		a.homeNothing(c, head, iconSearch, "没有匹配的收藏", "")
		return
	}
	a.homeRows(c, "home-saved", &v.list, homeGrid(w), len(indices), head, func(i int) ui.Element {
		it := rows[indices[i]].Item
		a.hubEnsure(it.Source)
		return a.homeRemovable(c.Key(it.Key()), it, hubItemSub(it), "取消收藏", "取消收藏", func(it hub.Item) { a.setFavorite(it, false) })
	})
}

func (a *app) homeHistoryList(c *ui.Context, w float32) {
	u := &a.hubUI
	a.hubMatchHistory()
	head := func() {
		a.hubSourceChips(c)
		a.hubUnfinishedChip(c)
		ui.Spacer(c)
		if u.loading {
			ui.Text(c, tl("正在同步各站历史…")).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
		}
		a.hubClearControl(c)
	}
	var items []hub.Item
	for _, it := range u.matches.items {
		if (u.filter == "" || it.Source == u.filter) && (!u.unfinished || it.Unfinished()) {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		title, hint := a.hubHistoryNote()
		a.homeNothing(c, head, iconHistory, title, hint)
		return
	}
	now := time.Now()
	a.homeRows(c, "home-history", &u.list, homeGrid(w), len(items), head, func(i int) ui.Element {
		it := items[i]
		return a.homeRemovable(c.Key(gridCardKey{i, it.Key()}), it, joinMeta(hubItemSub(it), hubWatchedDay(it.WatchedAt, now)),
			"删除 "+hubItemTitle(it), "从观看历史删除", a.forgetHubItem)
	})
}

// hubWatchedDay is the day a card of the history says it was watched on.
func hubWatchedDay(t, now time.Time) string {
	if day := hubDay(t, now); day == "今天" || day == "昨天" {
		return day
	}
	when, _, _ := strings.Cut(hubWhen(t, now), " ")
	return when
}

func (a *app) homeDownloadsList(c *ui.Context, w float32) {
	jobs := slices.Clone(a.ensureYT().downloads)
	slices.Reverse(jobs)
	if len(jobs) == 0 {
		homeEmpty(c, iconDownload, "还没有下载任务", "")
		return
	}
	homeGrid(w).list(c, "home-downloads", &a.home.downloads, len(jobs), func(i int) ui.Element {
		return a.homeDownload(c.Key(jobs[i].Dst), jobs[i])
	}, nil, nil)
}

func (a *app) homeDownload(c *ui.Context, j *ytDownloadJob) ui.Element {
	it := hub.Item{Source: hub.YouTube, ID: j.VideoID, Title: j.Title, Cover: ytCoverURL(j.VideoID)}
	return ui.Column(c).AlignItems(ui.Stretch).Gap(6).Children(func() {
		ui.Row(c.Key("video")).Children(func() {
			b := homeCardButton(c.Key("card"), j.Title)
			b.Children(func() {
				a.homeCover(c, b, it, false, func() {})
				homeCardText(c, j.Title, filepath.Base(j.Dst), "")
			})
			if b.Clicked() {
				a.hubOpenItem(it)
			}
		})
		// Its button is at the end, clear of the tabs over the first column.
		ui.Row(c.Key("state")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(j.state())).FontSize(12).TextColor(pal.muted).MaxLines(2).Grow(1).Shrink(1).MinWidth(0)
			switch {
			case j.cancel != nil:
				if panelPill(c.Key("pause"), "暂停", false).Shrink(0).Clicked() {
					j.cancel()
				}
			case !j.Completed:
				if panelPill(c.Key("resume"), "继续下载", false).Shrink(0).Clicked() {
					a.ytRunDownload(j, nil)
				}
			}
		})
	})
}
