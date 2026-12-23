package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

const (
	biliMineTabHistory   = 0
	biliMineTabFavorites = 1

	biliSearchTabVideo = 0
	biliSearchTabPGC   = 1
	biliSearchTabLive  = 2
	biliSearchTabUser  = 3
)

type biliDynamicState struct {
	items   []bili.Video
	seen    map[string]bool
	offset  string
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	vl      *biliVideoList // persistent list holder so ui.List keeps stable ListState pointer across frames

	// What the feed holds: 综合 (all) or 视频, of every followed UP or of
	// mid's only.
	all bool
	mid int64

	// Followed creators for the feed filter.
	ups                   []bili.DynamicUp
	upsLoaded, upsLoading bool
	upsGen                int
}

func (d *biliDynamicState) videoList() *biliVideoList {
	if d.vl == nil {
		d.vl = newBiliVideoList()
	}
	d.vl.items = d.items
	d.vl.hasMore = d.hasMore
	d.vl.loaded = d.loaded
	d.vl.loading = d.loading
	d.vl.err = d.err
	return d.vl
}

// reset drops the feed and the UP list, for a refresh or another account.
func (d *biliDynamicState) reset() {
	d.resetFeed()
	d.upsGen++
	d.ups = nil
	d.upsLoaded = false
	d.upsLoading = false
}

// filter shows all (综合) or videos of mid (0 for every UP), from the top.
func (d *biliDynamicState) filter(all bool, mid int64) bool {
	if d.all == all && d.mid == mid {
		return false
	}
	d.all, d.mid = all, mid
	d.resetFeed()
	return true
}

func (d *biliDynamicState) resetFeed() {
	d.gen++
	d.items = nil
	d.seen = map[string]bool{}
	d.offset = ""
	d.hasMore = true
	d.loaded = false
	d.loading = false
	d.err = ""
	if d.vl != nil {
		d.vl.reset()
	}
}

type biliHistoryState struct {
	items   []bili.HistoryItem
	seen    map[string]bool
	cursor  bili.HistoryCursor
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	list    ui.ListState
}

func (h *biliHistoryState) reset() {
	h.gen++
	h.items = nil
	h.seen = map[string]bool{}
	h.cursor = bili.HistoryCursor{}
	h.hasMore = true
	h.loaded = false
	h.loading = false
	h.err = ""
	h.list = ui.ListState{}
}

type biliMineState struct {
	tab int // 0=history, 1=Bilibili folders

	history *biliHistoryState

	folders        []bili.FavFolder
	foldersLoaded  bool
	foldersLoading bool
	foldersErr     string
	foldersGen     int
	activeFolderID int64
	favLists       map[int64]*biliVideoList
}

func newBiliMineState() *biliMineState {
	return &biliMineState{
		history:  &biliHistoryState{seen: map[string]bool{}, hasMore: true},
		favLists: map[int64]*biliVideoList{},
	}
}

func (m *biliMineState) favList(id int64) *biliVideoList {
	l := m.favLists[id]
	if l == nil {
		l = newBiliVideoList()
		m.favLists[id] = l
	}
	return l
}

func (m *biliMineState) resetAll() {
	m.history.reset()
	m.folders = nil
	m.foldersLoaded = false
	m.foldersLoading = false
	m.foldersErr = ""
	m.foldersGen++
	m.activeFolderID = 0
	m.favLists = map[int64]*biliVideoList{}
}

type biliSpaceState struct {
	mid            int64
	fallbackName   string
	profile        bili.SpaceProfile
	profileLoaded  bool
	profileLoading bool
	profileErr     string
	profileGen     int
	followBusy     bool

	order         string // "pubdate", "click", "stow"
	videos        *biliVideoList
	guestFallback bool
}

// --- Dynamic Feed ---

