package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// agentWith is an app that answers an agent through bsvc and ysvc, having
// opened neither mode.
func agentWith(t *testing.T, bsvc *stubBiliService, ysvc *stubYTService) *app {
	t.Helper()
	a := testApp(&app{mode: modeBili})
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.newBiliService = func(bili.Config) bili.Service { return bsvc }
	a.newYTService = func(yt.Config) yt.Service { return ysvc }
	a.openHubLog()
	letAgent(a)
	a.now = nil
	a.agent.biliSite.every, a.agent.ytSite.every = time.Microsecond, time.Microsecond
	runUI(t, a)
	return a
}

func TestAgentAccounts(t *testing.T) {
	t.Parallel()
	bsvc, ysvc := &stubBiliService{}, &stubYTService{}
	a := agentWith(t, bsvc, ysvc)
	b, ctx := &a.agent, t.Context()
	acc, err := b.Accounts(ctx, false)
	if err != nil || len(acc.Accounts) != 2 || acc.Accounts[0].SignedIn || acc.Accounts[1].SignedIn || acc.Accounts[0].Error != nil {
		t.Fatalf("signed out: %+v, %v", acc, err)
	}
	for _, kind := range []string{agentapi.LibraryHistory, agentapi.LibraryLiked, agentapi.LibraryFolders} {
		_, err := b.Library(ctx, agentapi.LibraryQuery{Kind: kind})
		wantCode(t, kind+" signed out", err, agentapi.CodeNeedsLogin)
	}
	bsvc.loggedIn = true
	bsvc.account = bili.Account{MID: 42, Name: "旧名"}
	bsvc.navFn = func(context.Context) (bili.Account, bool, error) {
		return bili.Account{MID: 42, Name: "阿三", VIPType: 2, VIPLabel: "年度大会员", Avatar: "https://i0.hdslb.com/a.jpg"}, true, nil
	}
	ysvc.hasSession, ysvc.account = true, yt.Account{Name: "Jo", Handle: "@jo"}
	ysvc.accountFn = func(context.Context) (yt.Account, error) {
		return yt.Account{}, errors.New(`Get "https://youtubei.googleapis.com/x?key=` + leaktest.Mark + `": EOF`)
	}
	acc, _ = b.Accounts(ctx, false)
	if x := acc.Accounts[0]; !x.SignedIn || x.Name != "阿三" || x.UID != "42" || !x.VIP || x.CachedAt == nil {
		t.Errorf("bili = %+v", x)
	}
	if x := acc.Accounts[1]; !x.SignedIn || x.Handle != "@jo" || x.Error == nil {
		t.Errorf("youtube = %+v", x)
	}
	out, _ := json.Marshal(acc)
	leaktest.Check(t, "accounts", out)
	if a.mode != modeBili || a.yt == nil {
		t.Errorf("mode = %v", a.mode)
	}
}

