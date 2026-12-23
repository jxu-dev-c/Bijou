package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// hubEnsure sets up src's mode without entering it, so the hub can search it
// and load its covers, as entering it the first time would.
func (a *app) hubEnsure(src hub.Source) {
	switch src {
	case hub.Bili:
		a.ensureBili()
	case hub.YouTube:
		a.ensureYT()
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
	if a.bili != nil && a.bili.svc != nil {
		ps = append(ps, biliHubProvider{b: a.bili})
	}
	if a.yt != nil && a.yt.svc != nil {
		ps = append(ps, ytHubProvider{a: a, y: a.yt})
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
	return biliHistoryItems(page), nil
}

// biliHistoryItems are a page of Bilibili's history as the hub lists them.
func biliHistoryItems(page bili.HistoryPage) []hub.Item {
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
	return out
}

// biliSeasonID is a Bangumi season's id on the timeline, one entry for the
// whole season: "ss" and the number, as the player names it.
func biliSeasonID(season int64) string { return "ss" + strconv.FormatInt(season, 10) }

// biliEpisodeID is an episode's id and biliLiveID a live room's, as --target
// and the TV name them.
func biliEpisodeID(ep int64) string { return "ep" + strconv.FormatInt(ep, 10) }

func biliLiveID(room int64) string { return "live:" + strconv.FormatInt(room, 10) }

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

func ytHubItem(v yt.Video) hub.Item {
	return hub.Item{
		Source:   hub.YouTube,
		ID:       v.ID,
		Title:    v.Title,
		Author:   v.Author,
		Cover:    v.Cover,
		Live:     v.IsLive,
		Duration: time.Duration(v.DurationSec) * time.Second,
	}
}

func ytHubItems(vs []yt.Video) []hub.Item {
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if v.ID == "" {
			continue
		}
		out = append(out, ytHubItem(v))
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

// fullSearch uses the native cursor when a provider supports pagination.
func (a *app) fullSearch(p hub.Provider, q string) hub.SearchPage {
	if paged, ok := p.(interface{ searchPages(string) hub.SearchPage }); ok {
		return paged.searchPages(q)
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