func (a *app) biliLoadDynamic(reset bool) {
	b := a.bili
	if b == nil || b.svc == nil || !b.signedIn {
		return
	}
	if b.dynamic == nil {
		b.dynamic = &biliDynamicState{seen: map[string]bool{}, hasMore: true}
	}
	d := b.dynamic
	if reset {
		d.reset()
	}
	if d.loading || (!reset && d.loaded && !d.hasMore) {
		return
	}
	if !d.upsLoaded && !d.upsLoading {
		a.biliLoadDynamicUps(d)
	}
	d.loading = true
	d.err = ""
	gen, svc := d.gen, b.svc
	q := bili.DynamicQuery{Offset: d.offset, All: d.all, MID: d.mid}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		pg, err := svc.DynamicVideos(ctx, q)
		cancel()
		a.post(func() {
			if a.bili != b || d.gen != gen {
				return
			}
			d.loading = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.loaded = true
			d.err = ""
			if d.seen == nil {
				d.seen = map[string]bool{}
			}
			for _, v := range pg.Items {
				if id := biliFirstNonEmpty(v.BVID, v.Link); id != "" {
					if d.seen[id] {
						continue
					}
					d.seen[id] = true
				}
				d.items = append(d.items, v)
			}
			d.offset = pg.NextOffset
			d.hasMore = pg.HasMore
		})
	}()
}

// biliLoadDynamicUps fills the UP panel. A failure leaves it with 全部动态
// only, until the next refresh.
func (a *app) biliLoadDynamicUps(d *biliDynamicState) {
	b := a.bili
	d.upsLoading = true
	gen, svc := d.upsGen, b.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		ups, err := svc.DynamicUps(ctx)
		cancel()
		a.post(func() {
			if a.bili != b || d.upsGen != gen {
				return
			}
			d.upsLoading, d.upsLoaded = false, true
			if err == nil {
				d.ups = ups
			}
		})
	}()
}

func (a *app) biliDynamicView(c *ui.Context, b *biliApp) {
	if !b.signedIn {
		channelLogin(c, biliLogo, "登录查看关注 UP 主动态", "扫码登录后实时同步你关注的 UP 主最新视频更新", "扫码登录 bilibili", a.biliOpenLogin)
		return
	}
	d := b.dynamic
	channelRefresh(c, "刷新动态", func() { a.biliLoadDynamic(true) })
	a.biliVideoGrid(c, b, "dynamic", d.videoList(), onOff(d.all, "暂无关注 UP 主的新动态", "暂无关注 UP 主的新视频"),
		func() { a.biliLoadDynamic(false) }, func() { a.biliLoadDynamic(len(d.items) == 0) })
}

func (a *app) biliDynamicFilters(c *ui.Context, b *biliApp, compact bool) {
	d := b.dynamic
	kind := channelTabs(c, "动态类型", onOff(d.all, 0, 1), []string{"综合", "视频"}, compact)
	active := slices.IndexFunc(d.ups, func(u bili.DynamicUp) bool { return u.MID == d.mid }) + 1
	next := channelPicker(c, "关注的 UP 主", active, len(d.ups)+1, func(i int) string {
		if i == 0 {
			return "全部动态"
		}
		return d.ups[i-1].Name
	}, func(i int) {
		if i == 0 {
			ui.Icon(c, iconFollow).Size(iconSM, iconSM).TextColor(pal.strong)
			return
		}
		u := d.ups[i-1]
		ui.Box(c).Size(22, 22).Shrink(0).Children(func() {
			a.biliAvatar(c, b, u.Avatar, u.Name, 22)
			if u.Updated {
				ui.Box(c).Absolute().Top(0).Right(0).Size(6, 6).Radius(3).Background(pal.accent)
			}
		})
	})
	mid := d.mid
	if next != active {
		mid = 0
		if next > 0 {
			mid = d.ups[next-1].MID
		}
	}
	if d.filter(kind == 0, mid) {
		a.biliLoadDynamic(false)
	}
}

// --- Mine (History / Bilibili folders) ---

func (a *app) biliEnsureMineLoaded() {
	b := a.bili
	if b == nil || !b.signedIn {
		return
	}
	if b.mine == nil {
		b.mine = newBiliMineState()
	}
	m := b.mine
	switch m.tab {
	case biliMineTabHistory:
		if !m.history.loaded && !m.history.loading && m.history.err == "" {
			a.biliLoadHistory(false)
		}
	case biliMineTabFavorites:
		if !m.foldersLoaded && !m.foldersLoading && m.foldersErr == "" {
			a.biliLoadMineFolders()
		} else if m.activeFolderID > 0 {
			fl := m.favList(m.activeFolderID)
			if !fl.loaded && !fl.loading && fl.err == "" {
				a.biliLoadFavFolderVideos(m.activeFolderID, false)
			}
		}
	}
}

