package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The same covers occupy the same columns on Home and in either channel.
// Scrolling the feed must move the covers without moving its controls.
func TestChannelFloatingNavigation(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(mode.String(), func(t *testing.T) {
			a, tt := homeApp(t)
			tt.SetSize(1224, 620)
			tt.Frame()
			home, _ := tt.AccessByRole(ui.RoleButton, a.bili.homeList(0).items[0].Title)
			title, tabs := a.bili.homeList(0).items[0].Title, []string{"动态", "热门", "排行榜", "番剧", "直播", "我的", "首页"}
			if mode == modeYouTube {
				title, tabs = a.yt.home.items[0].Title, []string{"探索", "订阅", "直播", "我的", "首页"}
			}
			a.openChannel(mode)
			tt.Frame()
			tt.Frame()
			first, ok := tt.AccessByRole(ui.RoleButton, title)
			r, base := first.Bounds, home.Bounds
			if !ok || r.X != base.X || r.Y != base.Y || r.W != base.W || r.W == 0 {
				t.Fatalf("first cover: %+v, home: %+v", r, base)
			}
			places := map[string]ui.Rect{}
			for _, label := range append(tabs, "切换视图", onOff(mode == modeBili, "换一换", "刷新"), "搜索", "AI 对话") {
				b, ok := tt.Access(label)
				size := onOff(label == "搜索", panelBarH, watchRailW)
				if !ok || b.Bounds.W != size || b.Bounds.H != size {
					t.Fatalf("floating button %s: %+v", label, b.Bounds)
				}
				places[label] = b.Bounds
			}
			tt.Scroll(600, 400, 0, 320)
			tt.Frame()
			tt.Frame()
			if scrolled, ok := tt.AccessByRole(ui.RoleButton, title); ok && scrolled.Bounds == r {
				t.Fatal("the feed did not scroll")
			}
			for label, old := range places {
				if b, ok := tt.Access(label); !ok || b.Bounds != old {
					t.Fatalf("%s moved from %+v to %+v", label, old, b.Bounds)
				}
			}
			for _, label := range tabs {
				click(t, tt, label)
				tt.Frame()
				if search, ok := tt.AccessByRole(ui.RoleButton, "搜索"); !ok || search.Bounds != places["搜索"] {
					t.Errorf("%s: search moved or resized: %+v, want %+v", label, search.Bounds, places["搜索"])
				}
				if b, ok := tt.AccessByRole(ui.RoleTab, label); !ok || !b.Selected || a.sidebarExpanded() {
					t.Fatalf("could not navigate to %s: %+v", label, b)
				}
			}
			click(t, tt, "主页")
			if !a.videoRoot() {
				t.Fatal("home button did not return to the mixed library")
			}
		})
	}
}

// A submitted query is its own search button. Editing and cancelling the
// draft should leave both the displayed query and the results in place.
func TestChannelSearchAndBack(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(mode.String(), func(t *testing.T) {
			a, tt := homeApp(t)
			a.openChannel(mode)
			tt.Frame()
			click(t, tt, "搜索")
			tt.Advance(time.Second)
			tt.Type("航拍")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			check := func() {
				t.Helper()
				tt.Frame()
				button, ok := tt.AccessByRole(ui.RoleButton, "搜索")
				if !ok || button.Value != "航拍" || tt.HasText("在所有来源中搜索「航拍」") || !tt.HasText("返回") {
					t.Fatalf("submitted search: %+v, %q", button, tt.Texts())
				}
				menu, ok := tt.AccessByRole(ui.RoleButton, "切换模式")
				if !ok || button.Bounds.Y != menu.Bounds.Y || button.Bounds.H != menu.Bounds.H {
					t.Fatalf("submitted search %+v, source menu %+v", button.Bounds, menu.Bounds)
				}
			}
			check()
			click(t, tt, "搜索")
			tt.Advance(time.Second)
			if !tt.Focused(onOff(mode == modeBili, "搜索", "搜索 YouTube")) {
				t.Fatal("query button did not refocus the field")
			}
			tt.Type("剪辑")
			tt.Key(0, ui.KeyEscape)
			check()
			click(t, tt, "返回")
			if a.channelNested() || a.mode != mode || a.homeTab() != homeChannel {
				t.Fatal("Back left the native channel")
			}
		})
	}
}

