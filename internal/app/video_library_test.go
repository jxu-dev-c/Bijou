package app

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestVideosLibraryAndBack(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	for _, m := range []appMode{modeBili, modeYouTube} {
		if _, found := tt.Access("切换到 " + modeTitle(m)); found {
			t.Fatalf("combined sidebar also lists %v", m)
		}
	}
	b := a.ensureBili().homeList(0)
	b.loaded, b.hasMore = true, false
	b.items = []bili.Video{{BVID: "BV1", Title: "B1", Duration: time.Minute}, {BVID: "BV2", Title: "B2"}}
	y := a.ensureYT().home
	y.loaded, y.hasMore = true, false
	y.items = []yt.Video{{ID: "short", Title: "Vertical", IsShort: true}, {ID: "yt1", Title: "Y1", Author: "Touring"}}
	if err := tt.Click("主页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	shot(t, tt, "video-library.png")
	if mixed := a.videoFeed(false).items; !a.videoRoot() || tt.HasText("Vertical") || len(mixed) != 3 {
		t.Fatalf("mixed library: %v", tt.Texts())
	}
	for card, source := range map[string]string{"B1": "哔哩哔哩", "Y1": "YouTube"} {
		if got, _ := tt.AccessByRole(ui.RoleButton, card); got.Description != source {
			t.Errorf("card %s describes %q, want source %q", card, got.Description, source)
		}
	}
	var last ui.Rect
	for _, name := range []string{"B1", "Y1", "B2"} {
		card, ok := tt.Access(name)
		if !ok || card.Bounds.W < 200 || card.Bounds.H < 110 || card.Bounds.Y < last.Y || (card.Bounds.Y == last.Y && card.Bounds.X <= last.X) {
			t.Fatalf("%s bounds %+v after %+v, texts %v", name, card.Bounds, last, tt.Texts())
		}
		last = card.Bounds
	}
	if err := tt.Click("B1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.biliPlaying() || a.videoRoot() || a.bili.player.video.BVID != "BV1" {
		t.Fatalf("opening card: %v", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.videoRoot() || !tt.HasText("Y1") {
		t.Fatalf("back lost library: %v", tt.Texts())
	}
	a.modes.hide(modeBili, true)
	tt.Frame()
	if tt.HasText("B1") || !tt.HasText("Y1") {
		t.Fatalf("hidden channel in video grid: %v", tt.Texts())
	}
}

func TestVideoSearchEnabledSources(t *testing.T) {
	a, tt := allModesApp(t)
	a.ensureBili().svc.(*stubBiliService).searchFn = func(_ context.Context, q string, _ int, _ bili.SearchOrder) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BV1", Title: q + " first"}}, false, nil
	}
	a.ensureYT().svc.(*stubYTService).searchFn = func(_ context.Context, q, _ string) (yt.FeedPage, error) {
		return yt.FeedPage{Items: []yt.Video{{ID: "short", Title: "Vertical", IsShort: true}, {ID: "yt1", Title: q + " second"}}}, nil
	}
	a.openVideos(modeBili)
	tt.Frame()
	click(t, tt, "搜索")
	tt.Type("Harbour")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitUntil(t, a, tt, "grouped search", func() bool { return len(a.hubUI.pending) == 0 })
	tt.Frame()
	shot(t, tt, "video-search.png")
	if len(a.hubUI.sections) != 2 || tt.HasText("Vertical") || !tt.HasText("Harbour first") || !tt.HasText("Harbour second") || a.hubUI.searchSource != hubVideos {
		t.Fatalf("search opened unrelated sources or omitted results: %+v, %v", a.hubUI.sections, tt.Texts())
	}
	if !tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") || tt.HasText("全部视频") {
		t.Fatalf("missing source previews: %q", tt.Texts())
	}
	edit := func(label, query, suffix string) {
		t.Helper()
		field, ok := tt.Access(label)
		if !ok || field.Value != query || field.Bounds.W <= 0 || field.Bounds.Y >= topBarHeight {
			t.Fatalf("missing editable query %q in the toolbar: %+v", query, field)
		}
		click(t, tt, label)
		tt.Key(0, ui.KeyEnd)
		tt.Type(suffix)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		waitUntil(t, a, tt, "edited search", func() bool {
			return tt.HasText(query+suffix+" second") && len(a.hubUI.pending) == 0
		})
	}
	edit("搜索长视频", "Harbour", " Lights")
	if !tt.HasText("Harbour Lights first") || tt.HasText("Vertical") {
		t.Fatalf("editing changed the long-video scope: %q", tt.Texts())
	}
	grouped := a.hubUI.hubSearchResults
	click(t, tt, "在YouTube查看全部")
	waitUntil(t, a, tt, "YouTube results", func() bool { return len(a.hubUI.pending) == 0 })
	if tt.HasText("Vertical") || tt.HasText("Harbour Lights first") || !tt.HasText("Harbour Lights second") {
		t.Fatalf("expanded YouTube results lost their scope: %q", tt.Texts())
	}
	edit("在 YouTube 里搜索", "Harbour Lights", " Live")
	if tt.HasText("Harbour Lights Live first") || tt.HasText("Vertical") {
		t.Fatalf("editing changed the YouTube scope: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hubUI.hubSearchResults != grouped || !tt.HasText("在B站查看全部") {
		t.Fatalf("Escape lost long-video groups: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if !a.videoRoot() || a.query != "Harbour" {
		t.Fatalf("back lost the video library: %q", tt.Texts())
	}
}

func TestHomeVideoSearchUsesSharedCards(t *testing.T) {
	a, tt := allModesApp(t)
	a.splitSources = true
	a.ensureBili().svc.(*stubBiliService).searchFn = func(context.Context, string, int, bili.SearchOrder) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BV1", Title: "Shore"}}, false, nil
	}
	a.ensureYT().svc.(*stubYTService).searchFn = func(context.Context, string, string) (yt.FeedPage, error) {
		return yt.FeedPage{Items: []yt.Video{{ID: "Y1", Title: "Reef"}, {ID: "S1", Title: "Short", IsShort: true}}}, nil
	}
	a.openBijouHome()
	tt.Frame()
	tt.Frame()
	if picker, ok := tt.Access("搜索来源"); !ok || picker.Value != "长视频" {
		t.Fatalf("home search default: %+v", picker)
	}
	click(t, tt, "搜索长视频")
	tt.Type("sea")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitUntil(t, a, tt, "home search", func() bool { return a.onPage(pageHub) && len(a.hubUI.pending) == 0 })
	tt.Frame()
	if a.hubUI.searchSource != hubVideos || a.hubUI.query != "sea" || tt.HasText("Short") ||
		tt.HasText("全部视频") || !tt.HasText("在B站查看全部") || !tt.HasText("在YouTube查看全部") {
		t.Fatalf("expected long-video results directly: %q", tt.Texts())
	}
	for _, name := range []string{"Shore", "Reef"} {
		card, ok := tt.Access(name)
		if !ok || card.Bounds.H < 100 || card.Bounds.W < 200 {
			t.Fatalf("card %v: %+v, %v", name, card.Bounds, tt.Texts())
		}
	}
}

func TestHomeVideoSearchOpensLink(t *testing.T) {
	a, tt := allModesApp(t)
	a.query = "channel query"
	a.openBijouHome()
	tt.Frame()
	tt.Frame()
	const link = "https://www.bilibili.com/video/BV1nVs16tESg/"
	click(t, tt, "搜索长视频")
	tt.Type(link)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.biliPlaying() || a.bili.player.video.BVID != "BV1nVs16tESg" || a.onPage(pageHub) {
		t.Fatalf("home link did not open the player: %q", tt.Texts())
	}
	click(t, tt, "返回")
	tt.Frame()
	if field, ok := tt.Access("搜索长视频"); !ok || field.Value != link || !a.bijouHomeOpen || a.query != "channel query" {
		t.Fatalf("Back lost the home or channel query: %+v, %q", field, a.query)
	}
}

func TestVideoCreatorSidebarVisibility(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(modeTitle(mode), func(t *testing.T) {
			a, tt := allModesApp(t)
			a.switchMode(mode)
			tt.SetSize(1440, 900)
			tt.Frame()
			tt.Frame()
			if a.sidebarExpanded() || tt.HasText("资料库") || !tt.HasText("首页") {
				t.Fatal("browse page should show floating channel navigation")
			}
			if mode == modeBili {
				a.biliOpenSpace(42, "Creator", "")
			} else {
				a.ytOpenChannel("channel", "Creator", "")
			}
			tt.Frame()
			tt.Frame()
			if a.sidebarExpanded() || tt.HasText("资料库") {
				t.Fatal("full-width creator page must not reserve a sidebar background")
			}
			// Up Next can cover a creator route still on the provider's stack.
			a.openBijouHome()
			tt.Frame()
			tt.Frame()
			if !a.sidebarExpanded() || !tt.HasText("资料库") {
				t.Fatal("Up Next should restore the sidebar over a creator route")
			}
			a.bijouHomeOpen = false
			tt.Frame()
			if err := tt.Click("返回"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if a.sidebarExpanded() || tt.HasText("资料库") || a.sidebarCollapsed || !tt.HasText("首页") {
				t.Fatal("returning to browse should restore the sidebar preference")
			}
		})
	}
}

func TestVideoCreatorAndBack(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
	a.prepareYTSABR = func(context.Context, yt.Service, *yt.WatchSession) (string, []byte, error) {
		return "", nil, context.Canceled
	}
	y := a.ensureYT()
	svc := y.svc.(*stubYTService)
	svc.watchFn = func(context.Context, string) (*yt.WatchSession, error) { return nil, context.Canceled }
	svc.channelFn = func(context.Context, string, string) (yt.ChannelInfo, error) {
		return yt.ChannelInfo{Name: "Studio", Videos: []yt.Video{{ID: "clip", Title: "Behind the scenes"}}}, nil
	}
	a.switchMode(modeYouTube)
	v := yt.Video{ID: "feature", Title: "Feature", Author: "Studio", ChannelID: "channel"}
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: v.ID, Duration: time.Hour, Progress: time.Minute})
	y.stack = []*ytPage{{kind: ytPagePlayer, video: v}}
	y.player = &ytPlayer{paused: true, video: v, detail: yt.VideoDetail{Video: v}, comments: newYTCommentFeed()}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("频道主页"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "creator videos", func() bool { return tt.HasText("Behind the scenes") })
	checkSourceBadge(t, tt, "Behind the scenes", modeYouTube, false)
	if _, ok := tt.Access("搜索"); !ok || !tt.HasText("Studio") || !tt.HasText("+ 订阅") || tt.HasText(brandName) {
		t.Fatalf("missing shared toolbar or creator details: %q", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if y.player == nil || y.player.video.ID != v.ID || y.player.resume != time.Minute || countText(tt, "Feature") != 1 {
		t.Fatalf("back did not restore video and position: %q", tt.Texts())
	}
}

func TestVideoCreatorRetryKeepsPreviousPage(t *testing.T) {
	a, tt := allModesApp(t)
	var attempts atomic.Int32
	a.ensureYT().svc.(*stubYTService).channelFn = func(_ context.Context, _, cursor string) (yt.ChannelInfo, error) {
		if cursor == "" {
			return yt.ChannelInfo{Videos: []yt.Video{{ID: "first", Title: "First clip"}}, Continuation: "next"}, nil
		}
		if attempts.Add(1) == 1 {
			return yt.ChannelInfo{}, errors.New("offline")
		}
		// A repeated cursor must not trigger another automatic request.
		return yt.ChannelInfo{Videos: []yt.Video{{ID: "second", Title: "Second clip"}}, Continuation: cursor}, nil
	}
	a.switchMode(modeYouTube)
	a.ytOpenChannel("channel", "Studio", "")
	waitUntil(t, a, tt, "channel retry", func() bool { return tt.HasText("重试") })
	click(t, tt, "重试")
	waitUntil(t, a, tt, "remaining clips", func() bool { return tt.HasText("Second clip") })
	if attempts.Load() != 2 || !tt.HasText("First clip") || !tt.HasText("没有更多了") || tt.HasText("重试") {
		t.Fatalf("unexpected continuation after retry: %q", tt.Texts())
	}
}

func TestPlayerHomeSkipsNestedVideoPages(t *testing.T) {
	for _, theater := range []bool{false, true} {
		a, tt := allModesApp(t)
		a.openVideos(modeYouTube)
		y := a.yt
		v := yt.Video{ID: "clip", Title: "Behind the scenes"}
		y.stack = []*ytPage{{kind: ytPagePlayer}, {kind: ytPageChannel}, {kind: ytPagePlayer, video: v}}
		vp := &fakeVideoPlayer{playing: true, dur: time.Minute}
		y.player = &ytPlayer{pl: players{vp: vp}, video: v, comments: newYTCommentFeed()}
		a.setFullScreen(theater)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("首页"); err != nil {
			t.Fatalf("theater=%v: %v, %q", theater, err, tt.Texts())
		}
		tt.Frame()
		if vp.Playing() || !vp.closed {
			t.Fatalf("theater=%v: Home left the stream open", theater)
		}
		if !a.videoRoot() || a.theater || a.fullScreen() || y.player != nil || len(y.stack) != 0 || !tt.HasText("主页") {
			t.Fatalf("theater=%v: Home did not leave the player for Videos: %q", theater, tt.Texts())
		}
	}
}

func TestVideoLibraryLoadMore(t *testing.T) {
	a := testApp(&app{})
	var biliCalls, ytCalls atomic.Int32
	b := a.ensureBili()
	b.svc.(*stubBiliService).recommendFn = func(_ context.Context, page int) ([]bili.Video, error) {
		biliCalls.Add(1)
		if page == 1 {
			return []bili.Video{{BVID: "BV1", Title: "One"}}, nil
		}
		return []bili.Video{{BVID: "BV2", Title: "Two"}}, nil
	}
	y := a.ensureYT()
	y.svc.(*stubYTService).homeFn = func(_ context.Context, cont string) (yt.FeedPage, error) {
		if ytCalls.Add(1) == 2 {
			return yt.FeedPage{}, errors.New("offline")
		}
		if cont == "" {
			return yt.FeedPage{Items: []yt.Video{{ID: "1", Title: "First"}}, HasMore: true, Continuation: "next"}, nil
		}
		if cont == "next" {
			return yt.FeedPage{Items: []yt.Video{{ID: "2", Title: "Second"}}, HasMore: true, Continuation: "shorts"}, nil
		}
		return yt.FeedPage{Items: []yt.Video{{ID: "3", Title: "Short", IsShort: true}}, HasMore: true, Continuation: "more"}, nil
	}
	a.openVideos(modeBili)
	tt := newTester(a)
	tt.Frame()
	waitUntil(t, a, tt, "one source failed, other reached a duplicate page", func() bool {
		return tt.HasText("Two") && tt.HasText("重试") && !tt.HasText("正在载入…")
	})
	click(t, tt, "重试")
	waitUntil(t, a, tt, "failed source recovered", func() bool { return tt.HasText("Second") && tt.HasText("没有更多了") })
	if !tt.HasText("One") || !tt.HasText("First") || !tt.HasText("Two") || tt.HasText("Short") || biliCalls.Load() != 3 || ytCalls.Load() != 4 {
		t.Fatalf("unexpected requests or missing videos, Bili=%d YouTube=%d: %q", biliCalls.Load(), ytCalls.Load(), tt.Texts())
	}
}

func TestSharedWatchGeometry(t *testing.T) {
	for _, m := range []appMode{modeBili, modeYouTube} {
		t.Run(m.String(), func(t *testing.T) {
			const title = "A film in winter"
			a := &app{mode: m}
			var view func(*ui.Context)
			label, tab := sourceLabel(m), "评论"
			switch m {
			case modeBili:
				a.bili = &biliApp{player: &biliPlayer{paused: true, video: bili.Video{BVID: "BV1", Title: title}, comments: newBiliCommentFeed(0), drawerTab: biliDrawerTabComments}}
				a.bili.player.related = []bili.Video{{BVID: "BV2"}}
				a.bili.player.comments.items = []bili.Comment{{RPID: 1, Content: "Hello"}}
				view = func(c *ui.Context) { a.biliPlayerView(c, a.bili, nil) }
			case modeYouTube:
				a.yt = &ytApp{player: &ytPlayer{paused: true, video: yt.Video{ID: "id", Title: title}, comments: newYTCommentFeed(), drawerTab: ytDrawerTabComments}}
				a.yt.player.detail.Related = []yt.Video{{ID: "other"}}
				a.yt.player.comments.items = []yt.Comment{{ID: "1", Author: "Viewer", Text: "Hello"}}
				view = func(c *ui.Context) { a.ytPlayerView(c, a.yt) }
			}
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				ui.Column(c).Fill().Children(func() { view(c) })
			}, 1440, 900)
			tt.Frame()
			tt.Frame()
			if tt.HasText("Hello") || tt.HasText("切换侧栏") {
				t.Fatalf("video should open with the side panel folded: %q", tt.Texts())
			}
			shot(t, tt, "folded-"+m.String()+".png")
			click(t, tt, tab)
			tt.Advance(time.Second)
			for _, size := range [][2]int{{1440, 900}, {960, 620}} {
				tt.SetSize(size[0], size[1])
				for range 3 {
					tt.Frame()
				}
				back, hasBack := tt.Find("返回")
				home, hasHome := tt.Find("首页")
				goBtn, hasGo := tt.Find("搜索按钮")
				search, hasSearch := tt.Find("搜索长视频")
				source, hasSource := tt.Find("搜索来源")
				history, hasHistory := tt.Find("历史")
				// #15: the search docks against the buttons on the right, with
				// no 正在播放. The title is under the video.
				if !hasBack || !hasHome || !hasGo || !hasSearch || !hasSource || !hasHistory || tt.HasText(brandName) || tt.HasText("正在播放") ||
					home.X < back.X+back.W || home.X+home.W > goBtn.X ||
					goBtn.X+goBtn.W > search.X || search.W <= 0 || search.X+search.W > source.X ||
					history.X < source.X+source.W || history.X-(source.X+source.W) > 30 {
					t.Fatalf("%v: back %+v, Home %+v, button %+v, search %+v, source %+v, history %+v", size, back, home, goBtn, search, source, history)
				}
				bar, ok := tt.Find("进度")
				var text ui.Rect // the title under the video
				hasTitle := false
				for _, n := range tt.AccessAll() {
					if n.Name == title && n.Bounds.Y > bar.Y {
						text, hasTitle = n.Bounds, true
					}
				}
				tabButton, hasTab := tt.Access(tab)
				comment, hasComment := tt.Find("Hello")
				if !ok || !hasTitle || countText(tt, title) != 1 || !hasTab || !hasComment || tt.HasText(label) ||
					text.Y < bar.Y+bar.H || text.Y > bar.Y+bar.H/2+44 || comment.X < bar.X+bar.W || text.Y+text.H > tabButton.Bounds.Y ||
					tabButton.Bounds.Y+tabButton.Bounds.H != float32(size[1])-watchRailGap {
					t.Fatalf("%v: stage %+v, title %+v, bottom tab %+v, texts %v", size, bar, text, tabButton.Bounds, tt.Texts())
				}
				controls := []string{"播放", "音量"}
				if m == modeBili {
					controls = append(controls, "弹幕开关", "弹幕输入框", "发送弹幕")
				}
				controls = append(controls, "播放设置")
				if m == modeBili {
					controls = append(controls, "小窗")
				}
				controls = append(controls, "全屏")
				for _, label := range []string{"剧场", "退出剧场", "字幕", "倍速", "清晰度"} {
					if _, ok := tt.Access(label); ok {
						t.Errorf("unexpected standalone control %q", label)
					}
				}
				var right float32
				for _, control := range controls {
					button, ok := tt.Access(control)
					b := button.Bounds
					if !ok || b.H != watchRailW || b.W < watchRailW || b.X < right || b.X+b.W > comment.X || b.Y+b.H > bar.Y {
						t.Errorf("%v: missing, incorrectly sized or overlapping %s: %+v after x=%v", size, control, b, right)
					}
					right = b.X + b.W
				}
				play, _ := tt.Find("播放")
				if play.X-bar.X != watchButtonInset || bar.X+bar.W-right != watchButtonInset {
					t.Errorf("%v: open panel track %+v, buttons from %v to %v", size, bar, play.X, right)
				}

				// Folding the details puts both sets of buttons on the same
				// baseline, even when the comments tab unfolds under the pointer.
				click(t, tt, tab)
				tt.Advance(time.Second)
				tt.Frame()
				tt.Frame()
				row := slices.Insert(slices.Clip(controls), slices.Index(controls, "播放设置"), "相关推荐", tab, "AI")
				for _, hover := range []bool{false, true} {
					if hover {
						button, _ := tt.Access(tab)
						tt.Move(button.Bounds.X+10, button.Bounds.Y+10)
						tt.Frame()
						tt.Advance(time.Second)
						tt.Frame()
					}
					top := float32(size[1]) - watchTrackInset - watchTrackHeight - watchRailW
					right = 0
					for _, name := range row {
						button, ok := tt.Access(name)
						r := button.Bounds
						if !ok || r.Y != top || r.H != watchRailW || r.X < right || r.W <= 0 || r.X+r.W > float32(size[0]) {
							t.Errorf("%v: folded %s at %+v after x=%v, want row at %v", size, name, r, right, top)
						}
						right = r.X + r.W
					}
					track, ok := tt.Find("进度")
					play, _ := tt.Find("播放")
					if !ok || track.Y != top+watchRailW || track.X != 0 || track.W != float32(size[0]) ||
						play.X != watchButtonInset || right != track.W-watchButtonInset {
						t.Errorf("%v: folded track %+v, buttons from %v to %v at y=%v", size, track, play.X, right, top)
					}
				}
				a.setFullScreen(true)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				// Switching to fullscreen removes the tabs without resizing
				// the controls or shifting the two groups toward the edges.
				for _, name := range controls {
					if name == "全屏" {
						name = "退出全屏"
					}
					r, ok := tt.Find(name)
					if !ok || r.H != watchRailW || r.W < watchRailW ||
						name == "播放" && r.X != watchButtonInset ||
						name == "退出全屏" && r.X+r.W != float32(size[0])-watchButtonInset {
						t.Errorf("%v: fullscreen %s at %+v", size, name, r)
					}
				}
				a.setFullScreen(false)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				click(t, tt, tab)
				tt.Advance(time.Second)
				tt.Frame()
			}
		})
	}
}

