package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// videoLibrary is presentation state only. Each source owns its feed, login,
// pagination and player, including while another source is being watched.
type videoLibrary struct {
	active  bool
	opening *videoOrigin // only while pushing a selection from shared UI
	parent  *videoOrigin // channel beneath the library
	search  ui.Handle
	list    ui.ListState
}

func longVideoMode(m appMode) bool {
	return m == modeBili || m == modeYouTube
}

func (a *app) videoRoot() bool {
	if !a.videos.active || a.split.on || a.bijouHomeOpen {
		return false
	}
	switch a.mode {
	case modeBili:
		return a.bili != nil && a.bili.top() == nil && a.bili.root == biliRootHome
	case modeYouTube:
		return a.yt != nil && a.yt.top() == nil && a.yt.root == ytRootHome
	}
	return false
}

// openChannel is a user navigation action. Keep switchMode available to
// specific playback, account and split-view flows that own their own stack.
func (a *app) openChannel(m appMode) {
	a.dropPage(pageHub)
	a.switchMode(m)
}

func (a *app) openVideos(m appMode) {
	if !a.split.on && (a.bijouHomeOpen || !a.videos.active && !a.showsPlayer()) {
		a.videos.parent = a.videoOrigin()
	}
	a.dropPage(pageHub)
	a.switchMode(m)
	a.videos.active = true
	if a.videoRoot() {
		return
	}
	switch m {
	case modeBili:
		a.biliSelectRoot(biliRootHome)
	case modeYouTube:
		a.ytSelectRoot(ytRootHome)
	}
}

type videoBatch struct {
	items           []hub.Item
	loading, failed bool
	more            []func()
	retry           func()
}

func (b *videoBatch) feedStatus(loading, loaded, hasMore bool, err string, loadMore func()) {
	b.loading = b.loading || loading
	b.failed = b.failed || err != ""
	if loaded && hasMore && !loading && loadMore != nil {
		b.more = append(b.more, loadMore)
	}
}

// Only opening Videos or searching here requests the enabled long-form
// providers. Up Next still renders from the local log alone.
func (a *app) videoFeed(refresh bool) videoBatch {
	var groups [][]hub.Item
	var batch videoBatch
	for _, m := range a.modes.shown() {
		var items []hub.Item
		switch m {
		case modeBili:
			b := a.ensureBili()
			l := b.homeList(0)
			if refresh && !l.loading {
				a.biliRefreshHome(0)
			} else if !l.loading && !l.loaded && l.err == "" {
				a.biliLoadHome(0, false)
			}
			batch.feedStatus(l.loading, l.loaded, l.hasMore, l.err, func() { a.biliLoadHome(0, false) })
			items = videoBiliItems(l.items)
		case modeYouTube:
			y := a.ensureYT()
			l := y.home
			if !l.loading && (refresh || !l.loaded && l.err == "") {
				a.ytLoadHome(true)
			}
			batch.feedStatus(l.loading, l.loaded, l.hasMore, l.err, func() { a.ytLoadHome(false) })
			items = videoYTItems(l.items)
		default:
			continue
		}
		groups = append(groups, items)
	}
	batch.items = mixVideos(groups)
	return batch
}

// Preserve the recommendation order within a feed, while giving small feeds
// a place in the first row. A series can occur on several shelves.
func mixVideos(groups [][]hub.Item) []hub.Item {
	var out []hub.Item
	seen := map[string]bool{}
	for i := 0; ; i++ {
		done := true
		for _, group := range groups {
			if i >= len(group) {
				continue
			}
			done = false
			v := group[i]
			if v.ID != "" && !seen[v.Key()] {
				seen[v.Key()] = true
				out = append(out, v)
			}
		}
		if done {
			return out
		}
	}
}

const videoSearchMinW = 155

func videoSearchWidth(room float32) float32 {
	if room < videoSearchMinW {
		return 0
	}
	return min(420, room)
}

// videoSearch centers the search field at center.
func (a *app) videoSearch(c *ui.Context, center, w float32) {
	if w == 0 {
		return
	}
	row := ui.Row(c.Key("video-search")).Absolute().Left(center - w/2).Top(12)
	src := a.searchScope(hubVideos)
	in, submitted, changed := a.scopedSearchField(c, row, w, &a.query, src, "搜索来源")
	in.Bind(&a.videos.search)
	switch {
	case submitted && *src == hubVideos:
		a.searchVideos(strings.TrimSpace(a.query))
	case changed || submitted:
		a.openScopedSearch(a.query, *src)
	default:
		a.searchHints(a.videos.search, in.Changed())
	}
}