func TestAgentLibrary(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	calls := 0 // for Bilibili's history
	bsvc := &stubBiliService{loggedIn: true, account: bili.Account{MID: 42}}
	bsvc.historyFn = func(_ context.Context, cur bili.HistoryCursor) (bili.HistoryPage, error) {
		calls++
		page := bili.HistoryPage{HasMore: cur.Max < 2, Next: bili.HistoryCursor{Max: cur.Max + 1, ViewAt: 9, Business: "archive"}}
		for i := range 3 {
			n := int(cur.Max)*3 + i
			it := bili.HistoryItem{Business: "archive", ViewAt: day.Add(-time.Duration(n) * time.Hour), Progress: time.Minute,
				Video: bili.Video{BVID: fmt.Sprintf("BV%d", n), Duration: 10 * time.Minute}}
			if n == 1 {
				it.Business, it.SeasonID, it.EPID, it.Progress = "pgc", 33, 777, -time.Second
			}
			page.Items = append(page.Items, it)
		}
		return page, nil
	}
	bsvc.favFoldersFn = func(_ context.Context, aid int64) ([]bili.FavFolder, error) {
		if aid != 0 {
			t.Errorf("aid = %d", aid)
		}
		return []bili.FavFolder{{ID: 7, Title: "默认收藏夹", Count: 3}}, nil
	}
	bsvc.favResourcesFn = func(_ context.Context, id int64, page int) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: fmt.Sprintf("BV%d-%d", id, page), FavAt: day}}, page < 2, nil
	}
	bsvc.dynamicUpsFn = func(context.Context) ([]bili.DynamicUp, error) {
		return []bili.DynamicUp{{Author: bili.Author{MID: 5, Name: "UP"}, Updated: true}}, nil
	}
	ysvc := &stubYTService{hasSession: true, libraryFn: func(_ context.Context, id, cont string) (yt.FeedPage, error) {
		if id == yt.BrowseHistory && cont != "" {
			return yt.FeedPage{}, errors.New("yt down")
		}
		return yt.FeedPage{Items: []yt.Video{{ID: "yt-" + id + cont, DurationSec: 60}}, Continuation: "c2", HasMore: cont == ""}, nil
	}}
	a := agentWith(t, bsvc, ysvc)
	b, ctx := &a.agent, t.Context()
	get := func(q agentapi.LibraryQuery) agentapi.Library {
		t.Helper()
		l, err := b.Library(ctx, q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return l
	}
	ids := func(g agentapi.LibraryGroup) string {
		var out []string
		for _, it := range g.Items {
			out = append(out, it.ID)
		}
		return strings.Join(out, " ")
	}

	// Page after page, limits falling inside them, every item comes once.
	var all []string
	q := agentapi.LibraryQuery{Kind: agentapi.LibraryHistory, ListQuery: agentapi.ListQuery{Sources: []hub.Source{hub.Bili}, Limit: 2}}
	for range 10 {
		g := get(q).Groups[0]
		all = append(all, ids(g))
		if q.Cursor = g.NextCursor; q.Cursor == "" {
			break
		}
		if strings.Contains(q.Cursor, "archive") {
			t.Fatal("the cursor is not opaque")
		}
	}
	if got := strings.Join(all, " | "); got != "BV0 ss33 | BV2 BV3 | BV4 BV5 | BV6 BV7 | BV8" {
		t.Fatalf("history = %s", got)
	}
	if calls != 3 {
		t.Errorf("%d requests for 3 pages", calls)
	}
	q.Cursor, q.Refresh = "", true
	get(q)
	if calls != 4 {
		t.Errorf("--refresh: %d requests", calls)
	}
	first := get(agentapi.LibraryQuery{Kind: agentapi.LibraryHistory})
	if len(first.Groups) != 2 || first.Groups[0].Items[1].Ref != 777 || first.Groups[0].Items[1].Pos != 600 || first.Groups[1].Note == "" ||
		first.Groups[1].Items[0].At != nil || first.Groups[1].CachedAt == nil {
		t.Fatalf("history = %+v", first)
	}
	since := get(agentapi.LibraryQuery{Kind: agentapi.LibraryHistory, ListQuery: agentapi.ListQuery{Since: day.Add(-90 * time.Minute), Limit: 50, Unfinished: true}})
	if ids(since.Groups[0]) != "BV0" || since.Groups[0].NextCursor != "" {
		t.Errorf("since = %+v", since.Groups[0])
	}
	// One site failing part way keeps what it gave, and the other's.
	if g := since.Groups[1]; g.Error == nil || g.Error.Code != agentapi.CodeInternal {
		t.Errorf("a failing page = %+v", g)
	}

	if g := get(agentapi.LibraryQuery{Kind: agentapi.LibraryFolders}).Groups[0]; len(g.Folders) != 1 || g.Folders[0].ID != 7 {
		t.Errorf("folders = %+v", g)
	}
	if g := get(agentapi.LibraryQuery{Kind: agentapi.LibraryFolder, Folder: 7, ListQuery: agentapi.ListQuery{Limit: 9}}).Groups[0]; ids(g) != "BV7-1 BV7-2" || g.Items[0].AddedAt == nil {
		t.Errorf("folder = %+v", g)
	}
	if g := get(agentapi.LibraryQuery{Kind: agentapi.LibraryFollowing}).Groups[0]; len(g.People) != 1 || g.Note == "" {
		t.Errorf("following = %+v", g)
	}
	liked := get(agentapi.LibraryQuery{Kind: agentapi.LibraryLiked})
	if len(liked.Groups) != 1 || ids(liked.Groups[0]) != "yt-VLLL" {
		t.Errorf("liked = %+v", liked)
	}
	_, err := b.Library(ctx, agentapi.LibraryQuery{Kind: agentapi.LibraryLiked, ListQuery: agentapi.ListQuery{Sources: []hub.Source{hub.Bili}}})
	wantCode(t, "liked of bili", err, agentapi.CodeUnsupported)
	_, err = b.Library(ctx, agentapi.LibraryQuery{Kind: agentapi.LibraryHistory, ListQuery: agentapi.ListQuery{Cursor: liked.Groups[0].NextCursor}})
	wantCode(t, "another list's cursor", err, agentapi.CodeBadRequest)

	// The merged history takes this computer's time for what both have.
	a.recordItem(hub.Item{Source: hub.Bili, ID: "BV2", Title: "本机", WatchedAt: day.Add(time.Hour)})
	h, err := b.History(ctx, agentapi.ListQuery{})
	if err != nil || h.Scope != agentapi.HistoryMerged || len(h.Items) != 4 || h.Items[0].ID != "BV2" || h.Items[3].Source != hub.YouTube {
		t.Fatalf("merged = %+v, %v", h, err)
	}
	if h, _ = b.History(ctx, agentapi.ListQuery{Local: true}); len(h.Items) != 1 || h.Scope != agentapi.HistoryLocal {
		t.Fatalf("local = %+v", h)
	}
	// Signed out, what the account was given is gone.
	bsvc.mu.Lock()
	bsvc.loggedIn = false
	bsvc.mu.Unlock()
	_, err = b.Library(ctx, agentapi.LibraryQuery{Kind: agentapi.LibraryFolders})
	wantCode(t, "signed out", err, agentapi.CodeNeedsLogin)
}
