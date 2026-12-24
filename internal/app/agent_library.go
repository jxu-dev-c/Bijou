package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// The user's accounts and libraries on the sites (#23), read only.

func (b *agentBridge) Accounts(ctx context.Context, refresh bool) (agentapi.Accounts, error) {
	out := agentapi.Accounts{Schema: agentapi.AccountsSchema, Accounts: make([]agentapi.Account, 2)}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { out.Accounts[0], errs[0] = b.biliAccount(ctx, refresh) })
	wg.Go(func() { out.Accounts[1], errs[1] = b.ytAccount(ctx, refresh) })
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			out.Accounts[i].Error = agentapi.AsError(err)
		}
	}
	return out, nil
}

func (b *agentBridge) biliAccount(ctx context.Context, refresh bool) (agentapi.Account, error) {
	out := agentapi.Account{Source: hub.Bili}
	svc, err := b.biliSvc(ctx)
	if err != nil || !svc.LoggedIn() {
		return out, err
	}
	type nav struct {
		acc bili.Account
		ok  bool
	}
	n, at, err := agentFetch(ctx, &b.biliSite, "account", refresh, func(ctx context.Context) (nav, error) {
		acc, ok, err := svc.NavAccount(ctx)
		return nav{acc, ok}, err
	})
	if err != nil {
		if agentapi.Code(err) == agentapi.CodeNeedsLogin {
			return out, nil // the sign-in no longer holds
		}
		n = nav{svc.CurrentAccount(), true}
	} else {
		out.CachedAt = &at
	}
	if !n.ok {
		return out, nil
	}
	out.SignedIn, out.Name, out.Avatar = true, n.acc.Name, agentapi.PublicURL(n.acc.Avatar)
	out.VIP, out.VIPLabel = n.acc.IsVIP(), n.acc.VIPLabel
	if n.acc.MID > 0 {
		out.UID = strconv.FormatInt(n.acc.MID, 10)
	}
	return out, err
}

func (b *agentBridge) ytAccount(ctx context.Context, refresh bool) (agentapi.Account, error) {
	out := agentapi.Account{Source: hub.YouTube}
	svc, err := b.ytSvc(ctx)
	if err != nil || !svc.HasSession() {
		return out, err
	}
	acc, at, err := agentFetch(ctx, &b.ytSite, "account", refresh, svc.Account)
	if err != nil {
		if agentapi.Code(err) == agentapi.CodeNeedsLogin {
			return out, nil
		}
		acc = svc.CurrentAccount()
	} else {
		out.CachedAt = &at
	}
	out.SignedIn, out.Name, out.Handle, out.UID, out.Avatar = true, acc.Name, acc.Handle, acc.ChannelID, agentapi.PublicURL(acc.Avatar)
	return out, err
}

// Library is what each site q goes to gives; where every one fails, the
// first's failure.
func (b *agentBridge) Library(ctx context.Context, q agentapi.LibraryQuery) (agentapi.Library, error) {
	sources, from, err := q.Asked()
	if err != nil {
		return agentapi.Library{}, err
	}
	out := agentapi.Library{Schema: agentapi.LibrarySchema, Kind: q.Kind, Groups: make([]agentapi.LibraryGroup, len(sources))}
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Go(func() {
			g, err := b.libraryOf(ctx, src, q, from)
			if g.Source = src; err != nil {
				g.Error = agentapi.AsError(err)
			}
			out.Groups[i] = g
		})
	}
	wg.Wait()
	for _, g := range out.Groups {
		if g.Error == nil || len(g.Items) > 0 {
			return out, nil
		}
	}
	return agentapi.Library{}, out.Groups[0].Error
}

// agentPage is a page of a site's list, and how the site names the next, ""
// for none.
type agentPage struct {
	items []agentapi.LibraryItem
	next  string
}

