package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// #335: the timeline stays in place when the controls hide, except in 清屏.
func TestBiliMiniProgressWhenControlsHide(t *testing.T) {
	svc := &stubBiliService{}
	a, tt := newBiliPlayingApp(t, svc)
	waitUntil(t, a, tt, "stream", func() bool { return a.bili.player.pl.vp != nil })
	bp := a.bili.player
	if fp, ok := bp.pl.vp.(*fakeVideoPlayer); ok {
		fp.mu.Lock()
		fp.pos, fp.dur = 30*time.Second, time.Minute
		fp.mu.Unlock()
	}
	tt.SetSize(1100, 760)
	tt.Frame()
	tt.Advance(time.Second) // let the portrait video settle before comparing the controls
	tt.Move(300, 300)       // over the stage: the controls show
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	visible, ok := tt.Find("进度")
	if !ok {
		t.Fatal("controls not shown at first")
	}
	if _, ok := tt.Find("迷你进度条"); ok {
		t.Fatal("mini progress drawn under the full controls")
	}

	tt.Advance(controlsHideAfter + 500*time.Millisecond)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("进度"); ok {
		t.Fatal("controls did not hide")
	}
	if idle, ok := tt.Find("迷你进度条"); !ok || idle != visible {
		t.Fatalf("progress moved on fade: visible %+v, idle %+v", visible, idle)
	}
	if dir := os.Getenv("BIJOU_PAYWALL_SHOT"); dir != "" {
		shoot(t, tt, filepath.Join(dir, "bili-mini-progress.png"))
	}

	a.clear = true
	tt.Frame()
	if _, ok := tt.Find("迷你进度条"); ok {
		t.Fatal("mini progress drawn in 清屏")
	}
}

func TestWatchProgressBelowTabsAndTheaterPanel(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream", func() bool { return bp.pl.vp != nil })
	biliAt(bp, 30*time.Second)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	tt.SetSize(1100, 760)
	tt.Frame()
	tt.Frame()
	idle := func() ui.Rect {
		t.Helper()
		tt.Move(100, 80)
		biliAt(bp, bp.at()+time.Second)
		tt.Frame()
		tt.Frame()
		tt.Advance(controlsHideAfter + time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find("迷你进度条")
		if !ok {
			t.Fatalf("no progress after controls faded: %v", tt.Texts())
		}
		img, y := tt.Image(), int(r.Y+r.H/2)
		if r.X != 0 || img.RGBAAt(0, y) != img.RGBAAt(1, y) || img.RGBAAt(0, y) == img.RGBAAt(int(r.W-1), y) {
			t.Errorf("progress does not reach the left edge at %+v", r)
		}
		// Wake the controls directly on the resting track. Both the
		// hit target and the endpoints must stay put throughout the fade.
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		for _, dt := range []time.Duration{50, 100, 150} {
			tt.Advance(dt * time.Millisecond)
			tt.Frame()
			bar, ok := tt.Find("进度")
			pause, shown := tt.Find("暂停")
			if !ok || bar != r || !shown || pause.Y+pause.H > bar.Y {
				t.Fatalf("rest %+v, hover %+v, pause %+v", r, bar, pause)
			}
		}
		return r
	}
	if r := idle(); r.Y+r.H >= 760-watchRailGap-watchRailW {
		t.Fatalf("expanded watch page lost its picture edge: %+v", r)
	}
	click(t, tt, "评论")
	r := idle()
	for _, label := range []string{"相关推荐", "评论", "AI"} {
		tab, ok := tt.Access(label)
		if !ok || r.Y < tab.Bounds.Y+tab.Bounds.H || r.Y+r.H != 760-watchTrackInset {
			t.Errorf("progress %+v should be at the window bottom below %s %+v", r, label, tab.Bounds)
		}
	}
	a.theater = true
	if r := idle(); r.Y+r.H != 760-watchTrackInset {
		t.Errorf("theater: progress left the window bottom: %+v", r)
	}
	for _, below := range []bool{false, true} {
		a.commentsBelow = below
		bp.drawerOpen = true
		r := idle()
		bottom := 760 - watchTrackInset
		if below {
			bottom -= a.commentsH + 12
		}
		if abs32(r.Y+r.H-bottom) > 1 {
			t.Errorf("theater below=%t: progress left the player bottom: %+v, want %v", below, r, bottom)
		}
	}
}

func TestWatchProgressReturnsFromTheater(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream", func() bool { return bp.pl.vp != nil })
	biliAt(bp, 30*time.Second)
	bp.paused, bp.drawerOpen = true, true
	track := func() ui.Rect {
		t.Helper()
		tt.Frame()
		bar, ok := tt.Find("进度")
		play, found := tt.Find("播放")
		if !ok || !found || play.Y+play.H > bar.Y {
			t.Fatalf("progress %+v, play %+v", bar, play)
		}
		return bar
	}
	for _, below := range []bool{false, true} {
		a.commentsBelow = below
		tt.Frame()
		tt.Advance(time.Second)
		normal := track()
		a.setFullScreen(true)
		wide := track()
		a.setFullScreen(false)
		start := track()
		tt.Advance(90 * time.Millisecond)
		mid := track()
		tt.Advance(time.Second)
		end := track()
		widthOK := start.W > mid.W && mid.W > end.W
		if below {
			widthOK = start.W == mid.W && mid.W == end.W
		}
		if start != wide || end != normal || !(start.Y > mid.Y && mid.Y > end.Y && widthOK) || mid.X != 0 {
			t.Fatalf("below=%v: theater %+v to normal %+v via %+v, %+v, %+v", below, wide, normal, start, mid, end)
		}
	}
}

type bufferedTestVideo struct {
	fakeVideoPlayer
	loaded time.Duration
}

func (v *bufferedTestVideo) BufferedUntil(at time.Duration) time.Duration {
	return max(at, v.loaded)
}

func TestBiliBufferedTimeline(t *testing.T) {
	a := &app{}
	v := &bufferedTestVideo{loaded: 45 * time.Second}
	v.pos = 15 * time.Second
	bp := &biliPlayer{pl: players{vp: v}, paused: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.biliTimeline(bp, time.Minute).draw(c)
		})
	}, 640, 100)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("进度")
	if !ok {
		t.Fatal("missing timeline")
	}
	img := tt.Image()
	light := func(f float32) float64 {
		pixel := img.RGBAAt(int(r.X+r.W*f), int(r.Y+r.H/2))
		if pixel.R != pixel.G || pixel.G != pixel.B {
			t.Errorf("expected neutral gray at %g, got %v", f, pixel)
		}
		return mediaLuminance(pixel)
	}
	played, buffered, empty := light(.125), light(.5), light(.875)
	if !(played > buffered && buffered > empty) {
		t.Fatalf("played=%g buffered=%g empty=%g", played, buffered, empty)
	}
	v.loaded = 0
	tt.Frame()
	img = tt.Image()
	if img.RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2)) != img.RGBAAt(int(r.X+7*r.W/8), int(r.Y+r.H/2)) {
		t.Fatal("stale buffered section after losing the loaded range")
	}
}

