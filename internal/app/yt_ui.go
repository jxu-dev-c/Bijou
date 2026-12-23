package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func (a *app) ytBrowse(c *ui.Context, y *ytApp) {
	a.ytEnsureActiveLoaded()
	if top := y.top(); top != nil {
		switch top.kind {
		case ytPageChannel:
			a.ytChannelView(c, y, top)
		case ytPageSearch:
			a.ytSearchView(c, y, top)
		}
		return
	}
	if !y.signedIn {
		switch y.root {
		case ytRootSubs:
			channelLogin(c, youtubeLogo, "登录查看订阅更新", "一键授权或扫码登录 YouTube，即可同步你订阅的全部频道动态", "登录 YouTube", a.ytOpenLogin)
			return
		case ytRootMine:
			channelLogin(c, youtubeLogo, "登录同步个人片库", "查看你在 YouTube 的观看历史以及赞过的视频", "登录 YouTube", a.ytOpenLogin)
			return
		}
	}
	channelRefresh(c, "刷新", func() { a.ytRefreshRoot(y) })
	var list *ytVideoList
	var empty string
	var load func(bool)
	key := y.root.title()
	switch y.root {
	case ytRootExplore:
		idx := y.exploreIdx
		list, empty, load = y.exploreFeed(idx), "该分区暂无视频", func(reset bool) { a.ytLoadExplore(idx, reset) }
		key = fmt.Sprintf("explore:%d", idx)
	case ytRootSubs:
		list, empty, load = y.subs, "暂无订阅动态", a.ytLoadSubs
	case ytRootLive:
		list, empty, load = y.live, "暂无正在直播的频道", a.ytLoadLive
	case ytRootMine:
		tab := y.mineTab
		list, empty, load = y.mineFeed(tab), "这里还没有视频", func(reset bool) { a.ytLoadMine(tab, reset) }
		key = fmt.Sprintf("mine:%d", tab)
	default:
		list, empty, load = y.home, "暂无推荐视频，请检查海外网络代理", a.ytLoadHome
	}
	a.ytVideoGrid(c, key, list, empty, func() { load(false) }, func() { load(len(list.items) == 0) })
}

func (a *app) ytRefreshRoot(y *ytApp) {
	switch y.root {
	case ytRootHome:
		a.ytLoadHome(true)
	case ytRootExplore:
		a.ytLoadExplore(y.exploreIdx, true)
	case ytRootSubs:
		a.ytLoadSubs(true)
	case ytRootLive:
		a.ytLoadLive(true)
	case ytRootMine:
		a.ytLoadMine(y.mineTab, true)
	}
}

func (a *app) ytFilters(c *ui.Context, y *ytApp, compact bool) {
	if y.top() != nil {
		return
	}
	switch y.root {
	case ytRootExplore:
		names := make([]string, len(yt.ExploreChannels))
		for i, ch := range yt.ExploreChannels {
			names[i] = ch.Name
		}
		if idx := channelTabs(c, "探索", y.exploreIdx, names, compact); idx != y.exploreIdx {
			y.exploreIdx = idx
			a.ytEnsureActiveLoaded()
		}
	case ytRootMine:
		if y.signedIn {
			if tab := channelTabs(c, "我的", y.mineTab, []string{"观看历史", "赞过的视频"}, compact); tab != y.mineTab {
				y.mineTab = tab
				a.ytEnsureActiveLoaded()
			}
		}
	}
}

func (a *app) ytSearchView(c *ui.Context, y *ytApp, p *ytPage) {
	channelRefresh(c, "刷新", func() { a.ytSearch(p.query) })
	a.ytVideoGrid(c, "search:"+p.query, p.results, "没有找到相关 YouTube 视频", func() {
		if y.svc != nil {
			svc := y.svc
			q := p.query
			a.ytLoadFeed(p.results, false, func(ctx context.Context, cont string) (yt.FeedPage, error) {
				return svc.Search(ctx, q, cont)
			})
		}
	}, func() {
		a.ytSearch(p.query)
	})
}

func (a *app) ytChannelView(c *ui.Context, y *ytApp, p *ytPage) {
	st := p.channel
	if st == nil {
		return
	}
	info, l := st.info, st.videos
	v := videoCreator{
		name: ytFirstNonEmpty(info.Name, info.ID), meta: joinMeta(info.Handle, info.SubCountText), description: info.Description,
		list:   &l.list,
		avatar: func() { a.ytAvatar(c, y, info.Avatar, info.Name, 62) },
		follow: func() {
			if followPill(c, "creator-follow", onOff(info.Subscribed, "已订阅", "+ 订阅"), info.Subscribed, st.subBusy) {
				a.ytToggleChannelSubscribe(st)
			}
		},
	}
	v.batch.items = videoYTItems(l.items)
	v.batch.feedStatus(st.loading || l.loading, l.loaded, l.hasMore, l.err, func() { a.ytLoadChannel(st, false) })
	v.batch.retry = func() { a.ytLoadChannel(st, true) }
	a.videoCreatorView(c, v)
}

func (a *app) ytVideoGrid(c *ui.Context, key string, l *ytVideoList, emptyText string, onMore, onRetry func()) {
	if l == nil {
		return
	}
	w, _ := c.Size()
	homeGrid(w).feed(c, "yt-grid:"+key, &l.list, len(l.items), gridFeed{
		loading: l.loading, loaded: l.loaded, hasMore: l.hasMore, more: onMore,
		err: l.err, empty: emptyText, showError: func() { a.channelError(c, key, l.err, onRetry) },
	}, func(i int) ui.Element {
		return a.ytVideoCard(c.Key(gridCardKey{i, l.items[i].ID}), l.items[i])
	})
}

func (a *app) ytVideoCard(c *ui.Context, v yt.Video) ui.Element {
	it := a.withProgress(ytHubItem(v))
	tile := channelVideo{item: it, short: v.IsShort, end: cardDuration(it),
		tip:   joinMeta(v.Author, v.ViewText, v.PublishText),
		open:  func() { a.ytOpenVideoAt(v, it.Progress) },
		hover: func() { a.ytNoteCardHover(c, v) },
	}
	if v.IsShort {
		tile.end = "Shorts"
	} else if tile.end == "" {
		tile.end = v.DurationText
	}
	if v.ChannelID != "" {
		tile.creator = func() { a.ytOpenChannel(v.ChannelID, v.Author, v.AuthorAvatar) }
	}
	return a.channelCard(c, tile)
}

func (a *app) ytAvatar(c *ui.Context, y *ytApp, url, name string, size float32) {
	ui.Box(c).Size(size, size).Radius(size / 2).Clip().Background(pal.well).Center().Shrink(0).Children(func() {
		if y != nil && y.img != nil && url != "" {
			if bmp := y.img.getSized(url, avatarEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				return
			}
		}
		ch := "Y"
		if r := []rune(strings.TrimLeft(strings.TrimSpace(name), "@")); len(r) > 0 { // a handle's first letter, not its @
			ch = strings.ToUpper(string(r[0]))
		}
		ui.Text(c, tl(ch)).FontSize(size * 0.42).FontWeight(600).TextColor(pal.muted)
	})
}