func (a *app) biliLoadHistory(reset bool) {
	b := a.bili
	if b == nil || b.svc == nil || !b.signedIn {
		return
	}
	if b.mine == nil {
		b.mine = newBiliMineState()
	}
	h := b.mine.history
	if reset {
		h.reset()
	}
	if h.loading || (!reset && h.loaded && !h.hasMore) {
		return
	}
	h.loading = true
	h.err = ""
	gen, cur, svc := h.gen, h.cursor, b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		pg, err := svc.History(ctx, cur)
		cancel()
		a.post(func() {
			if a.bili != b || h.gen != gen {
				return
			}
			h.loading = false
			if err != nil {
				h.err = err.Error()
				return
			}
			h.loaded = true
			h.err = ""
			if h.seen == nil {
				h.seen = map[string]bool{}
			}
			for _, it := range pg.Items {
				key := fmt.Sprintf("%s:%s:%d", it.Business, it.Video.BVID, it.EPID)
				if h.seen[key] {
					continue
				}
				h.seen[key] = true
				h.items = append(h.items, it)
			}
			h.cursor = pg.Next
			h.hasMore = pg.HasMore
		})
	}()
}

func (a *app) biliLoadMineFolders() {
	b := a.bili
	if b == nil || b.svc == nil || !b.signedIn {
		return
	}
	if b.mine == nil {
		b.mine = newBiliMineState()
	}
	m := b.mine
	if m.foldersLoading {
		return
	}
	m.foldersLoading = true
	m.foldersErr = ""
	m.foldersGen++
	gen, svc := m.foldersGen, b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		folders, err := svc.FavFolders(ctx, 0)
		cancel()
		a.post(func() {
			if a.bili != b || m.foldersGen != gen {
				return
			}
			m.foldersLoading = false
			if err != nil {
				m.foldersErr = err.Error()
				return
			}
			m.foldersLoaded = true
			m.folders = folders
			if len(folders) > 0 {
				if m.activeFolderID == 0 {
					m.activeFolderID = folders[0].ID
				}
				a.biliLoadFavFolderVideos(m.activeFolderID, false)
			}
		})
	}()
}

func (a *app) biliLoadFavFolderVideos(folderID int64, reset bool) {
	b := a.bili
	if b == nil || b.svc == nil || !b.signedIn || folderID <= 0 {
		return
	}
	if b.mine == nil {
		b.mine = newBiliMineState()
	}
	l := b.mine.favList(folderID)
	if reset {
		l.reset()
	}
	if l.loading || (!reset && l.loaded && !l.hasMore) {
		return
	}
	l.loading = true
	l.err = ""
	gen, reqPage, svc := l.gen, max(1, l.page), b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		items, hasMore, err := svc.FavResources(ctx, folderID, reqPage)
		cancel()
		a.post(func() {
			if a.bili != b || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			l.err = ""
			l.appendUnique(items)
			l.page = reqPage + 1
			l.hasMore = hasMore
		})
	}()
}

func (a *app) biliMineView(c *ui.Context, b *biliApp) {
	if !b.signedIn {
		channelLogin(c, biliLogo, "登录同步我的 B 站空间", "扫码登录后可查看历史记录与收藏夹", "扫码登录 bilibili", a.biliOpenLogin)
		return
	}
	m := b.mine
	channelRefresh(c, "刷新", func() {
		if m.tab == biliMineTabHistory {
			a.biliLoadHistory(true)
		} else {
			a.biliLoadMineFolders()
			if m.activeFolderID > 0 {
				a.biliLoadFavFolderVideos(m.activeFolderID, true)
			}
		}
	})
	if m.tab == biliMineTabFavorites {
		a.biliMineFavoritesBody(c, b, m)
	} else {
		a.biliMineHistoryBody(c, m.history)
	}
}

