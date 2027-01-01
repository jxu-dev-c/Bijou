package app

import (
	"image"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// The covers go from edge to edge, five to a row in the usual window, starting
// under the floating controls, which stay over them while they scroll.
func TestHomeFillsTheWindow(t *testing.T) {
	a, tt := homeApp(t)
	tt.Frame()
	first, ok := tt.Access(a.bili.homeList(0).items[0].Title)
	if !ok || first.Bounds.X != 13 || first.Bounds.Y != 52 {
		t.Fatalf("the first cover is at %+v", first.Bounds)
	}
	if g := homeGridSize(1224, 13, 212, 8); g.cols != 5 || abs32(first.Bounds.W-226.8) > 0.1 {
		t.Fatalf("%d columns, a cover %v wide", g.cols, first.Bounds.W)
	}
	places := func() map[string]ui.Rect {
		at := map[string]ui.Rect{}
		for _, name := range []string{"主页", "收藏", "历史", "下载", "切换视图", "刷新", "搜索", "AI 对话"} {
			b, ok := tt.Access(name)
			size := onOff(name == "搜索", panelBarH, watchRailW)
			if !ok || b.Bounds.W != size || b.Bounds.H != size {
				t.Fatalf("%s: got %+v, want a %v point button", name, b.Bounds, size)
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

func TestLibraryFloatingNavigation(t *testing.T) {
	for _, page := range []string{"收藏", "历史"} {
		t.Run(page, func(t *testing.T) {
			a, tt := homeApp(t)
			tt.SetSize(1224, 620)
			tt.Frame()
			home, ok := tt.Access(a.bili.homeList(0).items[0].Title)
			if !ok || home.Bounds.W == 0 {
				t.Fatal("missing first home card")
			}
			for _, video := range a.yt.home.items {
				it := ytHubItem(video)
				a.setFavorite(it, true)
				a.hub.Record(it)
			}
			click(t, tt, page)
			waitUntil(t, a, tt, page, func() bool { return !a.hubUI.loading })
			tt.Frame()
			title := a.yt.home.items[len(a.yt.home.items)-1].Title
			first, ok := tt.Access(title)
			r := first.Bounds
			if !ok || r.X != home.Bounds.X || r.Y != home.Bounds.Y || r.W != home.Bounds.W {
				t.Errorf("first card %+v, home %+v", r, home.Bounds)
			}
			remove, ok := tt.Access(onOff(page == "收藏", "取消收藏", "删除 "+title))
			search, _ := tt.Access("搜索")
			if !ok || remove.Bounds.Y < search.Bounds.Y+search.Bounds.H || remove.Bounds.Y >= r.Y+r.H {
				t.Errorf("remove button %+v must be below toolbar %+v and on card %+v", remove.Bounds, search.Bounds, r)
			}
			filter, ok := tt.Access("YouTube 16")
			if !ok || filter.Bounds.W == 0 {
				t.Fatalf("missing source tab: %q", tt.Texts())
			}
			tt.Scroll(600, 400, 0, 240)
			tt.Frame()
			tt.Frame()
			if scrolled, ok := tt.Access(title); ok && scrolled.Bounds == r {
				t.Fatal("cards did not scroll")
			}
			if after, ok := tt.Access("YouTube 16"); !ok || after.Bounds != filter.Bounds {
				t.Fatalf("source tab moved from %+v to %+v", filter.Bounds, after.Bounds)
			}
			click(t, tt, "YouTube 16")
			tt.Frame()
			if after, ok := tt.Access(title); !ok || after.Bounds != r {
				t.Fatalf("filter did not return to first row: %+v", after.Bounds)
			}
		})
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

func TestHomeSourceMenu(t *testing.T) {
	a, tt := homeApp(t)
	a.modes.move(modeYouTube, -1)
	click(t, tt, "切换模式")
	tt.Frame()
	home, hOK := tt.AccessByRole(ui.RoleButton, "切换到 主页")
	bili, bOK := tt.AccessByRole(ui.RoleButton, "切换到 哔哩哔哩")
	yt, yOK := tt.AccessByRole(ui.RoleButton, "切换到 YouTube")
	trigger, _ := tt.AccessByRole(ui.RoleButton, "切换模式")
	if !hOK || !bOK || !yOK || !home.Checked || yt.Checked || bili.Checked ||
		home.Bounds.Y < trigger.Bounds.Y+trigger.Bounds.H || home.Bounds.Y+home.Bounds.H > yt.Bounds.Y || yt.Bounds.Y+yt.Bounds.H > bili.Bounds.Y {
		t.Fatalf("expected Home above the reordered channels: %+v, %+v, %+v", home, yt, bili)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("切换到 YouTube") || a.homeTab() != homeFeed {
		t.Fatal("Escape should only dismiss the menu")
	}
	for _, m := range []appMode{modeYouTube, modeBili} {
		click(t, tt, "切换模式")
		click(t, tt, "切换到 "+modeTitle(m))
		tab, ok := tt.AccessByRole(ui.RoleTab, "首页")
		if !ok || !tab.Selected || a.mode != m || a.brandMenuOpen {
			t.Fatalf("expected %s home: %q", m, tt.Texts())
		}
		click(t, tt, "主页")
		if a.homeTab() != homeFeed {
			t.Fatal("expected the combined feed")
		}
	}
	a.modes.hide(modeYouTube, true)
	click(t, tt, "切换模式")
	if tt.HasText("切换到 YouTube") || !tt.HasText("切换到 哔哩哔哩") {
		t.Fatal("menu did not follow channel visibility")
	}
}

// Exercise the same actions through the menu available on the host.
func chooseHomeAction(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		click(t, tt, "更多")
		if err := tt.ChooseMenuItem(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		return
	}
	if _, ok := tt.Access("更多"); ok {
		t.Fatal("macOS still has a second menu in the bottom left")
	}
	for _, menu := range a.appMenuItems() {
		for _, item := range menu.Submenu {
			if item.Label == label && item.Click != nil {
				item.Click(item, nil)
				postFrames(a, tt, 1)
				return
			}
		}
	}
	t.Fatalf("missing application menu item %q", label)
}

func TestHomeMenu(t *testing.T) {
	a, tt := homeApp(t)
	chooseHomeAction(t, a, tt, "设置")
	if !a.onPage(pageSettings) {
		t.Fatal("no settings")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	chooseHomeAction(t, a, tt, "YouTube")
	if a.mode != modeYouTube || a.homeTab() != homeChannel || !tt.HasText("订阅") {
		t.Fatalf("YouTube's own pages did not open: %q", tt.Texts())
	}
	click(t, tt, "主页")
	if a.homeTab() != homeFeed {
		t.Fatal("no way back to the home page")
	}
}

func TestFeedGridPicker(t *testing.T) {
	a, tt := homeApp(t)
	tt.SetSize(1440, 800)
	tt.Frame()
	check := func(value string) {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RolePopUpButton, "切换视图")
		refresh, found := tt.Access(onOff(a.homeTab() == homeChannel && a.mode == modeBili, "换一换", "刷新"))
		if !ok || !found || b.Value != value || b.Expanded ||
			b.Bounds.X+b.Bounds.W != refresh.Bounds.X+refresh.Bounds.W ||
			b.Bounds.Y+b.Bounds.H+railButtonGap != refresh.Bounds.Y {
			t.Fatalf("grid trigger %+v, refresh %+v, want %q", b, refresh, value)
		}
	}
	check("自动")
	trigger, _ := tt.Access("切换视图")
	tt.Move(trigger.Bounds.X+watchRailW/2, trigger.Bounds.Y+watchRailW/2)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, "切换视图")
	tt.Advance(time.Second)
	tt.Frame()
	b, _ := tt.Access("切换视图")
	last, ok := tt.AccessByRole(ui.RoleOption, "紧凑视图")
	if !ok || !b.Expanded || b.Bounds.W != watchRailW || last.Bounds.Y+last.Bounds.H >= b.Bounds.Y || len(tt.Menu()) != 0 {
		t.Fatalf("expected only an in-app picker above the button: %+v, %+v, menu %v", b, last, tt.Menu())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	check("自动")
	click(t, tt, "切换视图")
	click(t, tt, "大卡视图")
	check("大卡视图")
	card, _ := tt.Access(a.bili.homeList(0).items[0].Title)
	if abs32(card.Bounds.W-460.67) > 0.1 {
		t.Fatalf("expected three columns on Home: %+v", card.Bounds)
	}
	a.openChannel(modeYouTube)
	tt.Frame()
	check("自动")
	click(t, tt, "切换视图")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	check("紧凑视图")
	card, _ = tt.Access(a.yt.home.items[0].Title)
	if abs32(card.Bounds.W-270) > 0.1 {
		t.Fatalf("expected five columns on YouTube: %+v", card.Bounds)
	}
	a.openChannel(modeBili)
	tt.Frame()
	check("自动")
	click(t, tt, "主页")
	check("大卡视图")
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	reloaded := testApp(&app{})
	reloaded.loadSettings(a.settingsFile)
	if reloaded.homeGridDensity != "large" || reloaded.ytGridDensity != "compact" || reloaded.biliGridDensity != "" {
		t.Fatal("each page should remember its own view")
	}
}

func TestFeedRefresh(t *testing.T) {
	a, tt := homeApp(t)
	b, y := a.bili.homeList(0), a.yt.home
	bg, yg := b.gen, y.gen
	click(t, tt, "刷新")
	if b.gen != bg+1 || y.gen != yg+1 {
		t.Fatal("home refresh should reload both feeds")
	}
	a.openChannel(modeYouTube)
	tt.Frame()
	click(t, tt, "刷新")
	if b.gen != bg+1 || y.gen != yg+2 {
		t.Fatal("YouTube refresh should only reload YouTube")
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

// The system's sharing badge replaces the inset traffic lights at the
// same center. Neither moves when the content is zoomed.
func TestHomeWindowControlsStayCentered(t *testing.T) {
	var glass ui.Rect
	zoom := float32(1)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetZoom(zoom)
		glass = homeLights(c)
	}, 1280, 820)
	tt.SetTitleBar(ui.TitleBar{Height: 66, Left: 79, Bottom: 33})
	for _, zoom = range []float32{1, 0.8, 1.25} {
		tt.Frame()
		x, y := (glass.X+glass.W/2)*zoom, (glass.Y+glass.H/2)*zoom
		if abs32(x-49) > 0.5 || abs32(y-26) > 0.5 || glass.W*zoom < 66 || glass.H*zoom < 20 {
			t.Errorf("at %v zoom the glass is %+v, centered at %v, %v", zoom, glass, x, y)
		}
	}
	tt.SetTitleBar(ui.TitleBar{})
	if glass != (ui.Rect{}) {
		t.Errorf("glass left in full screen: %+v", glass)
	}
}

func TestToolbarFollowsWindowControls(t *testing.T) {
	a, tt := homeApp(t)
	tt.SetSize(1800, 1080)
	check := func(want float32, labels ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, label := range labels {
			button, ok := tt.Access(label)
			r := button.Bounds
			if !ok || r.Y < 0 || r.H <= 0 || abs32(r.Y+r.H/2-want) > 0.5 {
				t.Errorf("%s at zoom %v: bounds %+v, want center y=%v", label, a.zoomScale(), r, want)
			}
		}
	}
	checkZoom := func(labels ...string) {
		t.Helper()
		for _, zoom := range uiScales {
			a.uiScale = zoom
			check(26, labels...)
		}
		a.uiScale = 1
	}
	checkZoom("切换模式", "搜索")
	click(t, tt, "收藏")
	checkZoom("全部 4", "搜索")
	for _, mode := range []appMode{modeBili, modeYouTube} {
		a.openChannel(mode)
		checkZoom("主页", "切换模式", "历史", "设置", "搜索")
	}
	for _, page := range []secondaryPage{pageYTLogin, pageSettings} {
		a.pushPage(page)
		check(26, "返回")
		a.dropPage(page)
	}
	tt.SetTitleBar(ui.TitleBar{Left: 80, Bottom: 35, Height: 66})
	check(28, "切换模式", "搜索")
	for _, bar := range []ui.TitleBar{{}, {Right: 138, Bottom: 56}} {
		tt.SetTitleBar(bar)
		check(watchRailGap+watchRailW/2, "切换模式", "搜索")
	}
}

// The covers' sides line up with what floats at the top, and the first row is
// as far under the source menu as the menu is from the window's top.
func TestHomeCoversAlignWithFloatingControls(t *testing.T) {
	a, tt := homeApp(t)
	title := a.bili.homeList(0).items[0].Title
	var titles []string
	for i := range 4 {
		titles = append(titles, a.bili.homeList(0).items[i].Title, a.yt.home.items[i].Title)
	}
	captions := float32(0) // the search leaves room for the window's own buttons
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		captions = 138
	}
	for name, bar := range map[string]ui.TitleBar{
		"traffic lights": {Height: 66, Left: 79, Bottom: 33},
		"full screen":    {},
	} {
		tt.SetTitleBar(bar)
		for _, zoom := range []float32{1, 1.25, 0.8} {
			a.uiScale = zoom
			tt.Frame()
			tt.Frame()
			menu, _ := tt.Access("切换模式")
			search, _ := tt.Access("搜索")
			first, _ := tt.Access(title)
			left, right := menu.Bounds.X, float32(0)
			if bar.Left > 0 {
				left = 13 // the traffic lights' glass
			}
			controlsRight := search.Bounds.X + search.Bounds.W + captions*zoom
			for _, title := range titles {
				if card, ok := tt.Access(title); ok && card.Bounds.Y == first.Bounds.Y {
					right = max(right, card.Bounds.X+card.Bounds.W)
				}
			}
			if abs32(first.Bounds.X-left) > 0.5 || abs32(right-controlsRight) > 0.5 {
				t.Errorf("%s at %v: covers %v to %v, controls %v to %v", name, zoom, first.Bounds.X, right, left, controlsRight)
			}
			if gap := first.Bounds.Y - menu.Bounds.Y - menu.Bounds.H; abs32(gap-menu.Bounds.Y) > 0.5 {
				t.Errorf("%s at %v: %v over the menu, %v under it", name, zoom, menu.Bounds.Y, gap)
			}
		}
	}
	// No bar holds the rows back: they scroll on up beneath the controls.
	a.uiScale = 1
	tt.Frame()
	tt.Frame()
	rest, _ := tt.Access(title)
	tt.Scroll(600, 400, 0, 40)
	tt.Frame()
	tt.Frame()
	menu, _ := tt.Access("切换模式")
	if card, _ := tt.Access(title); card.Bounds.Y >= rest.Bounds.Y || card.Bounds.Y >= menu.Bounds.Y+menu.Bounds.H {
		t.Errorf("the covers stop under the controls: %+v, menu %+v", card.Bounds, menu.Bounds)
	}
}

func TestHomeSearchMatchesSourceMenu(t *testing.T) {
	a, _ := homeApp(t)
	a.openChannel(modeBili)
	var search, menu ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		a.view(c)
		search = c.Resolve(a.home.searchBox).Bounds()
		menu = c.Resolve(a.home.source).Bounds()
	}, 1224, 756)
	tt.SetTitleBar(ui.TitleBar{Height: 66, Left: 79, Bottom: 33})
	tt.Frame()
	tt.Frame()
	want := menu
	for _, page := range []string{"首页", "番剧", "主页", "收藏", "历史", "YouTube"} {
		switch page {
		case "首页": // already on Bilibili
		case "YouTube":
			a.openChannel(modeYouTube)
			tt.Frame()
		default:
			click(t, tt, page)
		}
		tt.Frame()
		button, ok := tt.AccessByRole(ui.RoleButton, "搜索")
		if r := button.Bounds; !ok || r.Y != want.Y || r.H != want.H || r.W != want.H {
			t.Errorf("%s: folded search %+v, source menu %+v", page, r, want)
		}
		click(t, tt, "搜索")
		tt.Advance(time.Second)
		tt.Frame()
		if want.H == 0 || search.Y != want.Y || search.H != want.H {
			t.Errorf("%s: unfolded search %+v, source menu %+v", page, search, want)
		}
		click(t, tt, "收起搜索")
	}
}

// Give all three controls the same outline and backdrop. Compare
// the lens and its shadow above the icon, where neither control has ink.
func TestHomeSearchAndPlayerShareGlass(t *testing.T) {
	testViewMu.Lock()
	defer testViewMu.Unlock()
	old := pal
	defer func() { pal = old }()

	render := func(control string, reduce bool) *image.RGBA {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Center().Background(ui.Hex("#ffc940")).Children(func() {
				ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Width(48).Background(ui.Hex("#203040"))
				switch control {
				case "home":
					roundGlass(c, iconSearch, "搜索")
				case "player":
					watchGlass(c).Width(panelBarH)
				case "field":
					floatingSearch(c).Width(panelBarH)
				}
			})
		}, 96, 96)
		tt.SetPreferences(ui.Preferences{ReduceTransparency: reduce})
		tt.Frame()
		return tt.Image()
	}
	for _, dark := range []bool{false, true} {
		pal = paletteFor(dark, modeBili)
		for _, reduce := range []bool{false, true} {
			field, button := render("field", reduce), render("home", reduce)
			player := render("player", reduce)
			for y := 20; y < 34; y++ {
				for x := 32; x < 64; x++ {
					if player.RGBAAt(x, y) != button.RGBAAt(x, y) {
						t.Fatalf("dark=%v reduce=%v: player and home button differ at %d,%d", dark, reduce, x, y)
					}
					if field.RGBAAt(x, y) != button.RGBAAt(x, y) {
						t.Fatalf("dark=%v reduce=%v: search field and button differ at %d,%d", dark, reduce, x, y)
					}
				}
			}
		}
	}
}

func TestHomePagingKeepsExistingCardsInPlace(t *testing.T) {
	a := newHubApp(t)
	b, y := a.ensureBili().homeList(0), a.ensureYT().home
	b.loaded, b.hasMore = true, false
	y.loaded, y.hasMore = true, false
	b.appendUnique([]bili.Video{{BVID: "b1", Title: "B1"}})
	y.appendUnique([]yt.Video{{ID: "y1", Title: "Y1"}, {ID: "y2", Title: "Y2"}, {ID: "y3", Title: "Y3"}})
	a.openVideos(modeBili)
	tt := newTester(a)
	tt.Frame()
	card, ok := tt.Access("Y3")
	if !ok {
		t.Fatal("missing last card of the first page")
	}

	// The shorter feed returns first. Re-mixing from the start would put
	// B2 ahead of Y2 and move Y3 to a different row.
	y.loading = true
	b.appendUnique([]bili.Video{{BVID: "b2", Title: "B2"}})
	tt.Frame()
	if !tt.HasText("B2") {
		t.Fatal("the faster provider is waiting on the slower one")
	}
	y.appendUnique([]yt.Video{{ID: "y4", Title: "Y4"}})
	y.loading = false
	tt.Frame()
	if got, ok := tt.Access("Y3"); !ok || got.Bounds != card.Bounds || !tt.HasText("B2") || !tt.HasText("Y4") {
		t.Fatalf("paging moved or lost cards: %v -> %v, %q", card.Bounds, got.Bounds, tt.Texts())
	}

	b.reset()
	b.loaded, b.hasMore = true, false
	b.appendUnique([]bili.Video{{BVID: "new", Title: "New"}})
	tt.Frame()
	if tt.HasText("B1") || tt.HasText("B2") || !tt.HasText("New") || !tt.HasText("Y4") {
		t.Fatalf("stale recommendations after refresh: %q", tt.Texts())
	}
}
