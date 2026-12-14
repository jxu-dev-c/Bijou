package app

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/hub"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

func TestVideoOriginAcrossSources(t *testing.T) {
	for _, src := range []hub.Source{hub.Bili, hub.YouTube, hub.Renren, hub.TVBox} {
		t.Run(string(src), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.pages[0].grid = true
			a.ensureTV().loaded = &tvbox.LoadedConfig{Sites: tvTestSites}
			a.openVideos(modeBili)
			a.query = "ocean"
			it := hub.Item{Source: src, ID: "first", Title: "Ocean"}
			if src == hub.TVBox {
				it.ID = tvHubEncodeID("alist", "first")
			}
			parent := &hubSearchResults{searchSource: hubVideos, query: a.query}
			results := &hubSearchResults{query: a.query, searchSource: src, parent: parent,
				sections: []hub.Section{{Source: src, Items: []hub.Item{it}}}}
			a.hubUI.mode, a.hubUI.hubSearchResults = hubPanelSearch, results
			a.pushPage(pageHub)
			a.winFS = true // macOS window fullscreen, without player theater
			tt.Frame()
			tt.Frame()
			click(t, tt, it.Title)
			if !a.longVideoPlaying() || a.onPage(pageHub) || !a.fullScreen() || a.theater {
				t.Fatalf("did not open %s: %q", src, tt.Texts())
			}
			// These actions change the video within the current player.
			switch src {
			case hub.Bili:
				a.biliOpenVideo(bili.Video{BVID: "next"})
			case hub.YouTube:
				a.ytOpenVideo(yt.Video{ID: "next"})
			case hub.Renren:
				a.rrOpenDrama(rr.Drama{ID: "next"})
			case hub.TVBox:
				a.tvOpenVod(tvbox.Vod{SiteKey: "alist", ID: "next"})
			}
			tt.Frame()
			tt.Frame()
			click(t, tt, "返回")
			tt.Frame()
			if !a.fullScreen() || a.theater {
				t.Fatal("toolbar Back changed window fullscreen")
			}
			if a.mode != modeBili || !a.onPage(pageHub) || a.hubUI.hubSearchResults != results || !tt.HasText("Ocean") {
				t.Fatalf("lost results after changing playback: %q", tt.Texts())
			}
			a.winFS = false
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.hubUI.hubSearchResults != parent {
				t.Fatal("skipped source previews")
			}
			tt.Key(0, ui.KeyBack)
			tt.Frame()
			if !a.videoRoot() || a.query != "ocean" {
				t.Fatal("lost the library")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.mode != modeDouyin || a.videos.active {
				t.Fatal("could not leave Videos for the previous channel")
			}
		})
	}
}

