package app

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestHomeFavoritesSourceTabs(t *testing.T) {
	a, tt := homeApp(t)
	a.setFavorite(ytHubItem(a.yt.home.items[0]), true)
	click(t, tt, "收藏")
	click(t, tt, "YouTube 1")
	tt.Frame()
	if tab, ok := tt.AccessByRole(ui.RoleTab, "YouTube 1"); !ok || !tab.Selected {
		t.Fatalf("expected selected YouTube tab: %+v", tab)
	}
	if !tt.HasText("Harbour lights") || tt.HasText("第 1 个清晨") {
		t.Fatalf("filtered favorites: %q", tt.Texts())
	}
}

func TestFavoritesSidebarAndBack(t *testing.T) {
	a, tt := allModesApp(t)
	a.splitSources = true
	a.openBijouHome()
	tt.SetSize(1440, 900)
	a.setFavorite(hub.Item{Source: hub.Bili, ID: "BV1", Title: "Bili video", Author: "Test", Duration: time.Minute}, true)
	a.setFavorite(hub.Item{Source: hub.YouTube, ID: "yt1", Title: "YouTube video", Author: "Test channel", Duration: 2 * time.Minute}, true)
	tt.Frame()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v (%q)", label, err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
	}
	upNext, ok1 := tt.Access("继续观看")
	fav, ok2 := tt.Access("收藏")
	history, ok3 := tt.Access("历史")
	if !ok1 || !ok2 || !ok3 || fav.Bounds.X >= bijouSidebarWidth || !(upNext.Bounds.Y < fav.Bounds.Y && fav.Bounds.Y < history.Bounds.Y) {
		t.Fatal("favorites must be in the home sidebar between Up Next and History")
	}
	click("收藏")
	if !a.favoritesOpen() || !tt.HasText("资料库") || a.currentPage() != 0 {
		t.Fatal("favorites should keep the home sidebar visible")
	}
	shot(t, tt, "favorites.png")
	if !tt.HasText("Bili video") || !tt.HasText("YouTube video") {
		t.Fatal(tt.Texts())
	}
	click("B站 1")
	if tt.HasText("YouTube video") {
		t.Fatal("filter did not hide YouTube")
	}
	click("Bili video")
	if !a.biliPlaying() {
		t.Fatal("video did not open")
	}
	tt.Key(0, ui.KeyEscape) // Leave theater.
	click("返回")
	if !tt.HasText("Bili video") || tt.HasText("YouTube video") {
		t.Fatal(tt.Texts())
	}
	click("取消收藏")
	if a.favorites.Has(hub.Bili, "BV1") || !tt.HasText("YouTube video") {
		t.Fatal(tt.Texts())
	}
	click("取消收藏")
	if !tt.HasText("暂无收藏") {
		t.Fatal(tt.Texts())
	}
	click("继续观看")
	if a.favoritesOpen() || !a.bijouHomeOpen {
		t.Fatal("did not return to Up Next")
	}
	tt.SetSize(920, 680)
	tt.Frame()
	tt.Frame()
	click("收藏")
	if !tt.HasText("暂无收藏") {
		t.Fatal(tt.Texts())
	}
}

func TestYouTubeFavoriteWithoutLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a, tt, _ := ytPlayerHarness(t, path, nil, nil)
	const id = "dQw4w9WgXcQ"
	ytOpenAndWait(t, a, tt, id)
	click(t, tt, "返回")
	tt.Frame()
	if err := tt.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	next := testApp(&app{settingsFile: path})
	next.openHubLog()
	rows, err := next.favorites.List()
	if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Title == "" || rows[0].Duration != 10*time.Minute {
		t.Fatalf("saved: %+v %v", rows, err)
	}
	if err := tt.Click("取消收藏"); err != nil {
		t.Fatal(err)
	}
	if a.favorites.Has(hub.YouTube, id) {
		t.Fatal("still saved")
	}
}

func TestFavoritesKeepScrollOnBack(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1100, 720)
	for i := range 48 {
		id := fmt.Sprintf("BV%d", i)
		if err := a.favorites.Set(hub.Item{Source: hub.Bili, ID: id, Title: id}, true); err != nil {
			t.Fatal(err)
		}
	}
	a.openFavorites()
	tt.Frame()
	a.hubUI.favorites.list.ScrollToEnd()
	tt.Frame()
	tt.Frame()
	if first, _ := a.hubUI.favorites.list.Visible(); first == 0 {
		t.Fatal("grid did not scroll")
	}
	for _, label := range []string{"BV0", "返回", "返回"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	if !tt.HasText("BV0") || !a.hubUI.favorites.list.AtEnd() {
		t.Fatalf("lost scroll position: %v", tt.Texts())
	}
}

func TestFavoritesSearchIsItsOwn(t *testing.T) {
	a, tt := allModesApp(t)
	a.splitSources = true
	tt.SetSize(1440, 900)
	a.setFavorite(hub.Item{Source: hub.Bili, ID: "BV1", Title: "Ocean", Author: "Harbour"}, true)
	a.setFavorite(hub.Item{Source: hub.YouTube, ID: "yt1", Title: "Mountain", Author: "Summit"}, true)
	a.openBijouHome()
	tt.Frame()
	click(t, tt, "搜索来源")
	click(t, tt, "选择哔哩哔哩")
	click(t, tt, "在 哔哩哔哩 里搜索")
	tt.Type("home words")
	tt.Frame()

	a.openFavorites()
	tt.Frame()
	tt.Frame()
	field, ok := tt.Access("搜索收藏")
	if _, picker := tt.Access("搜索来源"); !ok || field.Value != "" || picker {
		t.Fatalf("favorites took over the home search: %+v, picker %v", field, picker)
	}
	click(t, tt, "YouTube 1")
	tt.Frame()
	click(t, tt, "搜索收藏")
	tt.Type("harb")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Ocean") || tt.HasText("Mountain") || a.onPage(pageHub) {
		t.Fatalf("query should filter favorites in place: %q", tt.Texts())
	}
	shot(t, tt, "favorites-search.png")
	click(t, tt, "Ocean")
	tt.Frame()
	tt.Key(0, ui.KeyEscape) // Leave theater.
	click(t, tt, "返回")
	tt.Frame()
	tt.Frame()
	if !a.favoritesOpen() || a.hubUI.favorites.query != "harb" || tt.HasText("Mountain") {
		t.Fatalf("back lost the favorites query: %q", tt.Texts())
	}
	click(t, tt, "搜索收藏")
	tt.Key(0, ui.KeyEnd)
	tt.Type("zzz")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("没有匹配的收藏") {
		t.Fatalf("no empty state: %q", tt.Texts())
	}
	click(t, tt, "清空搜索")
	tt.Frame()
	tt.Frame()
	if tt.HasText("Ocean") || !tt.HasText("Mountain") {
		t.Fatalf("clearing did not restore the YouTube list: %q", tt.Texts())
	}
	a.openBijouHome()
	tt.Frame()
	tt.Frame()
	if field, ok := tt.Access("搜索长视频"); !ok || field.Value != "home words" {
		t.Fatalf("favorites changed the home search: %+v", field)
	}
}