// The longest row, even offscreen, sizes the list and the video together.
// Replacing metadata with the same number of entries must remeasure it.
func TestWatchIndexWidth(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(mode.String(), func(t *testing.T) {
			const w = 1224
			a := &app{mode: mode}
			bp := &biliPlayer{paused: true, drawerTab: biliDrawerTabParts}
			yp := &ytPlayer{paused: true, drawerTab: ytDrawerTabChapters}
			a.bili, a.yt = &biliApp{player: bp}, &ytApp{player: yp}
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				ui.Column(c).Fill().Children(func() {
					if mode == modeBili {
						a.biliPlayerView(c, a.bili, nil)
					} else {
						a.ytPlayerView(c, a.yt)
					}
				})
			}, w, 900)
			measure := func(last string) (panel, video float32) {
				t.Helper()
				bp.detail.Pages = make([]bili.Page, 40)
				yp.detail.Chapters = make([]yt.Chapter, 40)
				for i := range 40 {
					name := onOff(i == 39, last, "湖面")
					bp.detail.Pages[i] = bili.Page{Index: i + 1, CID: int64(i + 1), Part: name, Duration: time.Minute}
					yp.detail.Chapters[i] = yt.Chapter{StartSec: i * 60, Title: name}
				}
				tt.Frame()
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
				row, ok := tt.Access(onOff(mode == modeBili, "P1  湖面", "湖面"))
				bar, found := tt.Find("进度")
				if !ok || !found || bar.X+bar.W > row.Bounds.X {
					t.Fatalf("row %+v, progress %+v, texts %q", row.Bounds, bar, tt.Texts())
				}
				return row.Bounds.W + 2*panelPad, bar.W
			}
			bp.drawerInit, bp.drawerOpen = true, true
			yp.drawerInit, yp.drawerOpen = true, true
			short, wideVideo := measure("远山")
			bp.comments, yp.comments = newBiliCommentFeed(1), newYTCommentFeed()
			bp.comments.items = []bili.Comment{{RPID: 1, Content: "Hello"}}
			yp.comments.items = []yt.Comment{{ID: "1", Text: "Hello"}}
			bp.drawerTab, yp.drawerTab = biliDrawerTabComments, ytDrawerTabComments
			tt.Frame()
			normal, ok := tt.Find("进度")
			bp.drawerTab, yp.drawerTab = biliDrawerTabParts, ytDrawerTabChapters
			mid, midVideo := measure("湖边的第一个清晨")
			long, smallVideo := measure("这里是最后一章，一个非常非常长的标题，不能再把画面挤窄了")
			if !ok || normal.W != smallVideo {
				t.Fatalf("comment tab kept the reduced width: progress %+v, want width %v", normal, smallVideo)
			}
			if !(short < mid && mid < long && long == watchPanelW(w) && wideVideo > midVideo && midVideo > smallVideo) {
				t.Fatalf("panel widths %v %v %v, video widths %v %v %v", short, mid, long, wideVideo, midVideo, smallVideo)
			}
		})
	}
}

