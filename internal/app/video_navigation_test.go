package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestVideoBackToSearchStopsPlayback(t *testing.T) {
	a, tt, opened := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	first := ytOpenAndWait(t, a, tt, "original").pl.vp
	if !first.Playing() {
		t.Fatal("original video never started")
	}
	a.openBiliStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		return players{vp: &fakeVideoPlayer{dur: time.Minute}}, nil
	}
	a.ensureBili().svc.(*stubBiliService).searchFn = func(context.Context, string, int, bili.SearchOrder) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BVresult", CID: 42, Title: "Ocean waves"}}, false, nil
	}
	a.searchVideos("ocean")
	waitUntil(t, a, tt, "search result", func() bool { return tt.HasText("Ocean waves") })
	if first.Playing() {
		t.Error("original video kept playing behind search")
	}
	click(t, tt, "Ocean waves")
	waitUntil(t, a, tt, "result playback", func() bool {
		return a.biliPlaying() && a.bili.player.pl.vp != nil && a.bili.player.pl.vp.Playing()
	})
	result := a.bili.player.pl.vp
	tt.Key(0, ui.KeyEscape) // Leave theater.
	click(t, tt, "返回")
	waitUntil(t, a, tt, "return to search", func() bool {
		return a.onPage(pageHub) && tt.HasText("Ocean waves") && (a.yt.player == nil || !a.yt.player.loading)
	})
	if result.Playing() || opened.at(opened.len()-1).Playing() {
		t.Fatal("returning to search left a video playing")
	}
}

func TestVideoLateDetailBehindSearch(t *testing.T) {
	svc := &stubBiliService{detailFn: func(context.Context, string) (bili.VideoDetail, error) {
		return bili.VideoDetail{Video: bili.Video{BVID: "BVfirst", CID: 42}}, nil
	}}
	a, tt, opened := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	a.biliOpenVideo(bili.Video{BVID: "BVfirst"})
	// Navigate before the UI handles the detail response containing the CID.
	a.biliSearchWord("ocean")
	bp := a.bili.player
	waitUntil(t, a, tt, "video detail", func() bool { return bp.detailLoaded })
	if bp.loading || bp.pl.vp != nil || opened.len() != 0 {
		t.Fatal("late detail started a stream under search results")
	}
	a.escape()
	waitUntil(t, a, tt, "visible player", func() bool { return bp.pl.vp != nil && bp.pl.vp.Playing() })
}

func TestVideoOriginFromDownloads(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(onOff(split, "split", "mixed"), func(t *testing.T) {
			a, tt := homeApp(t)
			a.splitSources = split
			a.openChannel(modeYouTube)
			a.yt.downloads = []*ytDownloadJob{{VideoID: "JZnewVideo1", Title: "Coastline", Dst: "coast.mp4", Completed: true}}
			a.openActiveDownloads()
			tt.Frame()
			tt.Frame()
			click(t, tt, "Coastline")
			if !a.ytPlaying() || a.currentPage() != 0 {
				t.Fatal("the download list covered the player")
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape) // Leave theater.
			click(t, tt, "返回")
			tt.Frame()
			if !a.onPage(pageYTDownloads) || !tt.HasText("Coastline") || !tt.HasText("coast.mp4") {
				t.Fatalf("did not get back to downloads: %q", tt.Texts())
			}
		})
	}
}

func TestVideoOriginAcrossSources(t *testing.T) {
	for _, src := range []hub.Source{hub.Bili, hub.YouTube} {
		t.Run(string(src), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.openVideos(modeBili)
			a.query = "ocean"
			it := hub.Item{Source: src, ID: "first", Title: "Ocean"}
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
			if a.mode != modeBili || a.videos.active {
				t.Fatal("could not leave Videos for the previous channel")
			}
		})
	}
}

func TestVideoLibraryBackThroughUpNext(t *testing.T) {
	a, tt := allModesApp(t)
	a.openVideos(modeBili)
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	a.openBijouHome()
	tt.Frame()
	a.openVideos(modeBili)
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
	if a.mode != modeBili {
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

func TestVideoHistoryOverPlayerAndUpNext(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
	a.openVideos(modeBili)
	a.hubOpenItem(hub.Item{Source: hub.Bili, ID: "first", Title: "Original"})
	a.theater = false // History is in the regular player toolbar.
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
	tt.Key(0, ui.KeyEscape) // Leave theater.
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
	tt.Key(0, ui.KeyEscape) // Leave theater.
	click(t, tt, "返回")
	tt.Frame()
	a.openBijouHome()
	tt.Frame()
	click(t, tt, "继续播放")
	tt.Frame()
	tt.Key(0, ui.KeyEscape) // Leave theater.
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
	tt.Key(0, ui.KeyEscape) // Leave theater.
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
	a.yt.player.settings.open = true
	a.escape()
	if a.yt.player.settings.open || !a.theater || !a.ytPlaying() {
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
		// The profile and both search presentations use the full window.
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
		tt.SetSize(w, 900)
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
			if got := card(0); got.X != first.X || math.Abs(float64(got.W-first.W)) > 0.01 || math.Abs(float64(got.H-first.H)) > 0.01 {
				t.Errorf("width %d grouped=%t: creator %+v vs search %+v", w, group, first, got)
			}
		}
		a.backPage()
	}
}

func TestVideoProviderBackToLibrary(t *testing.T) {
	for _, m := range []appMode{modeBili, modeYouTube} {
		a, _ := allModesApp(t)
		a.openVideos(m)
		switch m {
		case modeBili:
			a.biliSelectRoot(biliRootPopular)
		case modeYouTube:
			a.ytSelectRoot(ytRootExplore)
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
	a.escape() // Leave theater.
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

func TestVideoNativeSearchPreservesPlayback(t *testing.T) {
	for _, src := range []hub.Source{hub.Bili, hub.YouTube} {
		t.Run(string(src), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.openVideos(hubSourceMode(src))
			it := hub.Item{Source: src, ID: "first"}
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