func TestChannelCompactFilters(t *testing.T) {
	a, tt := homeApp(t)
	setUILang(langEnglish)
	defer setUILang("")
	a.splitSources = true
	a.openChannel(modeBili)
	a.upd.found = &release{Version: "9.9.9"}
	a.biliSearch("An intentionally long query about coastal landscapes")
	tt.SetSize(960, 620)
	tt.SetTitleBar(ui.TitleBar{Right: 138})
	check := func(labels ...string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		var right float32
		for _, label := range labels {
			b, ok := tt.Access(tl(label))
			r := b.Bounds
			if !ok || r.X < right || r.X+r.W > 960-138 || r.W < 26 || (label == "搜索类型" || label == "排序") && r.W < 80 {
				t.Fatalf("%s at %+v after %v: %q", label, r, right, tt.Texts())
			}
			right = r.X + r.W
		}
	}
	check("返回", "继续观看", "切换到 哔哩哔哩", "切换到 YouTube", "搜索类型", "排序", "有新版本 v9.9.9", "历史", "登录", "设置", "搜索")
	click(t, tt, tl("搜索"))
	check("搜索类型", "排序", "有新版本 v9.9.9", "搜索", "搜索来源", "收起搜索")
}

func TestSourceMenuKeepsDestinationsInPlace(t *testing.T) {
	a, tt := homeApp(t)
	var positions [3]ui.Rect
	for active, next := range []string{"哔哩哔哩", "YouTube", "主页"} {
		click(t, tt, "切换模式")
		trigger, _ := tt.AccessByRole(ui.RoleButton, "切换模式")
		for i, name := range []string{"主页", "哔哩哔哩", "YouTube"} {
			b, ok := tt.AccessByRole(ui.RoleButton, "切换到 "+name)
			if !ok || b.Checked != (i == active) || b.Checked != (name == trigger.Value) {
				t.Fatalf("menu on page %d: trigger %q, %s checked=%v", active, trigger.Value, name, b.Checked)
			}
			if active == 0 {
				positions[i] = b.Bounds
			} else if b.Bounds.Y != positions[i].Y || b.Bounds.H != positions[i].H {
				t.Fatalf("%s moved from %+v to %+v", name, positions[i], b.Bounds)
			}
		}
		if positions[1].Y-positions[0].Y != positions[2].Y-positions[1].Y || positions[1].Y <= positions[0].Y {
			t.Fatalf("expected three evenly spaced rows: %+v", positions)
		}
		click(t, tt, "切换到 "+next)
		if a.brandMenuOpen {
			t.Fatal("choosing a destination did not dismiss the menu")
		}
	}
	if a.homeTab() != homeFeed {
		t.Fatal("choosing Home should return to the combined feed")
	}
	a.openChannel(modeBili)
	a.modes.hide(modeYouTube, true)
	tt.Frame()
	click(t, tt, "切换模式")
	if !tt.HasText("切换到 主页") || tt.HasText("切换到 YouTube") || !tt.HasText("切换到 哔哩哔哩") {
		t.Fatalf("only the hidden channel should be absent: %q", tt.Texts())
	}
	click(t, tt, "切换到 哔哩哔哩")
	if a.brandMenuOpen || a.homeTab() != homeChannel || a.mode != modeBili {
		t.Fatal("choosing the current channel should only dismiss the menu")
	}
}

// With an empty cover, only a source logo can change the color in its corner.
func checkSourceBadge(t *testing.T, tt *ui.Tester, title string, mode appMode, want bool) {
	t.Helper()
	card, ok := tt.AccessByRole(ui.RoleButton, title)
	if !ok || card.Description != sourceLabel(mode) {
		t.Fatalf("missing source description on %q", title)
	}
	img := tt.Image()
	x, y := int(card.Bounds.X), int(card.Bounds.Y)
	if badge := img.RGBAAt(x+16, y+16) != img.RGBAAt(x+48, y+16); badge != want {
		t.Fatalf("source badge on %q = %v, want %v", title, badge, want)
	}
}

func TestChannelCoversOmitSourceBadge(t *testing.T) {
	for _, mode := range []appMode{modeBili, modeYouTube} {
		t.Run(mode.String(), func(t *testing.T) {
			a, tt := homeApp(t)
			// Use a middle card, clear of the floating navigation.
			title := a.bili.homeList(0).items[1].Title
			if mode == modeYouTube {
				title = a.yt.home.items[1].Title
			}
			checkSourceBadge(t, tt, title, mode, true)
			a.openChannel(mode)
			tt.Frame()
			checkSourceBadge(t, tt, title, mode, false)
		})
	}
}