// videoSearchField draws the search field, w wide, into row.
func (a *app) videoSearchField(row ui.Element, c *ui.Context, w float32) {
	v := &a.videos
	focused := c.Focused(v.search)
	row.Width(w).Height(34).Gap(6).Padding(0, 12, 0, 5).Radius(17).AlignItems(ui.Center).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
		a.searchSourceMenu(c, w, hubVideos, a.query)
		src := a.hubUI.picker.selected
		ui.Box(c).Size(1, 16).Background(pal.hairline)
		hint := onOff(src == hubVideos, "搜索长视频", "搜索…")
		in := ui.TextInputBase(c.Key("video-query"), &a.query).Bind(&v.search).Grow(1).Shrink(1).MinWidth(0).Label(tl("搜索长视频")).Placeholder(tl(hint)).FontSize(13)
		if in.Submitted() && !in.Composing() {
			if src == hubVideos {
				a.searchVideos(strings.TrimSpace(a.query))
			} else {
				a.openScopedSearch(a.query, src)
			}
		} else {
			a.searchHints(v.search, in.Changed())
		}
		if a.query != "" && iconButton(c.Key("video-clear"), iconClose, iconXS, pal.muted, "清空搜索").Clicked() {
			a.query = ""
		}
	})
}

func videoBiliItems(videos []bili.Video) []hub.Item {
	items := make([]hub.Item, 0, len(videos))
	for _, v := range videos {
		if v.BVID != "" {
			items = append(items, hub.Item{Source: hub.Bili, ID: v.BVID, Title: v.Title, Author: v.Owner.Name, Cover: v.Cover, Duration: v.Duration})
		}
	}
	return items
}

// Filter before projecting into the shared hub format, which deliberately
// carries no Shorts flag. The all-source search and history are unaffected.
func videoYTItems(videos []yt.Video) []hub.Item {
	long := make([]yt.Video, 0, len(videos))
	for _, v := range videos {
		if !v.IsShort {
			long = append(long, v)
		}
	}
	return ytHubItems(long)
}

func (a *app) searchVideos(q string) {
	if q == "" {
		return
	}
	if !a.modes.hidden[modeBili] && (bili.ExtractBVID(q) != "" || bili.IsShortLink(q) || strings.Contains(q, "bilibili.com/")) {
		if bili.IsShortLink(q) {
			a.biliResolveShortLink(q, true)
		} else {
			a.openVideoDestination(modeBili, func() { a.biliSearch(q) })
		}
		return
	}
	if !a.modes.hidden[modeYouTube] && strings.Contains(q, "/") && yt.ExtractVideoID(q) != "" {
		a.openVideoDestination(modeYouTube, func() { a.ytSearch(q) })
		return
	}
	a.openScopedSearch(q, hubVideos)
}

func (a *app) videoSearchProviders() []hub.Provider {
	for _, m := range a.modes.shown() {
		if longVideoMode(m) {
			a.hubEnsure(modeHubSource(m))
		}
	}
	var providers []hub.Provider
	for _, p := range a.hubProviders() {
		m := hubSourceMode(p.Source())
		if longVideoMode(m) && !a.modes.hidden[m] {
			providers = append(providers, p)
		}
	}
	return providers
}

