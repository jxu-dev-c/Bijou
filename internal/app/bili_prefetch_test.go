package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

func TestBiliHoverReusesPlaybackWithoutWaitingForDetail(t *testing.T) {
	detail := make(chan struct{})
	defer close(detail)
	svc := &stubBiliService{detailFn: func(ctx context.Context, id string) (bili.VideoDetail, error) {
		select {
		case <-detail:
		case <-ctx.Done():
		}
		return bili.VideoDetail{Video: bili.Video{BVID: id, CID: 42}}, nil
	}}
	a, tt, opened := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	item := videoBiliItems([]bili.Video{{BVID: "BVtest", CID: 42, Title: "Test"}})[0]
	grid := ui.NewTester(func(c *ui.Context) { a.videoCard(c, item) }, 320, 240)
	grid.Frame()
	grid.Move(40, 40)
	grid.Advance(100 * time.Millisecond)
	if a.bili.prefetch.pending != nil {
		t.Fatal("prefetch on a passing pointer")
	}
	grid.Advance(150 * time.Millisecond)
	prep := a.bili.prefetch.pending
	if prep == nil || prep.cid != 42 {
		t.Fatal("missing CID or hover request")
	}
	if opened.len() != 0 {
		t.Fatal("hover opened a player")
	}
	a.hubOpenItem(item)
	waitUntil(t, a, tt, "play while detail is pending", func() bool { return opened.len() > 0 && a.bili.player.pl.vp != nil })
	if a.bili.prefetch.pending != nil || a.bili.player.detailLoaded {
		t.Fatal("did not consume the prepared playback independently of detail")
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.playCalls) != 1 || svc.playCalls[0] != 42 {
		t.Fatalf("PlayURL calls %v", svc.playCalls)
	}
}

func TestBiliHoverDetailAndFailedPlayback(t *testing.T) {
	var details atomic.Int32
	svc := &stubBiliService{detailFn: func(ctx context.Context, id string) (bili.VideoDetail, error) {
		details.Add(1)
		return bili.VideoDetail{Video: bili.Video{BVID: id, CID: 42}}, nil
	}}
	a, tt, opened := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	id, cid := "BVfirst", int64(0)
	grid := ui.NewTester(func(c *ui.Context) { a.bili.hoverVideo(c, id, cid) }, 320, 240)
	grid.Frame()
	grid.Advance(biliHoverDelay)
	if a.bili.prefetch.pending == nil {
		t.Fatal("no detail request")
	}
	a.biliOpenVideo(bili.Video{BVID: id})
	waitUntil(t, a, tt, "detail and stream", func() bool { return opened.len() == 1 && a.bili.player.pl.vp != nil })
	if details.Load() != 1 {
		t.Fatalf("detail requested %d times", details.Load())
	}

	id, cid = "BVother", 99
	var calls atomic.Int32
	svc.mu.Lock()
	svc.playURLFn = func(ctx context.Context, id string, cid int64, qn int) (bili.Playback, error) {
		if calls.Add(1) == 1 {
			return bili.Playback{}, errors.New("failed prefetch")
		}
		return bili.Playback{URL: "https://cdn.example/retry.mp4"}, nil
	}
	svc.mu.Unlock()
	grid.Frame()
	grid.Advance(biliHoverDelay)
	if a.bili.prefetch.pending == nil || a.bili.prefetch.take(id, 100) != nil {
		t.Fatal("prefetch matched another part")
	}
	a.biliOpenVideo(bili.Video{BVID: id, CID: cid})
	waitUntil(t, a, tt, "fresh playback", func() bool { return opened.len() == 2 && a.bili.player.pl.vp != nil })
	if calls.Load() != 2 || opened.at(1).url != "https://cdn.example/retry.mp4" {
		t.Fatal("failed prefetch was not retried")
	}
}
