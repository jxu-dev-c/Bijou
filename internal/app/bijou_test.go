package app

import (
	"path/filepath"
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
	a := testApp(&app{splitSources: true})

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
	for _, want := range []string{"首页", "资料库", "继续观看", "来源", "YouTube", "哔哩哔哩"} {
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

func TestSidebarSourceLayout(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a, tt := allModesApp(t)
	a.loadSettings(file)
	a.openVideos(modeBili)
	tt.SetSize(1440, 900)
	check := func(combined, bili, youtube bool) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for label, want := range map[string]bool{
			"长视频":         combined,
			"切换到 哔哩哔哩":    bili,
			"切换到 YouTube": youtube,
		} {
			if _, ok := tt.AccessByRole(ui.RoleButton, label); ok != want {
				t.Errorf("sidebar button %q present = %v, want %v", label, ok, want)
			}
		}
	}
	pick := func(choice string) {
		t.Helper()
		click(t, tt, "设置")
		click(t, tt, "频道与账号")
		click(t, tt, choice)
		tt.Key(0, ui.KeyEscape)
	}
	check(true, false, false)
	pick("分开")
	check(false, true, true)
	if a.videoRoot() || tt.HasText("长视频") {
		t.Fatal("separate sources left the combined library open")
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if !next.splitSources {
		t.Fatal("separate sources did not persist")
	}
	click(t, tt, "切换到 YouTube")
	if a.mode != modeYouTube || a.videoRoot() {
		t.Fatal("YouTube did not open its own feed")
	}
	a.modes.hide(modeBili, true)
	a.playerHome()
	check(false, false, true)
	if a.videoRoot() || !tt.HasText("订阅") {
		t.Fatal("player Home did not return to the separate channel")
	}
	pick("聚合")
	check(true, false, false)
	click(t, tt, "长视频")
	if !a.videoRoot() || !a.modes.hidden[modeBili] {
		t.Fatal("reopening the library should preserve channel visibility")
	}
	tt.Key(ui.Cmd, ui.Key2)
	check(true, false, false)
	if a.videoRoot() || !tt.HasText("订阅") {
		t.Fatal("channel shortcut lost YouTube navigation")
	}
	flushTestSettings(t, a)
	next.loadSettings(file)
	if next.splitSources || next.mode != modeYouTube || !next.modes.hidden[modeBili] {
		t.Fatal("combined layout or channel settings lost on reload")
	}

	a.openSettings(settingsChannels)
	tt.Frame()
	click(t, tt, "分开")
	reset, ok := tt.AccessByRole(ui.RoleButton, "恢复默认")
	if !ok {
		t.Fatal("missing channel reset button")
	}
	tt.ClickAt(reset.Bounds.X+reset.Bounds.W/2, reset.Bounds.Y+reset.Bounds.H/2)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	check(true, false, false)
	if a.modes.hidden[modeBili] {
		t.Fatal("reset did not restore channel visibility")
	}
	flushTestSettings(t, a)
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
	if _, ok := tt.AccessByRole(ui.RoleButton, "搜索"); !ok {
		t.Fatal("home sidebar should open the search page")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "搜索按钮"); !ok {
		t.Fatal("home search field lost its submit button")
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

func TestLibrarySidebarNavigation(t *testing.T) {
	a, tt := allModesApp(t)
	a.openHubLog()
	a.hub.RecordSearch("星球", hub.Bili)
	a.openFavorites()
	a.hubUI.loaded = time.Now()
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	visit := func(label, title string) {
		t.Helper()
		click(t, tt, label)
		tt.Frame()
		if !tt.HasText("资料库") || a.navigationTitle() != title {
			t.Fatalf("%s: title %q, texts %q", label, a.navigationTitle(), tt.Texts())
		}
	}
	visit("历史", "历史")
	visit("下载列表", "下载列表")
	if b, ok := tt.Access("返回"); !ok || b.Bounds.X < bijouSidebarWidth {
		t.Fatalf("downloads toolbar overlaps navigation: %+v", b)
	}
	visit("搜索", "搜索")
	if !tt.HasText("星球") || len(a.secondary) != 1 {
		t.Fatalf("search landing page: %q, stack %v", tt.Texts(), a.secondary)
	}
	click(t, tt, "在全部来源中搜索")
	tt.Type("星球")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if a.hubUI.query != "星球" || !tt.HasText("资料库") || a.navigationTitle() != "搜索" {
		t.Fatalf("search results lost navigation: %q", tt.Texts())
	}
	visit("返回", favoritesTitle())
	visit("下载列表", "下载列表")
	visit("收藏", favoritesTitle())
	visit("历史", "历史")
	click(t, tt, "隐藏侧栏")
	tt.Frame()
	if tt.HasText("资料库") {
		t.Fatal("sidebar did not collapse")
	}
	visit("显示侧栏", "历史")
	visit("下载列表", "下载列表")
	visit("继续观看", "继续观看")
}