func (a *app) videoLibraryView(c *ui.Context) {
	w, h := a.roomSize(c)
	a.mainVideo.background(c, pal.bg)
	a.renderSideNav(c, "video-nav", h, 2, 0, func(look dockLook) {
		if dockRow(c, "video-history", iconHistory, "历史", false, pal.accent, look, "") {
			a.openHubHistory()
		}
		if dockRow(c, "video-settings", iconSettings, "设置", false, pal.accent, look, "") {
			a.pushPage(pageSettings)
		}
	}, nil)
	left := a.contentBarLeft()
	room := w - left
	ui.Column(c.Key("videos")).Fill().Children(func() {
		refresh := false
		ui.Row(c.Key("video-toolbar")).Height(topBarHeight).Padding(0, 18+windowTitleBarRight(c), 0, left).AlignItems(ui.Center).Gap(6).DragWindow().Children(func() {
			if !a.sidebarExpanded() {
				if a.sidebarHidden() {
					a.sidebarToggleButton(c, "tb-sidebar-show")
				}
				ui.Text(c, tl("长视频")).FontSize(18).FontWeight(700).TextColor(pal.strong)
			}
			a.videoSearch(c, left+room/2, videoSearchWidth(room-2*(110+windowTitleBarRight(c))))
			ui.Spacer(c)
			if refreshIconButton(c.Key("videos-refresh"), iconMD, pal.muted, "刷新").Clicked() {
				refresh = true
				a.videos.list = ui.ListState{}
			}
		})
		batch := a.videoFeed(refresh)
		ui.Column(c).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
			a.videoGrid(c, batch, &a.videos.list, w-a.pageLeft())
		})
	})
}

func (a *app) videoMatches(r *hubSearchResults) videoBatch {
	var groups [][]hub.Item
	failed, loading := false, false
	for _, s := range r.sections {
		if m := hubSourceMode(s.Source); longVideoMode(m) && !a.modes.hidden[m] {
			loading = loading || r.pending[s.Source]
			groups = append(groups, s.Items)
			failed = failed || s.Err != ""
		}
	}
	return videoBatch{items: mixVideos(groups), loading: loading, failed: failed}
}

func (a *app) videoSearchBody(c *ui.Context, width float32) {
	r := a.hubUI.hubSearchResults
	sec := r.sections[0] // Only single-source results use the full grid.
	batch := videoBatch{items: sec.Items, loading: r.pending[sec.Source], failed: sec.Err != ""}
	if sec.Next != nil && !batch.loading {
		load := func() { a.loadHubPage(sec) }
		batch.more = append(batch.more, load)
		batch.retry = load
	}
	a.videoGrid(c, batch, &r.videoList, width)
}

// Both providers share a horizontal shelf that opens per-source previews.
func (a *app) hubVideoShelf(c *ui.Context, r *hubSearchResults) bool {
	batch := a.videoMatches(r)
	if len(batch.items) == 0 && !batch.loading && !batch.failed {
		return false
	}
	ui.Column(c.Key("hub-videos")).Padding(6, 20).Gap(8).Children(func() {
		ui.Row(c).Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("长视频")).FontSize(14).FontWeight(700).TextColor(pal.strong)
			if batch.loading {
				ui.Text(c, tl("搜索中…")).FontSize(12).TextColor(pal.muted)
			}
			ui.Spacer(c)
			retry := batch.failed && len(batch.items) == 0
			label := onOff(retry, "重试", "全部视频")
			if hubTextButton(c, "hub-video-more", label, label) {
				if retry {
					for _, sec := range r.sections {
						if sec.Err != "" && longVideoMode(hubSourceMode(sec.Source)) {
							a.searchHubSource(sec.Source)
						}
					}
				} else {
					a.expandHubSearch(hubVideos)
				}
			}
		})
		if len(batch.items) > 0 {
			ui.ScrollHorizontal(c.Key("hub-video-row")).TrackScroll(&r.videoScroll).Gap(14).Padding(0, 0, 10, 0).Children(func() {
				for _, it := range batch.items {
					ui.Row(c.Key(it.Key())).Width(235).AlignItems(ui.Start).Children(func() { a.videoCard(c, it) })
				}
			})
		}
	})
	return len(batch.items) > 0
}

func (a *app) videoGrid(c *ui.Context, batch videoBatch, list *ui.ListState, width float32) {
	items, loading, failed := batch.items, batch.loading, batch.failed
	results := a.hubUI.hubSearchResults != nil && list == &a.hubUI.videoList
	if len(items) == 0 {
		ui.Column(c.Key("video-empty")).Grow(1).Gap(14).Center().Children(func() {
			text := "暂无推荐视频"
			if results {
				text = "没有结果"
			}
			if loading {
				text = "正在载入…"
			} else if failed {
				text = "加载失败"
			}
			ui.Text(c, tl(text)).FontSize(14).TextColor(pal.muted)
			if failed && !loading && ui.Button(c.Key("video-retry"), tl("重试")).Clicked() {
				if batch.retry != nil {
					batch.retry()
				} else if results {
					a.openScopedSearch(a.hubUI.query, a.hubUI.searchSource)
				} else {
					a.videoFeed(true)
				}
			}
		})
		return
	}
	var footer func()
	if len(batch.more) > 0 || loading {
		footer = func() {
			if loading {
				ui.Text(c, tl("正在载入…")).FontSize(13).TextColor(pal.muted)
			} else if bijouCapsuleButton(c, "video-more", iconChevronDown, onOff(failed && (results || batch.retry != nil), "重试", "加载更多"), false).Clicked() {
				for _, load := range batch.more {
					load()
				}
			}
		}
	}
	videoPageGrid(width).list(c, onOff(results, "video-results", "video-grid"), list, len(items), func(i int) ui.Element {
		return a.videoCard(c.Key(gridCardKey{i, items[i].Key()}), items[i])
	}, nil, footer)
}