func (a *app) biliMineFilters(c *ui.Context, m *biliMineState, compact bool) {
	tab := channelTabs(c, "个人片库", m.tab, []string{"历史记录", "收藏夹", "我的追番"}, compact)
	if tab == 2 {
		a.biliOpenPGCFollows()
		return
	}
	if tab != m.tab {
		m.tab = tab
		a.biliEnsureMineLoaded()
	}
	if tab != biliMineTabFavorites || len(m.folders) == 0 {
		return
	}
	active := max(0, slices.IndexFunc(m.folders, func(f bili.FavFolder) bool { return f.ID == m.activeFolderID }))
	idx := channelPicker(c, "选择收藏夹", active, len(m.folders), func(i int) string {
		f := m.folders[i]
		return fmt.Sprintf("%s (%d)", f.Title, f.Count)
	}, nil)
	if id := m.folders[idx].ID; id != m.activeFolderID {
		m.activeFolderID = id
		a.biliEnsureMineLoaded()
	}
}

func (a *app) biliMineHistoryBody(c *ui.Context, h *biliHistoryState) {
	w, _ := c.Size()
	homeGrid(w).feed(c, "bili-hist-list", &h.list, len(h.items), gridFeed{
		loading: h.loading, loaded: h.loaded, hasMore: h.hasMore, more: func() { a.biliLoadHistory(false) },
		err: h.err, empty: "暂无观看历史",
		showError: func() { a.channelError(c, "history", h.err, func() { a.biliLoadHistory(len(h.items) == 0) }) },
	}, func(i int) ui.Element {
		return a.biliHistoryCard(c.Key(gridCardKey{i, h.items[i].Video.BVID}), h.items[i])
	})
}

// The cloud's history has its own position, including -1 for completed
// items, and may refer to an episode rather than a video.
func (a *app) biliHistoryCard(c *ui.Context, it bili.HistoryItem) ui.Element {
	v := it.Video
	card := biliFavorite(v)
	card.Progress = it.Progress
	progress := "尚未播放"
	switch {
	case it.Progress < 0:
		card.Progress = card.Duration
		progress = "已看完"
	case it.Progress > 0:
		progress = "看到 " + biliClock(it.Progress)
	}
	card.Author = joinMeta(v.Owner.Name, it.PartTitle)
	return a.channelCard(c, channelVideo{
		item: card, end: progress, tip: ago(it.ViewAt, time.Now()),
		open: func() {
			if it.Business == "pgc" && (it.SeasonID > 0 || it.EPID > 0) {
				a.biliOpenPGCAt(it.SeasonID, it.EPID, v.Title, v.Cover, max(0, it.Progress))
			} else {
				a.biliOpenVideoAt(v, max(0, it.Progress))
			}
		},
	})
}

func (a *app) biliMineFavoritesBody(c *ui.Context, b *biliApp, m *biliMineState) {
	if len(m.folders) == 0 {
		switch {
		case m.foldersErr != "":
			ui.Column(c).Grow(1).Center().Children(func() { a.channelError(c, "mine-fav-folders", m.foldersErr, a.biliLoadMineFolders) })
		case m.foldersLoading:
			homeEmpty(c, iconBookmark, "载入收藏夹列表中…", "")
		case m.foldersLoaded:
			homeEmpty(c, iconBookmark, "暂无收藏夹", "")
		}
		return
	}
	if m.activeFolderID > 0 {
		fl := m.favList(m.activeFolderID)
		a.biliVideoGrid(c, b, fmt.Sprintf("fav:%d", m.activeFolderID), fl, "该收藏夹暂无视频", func() {
			a.biliLoadFavFolderVideos(m.activeFolderID, false)
		}, func() {
			a.biliLoadFavFolderVideos(m.activeFolderID, len(fl.items) == 0)
		})
	}
}

// --- UP Space Page ---

func (a *app) biliOpenSpace(mid int64, name, avatar string) {
	if mid <= 0 {
		return
	}
	b := a.ensureBili()
	a.biliHidePlayer()
	a.biliStopLive()

	sp := &biliSpaceState{
		mid:          mid,
		fallbackName: strings.TrimSpace(name),
		profile: bili.SpaceProfile{
			MID:    mid,
			Name:   strings.TrimSpace(name),
			Avatar: avatar,
		},
		order:  "pubdate",
		videos: newBiliVideoList(),
	}
	p := &biliPage{
		kind:  biliPageSpace,
		from:  a.videos.opening,
		title: biliFirstNonEmpty(name, fmt.Sprintf("UP 主 %d", mid)),
		space: sp,
	}
	b.stack = append(b.stack, p)
	a.biliLoadSpaceProfile(sp, p)
	a.biliLoadSpaceVideos(sp, false)
}

