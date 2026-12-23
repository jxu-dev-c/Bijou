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
	refresh bool         // the feed is to load again
	opening *videoOrigin // only while pushing a selection from shared UI
	parent  *videoOrigin // channel beneath the library
	search  ui.Handle
	list    ui.ListState
	mix     videoMix
}

// Each provider appends unique videos until its generation changes. Mix only
// the new pages so a shorter feed can't insert cards above the scroll position.
type videoMix struct {
	modes      modeLayout
	gen, count [modeCount]int
	items      []hub.Item
}

func longVideoMode(m appMode) bool {
	return m == modeBili || m == modeYouTube
}

// Keep the library in navigation history, but show the channel's own
// home when sources are separate, including after Back or a restart.
func (a *app) inVideoLibrary() bool {
	return a.videos.active && !a.splitSources
}

func (a *app) videoRoot() bool {
	if !a.inVideoLibrary() || a.bijouHomeOpen {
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
// specific playback and account flows that own their own stack.
func (a *app) openChannel(m appMode) {
	a.leaveLibraryPage()
	a.switchMode(m)
}

func (a *app) openVideos(m appMode) {
	if a.bijouHomeOpen || !a.videos.active && !a.showsPlayer() {
		a.videos.parent = a.videoOrigin()
	}
	a.leaveLibraryPage()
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
	items       []hub.Item
	loading     bool
	more, retry []func()
}

// Only an explicit retry should repeat a failed request. Other sources
// can still page forward when the grid reaches its last rows.
func (b *videoBatch) feedStatus(loading, hasMore bool, err string, load func()) {
	switch {
	case loading:
		b.loading = true
	case err != "":
		b.retry = append(b.retry, load)
	case hasMore:
		b.more = append(b.more, load)
	}
}

func (b videoBatch) retryFailed() {
	for _, load := range b.retry {
		load()
	}
}

// Only opening Videos or searching here requests the enabled long-form
// providers. Up Next still renders from the local log alone.
func (a *app) videoFeed(refresh bool) videoBatch {
	var batch videoBatch
	var gen, count [modeCount]int
	shown := a.modes.shown()
	for _, m := range shown {
		switch m {
		case modeBili:
			b := a.ensureBili()
			l := b.homeList(0)
			if refresh {
				a.biliRefreshHome(0)
			} else if !l.loading && !l.loaded && l.err == "" {
				a.biliLoadHome(0, false)
			}
			batch.feedStatus(l.loading, l.loaded && l.hasMore, l.err, func() { a.biliLoadHome(0, false) })
			gen[m], count[m] = l.gen, len(l.items)
		case modeYouTube:
			y := a.ensureYT()
			l := y.home
			if refresh || !l.loading && !l.loaded && l.err == "" {
				a.ytLoadHome(true)
			}
			batch.feedStatus(l.loading, l.loaded && l.hasMore && !l.shortsOnly, l.err, func() { a.ytLoadHome(false) })
			gen[m], count[m] = l.gen, len(l.items)
		}
	}
	mix := &a.videos.mix
	if mix.modes != a.modes || mix.gen != gen {
		*mix = videoMix{modes: a.modes, gen: gen}
	}
	batch.items = mix.items
	if count == mix.count {
		return batch
	}
	var groups [][]hub.Item
	for _, m := range shown {
		switch m {
		case modeBili:
			groups = append(groups, videoBiliItems(a.bili.homeList(0).items[mix.count[m]:]))
		case modeYouTube:
			groups = append(groups, videoYTItems(a.yt.home.items[mix.count[m]:]))
		}
	}
	batch.items = append(mix.items, mixVideos(groups)...)
	// Interleave the first pages once both arrive. Subsequent pages can
	// appear as soon as they arrive without moving any previous cards.
	if !batch.loading || len(mix.items) > 0 {
		mix.items, mix.count = batch.items, count
	}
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

func (a *app) videoSearchField(row ui.Element, c *ui.Context, w float32) {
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

func videoBiliItems(videos []bili.Video) []hub.Item {
	items := make([]hub.Item, 0, len(videos))
	for _, v := range videos {
		if v.BVID != "" {
			items = append(items, hub.Item{Source: hub.Bili, ID: v.BVID, Ref: v.CID, Title: v.Title, Author: v.Owner.Name, Cover: v.Cover, Duration: v.Duration})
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

func (a *app) videoMatches(r *hubSearchResults) videoBatch {
	var groups [][]hub.Item
	var batch videoBatch
	for _, s := range r.sections {
		if m := hubSourceMode(s.Source); longVideoMode(m) && !a.modes.hidden[m] {
			groups = append(groups, s.Items)
			batch.feedStatus(r.pending[s.Source], false, s.Err, func() { a.searchHubSource(s.Source) })
		}
	}
	batch.items = mixVideos(groups)
	return batch
}

func (a *app) videoSearchBody(c *ui.Context, width float32) {
	r := a.hubUI.hubSearchResults
	sec := r.sections[0] // Only single-source results use the full grid.
	batch := videoBatch{items: sec.Items}
	batch.feedStatus(r.pending[sec.Source], sec.Next != nil, sec.Err, func() {
		if sec.Next != nil {
			a.loadHubPage(sec)
		} else {
			a.searchHubSource(sec.Source)
		}
	})
	a.videoGridIn(c, batch, &r.videoList, homeGrid(width))
}

// Both providers share a grid that opens per-source previews.
func (a *app) hubVideoShelf(c *ui.Context, r *hubSearchResults, width float32) bool {
	batch := a.videoMatches(r)
	if len(batch.items) == 0 && !batch.loading && len(batch.retry) == 0 {
		return false
	}
	g := homeGrid(width)
	ui.Column(c.Key("hub-videos")).Gap(8).Children(func() {
		ui.Row(c).Height(panelBarH).PaddingX(g.inset).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("长视频")).FontSize(14).FontWeight(700).TextColor(pal.strong)
			if batch.loading {
				ui.Text(c, tl("搜索中…")).FontSize(12).TextColor(pal.muted)
			}
			ui.Spacer(c)
			retry := len(batch.retry) > 0 && len(batch.items) == 0
			label := onOff(retry, "重试", "全部视频")
			if panelPill(c.Key("hub-video-more"), label, true).Clicked() {
				if retry {
					batch.retryFailed()
				} else {
					a.expandHubSearch(hubVideos)
				}
			}
		})
		if len(batch.items) > 0 {
			g.rows(c, "hub-video-row", len(batch.items), func(i int) ui.Element {
				it := batch.items[i]
				return a.homeCard(c.Key(it.Key()), it)
			})
		}
	})
	return len(batch.items) > 0
}

func (a *app) videoGridIn(c *ui.Context, batch videoBatch, list *ui.ListState, g pageGrid) {
	items, loading, failed := batch.items, batch.loading, len(batch.retry) > 0
	results := a.hubUI.hubSearchResults != nil && list == &a.hubUI.videoList
	if len(items) == 0 {
		if loading {
			g.loading(c, 16.0/9.0)
			return
		}
		if g.head != nil {
			g.head()
		}
		ui.Column(c.Key("video-empty")).Grow(1).Gap(14).Center().Children(func() {
			text := "暂无推荐视频"
			if results {
				text = "没有结果"
			}
			if failed {
				text = "加载失败"
			}
			ui.Text(c, tl(text)).FontSize(14).TextColor(pal.muted)
			if failed && panelPill(c.Key("video-retry"), "重试", true).Clicked() {
				batch.retryFailed()
			}
		})
		return
	}
	var more func()
	if !loading && len(batch.more) > 0 {
		more = func() {
			for _, load := range batch.more {
				load()
			}
		}
	}
	g.list(c, onOff(results, "video-results", "video-grid"), list, len(items), func(i int) ui.Element {
		return a.homeCard(c.Key(gridCardKey{i, items[i].Key()}), items[i])
	}, more, func() {
		if failed && panelPill(c.Key("video-retry"), "重试", true).Clicked() {
			batch.retryFailed()
		}
		if loading || more != nil {
			ui.Text(c, tl("正在载入…")).Role(ui.RoleStatus).FontSize(13).TextColor(pal.muted)
		} else if !failed {
			ui.Text(c, tl("没有更多了")).Role(ui.RoleStatus).FontSize(12.5).TextColor(pal.faint)
		}
	})
}

// videoCardSource is the logo alone in the cover's corner; the card tells
// assistive technology the source's name, and the logo shows it on hover.
func videoCardSource(c *ui.Context, src hub.Source) {
	m := hubSourceMode(src)
	brandBadge(c.Key("video-card-source"), modeLogo(m), badgeSM).Absolute().Top(8).Left(8).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.35)).Tooltip(tl(sourceLabel(m)))
}

// withProgress is it with how far it was watched, and where to go on.
func (a *app) withProgress(it hub.Item) hub.Item {
	if saved, ok := a.hub.Get(it.Source, it.ID); ok && saved.Unfinished() && !it.Live {
		it.Progress, it.Duration = saved.Progress, saved.Duration
		if saved.Ref != 0 || saved.Episode != 0 {
			it.Episode, it.Ref = saved.Episode, saved.Ref
		}
	}
	return it
}

// The profile scrolls away with its first row. The provider owns follow
// state, and the channel navigation stays over the list.
type videoCreator struct {
	name, meta, description string
	avatar, follow          func()
	batch                   videoBatch
	list                    *ui.ListState
}

func (a *app) videoCreatorView(c *ui.Context, v videoCreator) {
	w, _ := c.Size()
	g := homeGrid(w)
	g.head = func() {
		ui.Row(c.Key("video-creator")).Padding(homeRoom-20, g.inset, 24, g.inset).Gap(16).AlignItems(ui.Center).Children(func() {
			v.avatar()
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				rawText(c, v.name).FontSize(22).FontWeight(700).TextColor(pal.strong).SingleLine()
				if v.meta != "" {
					ui.Text(c, tl(v.meta)).FontSize(13).TextColor(pal.muted).SingleLine()
				}
				if v.description != "" {
					rawText(c, strings.Join(strings.Fields(v.description), " ")).FontSize(13).TextColor(pal.muted).MaxLines(2).Tooltip(rawStr(v.description))
				}
			})
			v.follow()
		})
	}
	a.videoGridIn(c, v.batch, v.list, g)
}
