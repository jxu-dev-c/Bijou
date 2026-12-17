package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

func TestDanmakuFieldPruneBounded(t *testing.T) {
	t.Parallel()
	a := &app{}
	var f dmField

	const total = 10000
	list := make([]bullet, total)
	for i := range total {
		list[i] = bullet{
			At:   time.Duration(i) * 100 * time.Millisecond,
			Text: fmt.Sprintf("弹幕内容-%d", i),
		}
	}

	const flightDur = 8 * time.Second
	for step := 1; step <= total/10; step++ {
		at := time.Duration(step) * time.Second
		flyDanmakuIn(a, &f, list, sameDanmaku, at, 1280, 720, flightDur, dmPointer{})
		if len(f.lane) > dmPruneLaneLimit {
			t.Fatalf("at %v: len(f.lane) = %d, want <= %d", at, len(f.lane), dmPruneLaneLimit)
		}
		if len(f.group) > dmPruneLaneLimit {
			t.Fatalf("at %v: len(f.group) = %d, want <= %d", at, len(f.group), dmPruneLaneLimit)
		}
		if len(f.repeat) > dmPruneRepeatLimit {
			t.Fatalf("at %v: len(f.repeat) = %d, want <= %d", at, len(f.repeat), dmPruneRepeatLimit)
		}
	}

	// Verify held comments are preserved by prune until released.
	heldDM := bullet{At: 0, Text: "悬停保留弹幕"}
	f.lane[heldDM] = 0
	f.group[heldDM] = &dmGroup{d: heldDM, n: 1}
	f.held = map[bullet]*dmHeld{heldDM: {since: time.Second, still: true}}
	f.prune(2000*time.Second, flightDur)
	if _, ok := f.lane[heldDM]; !ok {
		t.Fatal("prune removed held comment from f.lane")
	}
	if _, ok := f.group[heldDM]; !ok {
		t.Fatal("prune removed held comment from f.group")
	}
	delete(f.held, heldDM)
	f.prune(2000*time.Second, flightDur)
	if _, ok := f.lane[heldDM]; ok {
		t.Fatal("prune failed to remove expired unheld comment from f.lane")
	}
	if _, ok := f.group[heldDM]; ok {
		t.Fatal("prune failed to remove expired unheld comment from f.group")
	}
}

func TestBiliLiveDanmakuTrimPrunesField(t *testing.T) {
	t.Parallel()
	a := &app{}
	lp := &biliLivePlayer{
		startedAt: time.Now().Add(-20 * time.Minute),
	}

	const total = biliLiveMaxMessages * 4
	for i := range total {
		// Advance startedAt backwards so each event has a monotonically increasing `at`.
		lp.startedAt = lp.startedAt.Add(-200 * time.Millisecond)
		a.biliHandleLiveEvent(lp, bili.LiveEvent{
			Kind:  bili.LiveEventDanmaku,
			User:  "观众",
			Text:  fmt.Sprintf("直播弹幕-%d", i),
			Color: 0xFFFFFF,
		})
		if i%20 == 0 {
			at := time.Since(lp.startedAt)
			flyDanmakuArea(a, &lp.dm, lp.screenDMs, func(d bili.Danmaku) bullet {
				return bullet{At: d.At, Text: d.Text}
			}, at, 1280, 720, dmPointer{})
		}
	}

	if len(lp.screenDMs) > biliLiveMaxMessages {
		t.Fatalf("len(lp.screenDMs) = %d, want <= %d", len(lp.screenDMs), biliLiveMaxMessages)
	}
	if len(lp.dm.lane) > biliLiveMaxMessages {
		t.Fatalf("len(lp.dm.lane) = %d, want <= %d", len(lp.dm.lane), biliLiveMaxMessages)
	}
	if len(lp.dm.group) > biliLiveMaxMessages {
		t.Fatalf("len(lp.dm.group) = %d, want <= %d", len(lp.dm.group), biliLiveMaxMessages)
	}
	if len(lp.dm.repeat) > dmPruneRepeatLimit {
		t.Fatalf("len(lp.dm.repeat) = %d, want <= %d", len(lp.dm.repeat), dmPruneRepeatLimit)
	}
}

