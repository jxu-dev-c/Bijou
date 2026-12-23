package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func newHubApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	a.openHubLog()
	a.posted = make(chan func(), 64)
	a.newBiliService = func(bili.Config) bili.Service { return &stubBiliService{} }
	a.newYTService = func(yt.Config) yt.Service { return &stubYTService{} }
	return a
}

// drainPost runs what a worker posted, so a test sees what the window would.
func drainPost(t *testing.T, a *app) {
	t.Helper()
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("nothing posted back")
	}
}

// The dock's 历史 opens the merged timeline: the local log first, then what
// the ready modes' own histories answer.
func TestHubHistoryPanel(t *testing.T) {
	a := newHubApp(t)
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "v1", Title: "B站看过的视频", Author: "阿三"})
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "s1", Title: "YouTube 看过的视频", Episode: 3, Progress: 10 * time.Second})
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.onPage(pageHub) || a.hubUI.mode != hubPanelHistory {
		t.Fatal("历史 did not open the panel")
	}
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
	tt.Frame()
	if got := a.hubUI.items; len(got) != 2 {
		t.Fatalf("timeline = %+v", got)
	}
	if !tt.HasText("B站看过的视频") || !tt.HasText("YouTube 看过的视频") {
		t.Fatalf("panel texts = %q", tt.Texts())
	}
	// The YouTube tab narrows the timeline to that source alone.
	if err := tt.Click("YouTube 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tab, ok := tt.AccessByRole(ui.RoleTab, "YouTube 1"); !ok || !tab.Selected {
		t.Fatalf("expected selected YouTube tab: %+v", tab)
	}
	if tt.HasText("B站看过的视频") || !tt.HasText("YouTube 看过的视频") {
		t.Fatalf("filtered texts = %q", tt.Texts())
	}
}

func TestHubHistorySearch(t *testing.T) {
	a := newHubApp(t)
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "BV123", Title: "冰岛旅行", Author: "North Studio", Progress: time.Minute})
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "y1", Title: "冰岛风光", Author: "Chris"})
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "BV456", Title: "挪威旅行", Author: "North Studio"})
	tt := newTester(a)
	tt.Frame()
	click(t, tt, "历史")
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
	tt.Frame()

	click(t, tt, "搜索")
	tt.Advance(time.Second)
	tt.Frame()
	tt.Type("冰岛")
	tt.Frame()
	if !tt.HasText("冰岛旅行") || !tt.HasText("冰岛风光") || tt.HasText("挪威旅行") || !tt.HasText("全部 2") {
		t.Fatalf("title matches: %q", tt.Texts())
	}
	tt.Type("  NORTH")
	tt.Frame()
	shot(t, tt, "history-search.png")
	if !tt.HasText("冰岛旅行") || tt.HasText("冰岛风光") || tt.HasText("挪威旅行") {
		t.Fatalf("title and uploader matches: %q", tt.Texts())
	}
	if _, ok := tt.Find("清空观看历史"); ok {
		t.Fatal("clearing all history should be unavailable while searching")
	}
	click(t, tt, "清空搜索")
	if !tt.HasText("全部 3") || !tt.HasText("挪威旅行") {
		t.Fatalf("clearing the query: %q", tt.Texts())
	}
	click(t, tt, "继续观看")
	click(t, tt, "搜索观看历史")
	tt.Type("bv456")
	tt.Frame()
	if !tt.HasText("没有匹配的观看记录") {
		t.Fatalf("finished or unstarted item passed the filter: %q", tt.Texts())
	}
	click(t, tt, "继续观看")
	if !tt.HasText("挪威旅行") || tt.HasText("冰岛旅行") {
		t.Fatalf("video ID matches: %q", tt.Texts())
	}
}

