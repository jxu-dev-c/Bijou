package app

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestVideoSearchPickerAndPaging(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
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
	click(t, tt, "搜索")
	tt.Advance(time.Second)
	tt.Frame()
	if picker, ok := tt.Access("搜索来源"); !ok || picker.Value != "长视频" {
		t.Fatalf("default video scope: %+v", picker)
	}
	click(t, tt, "搜索来源")
	if !tt.HasText("哔哩哔哩") || !tt.HasText("YouTube") || tt.HasText("全局") {
		t.Fatalf("wrong choices: %q", tt.Texts())
	}
	click(t, tt, "选择哔哩哔哩")
	if a.onPage(pageHub) || biliCalls.Load() != 0 {
		t.Fatal("empty selection started a request")
	}
	click(t, tt, "在 哔哩哔哩 里搜索")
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
	if biliCalls.Load() != 2 || ytCalls.Load() != 0 || !tt.HasText("gpt6.3 #7") || tt.HasText("在B站查看全部") || a.mode != modeYouTube {
		t.Fatalf("expected full results without changing channels: %q", tt.Texts())
	}
	shot(t, tt, "search-bili.png")
	postFrames(a, tt, 3)
	if !tt.HasText("gpt6.3 #7") || !tt.HasText("重试") || biliCalls.Load() != 2 {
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
	tt.Key(0, ui.KeyEscape) // Leave theater.
	click(t, tt, "返回")
	tt.Frame()
	if !a.onPage(pageHub) || a.hubUI.hubSearchResults != results || a.mode != modeYouTube || biliCalls.Load() != 3 || tt.HasText("排行榜") {
		t.Fatalf("player lost search: %q", tt.Texts())
	}
	click(t, tt, "结果来源")
	if tt.HasText("全局") {
		t.Fatalf("unexpected global option: %q", tt.Texts())
	}
	click(t, tt, "选择长视频")
	wait()
	videos := a.hubUI.hubSearchResults
	if videos.searchSource != hubVideos || ytCalls.Load() != 1 || !tt.HasText("gpt6.3 on YouTube") ||
		!tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") ||
		!tt.HasText("gpt6.3 #5") || tt.HasText("gpt6.3 #6") || tt.HasText("全部视频") {
		t.Fatalf("expected separate long-video previews: %q", tt.Texts())
	}
	click(t, tt, "在B站查看全部")
	wait()
	if a.hubUI.searchSource != hub.Bili || !tt.HasText("gpt6.3 #14") || !tt.HasText("没有更多了") ||
		tt.HasText("gpt6.3 on YouTube") || ytCalls.Load() != 1 {
		t.Fatalf("expected only the full Bilibili page: %q", tt.Texts())
	}
	click(t, tt, "返回")
	if a.hubUI.hubSearchResults != videos || !tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") {
		t.Fatalf("back skipped the long-video groups: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.onPage(pageHub) || !a.videoRoot() || a.mode != modeYouTube || a.query != "gpt6.3" || tt.HasText("排行榜") {
		t.Fatalf("did not return to Videos: %q", tt.Texts())
	}
	click(t, tt, "搜索来源")
	click(t, tt, "选择YouTube")
	wait()
	if a.hubUI.query != "gpt6.3" || a.hubUI.searchSource != hub.YouTube || ytCalls.Load() != 2 {
		t.Fatalf("selection did not immediately rerun query: %q", tt.Texts())
	}
}

func TestVideoSearchScrollLoadsNextPage(t *testing.T) {
	a, tt := allModesApp(t)
	var calls atomic.Int32
	next := make(chan struct{}, 1)
	defer close(next)
	a.ensureYT().svc.(*stubYTService).searchFn = func(_ context.Context, q, cursor string) (yt.FeedPage, error) {
		calls.Add(1)
		if cursor == "next" {
			<-next
			return yt.FeedPage{Items: []yt.Video{{ID: "last", Title: "Last video"}}}, nil
		}
		page := yt.FeedPage{HasMore: true, Continuation: "next"}
		for i := range 47 {
			page.Items = append(page.Items, yt.Video{ID: fmt.Sprint(i), Title: fmt.Sprintf("%s %d", q, i)})
		}
		return page, nil
	}
	a.openScopedSearch("Video", hub.YouTube)
	waitUntil(t, a, tt, "first page", func() bool { return tt.HasText("Video 0") })
	postFrames(a, tt, 3)
	if calls.Load() != 1 || tt.HasText("Last video") {
		t.Fatal("requested another page before scrolling near the end")
	}
	tt.Scroll(600, 400, 0, 10000)
	postFrames(a, tt, 4)
	last, ok := tt.Access("Video 46")
	placeholder, loading := tt.AccessByRole(ui.RoleStatus, "正在载入…")
	if !ok || !loading || placeholder.Bounds.Y != last.Bounds.Y ||
		placeholder.Bounds.X <= last.Bounds.X || placeholder.Bounds.W != last.Bounds.W ||
		placeholder.Bounds.H < last.Bounds.H || tt.HasText("没有更多了") {
		t.Fatalf("next slot is not a card-sized placeholder: last=%v status=%v", last.Bounds, placeholder.Bounds)
	}
	next <- struct{}{}
	waitUntil(t, a, tt, "next page", func() bool { return tt.HasText("Last video") })
	if _, loading := tt.AccessByRole(ui.RoleStatus, "正在载入…"); loading || calls.Load() != 2 || !tt.HasText("Video 46") || !tt.HasText("没有更多了") {
		t.Fatalf("expected both pages at the bottom, calls=%d: %q", calls.Load(), tt.Texts())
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
	click(t, tt, "排序")
	click(t, tt, "最多弹幕")
	waitUntil(t, a, tt, "sorted request failed", func() bool {
		return len(old.pending) == 0 && len(a.hubUI.pending) == 0
	})
	if tt.HasText("星球//1") || !tt.HasText("重试") {
		t.Fatalf("old results replaced the sorted search: %q", tt.Texts())
	}
	click(t, tt, "重试")
	waitUntil(t, a, tt, "sorted retry", func() bool { return tt.HasText("星球/dm/1") })
	waitUntil(t, a, tt, "sorted second page", func() bool { return tt.HasText("星球/dm/2") })
	click(t, tt, "返回")
	if a.hubUI.hubSearchResults != parent {
		t.Fatal("sorting changed the back path")
	}
}

func TestChannelSearchPickerUsesSelectedSource(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(mode.String(), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.switchMode(mode)
			a.query = "猫"
			tt.Frame()
			tt.Frame()
			click(t, tt, "搜索")
			tt.Advance(time.Second)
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

func TestChannelLongVideoShortcut(t *testing.T) {
	a, tt := homeApp(t)
	a.openChannel(modeBili)
	tt.Frame()
	click(t, tt, "搜索")
	tt.Advance(time.Second)
	tt.Type("航拍")
	tt.Frame()
	click(t, tt, "搜索长视频")
	if !a.onPage(pageHub) || a.hubUI.searchSource != hubVideos || a.hubUI.query != "航拍" || len(a.hubUI.sections) != 2 {
		t.Fatalf("shortcut did not search both channels: %q", tt.Texts())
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
	tt.Frame()
	click(t, tt, "搜索长视频")
	tt.Type("猫")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitUntil(t, a, tt, "full Bili page", func() bool { return len(a.hubUI.pending) == 0 })
	tt.Frame()
	if a.hubUI.searchSource != hubVideos || !tt.HasText("Full 7") || tt.HasText("在B站查看全部") || !tt.HasText("没有更多了") {
		t.Fatalf("single enabled provider still clipped: %v", tt.Texts())
	}
	click(t, tt, "Full 0")
	tt.Frame()
	tt.Key(0, ui.KeyEscape) // Leave theater.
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

func TestVideoSearchEditAndBack(t *testing.T) {
	a, tt := allModesApp(t)
	var ytCalls atomic.Int32
	a.ensureYT().svc.(*stubYTService).searchFn = func(context.Context, string, string) (yt.FeedPage, error) {
		ytCalls.Add(1)
		return yt.FeedPage{}, nil
	}
	a.ensureBili().svc.(*stubBiliService).searchFn = func(_ context.Context, q string, _ int, _ bili.SearchOrder) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BV1", Title: "B站 · " + q}}, false, nil
	}
	a.openVideos(modeYouTube)
	tt.Frame()
	click(t, tt, "搜索")
	tt.Advance(time.Second)
	tt.Frame()
	click(t, tt, "搜索来源")
	click(t, tt, "选择哔哩哔哩")
	const fieldLabel = "在 哔哩哔哩 里搜索"
	submit := func(suffix, want string) {
		t.Helper()
		click(t, tt, fieldLabel)
		tt.Key(0, ui.KeyEnd)
		tt.Type(suffix)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		waitUntil(t, a, tt, want, func() bool { return tt.HasText("B站 · " + want) })
		if ytCalls.Load() != 0 {
			t.Fatal("Bilibili search also queried YouTube")
		}
	}
	submit("猫", "猫")
	field, ok := tt.Access(fieldLabel)
	if !ok || field.Value != "猫" {
		t.Fatalf("results search field missing or wrong query: %q", field.Value)
	}
	back, _ := tt.Find("返回")
	if field.Bounds.X < back.X+back.W || field.Bounds.Y >= back.Y+back.H || field.Bounds.Y+field.Bounds.H <= back.Y {
		t.Fatalf("expected search to the right of Back in the title bar: search=%v back=%v", field.Bounds, back)
	}
	submit("咪", "猫咪")
	click(t, tt, "返回")
	if picker, ok := tt.Access("搜索来源"); !ok || picker.Value != "哔哩哔哩" {
		t.Fatalf("search source after Back: %q", picker.Value)
	}
	submit("头鹰", "猫头鹰")
}

func TestPlayerSearchEditAndBack(t *testing.T) {
	for _, src := range []hub.Source{hub.Bili, hub.YouTube} {
		t.Run(string(src), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.openVideos(hubSourceMode(src))
			a.hubOpenItem(hub.Item{Source: src, ID: "original", Title: "Original"})
			a.theater = false // Search is in the regular player toolbar.
			tt.Frame()
			tt.Frame()
			click(t, tt, "搜索来源")
			click(t, tt, "选择哔哩哔哩")
			const label = "在 哔哩哔哩 里搜索"
			click(t, tt, label)
			tt.Key(0, ui.KeyT)
			tt.Frame()
			if a.theater {
				t.Fatal("typing in player search triggered the theater shortcut")
			}
			tt.Type("猫")
			tt.Frame()
			click(t, tt, "搜索按钮")
			if !a.onPage(pageHub) || a.hubUI.searchSource != hub.Bili || a.hubUI.query != "猫" {
				t.Fatal("player search ignored the selected source or query")
			}
			click(t, tt, label)
			tt.Key(0, ui.KeyEnd)
			tt.Type("咪")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if a.hubUI.query != "猫咪" || a.hubUI.searchSource != hub.Bili {
				t.Fatal("editing the player search lost the selected source")
			}
			click(t, tt, "返回")
			tt.Frame()
			field, ok := tt.Access(label)
			if !ok || field.Value != "猫" || !a.longVideoPlaying() || a.mode != hubSourceMode(src) || a.onPage(pageHub) {
				t.Fatalf("Back lost the player, source or original query: %+v", field)
			}
		})
	}
}
