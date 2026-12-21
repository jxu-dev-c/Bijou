package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestLocalFavoritesReview(t *testing.T) {
	dir := os.Getenv("BIJOU_REVIEW_DIR")
	if dir == "" {
		t.Skip("set BIJOU_REVIEW_DIR")
	}
	defer setUILang("")
	snap := func(tt *ui.Tester, name string) {
		tt.Frame()
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
		shoot(t, tt, filepath.Join(dir, name+".png"))
	}
	titles := []string{"海边的慢火车｜沿着海岸线旅行", "Field Notes • Morning Light", "手冲咖啡的三个细节", "The Sound of Old Synths", "山野厨房：一碗春笋面", "Into the Blue | A Diving Diary", "城市观察：老街与新建筑", "A Tiny Workshop Tour", "用一支镜头记录四季", "Making a Short Film"}
	authors := []string{"沿途小站", "Slow Frame", "日常研习社", "Signal Lab", "一味山房", "Ocean Notes", "城市笔记", "Bench Studio", "四季放映室", "The Edit"}
	a, tt := allModesApp(t)
	a.openHubLog()
	b, y := a.ensureBili(), a.ensureYT()
	b.img.fetch, y.img.fetch = fakeCover, fakeCover
	var entries []hub.Item
	for i, title := range titles {
		it := hub.Item{Source: onOff(i%2 == 0, hub.Bili, hub.YouTube), ID: fmt.Sprintf("demo-%02d", i+1), Title: title, Author: authors[i], Cover: "wide:" + coverHues[(i+1)%len(coverHues)], Duration: time.Duration(271+97*i) * time.Second}
		if it.Source == hub.Bili {
			it.ID = fmt.Sprintf("BV1demo%05d", i+1)
		}
		entries = append(entries, it)
		b.homeList(0).items = append(b.homeList(0).items, bili.Video{BVID: fmt.Sprintf("BV1demo%05d", i+1), Title: title, Owner: bili.Author{Name: it.Author}, Cover: it.Cover, Duration: it.Duration})
	}
	b.homeList(0).loaded = true
	b.homeList(0).hasMore = false
	y.home.loaded = true
	y.home.items = []yt.Video{{ID: entries[1].ID, Title: titles[1], Author: authors[1], Cover: entries[1].Cover}}
	a.splitSources = true
	a.switchMode(modeBili)
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	waitUntil(t, a, tt, "cover fixtures", func() bool { return coversIn(b.img) })
	tt.Advance(time.Second)
	tt.Frame()
	r, ok := tt.Access(titles[0])
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Move(r.Bounds.X+80, r.Bounds.Y+45)
	snap(tt, "01-sidebar-hover")
	tt.Move(250, 50)
	a.splitSources = false
	a.openBijouHome()
	tt.Frame()
	tt.Frame()
	snap(tt, "00-home")
	click(t, tt, "收藏")
	snap(tt, "02-empty")
	for i := len(entries) - 1; i >= 0; i-- {
		a.setFavorite(entries[i], true)
	}
	for _, i := range []int{0, 3, 6} {
		it := entries[i]
		it.Progress = it.Duration * 3 / 8
		a.recordItem(it)
	}
	tt.Frame()
	tt.Frame()
	waitUntil(t, a, tt, "mixed covers", func() bool { return coversIn(b.img) && coversIn(y.img) })
	tt.Advance(5 * time.Second)
	tt.Frame()
	click(t, tt, "继续观看")
	tt.Move(270, 30)
	tt.Frame()
	waitUntil(t, a, tt, "hero", func() bool { return coversIn(b.img) && coversIn(y.img) })
	tt.Advance(time.Second)
	snap(tt, "00-home-recent")
	click(t, tt, "收藏")
	tt.Move(270, 30)
	snap(tt, "03-library")
	click(t, tt, "B站")
	snap(tt, "04-bili")
	click(t, tt, "YouTube")
	setUILang("en")
	a.theme = "dark"
	snap(tt, "05-youtube-en")
	all, ok := tt.Find("All 10")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(all.X+5, all.Y+4)
	tt.Frame()
	if a.hubUI.favorites.filter != "" {
		t.Fatal("still filtered")
	}
	tt.SetSize(940, 720)
	tt.Frame()
	tt.Frame()
	snap(tt, "06-compact-en")
	tt.Move(38, 335)
	tt.Frame()
	tt.Advance(time.Second)
	snap(tt, "07-rail-en")
	tt.Move(710, 32)
	tt.SetSize(1440, 900)
	tt.Advance(time.Second)
	snap(tt, "07-library-en")
	click(t, tt, "Unfavorite")
	tt.Move(710, 32)
	snap(tt, "07-remove-en")
	setUILang("")
	a, tt = newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "playback", func() bool { return a.bili.player.pl.vp != nil })
	tt.SetSize(1280, 820)
	a.bili.player.paused = true
	a.bili.player.video.Title = titles[0]
	a.bili.player.video.Owner.Name = authors[0]
	a.bili.top().title = titles[0]
	tt.Move(45, 75)
	snap(tt, "08-bili-before")
	click(t, tt, "收藏")
	tt.Move(45, 75)
	snap(tt, "09-bili-saved")
	tt.Advance(4 * time.Second)
	tt.Frame()
	click(t, tt, "取消收藏")
	tt.Move(45, 75)
	snap(tt, "10-bili-removed")
	a, tt, _ = ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	yp := ytOpenAndWait(t, a, tt, "demo-video1")
	yp.video.Title = titles[1]
	yp.detail.Title = titles[1]
	yp.detail.Author = authors[1]
	a.yt.top().title = titles[1]
	setUILang("en")
	a.theme = "dark"
	tt.SetSize(1280, 820)
	tt.Move(45, 75)
	snap(tt, "11-yt-before")
	click(t, tt, "Favorite")
	tt.Move(45, 75)
	snap(tt, "12-yt-saved")
}