// 清空 in the panel's head asks once, then empties the timeline: only the
// selected tab's source while one is chosen.
func TestHubHistoryClear(t *testing.T) {
	a := newHubApp(t)
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "v1", Title: "B站看过的视频"})
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "s1", Title: "YouTube 看过的视频"})
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
	tt.Frame()
	clear := func(label string) {
		t.Helper()
		if err := tt.Click("清空观看历史"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v; texts = %q", err, tt.Texts())
		}
		tt.Frame()
	}
	if err := tt.Click("YouTube 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clear("确认清空")
	if tt.HasText("YouTube 看过的视频") || len(a.hub.Recent(0)) != 1 {
		t.Fatalf("after clearing YouTube: texts = %q", tt.Texts())
	}
	if err := tt.Click("全部 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("B站看过的视频") {
		t.Fatalf("B站 went with YouTube: %q", tt.Texts())
	}
	clear("确认清空")
	if tt.HasText("B站看过的视频") || len(a.hub.Recent(0)) != 0 {
		t.Fatalf("after clearing all: texts = %q", tt.Texts())
	}
}

func TestBiliDockOpensHubHistory(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{recommendFn: func(context.Context, int) ([]bili.Video, error) {
		return []bili.Video{{AID: 1, BVID: "BV1aa411c7m1", CID: 11, Title: "B站推荐视频"}}, nil
	}}
	a, tt, _ := newBiliTestApp(t, svc)
	a.openHubLog()
	a.switchMode(modeBili)
	tt.Frame()
	if err := tt.Click("历史"); err != nil {
		t.Fatalf("dock 历史: %v, texts %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.onPage(pageHub) || a.mode != modeBili {
		t.Fatalf("panel = %+v in mode %v", a.hubUI, a.mode)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.onPage(pageHub) {
		t.Fatal("Escape left the panel open")
	}
}

// 继续观看 filters the history timeline to items with resumable mid-playback
// progress, and combines cleanly with the source tabs.
func TestHubContinueWatchingFilter(t *testing.T) {
	a := newHubApp(t)
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "v1", Title: "B站无进度"})
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "h1", Title: "YouTube未看完", Episode: 2, Progress: 12 * time.Second})
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "b1", Title: "B站看一半", Progress: 45 * time.Second, Duration: 5 * time.Minute})
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "b2", Title: "B站已看完", Progress: 4*time.Minute + 58*time.Second, Duration: 5 * time.Minute})
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "b3", Title: "B站直播", Live: true, Progress: 30 * time.Second})

	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
	tt.Frame()

	// Toggle 继续观看 on: only unfinished items appear.
	if err := tt.Click("继续观看"); err != nil {
		t.Fatalf("click 继续观看: %v, texts = %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.hubUI.unfinished {
		t.Fatal("unfinished filter not enabled")
	}
	if !tt.HasText("YouTube未看完") || !tt.HasText("B站看一半") {
		t.Fatalf("unfinished items missing: %q", tt.Texts())
	}
	if tt.HasText("B站无进度") || tt.HasText("B站已看完") || tt.HasText("B站直播") {
		t.Fatalf("finished/non-resumable items leaked: %q", tt.Texts())
	}

	// Combine with B站 tab: only B站看一半 remains.
	if err := tt.Click("B站 1"); err != nil {
		t.Fatalf("click B站: %v, texts = %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("B站看一半") || tt.HasText("YouTube未看完") {
		t.Fatalf("B站 + 继续观看 = %q", tt.Texts())
	}

	// Switching to a source with no unfinished items shows the unfinished empty state.
	if err := tt.Click("继续观看"); err != nil {
		t.Fatalf("toggle off 继续观看: %v", err)
	}
	tt.Frame()
	if a.hubUI.unfinished || !tt.HasText("B站无进度") {
		t.Fatalf("after toggle off: unfinished=%v texts=%q", a.hubUI.unfinished, tt.Texts())
	}
}

// Each watch history row can be deleted individually without opening it or
// affecting other entries.
func TestHubForgetSingleItem(t *testing.T) {
	a := newHubApp(t)
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "v1", Title: "要删除的视频"})
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "s1", Title: "保留的视频", Progress: 15 * time.Second})

	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
	tt.Frame()

	if err := tt.Click("删除 要删除的视频"); err != nil {
		t.Fatalf("click row ×: %v, texts = %q", err, tt.Texts())
	}
	tt.Frame()

	if !a.onPage(pageHub) {
		t.Fatal("deleting an item should not close the panel or open the video")
	}
	if tt.HasText("要删除的视频") || !tt.HasText("保留的视频") {
		t.Fatalf("after single delete: texts = %q", tt.Texts())
	}
	if got := a.hub.Recent(0); len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("local log after single delete = %+v", got)
	}
	// Server copy of the forgotten item is hidden by the tombstone.
	if vis := a.hub.Visible([]hub.Item{{Source: hub.Bili, ID: "v1"}}); len(vis) != 0 {
		t.Fatalf("server copy not hidden: %+v", vis)
	}
}