func TestWatchTimeFollowsPointer(t *testing.T) {
	var dragging bool
	var dragAt float32
	var seek time.Duration
	track := watchTimeline{
		duration: 2 * time.Minute, at: func() time.Duration { return 15 * time.Second },
		ready: true, dragging: &dragging, dragAt: &dragAt, seek: func(d time.Duration) { seek = d },
	}
	tt := ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		ui.Column(c).Fill().Justify(ui.End).PaddingBottom(watchTrackInset).Children(func() { track.draw(c) })
	}, 640, 240)
	tt.Frame()
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok || bar.W <= 0 || tt.HasText("0:15 / 2:00") {
		t.Fatalf("initial timeline: %+v, %q", bar, tt.Texts())
	}
	y := bar.Y + bar.H/2
	for _, f := range []float32{0, 0.125, 0.5, 0.875, 1} {
		tt.Move(bar.X+watchKnobX(f, bar.W), y)
		tt.Frame()
		tt.Frame()
		want := formatClock(time.Duration(float64(track.duration)*float64(f))) + " / 2:00"
		tip, ok := tt.Find(want)
		if !ok || tip.X < bar.X || tip.X+tip.W > bar.X+bar.W || tip.Y <= y || tip.Y+tip.H > 240 {
			t.Fatalf("tip %q %+v outside track %+v, %q", want, tip, bar, tt.Texts())
		}
	}
	tt.Press(bar.X+bar.W/2, y)
	tt.Move(bar.X+bar.W*0.75, y)
	tt.Frame()
	if !tt.HasText("1:30 / 2:00") || seek != 0 {
		t.Fatalf("scrub preview %q, seek=%v", tt.Texts(), seek)
	}
	tt.Release(bar.X+bar.W*0.75, y)
	tt.Move(12, 12)
	tt.Frame()
	if seek != 90*time.Second || tt.HasText("1:30 / 2:00") {
		t.Fatalf("after leaving timeline: %q, seek=%v", tt.Texts(), seek)
	}
}

