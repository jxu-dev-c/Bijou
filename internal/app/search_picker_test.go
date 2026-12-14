package app

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"douyin/internal/bili"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/yt"

	"github.com/egoist/mygo/ui"
)

func TestVideoSearchPickerAndPaging(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
	for _, m := range []appMode{modeTikTok, modeRenren, modeTVBox, modeFanqie} {
		a.modes.hide(m, true)
	}
	var biliCalls, ytCalls atomic.Int32
	a.ensureBili().svc.(*stubBiliService).searchFn = func(_ context.Context, q string, page int, _ bili.SearchOrder) ([]bili.Video, bool, error) {
		n := biliCalls.Add(1)
		if page == 2 && n == 2 {
			return nil, false, errors.New("offline")
		}
		var vs []bili.Video
		for i := range 8 {
			id := fmt.Sprint(i + 7*(page-1))
			vs = append(vs, bili.Video{BVID: "BV" + id, Title: q + " #" + id})
		}
		return vs, page == 1, nil
	}
	a.ensureYT().svc.(*stubYTService).searchFn = func(_ context.Context, q, _ string) (yt.FeedPage, error) {
		ytCalls.Add(1)
		return yt.FeedPage{Items: []yt.Video{{ID: "yt", Title: q + " on YouTube"}}}, nil
	}
	a.openVideos(modeYouTube)
	tt.SetSize(1440, 980)
	tt.Frame()
	tt.Frame()
	if picker, ok := tt.Access("搜索来源"); !ok || picker.Value != "长视频" {
		t.Fatalf("default video scope: %+v", picker)
	}
	click(t, tt, "搜索来源")
	if tt.HasText("人人视频") || !tt.HasText("全局") {
		t.Fatalf("wrong choices: %q", tt.Texts())
	}
	click(t, tt, "选择哔哩哔哩")
	if a.onPage(pageHub) || biliCalls.Load() != 0 {
		t.Fatal("empty selection started a request")
	}
	click(t, tt, "搜索长视频")
	tt.Type("gpt6.3")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	wait := func() {
		t.Helper()
		waitUntil(t, a, tt, "search response", func() bool {
			return a.onPage(pageHub) && len(a.hubUI.pending) == 0
		})
		tt.Frame()
	}
	wait()
	if biliCalls.Load() != 1 || ytCalls.Load() != 0 || !tt.HasText("gpt6.3 #7") || tt.HasText("在B站查看全部") || a.mode != modeYouTube {
		t.Fatalf("expected full results without changing channels: %q", tt.Texts())
	}
	shot(t, tt, "search-bili.png")
	click(t, tt, "加载更多")
	wait()
	if !tt.HasText("gpt6.3 #7") || !tt.HasText("重试") {
		t.Fatalf("failed page displaced loaded results: %q", tt.Texts())
	}
	click(t, tt, "重试")
	wait()
	if sec := a.hubUI.sections[0]; len(sec.Items) != 15 || sec.Items[14].Title != "gpt6.3 #14" || sec.Next != nil || ytCalls.Load() != 0 {
		t.Fatalf("bad page merge: %+v", sec)
	}
	results := a.hubUI.hubSearchResults
	click(t, tt, "gpt6.3 #0")
	tt.Frame()
	if a.mode != modeBili || !a.biliPlaying() || a.onPage(pageHub) {
		t.Fatalf("card did not open Bilibili player: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !a.onPage(pageHub) || a.hubUI.hubSearchResults != results || a.mode != modeYouTube || biliCalls.Load() != 3 || tt.HasText("排行榜") {
		t.Fatalf("player lost search: %q", tt.Texts())
	}
	click(t, tt, "结果来源")
	click(t, tt, "选择全局")
	wait()
	if ytCalls.Load() != 1 || !tt.HasText("gpt6.3 on YouTube") || a.hubUI.searchSource != "" || tt.HasText("gpt6.3 #7") {
		t.Fatalf("global scope did not restore previews: %q", tt.Texts())
	}
	global := a.hubUI.hubSearchResults
	click(t, tt, "全部视频")
	wait()
	videos := a.hubUI.hubSearchResults
	if videos.searchSource != hubVideos || !tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") ||
		!tt.HasText("gpt6.3 #5") || tt.HasText("gpt6.3 #6") || tt.HasText("全部视频") {
		t.Fatalf("expected separate long-video previews: %q", tt.Texts())
	}
	click(t, tt, "在B站查看全部")
	wait()
	if a.hubUI.searchSource != hub.Bili || !tt.HasText("gpt6.3 #7") || !tt.HasText("加载更多") ||
		tt.HasText("gpt6.3 on YouTube") || ytCalls.Load() != 2 {
		t.Fatalf("expected only the full Bilibili page: %q", tt.Texts())
	}
	click(t, tt, "返回")
	if a.hubUI.hubSearchResults != videos || !tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") {
		t.Fatalf("back skipped the long-video groups: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if !a.onPage(pageHub) || a.hubUI.hubSearchResults != global || !tt.HasText("全部视频") {
		t.Fatalf("missing grouped results after back: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !a.videoRoot() || a.mode != modeYouTube || a.query != "gpt6.3" || tt.HasText("排行榜") {
		t.Fatalf("did not return to Videos: %q", tt.Texts())
	}
	click(t, tt, "搜索来源")
	click(t, tt, "选择YouTube")
	wait()
	if a.hubUI.query != "gpt6.3" || a.hubUI.searchSource != hub.YouTube || ytCalls.Load() != 3 {
		t.Fatalf("selection did not immediately rerun query: %q", tt.Texts())
	}
}

func TestHubBiliSearchOrder(t *testing.T) {
	a, tt := allModesApp(t)
	var attempts atomic.Int32
	a.ensureBili().svc.(*stubBiliService).searchFn = func(_ context.Context, q string, page int, order bili.SearchOrder) ([]bili.Video, bool, error) {
		if order == bili.SearchMostDanmaku && attempts.Add(1) == 1 {
			return nil, false, errors.New("offline")
		}
		title := fmt.Sprintf("%s/%s/%d", q, order, page)
		return []bili.Video{{BVID: fmt.Sprint(page), Title: title}}, page == 1, nil
	}
	a.openScopedSearch("星球", hubVideos)
	tt.Frame()
	parent := a.hubUI.hubSearchResults
	if tt.HasText("最多弹幕") {
		t.Fatal("video sort shown on mixed previews")
	}
	a.expandHubSearch(hub.Bili)
	tt.Frame()
	old := a.hubUI.hubSearchResults
	// Change order before consuming the initial response.
	click(t, tt, "最多弹幕")
	waitUntil(t, a, tt, "sorted request failed", func() bool {
		return len(old.pending) == 0 && len(a.hubUI.pending) == 0
	})
	if tt.HasText("星球//1") || !tt.HasText("重试") {
		t.Fatalf("old results replaced the sorted search: %q", tt.Texts())
	}
	click(t, tt, "重试")
	waitUntil(t, a, tt, "sorted retry", func() bool { return tt.HasText("星球/dm/1") })
	click(t, tt, "加载更多")
	waitUntil(t, a, tt, "sorted second page", func() bool { return tt.HasText("星球/dm/2") })
	click(t, tt, "返回")
	if a.hubUI.hubSearchResults != parent {
		t.Fatal("sorting changed the back path")
	}
}

func TestChannelSearchPickerUsesSelectedSource(t *testing.T) {
	for _, mode := range []appMode{modeDouyin, modeHongguo, modeBili, modeYouTube, modeRenren, modeTVBox, modeFanqie} {
		t.Run(mode.String(), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.switchMode(mode)
			a.query = "猫"
			tt.Frame()
			tt.Frame()
			if picker, ok := tt.Access("搜索来源"); !ok || picker.Value != sourceLabel(mode) {
				t.Fatalf("channel default: %+v %q", picker, tt.Texts())
			}
			click(t, tt, "搜索来源")
			want := hub.Bili
			if mode == modeBili {
				want = hub.YouTube
			}
			click(t, tt, "选择"+hubSearchName(want))
			if !a.onPage(pageHub) || a.hubUI.query != "猫" || len(a.hubUI.sections) != 1 || a.hubUI.sections[0].Source != want || a.mode != mode {
				t.Fatalf("did not search just %s in place: %q", want, tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.mode != mode || a.onPage(pageHub) || a.query != "猫" {
				t.Fatalf("lost original channel after Escape: %q", tt.Texts())
			}
		})
	}
}

func TestHubSearchOneVisibleProviderSkipsPreview(t *testing.T) {
	a, tt := allModesApp(t)
	for _, m := range a.modes.shown() {
		if m != modeBili {
			a.modes.hide(m, true)
		}
	}
	a.ensureBili().svc.(*stubBiliService).searchFn = func(context.Context, string, int, bili.SearchOrder) ([]bili.Video, bool, error) {
		var items []bili.Video
		for i := range 8 {
			items = append(items, bili.Video{BVID: fmt.Sprint(i), Title: fmt.Sprintf("Full %d", i)})
		}
		return items, true, nil
	}
	a.openBijouHome()
	a.openHubSearch("猫")
	tt.Frame()
	waitUntil(t, a, tt, "full Bili page", func() bool { return len(a.hubUI.pending) == 0 })
	tt.Frame()
	if !tt.HasText("Full 7") || tt.HasText("全部视频") || !tt.HasText("加载更多") {
		t.Fatalf("single enabled provider still clipped: %v", tt.Texts())
	}
	click(t, tt, "Full 0")
	tt.Frame()
	click(t, tt, "返回")
	tt.Frame()
	if !a.onPage(pageHub) || !tt.HasText("Full 7") {
		t.Fatalf("back skipped results: %v", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !a.bijouHomeOpen || !tt.HasText("继续观看") || tt.HasText("排行榜") {
		t.Fatalf("back exposed a provider instead of Home: %v", tt.Texts())
	}
	a.openScopedSearch("猫", hubVideos)
	waitUntil(t, a, tt, "only enabled video provider", func() bool { return len(a.hubUI.pending) == 0 })
	tt.Frame()
	if !tt.HasText("Full 7") || tt.HasText("在B站查看全部") || !tt.HasText("加载更多") {
		t.Fatalf("single video provider still clipped: %v", tt.Texts())
	}
}

func TestScopedSearchSuggestions(t *testing.T) {
	a := newHubApp(t)
	a.openBijouHome()
	a.query = "other channel"
	b := a.ensureBili()
	b.suggestDelay = 1
	svc := b.svc.(*stubBiliService)
	svc.hotSearchFn = func(context.Context) ([]bili.HotWord, error) {
		return []bili.HotWord{{Keyword: "B站热词"}}, nil
	}
	svc.suggestFn = func(_ context.Context, q string) ([]string, error) {
		return []string{q + "的联想词"}, nil
	}
	tt := newTester(a)
	tt.Frame()
	click(t, tt, "搜索来源")
	click(t, tt, "选择哔哩哔哩")
	click(t, tt, "在 哔哩哔哩 里搜索")
	waitUntil(t, a, tt, "Bili hot words", func() bool { return tt.HasText("B站热词") })
	tt.Type("猫")
	tt.Frame()
	waitUntil(t, a, tt, "Bili suggestions", func() bool { return tt.HasText("猫的联想词") })
	click(t, tt, "猫的联想词")
	if !a.onPage(pageHub) || a.hubUI.searchSource != hub.Bili || a.hubUI.query != "猫的联想词" || a.query != "other channel" || a.yt != nil {
		t.Fatalf("suggestion ignored selection or overwrote channel query: %v", tt.Texts())
	}
}

func TestHubExpandKeepsScrollAndLateResponses(t *testing.T) {
	a := newHubApp(t)
	a.openBijouHome()
	a.bijouHomeQuery = "猫"
	ready := make(chan struct{})
	defer func() {
		select {
		case <-ready:
		default:
			close(ready)
		}
	}()
	a.ensureBili().svc.(*stubBiliService).searchFn = func(context.Context, string, int, bili.SearchOrder) ([]bili.Video, bool, error) {
		<-ready
		return []bili.Video{{BVID: "BVcat", Title: "来自 B 站"}}, false, nil
	}
	a.newHGService = func(hg.Config) (hg.Service, error) {
		return &stubHGService{searchFn: func(context.Context, string, string, hg.SearchFilter) (hg.Page[hg.Series], error) {
			var items []hg.Series
			for i := range 10 {
				items = append(items, hg.Series{ID: fmt.Sprint(i + 1), Title: fmt.Sprintf("短剧 %d", i+1)})
			}
			return hg.Page[hg.Series]{Items: items}, nil
		}}, nil
	}
	tt := newTesterSized(a, 840, 500)
	a.openHubSearch("猫")
	waitUntil(t, a, tt, "preview", func() bool { return tt.HasText("在红果查看全部") })
	tt.Frame()
	grouped := a.hubUI.hubSearchResults
	grouped.searchScroll.Y = 12
	tt.Frame()
	if grouped.searchScroll.Y != 12 || tt.HasText("短剧 7") {
		t.Fatalf("unexpected preview scroll or limit: %+v", grouped.searchScroll)
	}
	click(t, tt, "在红果查看全部")
	waitUntil(t, a, tt, "expanded", func() bool { return tt.HasText("短剧 10") })
	close(ready)
	waitUntil(t, a, tt, "late response", func() bool { return len(grouped.pending) == 0 })
	if tt.HasText("来自 B 站") || len(a.hubUI.sections) != 1 || a.mode != modeDouyin || !a.bijouHomeOpen {
		t.Fatalf("late reply changed current search: %v", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !tt.HasText("来自 B 站") || grouped.searchScroll.Y != 12 || a.hubUI.hubSearchResults != grouped {
		t.Fatalf("missing original results or scroll: %+v %v", grouped.searchScroll, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.onPage(pageHub) || !a.bijouHomeOpen || a.bijouHomeQuery != "猫" {
		t.Fatal("back did not return to home")
	}
}
