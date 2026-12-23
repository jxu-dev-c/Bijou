package app

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

func TestBiliFeedWideLayoutAndDensityColumns(t *testing.T) {
	t.Parallel()
	for _, w := range []float32{900, 1280, 1920, 2560, 3200} {
		if g, want := biliGridLayout(w, ""), homeGrid(w); g.cols != want.cols || g.inset != want.inset || !g.full {
			t.Fatalf("default Bilibili grid at %v: %+v, want %+v", w, g, want)
		}
	}
	// The live room keeps its narrower cap.
	if got := biliPageInset(2560); got <= 400 {
		t.Fatalf("biliPageInset(2560) = %v, expected legacy page cap preserved", got)
	}

	cases := []struct {
		winW    float32
		density string
		want    int
	}{
		{1280, "large", 3},
		{1920, "large", 3},
		{2560, "large", 3},
		{3200, "large", 3},
		{1920, "medium", 4},
		{2560, "medium", 4},
		{3200, "medium", 4},
		{1920, "compact", 5},
		{2560, "compact", 5},
		{3200, "compact", 5},
		{900, "large", 2},
	}
	for _, tc := range cases {
		grid := biliGridLayout(tc.winW, tc.density)
		if cols := grid.cols; cols != tc.want {
			t.Errorf("biliGridLayout(%v, %q) = %d, want %d", tc.winW, tc.density, cols, tc.want)
		}
	}
}

func TestBiliHomeDensityAndPartitionPicker(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{
				{AID: 1, BVID: "BV1lay000001", CID: 101, Title: "宽屏卡片一", Duration: 5 * time.Minute, Owner: bili.Author{MID: 1, Name: "作者甲"}, Stat: bili.Stat{View: 88000, Danmaku: 320, Like: 6500}, TName: "科技"},
				{AID: 2, BVID: "BV1lay000002", CID: 102, Title: "宽屏卡片二", Duration: 6 * time.Minute, Owner: bili.Author{MID: 2, Name: "作者乙"}, Stat: bili.Stat{View: 42000}},
				{AID: 3, BVID: "BV1lay000003", CID: 103, Title: "宽屏卡片三", Duration: 7 * time.Minute, Owner: bili.Author{MID: 3, Name: "作者丙"}, Stat: bili.Stat{View: 15000}},
				{AID: 4, BVID: "BV1lay000004", CID: 104, Title: "宽屏卡片四", Duration: 8 * time.Minute, Owner: bili.Author{MID: 4, Name: "作者丁"}, Stat: bili.Stat{View: 9900}},
			}, nil
		},
		regionFn: func(_ context.Context, tid int, _ int) ([]bili.Video, bool, error) {
			return []bili.Video{
				{AID: 5, BVID: "BV1craft0001", CID: 105, Title: "手工分区视频", Owner: bili.Author{MID: 5, Name: "手工匠"}},
			}, false, nil
		},
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "settings.json")
	a, tt, _ := newBiliTestApp(t, svc)
	a.settingsFile = cfgPath
	tt.SetSize(1920, 960)
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "home loaded", func() bool { return a.bili != nil && a.bili.homeList(0).loaded })
	tt.Frame()

	chooseSize := func(name string) {
		t.Helper()
		click(t, tt, "切换视图")
		if err := tt.ChooseMenuItem(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	chooseSize("大卡视图")
	c1, ok1 := tt.Access("宽屏卡片一")
	c3, ok3 := tt.Access("宽屏卡片三")
	c4, ok4 := tt.Access("宽屏卡片四")
	if !ok1 || !ok3 || !ok4 {
		t.Fatalf("expected cards visible: ok=(%v,%v,%v)", ok1, ok3, ok4)
	}
	if c1.Bounds.Y != c3.Bounds.Y || c4.Bounds.Y <= c1.Bounds.Y {
		t.Fatalf("wide 3-col layout unexpected: c1=%+v c3=%+v c4=%+v", c1.Bounds, c3.Bounds, c4.Bounds)
	}

	// Clicking 标准视图 switches to 4 columns so card 4 moves up onto row 1.
	chooseSize("标准视图")
	if a.biliGridDensity != "medium" {
		t.Fatalf("biliGridDensity = %q, want medium", a.biliGridDensity)
	}
	c1, _ = tt.Access("宽屏卡片一")
	c4, _ = tt.Access("宽屏卡片四")
	if c1.Bounds.Y != c4.Bounds.Y {
		t.Fatalf("medium 4-col layout should place card 4 on row 1: c1=%+v c4=%+v", c1.Bounds, c4.Bounds)
	}

	// Density persists across settings reload.
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings: %v", err)
	}
	reloaded := testApp(&app{posted: make(chan func(), 16)})
	reloaded.loadSettings(cfgPath)
	if reloaded.biliGridDensity != "medium" {
		t.Fatalf("reloaded biliGridDensity = %q, want medium", reloaded.biliGridDensity)
	}

	// Every partition remains reachable in a short window, including the
	// last few that used to live in the overflow drawer.
	tt.SetSize(960, 620)
	tt.Frame()
	click(t, tt, "分区")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitUntil(t, a, tt, "craft partition loaded", func() bool {
		return a.bili.partitionID == 1019 && a.bili.homeList(1019).loaded
	})
	if picker, ok := tt.Access("分区"); !ok || picker.Expanded || picker.Value != "手工" {
		t.Fatalf("selection should dismiss the partition picker and name 手工")
	}
	if !tt.HasText("手工") || !tt.HasText("手工分区视频") {
		t.Fatalf("expected 手工 and its videos")
	}
}

