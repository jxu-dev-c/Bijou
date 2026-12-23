package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// The live room has its own width cap for the player and chat.
func biliPageInset(winW float32) float32 {
	return max(16, (winW-1500)/2)
}

func normalizeBiliGridDensity(raw string) string {
	switch d := strings.ToLower(strings.TrimSpace(raw)); d {
	case "large", "medium", "compact":
		return d
	}
	return ""
}

// With no override the Bilibili feed has exactly the library's columns.
func biliGridLayout(width float32, density string) pageGrid {
	switch density {
	case "large":
		return homeGridSize(width, 360, 3)
	case "medium":
		return homeGridSize(width, 280, 4)
	case "compact":
		return homeGridSize(width, 212, 5)
	}
	return homeGrid(width)
}

func (a *app) biliDensityButton(c *ui.Context) {
	icon := iconGrid
	switch a.biliGridDensity {
	case "medium":
		icon = iconGridMedium
	case "compact":
		icon = iconGridCompact
	}
	b := railButton(c.Key("density"), watchTab{icon: icon, label: "切换视图"}, false, railEnd).Role(ui.RoleButton).
		Absolute().Right(watchRailGap).Bottom(homeBottom + watchRailW + railButtonGap).ZIndex(35)
	b.Menu(func(m *ui.Menu) {
		for _, opt := range []struct{ key, label string }{{"", "自动"}, {"large", "大卡视图"}, {"medium", "标准视图"}, {"compact", "紧凑视图"}} {
			if m.Item(tl(opt.label)).Radio(a.biliGridDensity == opt.key).Chosen() {
				a.biliGridDensity = opt.key
			}
		}
	})
}

func (a *app) biliBrowse(c *ui.Context, b *biliApp) {
	a.biliEnsureActiveLoaded()
	if top := b.top(); top != nil {
		switch top.kind {
		case biliPageSpace:
			a.biliSpaceView(c, b, top)
		case biliPageSearch:
			a.biliSearchView(c, b, top)
		}
		return
	}
	switch b.root {
	case biliRootDynamic:
		a.biliDynamicView(c, b)
	case biliRootPopular:
		channelRefresh(c, "刷新热门", func() { a.biliLoadPopular(true) })
		a.biliVideoGrid(c, b, "popular", b.popular, "暂无热门视频", func() { a.biliLoadPopular(false) }, func() { a.biliLoadPopular(len(b.popular.items) == 0) })
	case biliRootRank:
		a.biliRankView(c, b)
	case biliRootPGC:
		a.biliPGCView(c, b)
	case biliRootLive:
		a.biliLiveLobbyView(c, b)
	case biliRootMine:
		a.biliMineView(c, b)
	default:
		l := b.homeList(b.partitionID)
		channelRefresh(c, "换一换", func() { a.biliRefreshHome(b.partitionID) })
		a.biliVideoGrid(c, b, fmt.Sprintf("home:%d", b.partitionID), l, "暂无推荐视频", func() { a.biliLoadHome(b.partitionID, false) }, func() { a.biliLoadHome(b.partitionID, len(l.items) == 0) })
	}
}

func (a *app) biliFilters(c *ui.Context, b *biliApp, compact bool) {
	if p := b.top(); p != nil {
		if p.kind == biliPageSearch {
			tabs := []string{"视频", "番剧/影视", "直播", "UP 主"}
			if tab := channelTabs(c, "搜索类型", p.searchTab, tabs, compact); tab != p.searchTab {
				p.searchTab = tab
				a.biliLoadActiveSearchTab(p, false)
			}
			if p.searchTab == biliSearchTabVideo {
				if order := biliSearchOrderBar(c, p.searchOrder); order != p.searchOrder {
					p.searchOrder = order
					a.biliLoadSearch(p, true)
				}
			}
		}
		return
	}
	switch b.root {
	case biliRootHome:
		biliPartition(c, "分区", bili.HomePartitions, b.partitionID, a.biliSelectPartition)
	case biliRootRank:
		biliPartition(c, "排行榜分区", bili.RankCategories, b.rankRID, a.biliSelectRank)
	case biliRootDynamic:
		if b.signedIn && b.dynamic != nil {
			a.biliDynamicFilters(c, b, compact)
		}
	case biliRootMine:
		if b.signedIn && b.mine != nil {
			a.biliMineFilters(c, b.mine, compact)
		}
	case biliRootPGC:
		a.biliPGCFilters(c, b, compact)
	}
}