func TestVideoLibraryBackThroughUpNext(t *testing.T) {
	a, tt := allModesApp(t)
	a.pages[0].grid = true
	a.openVideos(modeBili)
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	click(t, tt, "继续观看")
	tt.Frame()
	click(t, tt, "长视频")
	if !a.videoRoot() {
		t.Fatal("did not reopen the library")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.bijouHomeOpen {
		t.Fatal("skipped Up Next when returning from the library")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.videoRoot() {
		t.Fatal("lost the original library beneath Up Next")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.mode != modeDouyin {
		t.Fatal("lost the channel beneath the original library")
	}
}

func TestVideoYTChannelOverTheater(t *testing.T) {
	a, tt := allModesApp(t)
	a.openVideos(modeYouTube)
	a.ytTheater = true
	a.ytOpenVideo(yt.Video{ID: "first"})
	a.setFullScreen(true)
	a.ytOpenVideo(yt.Video{ID: "second"})
	if !a.theater || !a.fullScreen() {
		t.Fatal("changing videos left player fullscreen")
	}
	a.ytOpenChannel("channel", "Creator", "")
	if a.theater || a.fullScreen() || a.yt.player != nil {
		t.Error("the channel inherited the player's theater mode")
	}
	tt.Frame()
	tt.Frame()
	click(t, tt, "返回")
	if !a.ytPlaying() || a.yt.player == nil || a.yt.player.video.ID != "second" || !a.theater || a.fullScreen() {
		t.Fatal("one click should restore the player and its default theater mode")
	}
}

func TestVideoGridDynamicPosts(t *testing.T) {
	a, tt := allModesApp(t)
	a.switchMode(modeBili)
	b := a.bili
	b.root, b.signedIn = biliRootDynamic, true
	b.dynamic = &biliDynamicState{all: true, loaded: true, upsLoaded: true, items: []bili.Video{
		{Link: "https://t.bilibili.com/1", Title: "First post"},
		{Link: "https://t.bilibili.com/2", Title: "Second post"},
	}}
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	first, ok := tt.AccessByRole(ui.RoleButton, "First post")
	second, ok2 := tt.AccessByRole(ui.RoleButton, "Second post")
	if !ok || !ok2 || first.Bounds.Y != second.Bounds.Y || first.Bounds.X >= second.Bounds.X {
		t.Fatalf("expected two posts in one row: %+v, %+v", first, second)
	}
}

func TestVideoGridRepeatedIDs(t *testing.T) {
	a, tt := allModesApp(t)
	a.openVideos(modeBili)
	sec := hub.Section{Source: hub.Bili, Items: []hub.Item{
		{Source: hub.Bili, ID: "same", Title: "First hit"},
		{Source: hub.Bili, ID: "same", Title: "Second hit"},
	}}
	a.hubUI.mode = hubPanelSearch
	a.pushPage(pageHub)
	for _, src := range []hub.Source{hubVideos, hub.Bili} {
		r := &hubSearchResults{query: "hit", searchSource: src, sections: []hub.Section{sec}}
		if src == hubVideos {
			r.sections = append(r.sections, hub.Section{Source: hub.YouTube})
		}
		a.hubUI.hubSearchResults = r
		tt.Frame()
		tt.Frame()
		if !tt.HasText("First hit") || !tt.HasText("Second hit") {
			t.Fatalf("missing %s results: %q", src, tt.Texts())
		}
	}
}

func TestVideoPosterGridsRepeatedIDs(t *testing.T) {
	a, tt := allModesApp(t)
	check := func(page string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		if !tt.HasText("First") || !tt.HasText("Second") {
			t.Fatalf("missing posters on %s: %q", page, tt.Texts())
		}
	}
	r := a.ensureRR()
	r.chanLoaded, r.channels = true, []rr.Channel{{ID: "rec"}}
	f := r.homeFeed("rec")
	f.loaded, f.hasMore = true, false
	f.sections = []rr.Section{{Items: []rr.Drama{{ID: "same", Title: "First"}, {ID: "same", Title: "Second"}}}}
	a.switchMode(modeRenren)
	check("Renren home")

	tv := a.ensureTV()
	tv.root, tv.discLoaded = tvRootDiscover, true
	tv.discItems = []tvbox.DiscoverItem{{ID: "same", Title: "First"}, {ID: "same", Title: "Second"}}
	a.switchMode(modeTVBox)
	check("TVBox discovery")
	hit := tvbox.SearchHit{SiteKey: "site", Items: []tvbox.Vod{
		{SiteKey: "site", ID: "same", Title: "First"},
		{SiteKey: "site", ID: "same", Title: "Second"},
	}}
	tv.stack = []*tvPage{{kind: tvPageSearch, search: &tvSearchState{total: 1, hits: []tvbox.SearchHit{hit}}}}
	check("TVBox by site")
}

func TestVideoHistoryOverPlayerAndUpNext(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
	a.pages[0].grid = true
	a.openVideos(modeBili)
	a.hubOpenItem(hub.Item{Source: hub.Bili, ID: "first", Title: "Original"})
	it := hub.Item{Source: hub.Bili, ID: "second", Title: "Another", Progress: time.Minute, Duration: time.Hour}
	a.hub.Record(it)
	u := &a.hubUI
	u.items, u.filter, u.unfinished, u.loaded, u.loadedRev = []hub.Item{it}, hub.Bili, true, time.Now(), a.hubRev
	tt.Frame()
	tt.Frame()
	click(t, tt, "历史")
	tt.Frame()
	click(t, tt, "Another")
	if a.bili.player == nil || a.bili.player.video.BVID != it.ID {
		t.Fatal("history selection did not play")
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	tt.Frame()
	if !a.onPage(pageHub) || u.mode != hubPanelHistory || u.filter != hub.Bili || !u.unfinished || !tt.HasText("Another") {
		t.Fatalf("back lost filtered history: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !a.biliPlaying() || a.bili.player == nil || a.bili.player.video.BVID != "first" {
		t.Fatalf("history replaced the underlying player: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	click(t, tt, "继续观看")
	tt.Frame()
	click(t, tt, "继续播放")
	tt.Frame()
	click(t, tt, "返回")
	tt.Frame()
	if !a.bijouHomeOpen || !tt.HasText("继续播放") {
		t.Fatalf("player skipped Up Next: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.videoRoot() {
		t.Fatal("Up Next lost the library beneath it")
	}
}

func TestVideoCreatorSecondPlaybackRestoresOriginal(t *testing.T) {
	svc := &stubBiliService{spaceVideosFn: func(context.Context, int64, int, string, string) ([]bili.Video, bool, bool, error) {
		return []bili.Video{{BVID: "BVsecond", Title: "Next upload"}}, false, false, nil
	}}
	a, tt := newBiliPlayingApp(t, svc)
	b := a.bili
	waitUntil(t, a, tt, "first stream", func() bool { return b.player.pl.vp != nil })
	biliAt(b.player, 12*time.Second)
	click(t, tt, "讲师甲")
	waitUntil(t, a, tt, "creator page", func() bool { return tt.HasText("Next upload") })
	creator := b.top()
	click(t, tt, "Next upload")
	tt.Frame()
	click(t, tt, "返回")
	tt.Frame()
	if b.top() != creator || !tt.HasText("Next upload") {
		t.Fatalf("lost the creator page: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	waitUntil(t, a, tt, "restored original stream", func() bool { return b.player != nil && b.player.pl.vp != nil })
	if b.player.video.BVID != "BV1cm0000001" || b.player.currentPos() != 12*time.Second {
		t.Fatalf("restored %q at %s", b.player.video.BVID, b.player.currentPos())
	}
}

func TestVideoBackDismissesTopLayer(t *testing.T) {
	a, tt := allModesApp(t)
	a.openVideos(modeYouTube)
	a.hubOpenItem(hub.Item{Source: hub.YouTube, ID: "first"})
	a.setFullScreen(true)
	a.yt.player.qualityOpen = true
	a.escape()
	if a.yt.player.qualityOpen || !a.theater || !a.ytPlaying() {
		t.Fatal("closing quality menu also exited theater")
	}
	a.escape()
	if a.theater || !a.ytPlaying() {
		t.Fatal("closing theater left the player")
	}
	a.winFS = true
	a.escape()
	if a.fullScreen() || !a.ytPlaying() {
		t.Fatal("Escape should leave window fullscreen before popping the player")
	}
	a.split.on, a.split.side, a.split.picker.open = true, modeBili, true
	a.escape()
	if a.split.picker.open || !a.ytPlaying() {
		t.Fatal("side picker consumed the main player's back stack")
	}
	a.split.picker.query, a.split.picker.searched = "ocean", "ocean"
	a.escape()
	if a.split.picker.query != "" || a.split.picker.searched != "" || !a.ytPlaying() {
		t.Fatal("back did not dismiss idle side search results first")
	}
	a.splitClose()
	tt.Frame()
	tt.Frame()
	click(t, tt, "返回")
	if !a.videoRoot() {
		t.Fatal("could not return to library")
	}
}

func TestVideoGridMatchesSearchAndCreator(t *testing.T) {
	a, tt := allModesApp(t)
	b := a.ensureBili()
	vs := []bili.Video{}
	for i := range 8 {
		vs = append(vs, bili.Video{BVID: fmt.Sprint(i), Title: fmt.Sprintf("grid %d", i)})
	}
	a.openVideos(modeBili)
	a.biliOpenSpace(42, "Creator", "")
	l := b.top().space.videos
	l.items, l.loaded, l.hasMore, l.loading = vs, true, false, false
	for _, w := range []int{840, 1440, 2800} {
		tt.SetSize(w, 900)
		tt.Frame()
		tt.Frame()
		card := func(i int) ui.Rect {
			t.Helper()
			got, ok := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("grid %d", i))
			if !ok {
				t.Fatalf("missing card %d: %q", i, tt.Texts())
			}
			return got.Bounds
		}
		first, last := card(0), card(len(vs)-1)
		if math.Abs(float64(first.W-last.W)) > 0.01 || last.X+last.W > float32(w) {
			t.Fatalf("last row at %d: %+v vs %+v", w, first, last)
		}
		sec := hub.Section{Source: hub.Bili, Items: videoBiliItems(vs)}
		a.hubUI.mode = hubPanelSearch
		a.pushPage(pageHub)
		for _, group := range []bool{true, false} {
			r := &hubSearchResults{query: "grid", searchSource: hub.Bili, sections: []hub.Section{sec}}
			if group {
				r.searchSource = hubVideos
				r.sections = append(r.sections, hub.Section{Source: hub.YouTube})
			}
			a.hubUI.hubSearchResults = r
			tt.Frame()
			tt.Frame()
			if got := card(0); got.X != first.X || got.W != first.W || got.H != first.H {
				t.Errorf("width %d grouped=%t: creator %+v vs search %+v", w, group, first, got)
			}
		}
		a.backPage()
	}
}

func TestVideoProviderBackToLibrary(t *testing.T) {
	for _, m := range []appMode{modeBili, modeYouTube, modeRenren, modeTVBox} {
		a, _ := allModesApp(t)
		a.openVideos(m)
		switch m {
		case modeBili:
			a.biliSelectRoot(biliRootPopular)
		case modeYouTube:
			a.ytSelectRoot(ytRootExplore)
		case modeRenren:
			a.rrSelectRoot(rrRootRank)
		case modeTVBox:
			a.tvSelectRoot(tvRootMine)
		}
		if a.videoRoot() {
			t.Fatalf("%v did not open the source tab", m)
		}
		a.escape()
		if !a.videoRoot() || a.mode != m {
			t.Fatalf("%v did not return to the library", m)
		}
	}
}

func TestVideoTVHistoryRequiresSource(t *testing.T) {
	a, _, _ := newTVTestApp(t, newFakeTVService())
	tv := a.ensureTV()
	a.pushPage(pageHub)
	a.hubUI.mode = hubPanelHistory
	tv.loaded = &tvbox.LoadedConfig{Sites: tvTestSites}
	it := hub.Item{Source: hub.TVBox, ID: tvHubEncodeID("removed", "one"), Title: "Film"}
	a.hubOpenItem(it)
	if !a.onPage(pageHub) || a.mode != modeDouyin || a.toast == "" {
		t.Fatal("a missing site dismissed history")
	}
	tv.loaded, tv.configLoading = nil, true
	it.ID = tvHubEncodeID("alist", "one")
	a.hubOpenItem(it)
	if !a.onPage(pageHub) || tv.pendingOpen == nil {
		t.Fatal("did not wait in history for the site to load")
	}
	a.escape()
	a.pushPage(pageHub) // a new visit must not revive the old request
	a.tvApplyConfig(&tvbox.LoadedConfig{Sites: tvTestSites}, false)
	if a.mode != modeDouyin || !a.onPage(pageHub) || tv.top() != nil {
		t.Fatal("a late site load opened a player after leaving history")
	}

	tv.loaded, tv.configLoading = nil, true
	a.hubOpenItem(it)
	a.query = "edited while loading"
	a.tvApplyConfig(&tvbox.LoadedConfig{Sites: tvTestSites}, false)
	if !a.tvPlaying() {
		t.Fatal("a valid selection should play once the site is ready")
	}
	a.escape()
	if !a.onPage(pageHub) || a.mode != modeDouyin || a.hubUI.mode != hubPanelHistory {
		t.Fatal("lost the history page after loading the site")
	}
}

func TestVideoTVRemoteFolderBack(t *testing.T) {
	a, _, _ := newTVTestApp(t, newFakeTVService())
	a.openVideos(modeTVBox)
	tv := a.tv
	tv.state.Libraries = []tvbox.RemoteLibrary{{ID: "a", RootPath: "/影视"}}
	tv.root, tv.remotePath = tvRootRemote, "/影视/剧集"
	tv.remoteSearchQuery, tv.remoteSearchActive = "剧", true
	a.escape()
	if tv.remoteSearchActive || tv.remoteSearchQuery != "" || tv.remotePath != "/影视/剧集" {
		t.Fatal("back from search skipped the current folder")
	}
	a.escape()
	if tv.remotePath != "/影视" || a.videoRoot() {
		t.Fatal("back from a folder skipped the library root")
	}
	a.escape()
	if !a.videoRoot() || tv.remotePath != "/影视" {
		t.Fatal("back went above the configured library root")
	}
}

func TestVideoShortLinkOverPlayer(t *testing.T) {
	svc := &stubBiliService{resolveFn: func(context.Context, string) (string, error) {
		return "https://www.bilibili.com/video/BV1nVs16tESg/", nil
	}}
	a, tt := newBiliPlayingApp(t, svc)
	first := a.bili.player.video.BVID
	a.query = "https://b23.tv/AbCd12"
	a.searchVideos(a.query)
	a.query = "" // clearing the field doesn't cancel an already submitted link
	waitUntil(t, a, tt, "short link", func() bool { return a.bili.player != nil && a.bili.player.video.BVID == "BV1nVs16tESg" })
	a.escape()
	tt.Frame()
	if !a.biliPlaying() || a.bili.player == nil || a.bili.player.video.BVID != first || a.query != "" {
		t.Fatal("searching a short link replaced the original player")
	}
}

func TestVideoShortLinkSuperseded(t *testing.T) {
	a := &app{mode: modeBili, posted: make(chan func(), 2)}
	a.bili = &biliApp{svc: &stubBiliService{}}
	var opened []string
	a.openExternalURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	a.biliFollowLink("https://b23.tv/first")
	a.biliFollowLink("https://b23.tv/second")
	drainPost(t, a)
	drainPost(t, a)
	if len(opened) != 1 || opened[0] != "https://b23.tv/second" {
		t.Fatalf("only the last submitted link should open: %q", opened)
	}
	a.biliFollowLink("https://b23.tv/third")
	a.bili.root = biliRootPopular
	drainPost(t, a)
	a.biliFollowLink("https://b23.tv/fourth")
	a.bili.stack = append(a.bili.stack, &biliPage{kind: biliPageSpace})
	drainPost(t, a)
	if len(opened) != 1 {
		t.Fatalf("link opened after leaving its page: %q", opened)
	}
}

func TestVideoTVFailedLoginKeepsPage(t *testing.T) {
	svc := newFakeTVService()
	svc.cfg.Sites = []tvbox.Site{{Key: "Wexconfig", Type: tvbox.SiteSpider, Name: "配置中心"}}
	a, _, _ := newTVTestApp(t, svc)
	a.openVideos(modeTVBox)
	a.tv.loaded = svc.cfg
	a.tvOpenSubPage()
	a.tvOpenNetdiskLogin("", nil)
	waitTV(t, a, nil, "login lookup", func() bool { return !a.tv.netdiskBusy })
	if !a.onPage(pageTVSubs) || a.toast == "" {
		t.Fatal("missing login card left source management")
	}
	a.escape()
	if !a.videoRoot() || a.currentPage() != 0 {
		t.Fatal("could not return from source management")
	}
}

func TestVideoNativeSearchPreservesPlayback(t *testing.T) {
	for _, src := range []hub.Source{hub.Bili, hub.YouTube, hub.Renren, hub.TVBox} {
		t.Run(string(src), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.openVideos(hubSourceMode(src))
			it := hub.Item{Source: src, ID: "first"}
			if src == hub.TVBox {
				a.tv.loaded = &tvbox.LoadedConfig{Sites: tvTestSites}
				it.ID = tvHubEncodeID("alist", "first")
			}
			a.hubOpenItem(it)
			a.submitChannelSearch("ocean")
			if a.longVideoPlaying() || a.videoRoot() || a.onPage(pageHub) {
				t.Fatal("did not enter the provider search")
			}
			a.escape()
			if src == hub.YouTube && a.yt.player == nil {
				t.Fatal("YouTube did not restore the player before the next frame")
			}
			tt.Frame()
			if !a.longVideoPlaying() {
				t.Fatal("provider search discarded the player")
			}
			a.escape()
			if !a.videoRoot() {
				t.Fatal("provider search discarded the origin")
			}
		})
	}
}
