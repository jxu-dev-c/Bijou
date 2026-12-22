package app

import (
	"context"
	"runtime"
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
	if err := tt.Click("长视频"); err != nil {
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
	if err := tt.Click("搜索长视频"); err != nil {
		t.Fatal(err)
	}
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

func TestHubVideoShelfUsesSharedCards(t *testing.T) {
	a, tt := allModesApp(t)
	a.ensureBili()
	a.ensureYT()
	a.pushPage(pageHub)
	a.hubUI.mode = hubPanelSearch
	a.hubUI.hubSearchResults = &hubSearchResults{query: "sea", sections: []hub.Section{
		{Source: hub.Bili, Items: []hub.Item{{Source: hub.Bili, ID: "B1", Title: "Shore"}}},
		{Source: hub.YouTube, Items: []hub.Item{{Source: hub.YouTube, ID: "Y1", Title: "Reef"}}},
	}}
	tt.Frame()
	tt.Frame()
	shot(t, tt, "global-video-results.png")
	for _, name := range []string{"Shore", "Reef"} {
		card, ok := tt.Access(name)
		if !ok || card.Bounds.H < 100 || card.Bounds.W < 200 {
			t.Fatalf("card %v: %+v, %v", name, card.Bounds, tt.Texts())
		}
	}
	if err := tt.Click("全部视频"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hubUI.searchSource != hubVideos || a.hubUI.query != "sea" {
		t.Fatalf("did not open the full video search for sea")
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
			if !a.sidebarExpanded() || !tt.HasText("资料库") {
				t.Fatal("browse page should show the expanded sidebar")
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
			if !a.sidebarExpanded() || !tt.HasText("资料库") || a.sidebarCollapsed {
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
	card, _ := tt.AccessByRole(ui.RoleButton, "Behind the scenes")
	if _, ok := tt.Access("搜索长视频"); !ok || card.Description != "YouTube" || !tt.HasText("频道主页 · Studio") || tt.HasText(brandName) {
		t.Fatalf("missing shared toolbar or badge: %q", tt.Texts())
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

func TestPlayerHomeSkipsNestedVideoPages(t *testing.T) {
	for _, theater := range []bool{false, true} {
		a, tt := allModesApp(t)
		a.openVideos(modeYouTube)
		y := a.yt
		v := yt.Video{ID: "clip", Title: "Behind the scenes"}
		y.stack = []*ytPage{{kind: ytPagePlayer}, {kind: ytPageChannel}, {kind: ytPagePlayer, video: v}}
		y.player = &ytPlayer{paused: true, loading: true, video: v, comments: newYTCommentFeed()}
		a.setFullScreen(theater)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("首页"); err != nil {
			t.Fatalf("theater=%v: %v, %q", theater, err, tt.Texts())
		}
		tt.Frame()
		if !a.videoRoot() || a.theater || a.fullScreen() || y.player != nil || len(y.stack) != 0 || !tt.HasText("长视频") {
			t.Fatalf("theater=%v: Home did not leave the player for Videos: %q", theater, tt.Texts())
		}
	}
}

func TestVideoLibraryLoadMore(t *testing.T) {
	a := testApp(&app{})
	b := a.ensureBili()
	b.svc.(*stubBiliService).recommendFn = func(_ context.Context, page int) ([]bili.Video, error) {
		if page == 1 {
			return []bili.Video{{BVID: "BV1", Title: "One"}}, nil
		}
		return []bili.Video{{BVID: "BV2", Title: "Two"}}, nil
	}
	y := a.ensureYT()
	y.svc.(*stubYTService).homeFn = func(_ context.Context, cont string) (yt.FeedPage, error) {
		if cont == "" {
			return yt.FeedPage{Items: []yt.Video{{ID: "1", Title: "First"}}, HasMore: true, Continuation: "next"}, nil
		}
		return yt.FeedPage{Items: []yt.Video{{ID: "2", Title: "Second"}}}, nil
	}
	a.openVideos(modeBili)
	tt := newTester(a)
	tt.Frame()
	waitUntil(t, a, tt, "initial pages", func() bool { return tt.HasText("One") && tt.HasText("First") })
	if err := tt.Click("加载更多"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "both cursors advanced", func() bool { return tt.HasText("Two") && tt.HasText("Second") })
	if !tt.HasText("One") || !tt.HasText("First") {
		t.Fatalf("lost previous videos: %q", tt.Texts())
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
				a.bili.player.comments.items = []bili.Comment{{RPID: 1, Content: "Hello"}}
				view = func(c *ui.Context) { a.biliPlayerView(c, a.bili, nil) }
			case modeYouTube:
				a.yt = &ytApp{player: &ytPlayer{paused: true, video: yt.Video{ID: "id", Title: title}, comments: newYTCommentFeed(), drawerTab: ytDrawerTabComments}}
				a.yt.player.comments.items = []yt.Comment{{ID: "1", Author: "Viewer", Text: "Hello"}}
				view = func(c *ui.Context) { a.ytPlayerView(c, a.yt) }
			}
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				ui.Column(c).Fill().Children(func() { view(c) })
			}, 1440, 900)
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
				panel, hasPanel := tt.Access(tab)
				if !ok || !hasTitle || countText(tt, title) != 1 || !hasPanel || tt.HasText(label) || text.Y < bar.Y+bar.H || panel.Bounds.X < bar.X+bar.W || text.Y+text.H > float32(size[1]) {
					t.Fatalf("%v: stage %+v, title %+v, side tab %+v, texts %v", size, bar, text, panel.Bounds, tt.Texts())
				}
				controls := []string{"播放", "音量"}
				if m == modeBili {
					controls = append(controls, "弹幕开关", "弹幕输入框", "发送弹幕")
				}
				if m == modeYouTube {
					controls = append(controls, "字幕")
				}
				controls = append(controls, "倍速")
				if m == modeBili {
					controls = append(controls, "播放设置")
					if _, ok := tt.Access("字幕"); ok {
						t.Error("captions must be inside playback settings")
					}
				}
				controls = append(controls, "剧场", "全屏")
				var right float32
				for _, control := range controls {
					button, ok := tt.Access(control)
					b := button.Bounds
					if !ok || b.H != watchTarget || b.W < watchTarget || b.X < right || b.X+b.W > panel.Bounds.X {
						t.Errorf("%v: missing, incorrectly sized or overlapping %s: %+v after x=%v", size, control, b, right)
					}
					right = b.X + b.W
				}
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
		ui.Column(c).Fill().Justify(ui.End).Children(func() { track.draw(c) })
	}, 640, 240)
	tt.Frame()
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok || bar.W <= 0 || tt.HasText("0:15 / 2:00") {
		t.Fatalf("initial timeline: %+v, %q", bar, tt.Texts())
	}
	y := bar.Y + bar.H/2
	for _, f := range []float32{0.01, 0.5, 0.99} {
		tt.Move(bar.X+bar.W*f, y)
		tt.Frame()
		tt.Frame()
		want := formatClock(time.Duration(float64(track.duration)*float64(f))) + " / 2:00"
		tip, ok := tt.Find(want)
		if !ok || tip.X < bar.X || tip.X+tip.W > bar.X+bar.W || tip.Y+tip.H > bar.Y {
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

// #11: once 隐藏侧栏 puts the wide sidebar away, every page shows 显示侧栏
// to bring it back, 长视频 among them, and so does the shortcut its tooltip
// names.
func TestSidebarShowsAgainAfterHiding(t *testing.T) {
	pages := []struct {
		name string
		open func(a *app)
	}{
		{"长视频", func(a *app) { a.openVideos(modeBili) }},
		{"YouTube", func(a *app) { a.switchMode(modeYouTube) }},
	}
	for _, p := range pages {
		t.Run(p.name, func(t *testing.T) {
			a, tt := allModesApp(t)
			tt.SetSize(1280, 820)
			p.open(a)
			tt.Frame()
			tt.Frame()
			if err := tt.Click("隐藏侧栏"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if a.sidebarExpanded() || tt.HasText("资料库") {
				t.Fatal("隐藏侧栏 did not put the sidebar away")
			}
			if err := tt.Click("显示侧栏"); err != nil {
				t.Fatalf("no way back: %v", err)
			}
			tt.Frame()
			tt.Frame()
			if !a.sidebarExpanded() || !tt.HasText("资料库") {
				t.Fatal("显示侧栏 did not bring the sidebar back")
			}

			tt.Key(sidebarShortcut(runtime.GOOS), ui.KeyS)
			tt.Frame()
			if a.sidebarExpanded() {
				t.Fatal("the shortcut did not hide the sidebar")
			}
			tt.Key(sidebarShortcut(runtime.GOOS), ui.KeyS)
			tt.Frame()
			if !a.sidebarExpanded() {
				t.Fatal("the shortcut did not show the sidebar")
			}
		})
	}
}

// #17: a card's source shows as the logo alone in the cover's corner. The
// card names the source to assistive technology. Clicking the logo opens it.
func TestVideoCardSourceShowsOnlyTheLogo(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1440, 900)
	b := a.ensureBili().homeList(0)
	b.loaded, b.hasMore = true, false
	b.items = []bili.Video{{BVID: "BV1", Title: "B1", Duration: time.Minute}}
	if err := tt.Click("长视频"); err != nil {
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
