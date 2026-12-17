package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

// A B站 video that plays and stands still says it is buffering after a
// second and stops saying so once it moves on. Standing stallKickAfter, it
// is sought where it stands, as a drag of the progress bar got it going;
// standing as long again, the stage offers 重试 and 换清晰度 (#14).
func TestBiliStallShowsBufferingSeeksThenAsks(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.playURLFn = func(_ context.Context, bvid string, cid int64, qn int) (bili.Playback, error) {
		if qn == 0 {
			qn = 64
		}
		return bili.Playback{BVID: bvid, CID: cid, Quality: qn, URL: "https://upos-sz-mirror.example/v.mp4", Duration: 3 * time.Minute,
			AcceptQualities: []bili.QualityOption{{QN: 80, Label: "高清 1080P"}, {QN: 64, Label: "高清 720P"}, {QN: 32, Label: "清晰 480P"}}}, nil
	}
	a, tt := newBiliPlayingApp(t, svc)
	bp := a.bili.player
	waitUntil(t, a, tt, "stream open", func() bool { return bp.pl.vp != nil && !bp.loading })
	if bp.paused {
		a.biliTogglePlay()
	}
	fp := bp.pl.vp.(*fakeVideoPlayer)
	step := func(d time.Duration) {
		tt.Advance(d)
		tt.Frame()
	}
	buffering := func() bool { _, ok := tt.Access("正在缓冲"); return ok }
	moveOn := func(fp *fakeVideoPlayer, d time.Duration) {
		fp.mu.Lock()
		fp.pos += d
		fp.mu.Unlock()
	}
	const stuck = "播放卡住了，自动重试没有恢复"

	tt.Frame()
	step(800 * time.Millisecond)
	if buffering() {
		t.Fatal("buffering shown before the video stood a second")
	}
	step(400 * time.Millisecond)
	if !buffering() {
		t.Fatal("a video standing still while it plays shows no buffering")
	}
	moveOn(fp, 500*time.Millisecond)
	step(100 * time.Millisecond)
	if buffering() {
		t.Fatal("buffering still shown after the video moved on")
	}

	at := fp.Position()
	step(stallKickAfter + 100*time.Millisecond)
	if !slices.Contains(fp.seeks, at) || !buffering() {
		t.Fatalf("standing %v should seek where it stands (%v) and keep buffering, seeks %v", stallKickAfter, at, fp.seeks)
	}
	if tt.HasText(stuck) {
		t.Fatal("asked before the seek had its time")
	}
	step(stallKickAfter + 100*time.Millisecond)
	if !tt.HasText(stuck) || buffering() {
		t.Fatalf("still standing after the seek should ask, texts %q", tt.Texts())
	}
	if n := len(fp.seeks); n != 1 {
		t.Fatalf("sought %d times, want once", n)
	}

	if err := tt.Click("换清晰度"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "480P open", func() bool { return bp.pl.vp != nil && bp.pl.vp != fp && !bp.loading && bp.pb.Quality == 32 })
	tt.Frame()
	if tt.HasText(stuck) {
		t.Fatal("the new stream still shows the old stall")
	}

	// A stall the seek ends asks nothing.
	fp = bp.pl.vp.(*fakeVideoPlayer)
	opened := len(fp.seeks) // the 480P stream starts where 720P stood
	step(100 * time.Millisecond)
	step(stallKickAfter + 100*time.Millisecond)
	moveOn(fp, time.Second)
	step(100 * time.Millisecond)
	step(stallKickAfter + 100*time.Millisecond)
	if tt.HasText(stuck) || len(fp.seeks) != opened+2 {
		t.Fatalf("a stall after recovering should be sought again first: texts %q, seeks %v", tt.Texts(), fp.seeks)
	}

	if err := tt.Click("重试"); err == nil {
		t.Fatal("重试 offered before the second stall outlived its seek")
	}
	step(stallKickAfter + 100*time.Millisecond)
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("still standing after its seek: %v, texts %q", err, tt.Texts())
	}
	waitUntil(t, a, tt, "the stream opened again", func() bool { return bp.pl.vp != nil && bp.pl.vp != fp && !bp.loading })
	if bp.pb.Quality != 32 || bp.resume != fp.Position() {
		t.Fatalf("重试 should reopen 480P where it stood: qn %d at %v", bp.pb.Quality, bp.resume)
	}
}

// A paused video stands still by choice: no buffering, no seek.
func TestBiliPausedVideoIsNoStall(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream open", func() bool { return bp.pl.vp != nil && !bp.loading })
	if !bp.paused {
		a.biliTogglePlay()
	}
	fp := bp.pl.vp.(*fakeVideoPlayer)
	for range 4 {
		tt.Advance(stallKickAfter)
		tt.Frame()
	}
	if _, ok := tt.Access("正在缓冲"); ok || len(fp.seeks) != 0 {
		t.Fatalf("a paused video showed buffering or was sought: %v", fp.seeks)
	}
}