func biliPartition(c *ui.Context, label string, parts []bili.Partition, current int, pick func(int)) {
	idx := max(0, slices.IndexFunc(parts, func(p bili.Partition) bool { return p.ID == current }))
	if next := channelPicker(c, label, idx, len(parts), func(i int) string { return parts[i].Name }, nil); next != idx {
		pick(parts[next].ID)
	}
}

func (a *app) biliRankView(c *ui.Context, b *biliApp) {
	l := b.rankList(b.rankRID)
	w, _ := c.Size()
	channelRefresh(c, "刷新", func() { a.biliLoadRank(b.rankRID) })
	homeGrid(w).feed(c, fmt.Sprintf("bili-rank-list:%d", b.rankRID), &l.list, len(l.items), gridFeed{
		loading: l.loading, loaded: l.loaded, empty: "暂无排行榜数据", err: l.err,
		showError: func() { a.channelError(c, "rank", l.err, func() { a.biliLoadRank(b.rankRID) }) },
	}, func(i int) ui.Element {
		v := l.items[i]
		return a.biliVideoCard(c.Key(gridCardKey{i, v.BVID}), b, v, i+1)
	})
}

// biliRankMedal is the color of the 排行榜 corner badge for idx: the top
// three in Bilibili's pink, orange and gold, the rest dark glass.
func biliRankMedal(idx int) ui.Color {
	switch idx {
	case 0:
		return pal.accent
	case 1:
		return ui.Hex("#ff9f43")
	case 2:
		return ui.Hex("#f5b82e")
	}
	return ui.RGBA(0, 0, 0, 0.62)
}

// Sorting stays with the results page, including when it is reached
// through the library instead of the channel's search field.
func biliSearchOrderBar(c *ui.Context, current bili.SearchOrder) bili.SearchOrder {
	orders := []bili.SearchOrder{bili.SearchDefault, bili.SearchMostPlayed, bili.SearchLatest, bili.SearchMostDanmaku}
	names := []string{"综合排序", "最多播放", "最新发布", "最多弹幕"}
	at := max(0, slices.Index(orders, current))
	return orders[channelPicker(c, "排序", at, len(orders), func(i int) string { return names[i] }, nil)]
}

func (a *app) biliSearchView(c *ui.Context, b *biliApp, p *biliPage) {
	channelRefresh(c, "刷新", func() { a.biliLoadActiveSearchTab(p, true) })
	switch p.searchTab {
	case biliSearchTabPGC:
		a.biliPGCGrid(c, b, "search-pgc:"+p.query, p.pgcResults, "没有找到相关番剧或影视", func() {
			a.biliLoadSearchPGC(p, false)
		}, func() {
			a.biliLoadSearchPGC(p, len(p.pgcResults.items) == 0)
		})
	case biliSearchTabLive:
		a.biliLiveRoomGrid(c, "search-live:"+p.query, p.liveResults, "没有找到相关直播间", func() {
			a.biliLoadSearchLive(p, false)
		}, func() {
			a.biliLoadSearchLive(p, len(p.liveResults.items) == 0)
		})
	case biliSearchTabUser:
		a.biliSearchUsersList(c, b, p)
	default:
		a.biliVideoGrid(c, b, "search:"+p.query, p.results, "没有找到相关 B 站视频", func() {
			a.biliLoadSearch(p, false)
		}, func() {
			a.biliLoadSearch(p, len(p.results.items) == 0)
		})
	}
}

