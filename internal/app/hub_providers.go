package app

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/rr"
	"douyin/internal/yt"
)

// hubEnsure sets up src's mode without entering it, so the hub can search it
// and load its covers, as entering it the first time would.
func (a *app) hubEnsure(src hub.Source) {
	switch src {
	case hub.TikTok:
		a.ensureTikTokClient()
	case hub.Hongguo:
		a.ensureHG()
	case hub.Bili:
		a.ensureBili()
	case hub.YouTube:
		a.ensureYT()
	case hub.Renren:
		a.ensureRR()
	case hub.TVBox:
		a.ensureTV()
	case hub.Fanqie:
		a.ensureFQ()
	}
}

// hubProvider is src's hub provider, its mode set up first.
func (a *app) hubProvider(src hub.Source) hub.Provider {
	a.hubEnsure(src)
	for _, prov := range a.hubProviders() {
		if prov.Source() == src {
			return prov
		}
	}
	return nil
}

// hubProviders are the modes that can answer right now: their client is up,
// and for a history, signed in. Search works signed out on every site.
func (a *app) hubProviders() []hub.Provider {
	var ps []hub.Provider
	if a.c != nil {
		ps = append(ps, dyHubProvider{a: a})
	}
	if a.tt != nil {
		ps = append(ps, ttHubProvider{a: a})
	}
	if a.hg != nil && a.hg.svc != nil {
		ps = append(ps, hgHubProvider{a: a, h: a.hg})
	}
	if a.bili != nil && a.bili.svc != nil {
		ps = append(ps, biliHubProvider{b: a.bili})
	}
	if a.yt != nil && a.yt.svc != nil {
		ps = append(ps, ytHubProvider{a: a, y: a.yt})
	}
	if a.rr != nil && a.rr.svc != nil {
		ps = append(ps, rrHubProvider{a: a, r: a.rr})
	}
	if a.tv != nil && a.tv.svc != nil {
		ps = append(ps, newTVHubProvider(a.tv))
	}
	if a.fq != nil && a.fq.svc != nil {
		ps = append(ps, fqHubProvider{svc: a.fq.svc})
	}
	return ps
}

// hubHistoryNow merges the local watch log with every server history ready,
// newest first. Local always wins on time; a server copy adds metadata.
func (a *app) hubHistoryNow(ctx context.Context) []hub.Item {
	var local []hub.Item
	if a.hub != nil {
		local = a.hub.Recent(0)
	}
	server, _ := hub.RecentAll(ctx, a.hubProviders())
	return a.hub.Visible(hub.Merge(local, server))
}

// dyHubProvider is MyDouyin's (and, swapped in, MyTikTok's) way into the hub.
type dyHubProvider struct{ a *app }

func (p dyHubProvider) Source() hub.Source { return hub.Douyin }

func (p dyHubProvider) Recent(context.Context) ([]hub.Item, error) {
	c := p.a.c
	if c == nil || !p.a.signedIn {
		return nil, nil
	}
	vs, err := c.History()()
	if err != nil {
		return nil, err
	}
	// 观看历史 carries no watch time: its items stay undated, so they fill in
	// metadata and follow the timed ones rather than pass for just watched.
	return dyHubItems(vs, hub.Douyin), nil
}

func (p dyHubProvider) Search(_ context.Context, q string) ([]hub.Item, error) {
	c := p.a.c
	if c == nil {
		return nil, nil
	}
	vs, err := c.Search(q)()
	if err != nil {
		return nil, err
	}
	return dyHubItems(vs, hub.Douyin), nil
}

func dyHubItems(vs []dy.Video, src hub.Source) []hub.Item {
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if v.ID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source:   src,
			ID:       v.ID,
			Title:    v.Desc,
			Author:   v.Author,
			UID:      v.AuthorUID,
			Cover:    v.Cover,
			Live:     v.Live != nil,
			Duration: v.Duration,
		})
	}
	return out
}

// ttHubProvider serves MyTikTok's search; TikTok has no history API, so its
// timeline comes from the local log alone.
type ttHubProvider struct{ a *app }