func (b *agentBridge) libraryOf(ctx context.Context, src hub.Source, q agentapi.LibraryQuery, from agentapi.Cursor) (agentapi.LibraryGroup, error) {
	var (
		g       agentapi.LibraryGroup
		page    func(ctx context.Context, at string) (agentPage, time.Time, error)
		undated bool
	)
	switch src {
	case hub.Bili:
		svc, err := b.biliSvc(ctx)
		if err != nil {
			return g, err
		}
		if !svc.LoggedIn() {
			return g, needsLogin(src)
		}
		switch q.Kind {
		case agentapi.LibraryFolders:
			folders, at, err := agentFetch(ctx, &b.biliSite, "folders", q.Refresh, func(ctx context.Context) ([]bili.FavFolder, error) { return svc.FavFolders(ctx, 0) })
			if err != nil {
				return g, err
			}
			g.CachedAt, g.Folders = &at, []agentapi.Folder{}
			for _, f := range limited(folders, q.Limit) {
				g.Folders = append(g.Folders, agentapi.Folder{ID: f.ID, Title: f.Title, Count: f.Count})
			}
			return g, nil
		case agentapi.LibraryFollowing:
			ups, at, err := agentFetch(ctx, &b.biliSite, "ups", q.Refresh, svc.DynamicUps)
			if err != nil {
				return g, err
			}
			g.People = []agentapi.Person{}
			g.CachedAt, g.Note = &at, "这是动态栏里的 UP 主，不是完整的关注列表"
			for _, u := range limited(ups, q.Limit) {
				g.People = append(g.People, agentapi.Person{ID: strconv.FormatInt(u.MID, 10), Name: u.Name, Avatar: u.Avatar, New: u.Updated})
			}
			return g, nil
		}
		page = b.biliPages(svc, q)
	case hub.YouTube:
		svc, err := b.ytSvc(ctx)
		if err != nil {
			return g, err
		}
		if !svc.HasSession() {
			return g, needsLogin(src)
		}
		page, undated = b.ytPages(svc, q), true
		switch {
		case q.Kind == agentapi.LibraryHistory:
			g.Note = "YouTube 不给观看时间：条目没有 at，按平台的顺序排列，--since 对它们无效"
		case !q.Since.IsZero():
			g.Note = "YouTube 只给文字的发布时间，--since 对它们无效"
		}
	}

	if from.Source == "" {
		from = agentapi.Cursor{Source: src, Kind: q.Kind, Folder: q.Folder}
	}
	cur := from
	for range 200 { // pages; more than any request's time is enough for
		p, at, err := page(ctx, cur.At)
		if err != nil {
			if len(g.Items) > 0 {
				g.NextCursor = cur.String()
			}
			return g, err
		}
		if g.Items == nil {
			g.Items = []agentapi.LibraryItem{}
		}
		if g.CachedAt == nil || at.Before(*g.CachedAt) {
			g.CachedAt = &at
		}
		for i := cur.Skip; i < len(p.items); i++ {
			it := p.items[i]
			if q.Limit > 0 && len(g.Items) == q.Limit {
				cur.Skip = i
				g.NextCursor = cur.String()
				return g, nil
			}
			if t := itemTime(it); !undated && !q.Since.IsZero() && t != nil && t.Before(q.Since) {
				return g, nil // the newest are first
			}
			if q.Unfinished && !it.Unfinished() {
				continue
			}
			g.Items = append(g.Items, it)
		}
		if p.next == "" || p.next == cur.At {
			return g, nil
		}
		cur.At, cur.Skip = p.next, 0
		if q.Limit == 0 || len(g.Items) >= q.Limit {
			break
		}
	}
	g.NextCursor = cur.String()
	return g, nil
}

// itemTime is what a list is ordered by, where its site tells.
func itemTime(it agentapi.LibraryItem) *time.Time {
	switch {
	case it.At != nil:
		return it.At
	case it.AddedAt != nil:
		return it.AddedAt
	}
	return it.PublishedAt
}

func limited[T any](rows []T, limit int) []T {
	if limit > 0 && len(rows) > limit {
		return rows[:limit]
	}
	return rows
}

func (b *agentBridge) biliPages(svc bili.Service, q agentapi.LibraryQuery) func(ctx context.Context, at string) (agentPage, time.Time, error) {
	return func(ctx context.Context, at string) (agentPage, time.Time, error) {
		key := fmt.Sprintf("%s %d %s", q.Kind, q.Folder, at)
		return agentFetch(ctx, &b.biliSite, key, q.Refresh, func(ctx context.Context) (agentPage, error) {
			var p agentPage
			switch q.Kind {
			case agentapi.LibraryHistory:
				var cur bili.HistoryCursor
				if at != "" && json.Unmarshal([]byte(at), &cur) != nil {
					return p, agentapi.NewError(agentapi.CodeBadRequest, "--cursor 读不出来")
				}
				page, err := svc.History(ctx, cur)
				if err != nil {
					return p, err
				}
				if page.HasMore {
					next, _ := json.Marshal(page.Next)
					p.next = string(next)
				}
				for _, it := range biliHistoryItems(page) {
					p.items = append(p.items, agentapi.LibraryItem{Item: agentapi.ItemOf(it)})
				}
			case agentapi.LibraryFolder:
				n, _ := strconv.Atoi(at)
				n = max(1, n)
				vs, more, err := svc.FavResources(ctx, q.Folder, n)
				if err != nil {
					return p, err
				}
				if more {
					p.next = strconv.Itoa(n + 1)
				}
				for _, v := range vs {
					p.items = append(p.items, agentapi.LibraryItem{Item: biliItem(v), AddedAt: agentTime(v.FavAt)})
				}
			case agentapi.LibrarySubscriptions:
				page, err := svc.DynamicVideos(ctx, bili.DynamicQuery{Offset: at})
				if err != nil {
					return p, err
				}
				if page.HasMore {
					p.next = page.NextOffset
				}
				for _, v := range page.Items {
					p.items = append(p.items, agentapi.LibraryItem{Item: biliItem(v), PublishedAt: agentTime(v.PubDate)})
				}
			}
			return p, nil
		})
	}
}