func (a *app) biliLoadSpaceProfile(sp *biliSpaceState, p *biliPage) {
	b := a.bili
	if b == nil || b.svc == nil || sp == nil {
		return
	}
	sp.profileLoading = true
	sp.profileErr = ""
	sp.profileGen++
	gen, mid, svc := sp.profileGen, sp.mid, b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		prof, err := svc.SpaceProfile(ctx, mid)
		cancel()
		a.post(func() {
			if a.bili != b || sp.profileGen != gen {
				return
			}
			sp.profileLoading = false
			if err != nil {
				sp.profileErr = err.Error()
				return
			}
			sp.profileLoaded = true
			sp.profile = prof
			if prof.Name != "" {
				sp.fallbackName = prof.Name
				if p != nil {
					p.title = prof.Name
				}
			}
		})
	}()
}

func (a *app) biliLoadSpaceVideos(sp *biliSpaceState, reset bool) {
	b := a.bili
	if b == nil || b.svc == nil || sp == nil || sp.videos == nil {
		return
	}
	l := sp.videos
	if reset {
		l.reset()
		sp.guestFallback = false
	}
	if l.loading || (!reset && l.loaded && !l.hasMore) {
		return
	}
	l.loading = true
	l.err = ""
	gen, mid, reqPage, order, fallback, svc := l.gen, sp.mid, max(1, l.page), sp.order, sp.fallbackName, b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		items, hasMore, guestFB, err := svc.SpaceVideos(ctx, mid, reqPage, order, fallback)
		cancel()
		a.post(func() {
			if a.bili != b || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			l.err = ""
			l.appendUnique(items)
			l.page = reqPage + 1
			l.hasMore = hasMore
			sp.guestFallback = guestFB
		})
	}()
}

func (a *app) biliToggleSpaceFollow(sp *biliSpaceState) {
	if !a.biliRequireLogin("请先扫码登录 B 站账号") || sp == nil || sp.followBusy {
		return
	}
	b := a.bili
	target := !sp.profile.IsFollowing
	sp.followBusy = true
	mid, svc := sp.mid, b.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		err := svc.FollowAuthor(ctx, mid, target)
		cancel()
		a.post(func() {
			if a.bili != b {
				return
			}
			sp.followBusy = false
			if err != nil {
				a.toast = err.Error()
				return
			}
			sp.profile.IsFollowing = target
			if target {
				sp.profile.Fans++
				a.toast = "已关注 " + sp.profile.Name
			} else {
				if sp.profile.Fans > 0 {
					sp.profile.Fans--
				}
				a.toast = "已取消关注"
			}
		})
	}()
}

func (a *app) biliSpaceView(c *ui.Context, b *biliApp, p *biliPage) {
	sp := p.space
	if sp == nil {
		return
	}
	prof, l := sp.profile, sp.videos
	v := videoCreator{
		name: biliFirstNonEmpty(prof.Name, p.title), description: prof.Sign,
		list:   &l.list,
		avatar: func() { a.biliAvatar(c, b, prof.Avatar, prof.Name, 62) },
		follow: func() {
			if followPill(c, "creator-follow", onOff(prof.IsFollowing, "已关注", "+ 关注"), prof.IsFollowing, sp.followBusy) {
				a.biliToggleSpaceFollow(sp)
			}
		},
	}
	if prof.Fans > 0 {
		v.meta = "粉丝 " + biliCount(prof.Fans)
	}
	if sp.guestFallback && !b.signedIn {
		v.meta = joinMeta(v.meta, tl("游客模式受风控限制，仅展示部分视频"))
	}
	v.batch.items = videoBiliItems(l.items)
	v.batch.feedStatus(l.loading, l.loaded, l.hasMore, l.err, func() { a.biliLoadSpaceVideos(sp, false) })
	v.batch.retry = func() { a.biliLoadSpaceVideos(sp, true) }
	a.videoCreatorView(c, v)
}
