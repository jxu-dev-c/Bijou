package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"

	"github.com/egoist/mygo/ui"
)

func TestBijouWindowTitleAndBrandIdentity(t *testing.T) {
	t.Parallel()
	if logo == douyinLogo {
		t.Fatal("Bijou app logo must be distinct from Douyin channel badge")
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
	a := withRoots(&app{pages: []*page{stub("精选", 4)}})
	a.pages[0].grid = true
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
	for _, want := range []string{"精选", "资料库", "继续观看", "来源", "红果短剧", "长视频"} {
		if !tt.HasText(want) {
			t.Errorf("expanded sidebar missing %q; texts=%q", want, tt.Texts())
		}
	}
	if title, ok := tt.Find("精选"); !ok || title.X >= bijouSidebarWidth || title.Y >= 90 || tt.HasText(brandName) {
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
	if err := tt.RightClick("切换到 MyHongguo"); err != nil {
		t.Fatalf("right-click Hongguo channel: %v", err)
	}
	tt.Frame()
	menu := tt.Menu()
	if !slices.Contains(menu, "在副栏打开") || !slices.Contains(menu, "隐藏此频道") {
		t.Fatalf("unexpected channel context menu: %q", menu)
	}
}

func TestBijouCompactRailProvidesUpNextHomeAccess(t *testing.T) {
	a := newHubApp(t)
	a.pages[0].grid = true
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

func TestShortVideoHomeSkipsSavedSubpages(t *testing.T) {
	for _, mode := range []appMode{modeDouyin, modeTikTok} {
		t.Run(mode.String(), func(t *testing.T) {
			home := stub("引力场", 1)
			home.grid = true
			a := withRoots(&app{mode: mode, home: home, pages: []*page{stub("关注", 1), stub("@作者", 1)}})
			if mode == modeTikTok {
				a.ttFeed = stub("For You", 1)
				home = a.ttFeed
				a.theater = true
			}
			a.stacks = map[*page][]*page{home: {home, stub("搜索：猫", 1)}}
			tt := newTester(a)
			tt.Frame()
			tt.Frame()
			if err := tt.Click("首页"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.theater || len(a.pages) != 1 || a.cur() != home || !tt.HasText(home.title) {
				t.Fatalf("Home landed on %q with %d pages", a.cur().title, len(a.pages))
			}
		})
	}
}

func TestHongguoHomeFromTheater(t *testing.T) {
	a, tt := allModesApp(t)
	a.switchMode(modeHongguo)
	h := a.hg
	h.root = hgRootRank
	h.stack = []*hgPage{{kind: hgPageDetail}, {kind: hgPagePlayer, title: "短剧"}}
	h.player = &hgPlayer{paused: true, loading: true}
	a.theater = true
	tt.Frame()
	tt.Frame()
	if err := tt.Click("首页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.theater || h.top() != nil || h.player != nil || h.root != hgRootOrbit || !tt.HasText("红果短剧 · 引力场") {
		t.Fatalf("Home did not return to Hongguo Orbit: %q", tt.Texts())
	}
}

func TestBijouSidebarSplitOpenOpensRequestedChannel(t *testing.T) {
	a, tt := allModesApp(t)
	a.pages[0].grid = true
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()

	// Choosing "在副栏打开" on YouTube must open YouTube (not defaultSplitSide Hongguo).
	if err := tt.RightClick("长视频"); err != nil {
		t.Fatalf("right-click Videos: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("在副栏打开 · YouTube"); err != nil {
		t.Fatalf("choose 在副栏打开: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !a.split.on || a.split.side != modeYouTube {
		t.Fatalf("after sidebar split on YouTube: split.on=%v split.side=%v, want modeYouTube", a.split.on, a.split.side)
	}
}

func TestBijouUpNextHeroSelectionAndLocalView(t *testing.T) {
	now := time.Now()
	items := []hub.Item{
		{Source: hub.Bili, ID: "done1", Title: "已看完的视频", Duration: 10 * time.Minute, Progress: 10 * time.Minute, WatchedAt: now.Add(-1 * time.Minute)},
		{Source: hub.Hongguo, ID: "hg1", Title: "热播短剧", Episode: 8, Duration: 6 * time.Minute, Progress: 2 * time.Minute, WatchedAt: now.Add(-5 * time.Minute)},
		{Source: hub.YouTube, ID: "yt1", Title: "Older Unfinished", Duration: 20 * time.Minute, Progress: 4 * time.Minute, WatchedAt: now.Add(-1 * time.Hour)},
	}
	hero, ok := bijouHeroCandidate(items)
	if !ok || hero.ID != "hg1" {
		t.Fatalf("bijouHeroCandidate = (%+v, %v), want latest unfinished hg1", hero, ok)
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
	a.pages[0].grid = true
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
	if a.hg != nil || a.bili != nil || a.yt != nil || a.rr != nil {
		t.Fatal("Up Next home must not lazily initialize untouched channel services")
	}
	for _, want := range []string{"热播短剧", "继续播放 第8集", "从头播放", "按频道浏览"} {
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

func TestBijouFreshInstallDefaultsHideTikTokAndFanqie(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	freshFile := filepath.Join(dir, "fresh-settings.json")

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(freshFile)
	shown := a.modes.shown()
	if slices.Contains(shown, modeTikTok) || slices.Contains(shown, modeFanqie) {
		t.Fatalf("fresh install should hide TikTok and Fanqie by default, got shown=%v", shown)
	}
	for _, keep := range []appMode{modeDouyin, modeHongguo, modeBili, modeYouTube, modeRenren, modeTVBox} {
		if !slices.Contains(shown, keep) {
			t.Errorf("fresh install unexpectedly hid video channel %v", keep)
		}
	}

	// Existing settings.json (even empty JSON object) preserves all 8 channels.
	existingFile := filepath.Join(dir, "existing-settings.json")
	if err := os.WriteFile(existingFile, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	existing := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	existing.loadSettings(existingFile)
	if len(existing.modes.shown()) != modeCount {
		t.Fatalf("existing install should keep all %d channels visible, got %d", modeCount, len(existing.modes.shown()))
	}
}

// TestBijouShots renders key redesigned Bijou screens (light & dark, 1440x900
// and 1100x760) to PNGs when BIJOU_SHOT=dir is set.
func TestBijouShots(t *testing.T) {
	dir := os.Getenv("BIJOU_SHOT")
	if dir == "" {
		t.Skip("no BIJOU_SHOT")
	}

	a := newHubApp(t)
	a.pages[0].grid = true
	now := time.Now()
	seed := []hub.Item{
		{Source: hub.Hongguo, ID: "h1", Title: "繁花似锦 · 剧场版", Author: "红果精选", Cover: "wide:#4a3f9f", Episode: 12, Duration: 42 * time.Minute, Progress: 18 * time.Minute, WatchedAt: now.Add(-6 * time.Minute)},
		{Source: hub.Bili, ID: "BV1bijou01", Title: "【4K杜比视界】北欧极光延时摄影合集", Author: "光影研究所", Cover: "wide:#2a6f97", Duration: 16 * time.Minute, Progress: 6 * time.Minute, WatchedAt: now.Add(-22 * time.Minute)},
		{Source: hub.YouTube, ID: "yt1", Title: "Designing macOS Apps That Feel Native", Author: "Apple Design", Cover: "wide:#3b2d6e", Duration: 28 * time.Minute, Progress: 11 * time.Minute, WatchedAt: now.Add(-45 * time.Minute)},
		{Source: hub.Renren, ID: "rr1", Title: "人生切割术 第二季", Author: "Apple TV+", Cover: "wide:#1d3557", Episode: 4, Duration: 52 * time.Minute, Progress: 24 * time.Minute, WatchedAt: now.Add(-2 * time.Hour)},
		{Source: hub.Douyin, ID: "d1", Title: "京都秋日雨后慢镜头", Author: "胶片日记", Cover: "tall:#9b5de5", Duration: 48 * time.Second, Progress: 48 * time.Second, WatchedAt: now.Add(-4 * time.Hour)},
		{Source: hub.Bili, ID: "BV1bijou02", Title: "建筑声学与音乐厅设计漫谈", Author: "声景频道", Cover: "wide:#2b9348", Duration: 22 * time.Minute, Progress: 22 * time.Minute, WatchedAt: now.Add(-8 * time.Hour)},
	}
	for _, it := range seed {
		a.hub.Record(it)
	}
	pics := make(chan func(), 64)
	a.img = newImages(fakeCover, func(fn func()) { pics <- fn })
	for _, h := range []*images{a.hubImages(hub.Hongguo), a.hubImages(hub.Bili), a.hubImages(hub.YouTube), a.hubImages(hub.Renren)} {
		*h = *newImages(fakeCover, func(fn func()) { pics <- fn })
	}

	tt := newTester(a)
	tt.SetSize(1440, 900)
	a.openBijouHome()

	// 1. Up Next Home — Dark 1440x900
	a.orbit.theme = "dark"
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-upnext-dark-1440.png"))

	// 2. Up Next Home — Light 1440x900
	a.orbit.theme = "light"
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-upnext-light-1440.png"))

	// 3. Up Next Home — Dark 1100x760 (narrow rail breakpoint)
	a.orbit.theme = "dark"
	tt.SetSize(1100, 760)
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-upnext-dark-1100.png"))

	// 4. Settings — Dark & Light 1440x900
	tt.SetSize(1440, 900)
	a.settingsOpen = true
	a.orbit.theme = "dark"
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-settings-dark-1440.png"))

	a.orbit.theme = "light"
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-settings-light-1440.png"))
	a.settingsOpen = false

	// 5. Player HUD — Dark 1440x900
	a.bijouHomeOpen = false
	a.orbit.theme = "dark"
	playPage := &page{
		title: "推荐",
		list: []*slot{{
			v: dy.Video{
				ID:       "p1",
				Desc:     "午夜霓虹与雨声 · 4K 电影质感短片",
				Author:   "影调实验室",
				Duration: 4*time.Minute + 35*time.Second,
				Likes:    128400,
				Comments: 3240,
			},
			resume: time.Minute + 42*time.Second,
		}},
	}
	a.pages = []*page{playPage}
	a.keepOverlay = true
	settle(tt, pics)
	shoot(t, tt, filepath.Join(dir, "bijou-player-dark-1440.png"))
}