func (p ttHubProvider) Source() hub.Source { return hub.TikTok }

func (p ttHubProvider) Recent(context.Context) ([]hub.Item, error) { return nil, nil }

func (p ttHubProvider) Search(_ context.Context, q string) ([]hub.Item, error) {
	if p.a.tt == nil {
		return nil, nil
	}
	vs, err := p.a.tt.Search(q)()
	if err != nil {
		return nil, err
	}
	return dyHubItems(vs, hub.TikTok), nil
}

// hgHubProvider serves MyHongguo. Its history is local already, so Recent
// just reads the same store the 追剧 tab does.
type hgHubProvider struct {
	a *app
	h *hgApp
}

func (p hgHubProvider) Source() hub.Source { return hub.Hongguo }

func (p hgHubProvider) Recent(context.Context) ([]hub.Item, error) {
	if p.h.hist == nil {
		return nil, nil
	}
	entries := p.h.hist.Recent()
	out := make([]hub.Item, 0, len(entries))
	for _, e := range entries {
		out = append(out, hgHubItem(e))
	}
	return out, nil
}

func hgHubItem(e hg.WatchEntry) hub.Item {
	return hub.Item{
		Source:    hub.Hongguo,
		ID:        e.SeriesID,
		Episode:   e.EpisodeIndex,
		Title:     e.Title,
		Author:    "",
		Cover:     e.CoverURL,
		Duration:  e.Duration,
		Progress:  e.Position,
		WatchedAt: e.UpdatedAt,
	}
}

func (p hgHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	items, _, err := p.searchPages(q)(ctx)
	return items, err
}

func (p hgHubProvider) searchPages(q string) hub.SearchPage {
	return hubPages("", func(ctx context.Context, cursor string) ([]hub.Item, string, bool, error) {
		page, err := p.h.svc.Search(ctx, q, cursor, hg.SearchAll)
		return hgHubItems(page.Items), page.Cursor, page.HasMore && page.Cursor != "", err
	})
}

func hgHubItems(series []hg.Series) []hub.Item {
	out := make([]hub.Item, 0, len(series))
	for _, s := range series {
		if s.ID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source: hub.Hongguo,
			ID:     s.ID,
			Title:  s.Title,
			Author: strings.Join(s.Actors, " "),
			Cover:  s.CoverURL,
		})
	}
	return out
}

// biliHubProvider serves MyBili: its search, and its history when signed in.
// A Bangumi episode goes on the timeline as its season, with the episode in
// Ref, so the card reopens it in the Bangumi player.
type biliHubProvider struct {
	b     *biliApp
	order bili.SearchOrder
}

func (p biliHubProvider) Source() hub.Source { return hub.Bili }