func (a *app) biliSearchUsersList(c *ui.Context, b *biliApp, p *biliPage) {
	l := p.userResults
	if l == nil {
		return
	}
	w, _ := c.Size()
	homeGrid(w).feed(c, "bili-user-search:"+p.query, &l.list, len(l.items), gridFeed{
		loading: l.loading, loaded: l.loaded, hasMore: l.hasMore, more: func() { a.biliLoadSearchUsers(p, false) },
		err: l.err, empty: "没有找到相关 UP 主", showError: func() {
			a.channelError(c, "search-user", l.err, func() { a.biliLoadSearchUsers(p, len(l.items) == 0) })
		},
	}, func(i int) ui.Element {
		u := l.items[i]
		btn := homeCardButton(c.Key(u.MID), u.Name).AlignItems(ui.Center).Padding(48, 12, 10, 12)
		btn.Children(func() {
			a.biliAvatar(c, b, u.Avatar, u.Name, 80)
			rawText(c, u.Name).FontSize(15).FontWeight(600).TextColor(onOff(btn.Hovered(), pal.accent, pal.strong)).SingleLine()
			ui.Text(c, tl(fmt.Sprintf("粉丝 %s · 投稿 %d", biliCount(u.Fans), u.Videos))).FontSize(12).TextColor(pal.muted).SingleLine()
			if u.Sign != "" {
				rawText(c, u.Sign).FontSize(12).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(2)
			}
		})
		if btn.Clicked() {
			a.biliOpenSpace(u.MID, u.Name, u.Avatar)
		}
		return btn
	})
}

func (a *app) biliVideoGrid(c *ui.Context, b *biliApp, key string, l *biliVideoList, emptyText string, onMore, onRetry func()) {
	if l == nil {
		return
	}
	w, _ := c.Size()
	a.biliDensityButton(c)
	g := biliGridLayout(w, a.biliGridDensity)
	g.feed(c, "bili-grid:"+key, &l.list, len(l.items), gridFeed{
		loading: l.loading, loaded: l.loaded, hasMore: l.hasMore, more: onMore,
		err: l.err, empty: emptyText, showError: func() { a.channelError(c, key, l.err, onRetry) },
	}, func(i int) ui.Element {
		v := l.items[i]
		return a.biliVideoCard(c.Key(gridCardKey{i, biliFirstNonEmpty(v.BVID, v.Link)}), b, v, 0)
	})
}

// The ranking replaces the source mark. Statistics and quick save appear
// on hover so the image and the two lines below it stay as quiet as Home.
func (a *app) biliVideoCard(c *ui.Context, b *biliApp, v bili.Video, rank int) ui.Element {
	it := a.withProgress(biliFavorite(v))
	tile := channelVideo{item: it, end: cardDuration(it), tip: joinMeta(v.Owner.Name, biliFirstNonEmpty(ago(v.PubDate, time.Now()), v.PubText), v.TName)}
	tile.open = func() {
		if v.Link != "" {
			c.OpenURL(v.Link)
			return
		}
		if it.Progress > 0 && it.Ref != 0 {
			v.CID = it.Ref
		}
		a.biliOpenVideoAt(v, it.Progress)
	}
	if v.Owner.MID > 0 {
		tile.creator = func() { a.biliOpenSpace(v.Owner.MID, v.Owner.Name, v.Owner.Avatar) }
	}
	if v.Link == "" && v.BVID != "" {
		tile.hover = func() { b.hoverVideo(c, v.BVID, it.Ref) }
		tile.quick = func() ui.Element {
			saved := a.favorites.Has(hub.Bili, v.BVID)
			label := onOff(saved, "取消收藏", "收藏")
			save := roundGlass(c.Key("favorite"), onOff(saved, iconBookmarkFill, iconBookmark), label)
			if save.Clicked() {
				a.setFavorite(biliFavorite(v), !saved)
			}
			return save
		}
	}
	tile.overlay = func(hovered bool) {
		if rank > 0 {
			ui.Box(c).Absolute().Bottom(8).Right(8).MinWidth(26).Height(26).Radius(13).PaddingX(6).Center().Background(biliRankMedal(rank - 1)).PassThrough().Children(func() {
				rawText(c, fmt.Sprint(rank)).FontSize(13).FontWeight(700).TextColor(white)
			})
		} else {
			videoCardSource(c, hub.Bili)
		}
		if v.PayBadge != "" {
			ui.Box(c).Absolute().Left(8).Bottom(8).PassThrough().Children(func() { biliPayBadge(c, v.PayBadge) })
		}
		if hovered && v.PayBadge == "" {
			biliCoverStats(c, v, rank > 0)
		}
	}
	return a.channelCard(c, tile)
}