func TestWatchMiniTimeline(t *testing.T) {
	v := &bufferedTestVideo{loaded: 45 * time.Second}
	v.pos = 15 * time.Second
	bp := &biliPlayer{pl: players{vp: v}}
	a := &app{}
	bg := ui.Hex("#d2d0de")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(bg).Children(func() {
			a.biliTimeline(bp, time.Minute).drawTrack(c, 0, 1)
		})
	}, 360, 80)
	for _, scale := range []int{1, 2} {
		tt.SetScale(float32(scale))
		tt.Frame()
		img := tt.Image()
		y := int(watchTrackHeight/2) * scale
		picture := img.RGBAAt(0, 50*scale)
		played, buffered, empty := img.RGBAAt(0, y), img.RGBAAt(90*scale, y), img.RGBAAt(270*scale, y)
		if played.R != played.G || played.G != played.B {
			t.Errorf("%dx: expected neutral gray progress at rest, got %v", scale, played)
		}
		if !(mediaLuminance(played) > mediaLuminance(buffered) && mediaLuminance(buffered) > mediaLuminance(empty)) ||
			played != img.RGBAAt(90*scale-1, y) || buffered != img.RGBAAt(270*scale-1, y) ||
			empty != img.RGBAAt(360*scale-1, y) || empty == picture {
			t.Errorf("%dx: expected continuous played, buffered and remaining segments, got %v %v %v", scale, played, buffered, empty)
		}
		for x := range 360 * scale {
			if img.RGBAAt(x, y-3) != picture || img.RGBAAt(x, y+2) != picture {
				t.Fatalf("%dx: unexpected shadow or playhead at x=%d", scale, x)
			}
		}
	}
	tt.SetScale(1)
	v.pos, v.loaded = 0, 0
	tt.Frame()
	img := tt.Image()
	if img.RGBAAt(0, 15) != img.RGBAAt(359, 15) || img.RGBAAt(0, 15) == img.RGBAAt(0, 50) {
		t.Error("expected a full empty track at the start")
	}
}