func biliItem(v bili.Video) agentapi.Item {
	return agentapi.ItemOf(hub.Item{Source: hub.Bili, ID: v.BVID, Title: v.Title, Author: v.Owner.Name, Duration: v.Duration})
}

func (b *agentBridge) ytPages(svc yt.Service, q agentapi.LibraryQuery) func(ctx context.Context, at string) (agentPage, time.Time, error) {
	return func(ctx context.Context, at string) (agentPage, time.Time, error) {
		return agentFetch(ctx, &b.ytSite, q.Kind+" "+at, q.Refresh, func(ctx context.Context) (agentPage, error) {
			var page yt.FeedPage
			var err error
			switch q.Kind {
			case agentapi.LibraryHistory:
				page, err = svc.LibraryFeed(ctx, yt.BrowseHistory, at)
			case agentapi.LibraryLiked:
				page, err = svc.LibraryFeed(ctx, yt.BrowseLiked, at)
			case agentapi.LibrarySubscriptions:
				page, err = svc.Subscriptions(ctx, at)
			}
			if err != nil {
				return agentPage{}, err
			}
			var p agentPage
			if page.HasMore {
				p.next = page.Continuation
			}
			for _, v := range page.Items {
				if v.ID != "" {
					it := agentapi.ItemOf(ytHubItems([]yt.Video{v})[0])
					p.items = append(p.items, agentapi.LibraryItem{Item: it, Published: v.PublishText})
				}
			}
			return p, nil
		})
	}
}

// History is this computer's, or with each site's first page merged in, as
// the app's own 历史 shows them.
func (b *agentBridge) History(ctx context.Context, q agentapi.ListQuery) (agentapi.History, error) {
	if q.Local {
		return localdata.History(b.app.hub, q, true), nil
	}
	pages := make([][]hub.Item, len(agentapi.Modes))
	errs := make([]error, len(pages))
	var wg sync.WaitGroup
	for i, m := range agentapi.Modes {
		if q.Has(m.Source) {
			wg.Go(func() { pages[i], errs[i] = b.recent(ctx, m.Source, q.Refresh) })
		}
	}
	wg.Wait()
	var local []hub.Item
	if b.app.hub != nil {
		local = b.app.hub.Recent(0)
	}
	items := b.app.hub.Visible(hub.Merge(local, slices.Concat(pages...)))
	out := agentapi.History{Schema: agentapi.HistorySchema, Live: true, Scope: agentapi.HistoryMerged, Items: q.Pick(items)}
	for i, err := range errs {
		if err != nil {
			if out.Errors == nil {
				out.Errors = map[hub.Source]*agentapi.Error{}
			}
			out.Errors[agentapi.Modes[i].Source] = agentapi.AsError(err)
		}
	}
	return out, nil
}

// recent is a site's history's first page, none signed out.
func (b *agentBridge) recent(ctx context.Context, src hub.Source, refresh bool) ([]hub.Item, error) {
	if src == hub.Bili {
		svc, err := b.biliSvc(ctx)
		if err != nil || !svc.LoggedIn() {
			return nil, err
		}
		items, _, err := agentFetch(ctx, &b.biliSite, "recent", refresh, func(ctx context.Context) ([]hub.Item, error) {
			page, err := svc.History(ctx, bili.HistoryCursor{})
			return biliHistoryItems(page), err
		})
		return items, err
	}
	svc, err := b.ytSvc(ctx)
	if err != nil || !svc.HasSession() {
		return nil, err
	}
	items, _, err := agentFetch(ctx, &b.ytSite, "recent", refresh, func(ctx context.Context) ([]hub.Item, error) {
		page, err := svc.LibraryFeed(ctx, yt.BrowseHistory, "")
		return ytHubItems(page.Items), err
	})
	return items, err
}