func TestDanmakuClearCanvasesOnModeSwitchAndStop(t *testing.T) {
	t.Parallel()
	a, _, _ := newBiliTestApp(t, &stubBiliService{})
	seedCaches := func() {
		sh := a.danmakuText("测试弹幕画布释放")
		if a.dmSprites.m == nil {
			a.dmSprites.m = map[*dmShaped]*dmSprite{}
		}
		a.dmSprites.m[sh] = &dmSprite{sh: sh}
		a.danmakuBadge(2)
		a.danmakuBadge(12)
		if len(a.dmSprites.m) == 0 || len(a.dmBadges) == 0 {
			t.Fatal("failed to seed dmSprites and dmBadges")
		}
	}
	assertCleared := func(what string) {
		t.Helper()
		if len(a.dmSprites.m) != 0 {
			t.Fatalf("%s left %d dmSprites retained", what, len(a.dmSprites.m))
		}
		if len(a.dmBadges) != 0 {
			t.Fatalf("%s left %d dmBadges retained", what, len(a.dmBadges))
		}
	}

	// Direct clearDanmakuCanvases clears both sprites and badges.
	seedCaches()
	a.clearDanmakuCanvases()
	assertCleared("clearDanmakuCanvases")

	// Switching modes clears both sprites and badges.
	seedCaches()
	a.switchMode(modeYouTube)
	assertCleared("switchMode")
	a.switchMode(modeBili)

	// Stopping players clears both sprites and badges.
	seedCaches()
	a.biliStopPlayer()
	assertCleared("biliStopPlayer")

	seedCaches()
	a.biliStopLive()
	assertCleared("biliStopLive")
}

// delayedSeekPlayer keeps the pre-seek clock visible until the test completes the seek.
type delayedSeekPlayer struct{ fakeVideoPlayer }

func (p *delayedSeekPlayer) Seek(target time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seeks = append(p.seeks, target)
	p.seeking = true
}

func (p *delayedSeekPlayer) completeSeek() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pos = p.seeks[len(p.seeks)-1]
	p.seeking = false
}

func TestLongVideoReplayResetsDanmakuLanes(t *testing.T) {
	const end = 12 * time.Minute
	opening := bullet{At: time.Second, Text: "片头弹幕"}
	comments := []bullet{opening}
	for i := range dmLanesMax {
		comments = append(comments, bullet{At: end - time.Second, Text: fmt.Sprintf("片尾弹幕-%d", i)})
	}

	vp := &delayedSeekPlayer{fakeVideoPlayer: fakeVideoPlayer{dur: end}}
	a := testApp(&app{dmMergeOff: true, biliBullets: true})
	var dm *dmField
	var replay func()
	var stage func(*ui.Context)
	bp := &biliPlayer{video: bili.Video{BVID: "BV1replay"}, pl: players{vp: vp}, finished: true, paused: true}
	for _, d := range comments {
		bp.danmaku = append(bp.danmaku, bili.Danmaku{At: d.At, Text: d.Text})
	}
	a.mode, a.bili = modeBili, &biliApp{player: bp}
	dm, replay = &bp.dm, a.biliTogglePlay
	stage = func(c *ui.Context) { a.biliStage(c, a.bili, bp) }

	now := time.Now()
	a.now = func() time.Time { return now }
	tt := ui.NewTesterWith(stage, 640, 360, ui.TesterOptions{Now: now})
	a.now = tt.Now
	vp.setPos(end)
	tt.Frame()
	if dm.lanes == 0 {
		t.Fatal("ending danmaku never laid out")
	}
	for lane, tail := range dm.tail[:dm.lanes] {
		if !tail.used || tail.at != end-time.Second {
			t.Fatalf("closing comments did not fill lane %d", lane)
		}
	}

	replay()
	if !vp.Seeking() || vp.Position() != end || len(vp.seeks) != 1 || vp.seeks[0] != 0 {
		t.Fatal("replay did not start a pending seek from the end to zero")
	}
	tt.Frame() // The old position is still visible when the overlay paints.
	vp.completeSeek()
	tt.Frame()
	vp.setPos(2 * time.Second)
	tt.Frame()

	lane, placed := dm.lane[opening]
	withDanmaku := tt.Image()
	a.dmOff, a.biliBullets = true, false
	tt.Frame()
	withoutDanmaku := tt.Image()
	pixels := 0
	laneY := dmTop + max(0, lane)*a.dmLaneHeight()
	for y := laneY; y < laneY+a.dmLaneHeight(); y++ {
		for x := 0; x < withDanmaku.Bounds().Dx(); x++ {
			if withDanmaku.RGBAAt(x, y) != withoutDanmaku.RGBAAt(x, y) {
				pixels++
			}
		}
	}
	if !placed || lane < 0 || lane >= dm.lanes || pixels == 0 {
		t.Fatalf("opening danmaku after replay: placed=%v lane=%d painted pixels=%d", placed, lane, pixels)
	}
	t.Logf("opening danmaku after replay: lane=%d painted pixels=%d", lane, pixels)
}