func TestMiniProgressNextPixel(t *testing.T) {
	r := ui.Rect{X: 10, W: 100}
	for _, tt := range []struct {
		pos   time.Duration
		speed float64
		delay time.Duration
	}{
		{0, 1, 250 * time.Millisecond},
		{0, 2, 125 * time.Millisecond},
		{250 * time.Millisecond, 1, 500 * time.Millisecond},
		{100 * time.Second, 1, 0},
	} {
		if got := miniProgressDelay(r, 2, tt.pos, 100*time.Second, tt.speed); got != tt.delay {
			t.Errorf("at %v, %gx: got %v want %v", tt.pos, tt.speed, got, tt.delay)
		}
	}
	r.X += .125
	if got := miniProgressDelay(r, 2, 0, 100*time.Second, 1); got != 125*time.Millisecond {
		t.Errorf("fractional origin: got %v", got)
	}
}

func TestWatchKnobAtBothEdges(t *testing.T) {
	for _, width := range []float32{320, 960, 1440} {
		for _, f := range []float32{0, .001, .02, .34, .9, .995, 1} {
			x := watchKnobX(f, width)
			if x < watchKnobRadius || x > width-watchKnobRadius || abs32(watchTrackFraction(x, width)-f) > 1e-6 {
				t.Errorf("knob at %g of %g: center %g, maps to %g", f, width, x, watchTrackFraction(x, width))
			}
		}
	}
}

func TestWatchDragFromIdleToBothEnds(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream", func() bool { return bp.pl.vp != nil })
	biliAt(bp, 30*time.Second)
	fp := bp.pl.vp.(*fakeVideoPlayer)
	tt.Move(200, 180)
	tt.Frame()
	tt.Advance(controlsHideAfter + time.Second)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	r, ok := tt.Find("迷你进度条")
	if !ok || r.X != 0 {
		t.Fatalf("resting track %+v", r)
	}
	dur := bp.duration()
	x := watchKnobX(float32(bp.at())/float32(dur), r.W)
	y := r.Y + r.H/2
	tt.Move(x, y)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.Cursor() != ui.CursorGrab {
		t.Fatalf("cursor over knob: %v", tt.Cursor())
	}
	for _, end := range []struct {
		x    float32
		want time.Duration
	}{{6, 0}, {r.W - 6, dur}, {-20, 0}, {r.W + 20, dur}} {
		before := len(fp.seekLog())
		pos := bp.at()
		tt.Press(x+5, y)
		tt.Frame()
		if !bp.dragging || abs32(bp.dragAt-float32(pos)/float32(dur)) > 1e-5 {
			t.Fatalf("off-center grab moved playhead from %v to %g", pos, bp.dragAt)
		}
		tt.Move(end.x, y-55)
		tt.Frame()
		if !bp.dragging || bp.dragAt != float32(end.want)/float32(dur) || len(fp.seekLog()) != before {
			t.Fatalf("preview at x=%g: dragging=%v at=%g seeks=%v", end.x, bp.dragging, bp.dragAt, fp.seekLog())
		}
		tt.Release(end.x, y-55)
		tt.Frame()
		if got := fp.seekLog(); bp.dragging || len(got) != before+1 || got[before] != end.want {
			t.Fatalf("release at x=%g: seeks %v, want %v", end.x, got, end.want)
		}
		x = watchKnobX(float32(end.want)/float32(dur), r.W)
		tt.Move(x, y)
		tt.Frame()
	}
}

func TestWatchKnobHasNoGlow(t *testing.T) {
	v := &fakeVideoPlayer{pos: 30 * time.Second, dur: time.Minute}
	bp := &biliPlayer{paused: true, pl: players{vp: v}}
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.Hex("#141525")).Children(func() {
			a.biliTimeline(bp, v.dur).draw(c)
		})
	}, 360, 100)
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatal("missing track")
	}
	x, y := bar.X+bar.W/2, bar.Y+bar.H/2
	tt.Move(x, y)
	tt.Frame()
	tt.Advance(210 * time.Millisecond)
	tt.Frame()
	img := tt.Image()
	picture := img.RGBAAt(0, 60)
	if img.RGBAAt(int(x), int(y)-3) == picture || img.RGBAAt(int(x), int(y)-6) != picture ||
		img.RGBAAt(int(x)-30, int(y)-3) != picture {
		t.Fatal("expected a small solid knob and no shadow around the track")
	}
}
