package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
	}
	tt.Frame()
}

func coversIn(im *images) bool {
	for _, p := range im.m {
		if p.loading {
			return false
		}
	}
	return len(im.m) > 0
}

var coverHues = []string{"#d9534f", "#5b8def", "#e0a030", "#3fb27f", "#9b59b6", "#e67e22", "#16a085", "#c0392b", "#2c7be5"}

// shotThemes shoots the window as name.png and, dark, as name-dark.png,
// once its covers have faded in and its menus opened, and goes back to light.
// reopen, if any, opens again what the change of theme shut.
func shotThemes(t *testing.T, a *app, tt *ui.Tester, name string, reopen func()) {
	t.Helper()
	if os.Getenv("BIJOU_SPLIT_SHOT") == "" {
		return
	}
	for _, theme := range []string{"light", "dark"} {
		a.theme = theme
		if reopen != nil {
			reopen()
		}
		tt.Advance(time.Second)
		tt.Frame()
		shot(t, tt, name+onOff(theme == "dark", "-dark", "")+".png")
	}
	a.theme = "light"
	tt.Frame()
}

// sameRow reports whether the picks a and b sit side by side, a first.
func sameRow(t *testing.T, tt *ui.Tester, a, b string) bool {
	t.Helper()
	ra, okA := tt.Find(a)
	rb, okB := tt.Find(b)
	if !okA || !okB {
		t.Fatalf("no %q or %q: %q", a, b, tt.Texts())
	}
	return ra.Y == rb.Y && rb.X > ra.X+ra.W/2
}

func TestSplitPickerShowsBiliCovers(t *testing.T) {
	t.Parallel()
	var vids []bili.Video
	for i := range 8 {
		v := bili.Video{BVID: fmt.Sprintf("BV%d", i), Title: fmt.Sprintf("视频 %d：没有切换键的中英输入法，居然能丝滑成这样", i), Cover: "wide:" + coverHues[i%len(coverHues)], Duration: time.Duration(80+i*37) * time.Second}
		v.Owner.Name = "figurich_dev"
		vids = append(vids, v)
	}
	svc := &stubBiliService{recommendFn: func(context.Context, int) ([]bili.Video, error) { return vids, nil }}
	a, tt, _ := newBiliTestApp(t, svc)
	a.openHubLog()
	a.recordItem(hub.Item{Source: hub.Bili, ID: "BVseen", Title: "凡人修仙传", Author: "哔哩哔哩国创", Cover: "wide:#2c7be5", Episode: 105, Duration: 20 * time.Minute, Progress: 5 * time.Minute, WatchedAt: time.Now()})
	tt.Frame()
	a.switchMode(modeYouTube)
	a.splitOpen()
	a.splitSetSide(modeBili)
	a.ensureBili().img.fetch = fakeCover
	waitUntil(t, a, tt, "covers beside", func() bool { return tt.HasText(vids[7].Title) })
	waitUntil(t, a, tt, "the covers", func() bool { return coversIn(a.bili.img) })
	shotThemes(t, a, tt, "split-picker-bili", nil)
	if !sameRow(t, tt, vids[0].Title, vids[1].Title) {
		t.Fatalf("the picks are not side by side: %q", tt.Texts())
	}
}

func TestSplitSideShowsWhyItDidNotOpen(t *testing.T) {
	t.Parallel()
	const why = "该视频或剧集不存在，或暂未开放观看"
	svc := &stubBiliService{pgcDetailFn: func(context.Context, int64, int64) (bili.PGCSeason, error) {
		return bili.PGCSeason{}, errors.New(why)
	}}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.Frame()
	a.switchMode(modeYouTube)
	a.splitOpen()
	a.splitSetSide(modeBili)
	tt.Frame()
	a.splitPlay(hub.Item{Source: hub.Bili, ID: "ss1905711884", Ref: 785544, Title: "凡人修仙传"})
	waitUntil(t, a, tt, "the season's error beside", func() bool {
		return a.bili.player != nil && a.bili.player.detailErr != ""
	})
	tt.Frame()
	if a.mode != modeYouTube || a.split.side != modeBili || tt.HasText("正在打开…") || !tt.HasText("播放出错："+why) {
		t.Fatalf("the side after a failed open: main %v, side %v, texts %q", a.mode, a.split.side, tt.Texts())
	}
	click(t, tt, "重新选片")
	if !tt.HasText("副栏搜索框") {
		t.Fatalf("重新选片 left the picker shut: %q", tt.Texts())
	}
}