func (p biliHubProvider) Recent(ctx context.Context) ([]hub.Item, error) {
	if !p.b.signedIn {
		return nil, nil
	}
	page, err := p.b.svc.History(ctx, bili.HistoryCursor{})
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(page.Items))
	for _, it := range page.Items {
		pos := it.Progress
		if pos < 0 { // finished
			pos = it.Video.Duration
		}
		item := hub.Item{
			Source:    hub.Bili,
			ID:        it.Video.BVID,
			Title:     it.Video.Title,
			Author:    it.Video.Owner.Name,
			Cover:     it.Video.Cover,
			Duration:  it.Video.Duration,
			Progress:  pos,
			WatchedAt: it.ViewAt,
		}
		if it.Business == "pgc" {
			if it.SeasonID <= 0 {
				continue
			}
			item.ID, item.Ref, item.Author = biliSeasonID(it.SeasonID), it.EPID, ""
		}
		if item.ID == "" {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

// biliSeasonID is a Bangumi season's id on the timeline, one entry for the
// whole season as for a drama: "ss" and the number, as the player names it.
func biliSeasonID(season int64) string { return "ss" + strconv.FormatInt(season, 10) }

// biliSeasonOf reads a season back from biliSeasonID, 0 for a plain video.
func biliSeasonOf(id string) int64 {
	if !strings.HasPrefix(id, "ss") {
		return 0
	}
	n, _ := strconv.ParseInt(id[2:], 10, 64)
	return n
}

func (p biliHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	items, _, err := p.searchPages(q)(ctx)
	return items, err
}

func (p biliHubProvider) searchPages(q string) hub.SearchPage {
	return hubPages(1, func(ctx context.Context, page int) ([]hub.Item, int, bool, error) {
		vs, more, err := p.b.svc.Search(ctx, q, page, p.order)
		return videoBiliItems(vs), page + 1, more, err
	})
}

// ytHubProvider serves MyYouTube: its search, and its library history when
// signed in. YouTube's feed carries no watch time, so its items stay undated
// and keep the feed's order after the timed ones.
type ytHubProvider struct {
	a        *app
	y        *ytApp
	longOnly bool
}

func (p ytHubProvider) Source() hub.Source { return hub.YouTube }

func (p ytHubProvider) Recent(ctx context.Context) ([]hub.Item, error) {
	if !p.y.signedIn {
		return nil, nil
	}
	page, err := p.y.svc.LibraryFeed(ctx, yt.BrowseHistory, "")
	if err != nil {
		return nil, err
	}
	return ytHubItems(page.Items), nil
}

func ytHubItems(vs []yt.Video) []hub.Item {
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if v.ID == "" {
			continue
		}
		out = append(out, hub.Item{
			Source:   hub.YouTube,
			ID:       v.ID,
			Title:    v.Title,
			Author:   v.Author,
			Cover:    v.Cover,
			Live:     v.IsLive,
			Duration: time.Duration(v.DurationSec) * time.Second,
		})
	}
	return out
}

func (p ytHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	items, _, err := p.searchPages(q)(ctx)
	return items, err
}

func (p ytHubProvider) searchPages(q string) hub.SearchPage {
	project := onOff(p.longOnly, videoYTItems, ytHubItems)
	return hubPages("", func(ctx context.Context, cursor string) ([]hub.Item, string, bool, error) {
		page, err := p.y.svc.Search(ctx, q, cursor)
		return project(page.Items), page.Continuation, page.HasMore && page.Continuation != "", err
	})
}

// rrHubProvider serves MyRenren: its search, and its server watch history when
// signed in.
type rrHubProvider struct {
	a *app
	r *rrApp
}

func (p rrHubProvider) Source() hub.Source { return hub.Renren }

func (p rrHubProvider) Recent(ctx context.Context) ([]hub.Item, error) {
	if !p.r.signedIn {
		return nil, nil
	}
	page, err := p.r.svc.History(ctx, 1, 50)
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(page.Items))
	for _, it := range page.Items {
		if it.DramaID == "" {
			continue
		}
		ref, _ := strconv.ParseInt(strings.TrimSpace(it.EpisodeSID), 10, 64)
		out = append(out, hub.Item{
			Source:    hub.Renren,
			ID:        it.DramaID,
			Episode:   it.EpisodeNo,
			Ref:       ref,
			Title:     it.Title,
			Cover:     it.CoverURL,
			Duration:  it.Duration,
			Progress:  it.Position,
			WatchedAt: it.UpdatedAt,
		})
	}
	return out, nil
}

func (p rrHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	page, err := p.r.svc.Search(ctx, q, "", 12)
	return rrHubItems(page.Items), err
}

func (p rrHubProvider) searchPages(q string) hub.SearchPage {
	return hubPages("", func(ctx context.Context, cursor string) ([]hub.Item, string, bool, error) {
		page, err := p.r.svc.Search(ctx, q, cursor, rrSearchPageSize)
		return rrHubItems(page.Items), page.NextCursor, page.HasMore && page.NextCursor != "", err
	})
}