// biliPayBadge is bilibili.com's pink 充电专属 / 付费 label, on a card's
// cover or by a related video's name, so a video that stops after its
// preview is known before it is opened (#317); nothing for a free video.
func biliPayBadge(c *ui.Context, badge string) {
	if badge == "" {
		return
	}
	ui.Row(c).Height(20).PaddingX(6).Radius(4).AlignItems(ui.Center).
		Background(ui.Hex("#fb7299")).PassThrough().Children(func() {
		ui.Text(c, tl(badge)).FontSize(11).FontWeight(700).TextColor(white).SingleLine()
	})
}

// The bottom corner is reserved for the rank on the charts.
func biliCoverStats(c *ui.Context, v bili.Video, ranked bool) {
	tag := biliFirstNonEmpty(v.RcmdReason, v.TName)
	if v.Stat.View+v.Stat.Danmaku+v.Stat.Like == 0 && (tag == "" || ranked) {
		return
	}
	ui.Row(c).Absolute().Left(8).Bottom(8).Right(onOff[float32](ranked, 46, 8)).PassThrough().Children(func() {
		ui.Row(c).Height(22).PaddingX(8).Radius(11).Gap(7).AlignItems(ui.Center).Shrink(1).MinWidth(0).
			Background(ui.RGBA(0, 0, 0, 0.66)).PassThrough().Children(func() {
			stat := func(icon *ui.SVG, count int64) {
				if count <= 0 {
					return
				}
				ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
					if icon != nil {
						ui.Icon(c, icon).Size(iconXS, iconXS).TextColor(white)
					} else {
						ui.Text(c, tl("弹")).FontSize(10).FontWeight(600).TextColor(white)
					}
					rawText(c, biliCount(count)).FontSize(11).FontWeight(500).TextColor(white).SingleLine()
				})
			}
			stat(iconPlay, v.Stat.View)
			stat(nil, v.Stat.Danmaku)
			stat(iconHeart, v.Stat.Like)
			if tag != "" && !ranked {
				rawText(c, tag).FontSize(11).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
			}
		})
	})
}

func biliUPBadge(c *ui.Context) {
	ui.Box(c).Padding(1, 4).Radius(3).Border(1, pal.faint.Alpha(0.45)).Center().Children(func() {
		ui.Text(c, "UP").FontSize(9).FontWeight(700).TextColor(pal.faint).SingleLine()
	})
}

func (a *app) biliAvatar(c *ui.Context, b *biliApp, url, name string, size float32) {
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Clip().Background(pal.press).Center().Children(func() {
		if b != nil && b.img != nil && url != "" {
			if bmp := b.img.getSized(bili.ResizeImageURL(url, 160, 160), avatarEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				return
			}
		}
		ch := "?"
		if r := []rune(strings.TrimSpace(name)); len(r) > 0 {
			ch = strings.ToUpper(string(r[0]))
		}
		ui.Text(c, tl(ch)).FontSize(size * 0.42).FontWeight(600).TextColor(pal.muted)
	})
}

func biliCount(n int64) string {
	if n < 0 {
		n = 0
	}
	if uiEnglish.Load() {
		return countEnglish(n)
	}
	if n >= 100000000 {
		return fmt.Sprintf("%.1f亿", float64(n)/1e8)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/1e4)
	}
	return fmt.Sprint(n)
}

func biliClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