func TestWatchTimeFloatsBelowTrack(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream", func() bool { return bp.pl.vp != nil })
	bp.paused, bp.drawerOpen = true, true
	tt.Frame()
	tt.Advance(time.Second)
	bar, ok := tt.Find("进度")
	title, hasTitle := tt.Find(bp.video.Title)
	byline, hasByline := tt.Find(bp.video.Owner.Name)
	if !ok || !hasTitle || !hasByline {
		t.Fatalf("missing player details: %q", tt.Texts())
	}
	x, y := bar.X+bar.W/2, bar.Y+bar.H/2
	tt.Move(x, y)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	dur := bp.duration()
	tip, ok := tt.Find(formatClock(dur/2) + " / " + formatClock(dur))
	if !ok || tip.Y <= y || abs32(tip.X+tip.W/2-x) > 1 {
		t.Fatalf("expected clock below pointer (%v, %v), got %+v", x, y, tip)
	}
	for name, before := range map[string]ui.Rect{"进度": bar, bp.video.Title: title, bp.video.Owner.Name: byline} {
		if after, ok := tt.Find(name); !ok || after != before {
			t.Errorf("%s moved on hover from %+v to %+v", name, before, after)
		}
	}
}

// The channel rail can be hidden without the covers moving. Its single
// restore control and the sidebar shortcut both bring it back.
func TestSidebarShowsAgainAfterHiding(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1280, 820)
	a.ensureYT().home.loaded = true
	a.yt.home.hasMore = false
	a.yt.home.items = []yt.Video{{ID: "test", Title: "One"}}
	a.switchMode(modeYouTube)
	tt.Frame()
	first, _ := tt.Access("One")
	check := func(hidden bool) {
		t.Helper()
		tt.Frame()
		restore, show := tt.Access("显示侧栏")
		_, subs := tt.Access("订阅")
		card, ok := tt.Access("One")
		if show != hidden || subs == hidden || !ok || card.Bounds != first.Bounds || show && restore.Bounds.W < watchRailW {
			t.Fatalf("hidden=%t restore=%t subscriptions=%t card=%+v want=%+v", hidden, show, subs, card.Bounds, first.Bounds)
		}
	}
	check(false)
	chooseHomeAction(t, a, tt, onOff(runtime.GOOS == "darwin", "切换侧栏", "隐藏侧栏"))
	check(true)
	click(t, tt, "显示侧栏")
	check(false)
	tt.Key(sidebarShortcut(runtime.GOOS), ui.KeyS)
	check(true)
	tt.Key(sidebarShortcut(runtime.GOOS), ui.KeyS)
	check(false)
}

// #17: a card's source shows as the logo alone in the cover's corner. The
// card names the source to assistive technology. Clicking the logo opens it.
func TestVideoCardSourceShowsOnlyTheLogo(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1440, 900)
	b := a.ensureBili().homeList(0)
	b.loaded, b.hasMore = true, false
	b.items = []bili.Video{{BVID: "BV1", Title: "B1", Duration: time.Minute}}
	if err := tt.Click("主页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	for _, c := range []struct{ card, source string }{{"B1", "哔哩哔哩"}} {
		card, ok := tt.AccessByRole(ui.RoleButton, c.card)
		if !ok || card.Description != c.source {
			t.Errorf("card %s describes %q, want %q", c.card, card.Description, c.source)
		}
	}
	card, _ := tt.AccessByRole(ui.RoleButton, "B1")
	tt.ClickAt(card.Bounds.X+10+badgeSM/2, card.Bounds.Y+10+badgeSM/2)
	tt.Frame()
	if !a.biliPlaying() || a.bili.player.video.BVID != "BV1" {
		t.Fatal("a click on the logo did not open the card")
	}
}
