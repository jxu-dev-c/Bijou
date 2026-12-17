package app

import (
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestBijouWindowTitleAndBrandIdentity(t *testing.T) {
	t.Parallel()
	if logo == biliLogo || logo == youtubeLogo {
		t.Fatal("Bijou app logo must be distinct from both channel badges")
	}
	a := &app{}
	for i := range modeCount {
		m := appMode(i)
		a.mode = m
		if got := a.windowTitle(); got != brandName {
			t.Errorf("mode %s windowTitle = %q, want %q", m, got, brandName)
		}
		if label := sourceLabel(m); label == "" {
			t.Errorf("mode %s has empty sourceLabel", m)
		}
	}
}

func TestBijouSidebarBreakpointAndToggleShortcut(t *testing.T) {
	t.Parallel()
	a := testApp(&app{})

	tt := newTester(a)

	// Narrow 1100x760 stays in compact rail mode (contentLeft = 88).
	tt.SetSize(1100, 760)
	tt.Frame()
	if a.sidebarExpanded() {
		t.Fatal("expected sidebar collapsed to rail at width 1100")
	}
	if got := a.pageLeft(); got != contentLeft {
		t.Fatalf("pageLeft at 1100 = %v, want %v", got, contentLeft)
	}

	// Wide 1440x900 expands into the 220px Apple TV macOS sidebar (pageLeft = 236).
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	if !a.sidebarExpanded() {
		t.Fatal("expected Apple TV sidebar expanded at width 1440")
	}
	if got := a.pageLeft(); got != bijouSidebarPageLeft {
		t.Fatalf("pageLeft at 1440 = %v, want %v", got, bijouSidebarPageLeft)
	}
	for _, want := range []string{"首页", "资料库", "继续观看", "来源", "YouTube", "长视频"} {
		if !tt.HasText(want) {
			t.Errorf("expanded sidebar missing %q; texts=%q", want, tt.Texts())
		}
	}
	if title, ok := tt.Find("首页"); !ok || title.X >= bijouSidebarWidth || title.Y >= 90 || tt.HasText(brandName) {
		t.Fatalf("expected the current page above the sidebar navigation, got %+v, %q", title, tt.Texts())
	}

	// The sidebar shortcut is Control+Command+S on macOS and Ctrl+Alt+S elsewhere.
	mods := sidebarShortcut(runtime.GOOS)
	tt.Key(mods, ui.KeyS)
	tt.Frame()
	if a.sidebarExpanded() || a.pageLeft() != contentLeft {
		t.Fatalf("after shortcut collapse: expanded=%v pageLeft=%v", a.sidebarExpanded(), a.pageLeft())
	}
	tt.Key(mods, ui.KeyS)
	tt.Frame()
	if !a.sidebarExpanded() || a.pageLeft() != bijouSidebarPageLeft {
		t.Fatalf("after shortcut expand: expanded=%v pageLeft=%v", a.sidebarExpanded(), a.pageLeft())
	}

	// Context menu on a sidebar channel offers Split View and Hide Channel.
	if err := tt.RightClick("切换到 YouTube"); err != nil {
		t.Fatalf("right-click YouTube channel: %v", err)
	}
	tt.Frame()
	menu := tt.Menu()
	if !slices.Contains(menu, "在副栏打开") || !slices.Contains(menu, "隐藏此频道") {
		t.Fatalf("unexpected channel context menu: %q", menu)
	}
}

func TestBijouCompactRailProvidesUpNextHomeAccess(t *testing.T) {
	a := newHubApp(t)

	a.hub.Record(hub.Item{
		Source:    hub.YouTube,
		ID:        "yt-compact",
		Title:     "Compact Rail Up Next Item",
		Duration:  10 * time.Minute,
		Progress:  3 * time.Minute,
		WatchedAt: time.Now().Add(-2 * time.Minute),
	})
	tt := newTester(a)
	tt.SetSize(1100, 760)
	tt.Frame()
	if a.sidebarExpanded() {
		t.Fatal("expected compact rail at width 1100")
	}
	if err := tt.Click("继续观看"); err != nil {
		t.Fatalf("compact rail missing 继续观看 entry: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if !a.bijouHomeOpen || !tt.HasText("Compact Rail Up Next Item") {
		t.Fatalf("compact rail did not open Up Next home: open=%v texts=%q", a.bijouHomeOpen, tt.Texts())
	}
}

func TestBijouUpNextHeroSelectionAndLocalView(t *testing.T) {
	now := time.Now()
	items := []hub.Item{
		{Source: hub.Bili, ID: "done1", Title: "已看完的视频", Duration: 10 * time.Minute, Progress: 10 * time.Minute, WatchedAt: now.Add(-1 * time.Minute)},
		{Source: hub.YouTube, ID: "series1", Title: "旅行日志", Episode: 8, Duration: 6 * time.Minute, Progress: 2 * time.Minute, WatchedAt: now.Add(-5 * time.Minute)},
		{Source: hub.YouTube, ID: "yt1", Title: "Older Unfinished", Duration: 20 * time.Minute, Progress: 4 * time.Minute, WatchedAt: now.Add(-1 * time.Hour)},
	}
	hero, ok := bijouHeroCandidate(items)
	if !ok || hero.ID != "series1" {
		t.Fatalf("bijouHeroCandidate = (%+v, %v), want latest unfinished series1", hero, ok)
	}

	// When all items are finished, fall back to the most recent watched item.
	finishedOnly := []hub.Item{items[0]}
	hero2, ok2 := bijouHeroCandidate(finishedOnly)
	if !ok2 || hero2.ID != "done1" {
		t.Fatalf("bijouHeroCandidate(finished only) = (%+v, %v), want done1", hero2, ok2)
	}

	// Opening Up Next renders hero + shelves strictly from local hub.json
	// without triggering lazy initialization of untouched mode services.
	a := newHubApp(t)

	for _, it := range items {
		a.hub.Record(it)
	}
	tt := newTester(a)
	tt.SetSize(1440, 900)
	tt.Frame()
	if err := tt.Click("继续观看"); err != nil {
		t.Fatalf("click 继续观看: %v", err)
	}
	tt.Frame()
	if !a.bijouHomeOpen {
		t.Fatal("expected bijouHomeOpen true after clicking 继续观看")
	}
	if a.yt != nil {
		t.Fatal("Up Next home must not lazily initialize untouched channel services")
	}
	for _, want := range []string{"旅行日志", "继续播放 第8集", "从头播放", "按频道浏览"} {
		if !tt.HasText(want) {
			t.Errorf("Up Next home missing %q; texts=%q", want, tt.Texts())
		}
	}

	// Escape returns from Up Next to the active channel.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.bijouHomeOpen {
		t.Fatal("expected Escape to close Up Next home")
	}
}
