package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// The covers go from edge to edge, the top one too, five to a row in the usual
// window, and what is over them stays while they scroll.
func TestHomeFillsTheWindow(t *testing.T) {
	a, tt := homeApp(t)
	tt.Frame()
	first, ok := tt.Access(a.bili.homeList(0).items[0].Title)
	if !ok || first.Bounds.X != homeInset || first.Bounds.Y != homeInset {
		t.Fatalf("the first cover is at %+v", first.Bounds)
	}
	if g := homeGrid(1224); g.cols != 5 || first.Bounds.W != 224 {
		t.Fatalf("%d columns, a cover %v wide", g.cols, first.Bounds.W)
	}
	places := func() map[string]ui.Rect {
		at := map[string]ui.Rect{}
		for _, name := range []string{"主页", "收藏", "历史", "下载", "更多", "搜索", "AI 对话"} {
			b, ok := tt.Access(name)
			if !ok || b.Bounds.W != watchRailW || b.Bounds.H != watchRailW {
				t.Fatalf("%s is not a button of the rail: %+v, %q", name, b.Bounds, tt.Texts())
			}
			at[name] = b.Bounds
		}
		return at
	}
	was := places()
	tt.Scroll(600, 400, 0, 500)
	tt.Frame()
	tt.Frame()
	if row, _ := a.videos.list.Visible(); row == 0 {
		t.Fatal("the feed did not scroll")
	}
	for name, at := range places() {
		if at != was[name] {
			t.Errorf("%s moved from %+v to %+v", name, was[name], at)
		}
	}
	click(t, tt, "主页")
	tt.Frame()
	if row, _ := a.videos.list.Visible(); row != 0 {
		t.Error("a press on the tab on show does not go back to its top")
	}
}

func TestHomeTabsAndSearch(t *testing.T) {
	a, tt := homeApp(t)
	mine := "Harbour lights, part 1"
	click(t, tt, "历史")
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading && tt.HasText(mine) })
	click(t, tt, "搜索")
	tt.Type("harbour")
	tt.Frame()
	tt.Frame()
	if !tt.HasText(mine) || tt.HasText(a.bili.homeList(0).items[0].Title) {
		t.Fatalf("the search does not narrow the history: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hubUI.historyQuery != "" || a.homeTab() != homeHistory || a.homeSearching(homeHistory) {
		t.Fatalf("Escape should end the search alone: %q, tab %v", a.hubUI.historyQuery, a.homeTab())
	}
	click(t, tt, "删除 "+mine)
	tt.Frame()
	if _, ok := a.hub.Get(hub.YouTube, "yt0"); ok || tt.HasText(mine) {
		t.Fatal("the card's button did not take it off the history")
	}
	click(t, tt, "收藏")
	if a.homeTab() != homeSaved {
		t.Fatalf("收藏 opened tab %v", a.homeTab())
	}
	click(t, tt, "下载")
	if a.homeTab() != homeDownloads || !tt.HasText("还没有下载任务") {
		t.Fatalf("下载 opened tab %v: %q", a.homeTab(), tt.Texts())
	}
	click(t, tt, "主页")
	if a.homeTab() != homeFeed || a.bijouHomeOpen {
		t.Fatalf("主页 opened tab %v", a.homeTab())
	}
	click(t, tt, "收藏")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.homeTab() != homeFeed {
		t.Fatalf("Escape left favorites for tab %v", a.homeTab())
	}
}

// What the page has no button for is in its menu, each site's own pages too.
func TestHomeMenu(t *testing.T) {
	a, tt := homeApp(t)
	click(t, tt, "更多")
	if err := tt.ChooseMenuItem("设置"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if !a.onPage(pageSettings) {
		t.Fatal("no settings")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "更多")
	if err := tt.ChooseMenuItem("YouTube"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeYouTube || a.homeTab() != homeChannel || !tt.HasText("订阅") {
		t.Fatalf("YouTube's own pages did not open: %q", tt.Texts())
	}
	click(t, tt, "主页")
	if a.homeTab() != homeFeed {
		t.Fatal("no way back to the home page")
	}
}

func TestHomeAskGrowsFromTheGem(t *testing.T) {
	a, tt := homeApp(t)
	withAgents(a, nil, "codex")
	a.agent.read = true
	click(t, tt, "AI 对话")
	waitUntil(t, a, tt, "agents", func() bool { return a.chat.looked })
	tt.Advance(time.Second)
	tt.Frame()
	box, ok := tt.Access("AI 对话")
	if !ok || box.Bounds.W != chatLineW || !tt.Focused("AI 对话输入框") {
		t.Fatalf("the field: %+v, %q", box.Bounds, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if gem, _ := tt.Access("AI 对话"); a.chat.open || gem.Bounds.W != watchRailW {
		t.Fatalf("Escape should leave the gem: %+v", gem.Bounds)
	}
}