func rrHubItems(dramas []rr.Drama) []hub.Item {
	out := make([]hub.Item, 0, len(dramas))
	for _, d := range dramas {
		if d.ID == "" {
			continue
		}
		meta := strings.TrimSpace(strings.Join(rrNonEmpty(d.Area, d.Year, d.DramaTypeLabel()), " · "))
		out = append(out, hub.Item{
			Source: hub.Renren,
			ID:     d.ID,
			Title:  d.Title,
			Author: meta,
			Cover:  d.CoverURL,
		})
	}
	return out
}

func rrNonEmpty(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// fqHubProvider serves MyFanqie's built-in novel search. Reading history is
// recorded into hub.Log directly via fqRecordHubProgress when enabled, so
// Recent avoids extra work or network requests.
type fqHubProvider struct {
	svc *fq.Service
}

func (p fqHubProvider) Source() hub.Source { return hub.Fanqie }

func (p fqHubProvider) Recent(context.Context) ([]hub.Item, error) { return nil, nil }

func (p fqHubProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	if p.svc == nil {
		return nil, nil
	}
	res, err := p.svc.Search(ctx, q, 0, hubSearchPerSource)
	if err != nil {
		return nil, err
	}
	return fqHubItems(res), nil
}

func (p fqHubProvider) searchPages(q string) hub.SearchPage {
	return hubPages(1, func(ctx context.Context, page int) ([]hub.Item, int, bool, error) {
		res, err := p.svc.SearchSource(ctx, fq.BuiltinSourceID, q, page)
		return fqHubItems(res), page + 1, res != nil && res.HasMore, err
	})
}

func fqHubItems(res *fq.SearchResult) []hub.Item {
	if res == nil {
		return nil
	}
	out := make([]hub.Item, 0, len(res.Items))
	for _, b := range res.Items {
		id := fqHubEncodeID(b.SourceID, b.BookID)
		if id == "" {
			continue
		}
		out = append(out, hub.Item{
			Source: hub.Fanqie,
			ID:     id,
			Title:  b.Title,
			Author: b.Author,
			Cover:  b.CoverURL,
		})
	}
	return out
}

// A single provider can paginate. TVBox searches its
// configured sites in one batch, with the same site limit as its own page.
func (a *app) fullSearch(p hub.Provider, q string) hub.SearchPage {
	if paged, ok := p.(interface{ searchPages(string) hub.SearchPage }); ok {
		return paged.searchPages(q)
	}
	if tv, ok := p.(tvHubProvider); ok {
		tv.sites = a.tv.searchSites(tvSearchMaxSites)
		p = tv
	}
	return func(ctx context.Context) ([]hub.Item, hub.SearchPage, error) {
		items, err := p.Search(ctx, q)
		return items, nil, err
	}
}

// Each continuation captures its own cursor. A failed request can retry that
// cursor without skipping a page or changing another search for the same word.
func hubPages[C comparable](cursor C, fetch func(context.Context, C) ([]hub.Item, C, bool, error)) hub.SearchPage {
	return func(ctx context.Context) ([]hub.Item, hub.SearchPage, error) {
		items, next, more, err := fetch(ctx, cursor)
		if err != nil || !more || next == cursor {
			return items, nil, err
		}
		return items, hubPages(next, fetch), nil
	}
}

func (p dyHubProvider) searchPages(q string) hub.SearchPage {
	return shortSearchPages(hub.Douyin, p.a.c.Search(q))
}

func (p ttHubProvider) searchPages(q string) hub.SearchPage {
	return shortSearchPages(hub.TikTok, p.a.tt.Search(q))
}

// These clients own a mutable cursor and ignore cancellation. A retry after
// a timeout must wait for (and reuse) the outstanding page.
func shortSearchPages(src hub.Source, pager dy.Pager[dy.Video]) hub.SearchPage {
	var mu sync.Mutex
	var items []dy.Video
	return func(ctx context.Context) ([]hub.Item, hub.SearchPage, error) {
		mu.Lock()
		defer mu.Unlock()
		if items == nil {
			var err error
			items, err = pager()
			if err != nil || len(items) == 0 {
				return nil, nil, err
			}
		}
		return dyHubItems(items, src), shortSearchPages(src, pager), nil
	}
}