// Deleting a paused YouTube video from Hub history, closing the panel, and
// reopening it must not resurrect the deleted item; resuming playback and
// advancing progress brings it back.
func TestHubForgetPausedYouTubeDoesNotResurrectOnReopen(t *testing.T) {
	a := newHubApp(t)
	a.switchMode(modeYouTube)
	fp := &fakeVideoPlayer{playing: true, pos: 30 * time.Second, dur: 5 * time.Minute}
	a.yt.player = &ytPlayer{
		video: yt.Video{ID: "yt1", Title: "暂停中的视频", Author: "作者", DurationSec: 300},
		pl:    players{vp: fp},
	}

	// Pause playback: this checkpoints the video at 30s.
	a.ytTogglePlay()
	if !a.yt.player.paused {
		t.Fatal("expected YouTube player to be paused")
	}

	tt := newTester(a)
	tt.Frame()
	waitHubLoaded := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); a.hubUI.loading; {
			if time.Now().After(deadline) {
				t.Fatal("hub history did not finish loading")
			}
			drainPost(t, a)
		}
	}

	// Open Hub history and verify the paused video is listed.
	if err := tt.Click("历史"); err != nil {
		t.Fatalf("open hub history: %v", err)
	}
	waitHubLoaded()
	tt.Frame()
	if !tt.HasText("暂停中的视频") {
		t.Fatalf("paused video missing before delete: %q", tt.Texts())
	}

	// Delete the item from Hub history.
	if err := tt.Click("删除 暂停中的视频"); err != nil {
		t.Fatalf("delete paused video: %v, texts = %q", err, tt.Texts())
	}
	tt.Frame()
	if tt.HasText("暂停中的视频") || len(a.hub.Recent(0)) != 0 {
		t.Fatalf("item still present after delete: texts = %q, recent = %+v", tt.Texts(), a.hub.Recent(0))
	}

	// Close Hub history and reopen it without resuming playback.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.onPage(pageHub) {
		t.Fatal("Escape did not close Hub panel")
	}
	if err := tt.Click("历史"); err != nil {
		t.Fatalf("reopen hub history: %v", err)
	}
	waitHubLoaded()
	tt.Frame()
	if tt.HasText("暂停中的视频") || len(a.hub.Recent(0)) != 0 {
		t.Fatalf("deleted paused video resurrected on reopen: texts = %q, recent = %+v", tt.Texts(), a.hub.Recent(0))
	}

	// Even an explicit checkpoint at the unchanged paused position (e.g. mode
	// switch or stop) must not resurrect the forgotten item.
	a.ytCheckpoint()
	if len(a.hub.Recent(0)) != 0 {
		t.Fatalf("unchanged ytCheckpoint resurrected item: %+v", a.hub.Recent(0))
	}

	// Close Hub, resume playback, advance progress, and reopen Hub: item reappears.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.ytTogglePlay()
	if a.yt.player.paused {
		t.Fatal("expected YouTube player to resume")
	}
	fp.Seek(35 * time.Second)
	if err := tt.Click("历史"); err != nil {
		t.Fatalf("reopen hub history after resume: %v", err)
	}
	waitHubLoaded()
	tt.Frame()
	if !tt.HasText("暂停中的视频") {
		t.Fatalf("resumed video did not reappear: texts = %q", tt.Texts())
	}
	got := a.hub.Recent(0)
	if len(got) != 1 || got[0].ID != "yt1" || got[0].Progress != 35*time.Second {
		t.Fatalf("resumed local log = %+v", got)
	}
}