func TestBiliCardDisplaysLikeCountTagAndHoverFavorite(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{MID: 1, Name: "测试号"},
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{
				AID: 77, BVID: "BV1card00001", CID: 771,
				Title:    "美食大厨实测",
				Duration: 1588 * time.Second,
				PubDate:  time.Now().Add(-48 * time.Hour),
				Owner:    bili.Author{MID: 88, Name: "老东北美食"},
				Stat:     bili.Stat{View: 756000, Danmaku: 3458, Like: 36000},
				TName:    "美食侦探",
			}}, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "card loaded", func() bool { return tt.HasText("美食大厨实测") })

	cardInfo, ok := tt.Access("美食大厨实测")
	if !ok {
		t.Fatalf("card cover not accessible")
	}
	tt.Move(cardInfo.Bounds.X+cardInfo.Bounds.W/2, cardInfo.Bounds.Y+cardInfo.Bounds.H/2)
	tt.Frame()
	for _, want := range []string{"75.6万", "3458", "3.6万", "26:28", "老东北美食", "美食侦探"} {
		if !tt.HasText(want) {
			t.Fatalf("card missing %q in %q", want, tt.Texts())
		}
	}

	if save, ok := tt.Access("收藏"); !ok || save.Bounds.Y < watchRailGap+watchRailW {
		t.Fatalf("first-row save action should clear the floating toolbar: %+v", save.Bounds)
	}
	if err := tt.Click("收藏"); err != nil {
		t.Fatalf("hover 收藏 click failed: %v", err)
	}
	if !a.favorites.Has("bili", "BV1card00001") {
		t.Fatal("hover action did not save the video")
	}
	if a.bili.player != nil {
		t.Fatalf("clicking hover 收藏 unexpectedly opened the video player")
	}
}

// 关注动态 (#280): the floating creator picker filters to one
// of them, 综合 / 视频 pick what the feed holds, and a picture post opens
// its page rather than the player.
func TestBiliDynamicUpPanelAndKindTabs(t *testing.T) {
	t.Parallel()
	var (
		mu   sync.Mutex
		last bili.DynamicQuery
	)
	svc := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{MID: 1, Name: "测试号"},
		dynamicFn: func(_ context.Context, q bili.DynamicQuery) (bili.DynamicPage, error) {
			mu.Lock()
			last = q
			mu.Unlock()
			video := bili.Video{BVID: "BV1dynall001", CID: 1, Title: "全站新片", Duration: 90 * time.Second,
				Owner: bili.Author{MID: 2, Name: "作者甲"}, Stat: bili.Stat{View: 152000, Danmaku: 1200}}
			switch {
			case q.MID == 99:
				video = bili.Video{BVID: "BV1dynup0001", CID: 2, Title: "飓风新片", Owner: bili.Author{MID: 99, Name: "作者乙"}}
			case q.All:
				return bili.DynamicPage{Items: []bili.Video{video, {Title: "开箱图文", TName: "图文", Link: "https://t.bilibili.com/42", Owner: bili.Author{MID: 2, Name: "作者甲"}}}}, nil
			}
			return bili.DynamicPage{Items: []bili.Video{video}}, nil
		},
		dynamicUpsFn: func(context.Context) ([]bili.DynamicUp, error) {
			return []bili.DynamicUp{{Author: bili.Author{MID: 99, Name: "影视飓风"}, Updated: true}}, nil
		},
	}
	query := func() bili.DynamicQuery {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.SetSize(1920, 960)
	a.switchMode(modeBili)
	a.biliSelectRoot(biliRootDynamic)
	waitUntil(t, a, tt, "videos and UPs loaded", func() bool { return tt.HasText("全站新片") && a.bili.dynamic.upsLoaded })
	card, _ := tt.Access("全站新片")
	if card.Bounds.X != homeInset || card.Bounds.Y != homeInset {
		t.Errorf("the UP picker reserved grid space: %+v", card.Bounds)
	}
	tt.Move(card.Bounds.X+card.Bounds.W/2, card.Bounds.Y+card.Bounds.H/2)
	tt.Frame()
	for _, want := range []string{"15.2万", "1200", "1:30", "全部动态", "综合", "视频"} {
		if !tt.HasText(want) {
			t.Fatalf("动态 is missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("综合"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "综合 loaded", func() bool { return tt.HasText("开箱图文") })
	if q := query(); !q.All || q.MID != 0 {
		t.Fatalf("综合 asked %+v", q)
	}
	if err := tt.Click("开箱图文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u := tt.OpenedURLs(); len(u) != 1 || u[0] != "https://t.bilibili.com/42" || a.bili.player != nil {
		t.Fatalf("the picture post opened %v, player %v", u, a.bili.player != nil)
	}

	click(t, tt, "关注的 UP 主")
	if err := tt.Click("影视飓风"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "one UP's posts", func() bool { return tt.HasText("飓风新片") && !tt.HasText("全站新片") })
	if q := query(); !q.All || q.MID != 99 {
		t.Fatalf("the UP's 综合 asked %+v", q)
	}
	click(t, tt, "关注的 UP 主")
	if err := tt.Click("全部动态"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "every UP again", func() bool { return tt.HasText("全站新片") })
	if q := query(); q.MID != 0 {
		t.Fatalf("全部动态 asked %+v", q)
	}

	// The picker stays usable even at widths that used to hide the UP panel.
	tt.SetSize(900, 800)
	tt.Frame()
	click(t, tt, "关注的 UP 主")
	if !tt.HasText("影视飓风") || !tt.HasText("全站新片") {
		t.Fatalf("narrow 动态: %q", tt.Texts())
	}
}