// videoCardSource is the logo alone in the cover's corner; the card tells
// assistive technology the source's name, and the logo shows it on hover.
func videoCardSource(c *ui.Context, m appMode, name string) {
	brandBadge(c.Key("video-card-source"), modeLogo(m), badgeSM).Absolute().Top(10).Left(10).ZIndex(15).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.35)).Tooltip(tl(name))
}

func (a *app) videoCard(c *ui.Context, it hub.Item) ui.Element {
	m := hubSourceMode(it.Source)
	if saved, ok := a.hub.Get(it.Source, it.ID); ok && saved.Unfinished() && !it.Live {
		it.Progress, it.Duration = saved.Progress, saved.Duration
		it.Episode, it.Ref = saved.Episode, saved.Ref
	}
	title := hubItemTitle(it)
	btn := ui.ButtonBase(c).Column().Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Gap(8).Label(rawStr(title))
	source := sourceLabel(m)
	btn.Description(tl(source))
	btn.Children(func() {
		ui.Box(c).AspectRatio(16.0/9.0).Radius(13).Clip().Background(pal.well).AnimatePose(bijouCardPose(c, btn.Hovered(), btn.Pressed()), ui.Snappy).Children(func() {
			bmp := a.hubCover(it.Source, it.Cover, coverEdge)
			if bmp != nil {
				ui.Image(c, bmp).Fill().Fit(ui.Cover)
			}
			videoCardSource(c, m, source)
			if it.Duration > 0 || it.Live {
				ui.Box(c).Absolute().Right(9).Bottom(9).Padding(3, 6).Radius(5).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
					ui.Text(c, tl(onOff(it.Live, "直播", formatClock(it.Duration)))).FontSize(11.5).FontWeight(600).TextColor(white)
				})
			}
			bijouProgressHairline(c, hubItemProgressFrac(it))
		})
		ui.Column(c).Gap(4).Children(func() {
			rawText(c, title).FontSize(14).FontWeight(600).TextColor(pal.strong).MaxLines(2)
			if it.Author != "" {
				rawText(c, it.Author).FontSize(12).TextColor(pal.muted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.hubOpenItem(it)
	}
	return btn
}

// A creator opens over the watch page, keeping the same search field, back
// button, card layout and source tags. The provider still owns subscriptions.
type videoCreator struct {
	name, meta, description string
	avatar, follow          func()
	batch                   videoBatch
	list                    *ui.ListState
}

func (a *app) videoCreatorView(c *ui.Context, v videoCreator) {
	w, _ := a.roomSize(c)
	ui.Column(c.Key("video-creator")).Fill().Children(func() {
		title := joinMeta(tl(onOff(a.mode == modeYouTube, "频道主页", "作者主页")), v.name)
		if a.watchToolbar(c, title, nil) {
			return
		}
		inset := pageGridInset(w)
		ui.Row(c).Padding(18, inset+barGutter, 24, inset).Gap(16).AlignItems(ui.Center).Children(func() {
			v.avatar()
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				rawText(c, v.name).FontSize(22).FontWeight(700).TextColor(pal.strong).SingleLine()
				if v.meta != "" {
					ui.Text(c, tl(v.meta)).FontSize(13).TextColor(pal.muted).SingleLine()
				}
				if v.description != "" {
					rawText(c, v.description).FontSize(13).TextColor(pal.muted).MaxLines(2)
				}
			})
			v.follow()
		})
		a.videoGrid(c, v.batch, v.list, w)
	})
}
