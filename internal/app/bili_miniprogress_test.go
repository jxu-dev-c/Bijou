package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// #335: when the controls hide, a band of light stays at the foot of
// the video; it goes when the controls come back and in 清屏.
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
		pixel := tt.Image().RGBAAt(int(r.X), int(r.Y+r.H/2))
		if r.X != 0 || ui.RGB(pixel.R, pixel.G, pixel.B) != bijouAccentDark {
			t.Errorf("progress does not reach the left edge at %+v", r)
		}
		// Wake the controls directly on the resting light. Both the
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
	light := func(f float32) float64 { return mediaLuminance(img.RGBAAt(int(r.X+r.W*f), int(r.Y+r.H/2))) }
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

// A full buffer must not draw a line past the current position.
func TestWatchPlayedEdge(t *testing.T) {
	a := &app{}
	v := &bufferedTestVideo{loaded: time.Minute}
	v.pos = 30 * time.Second
	background := ui.Hex("#12131a")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(background).Children(func() {
			host := ui.Column(c).Width(340).Height(100 + watchTrackHeight/2).Justify(ui.End)
			host.Children(func() {
				bp := &biliPlayer{pl: players{vp: v}, paused: true}
				a.biliTimeline(bp, time.Minute).drawTrack(c, 0, 1)
			})
		})
	}, 360, 140)
	tt.Frame()
	img := tt.Image()
	bg := img.RGBAAt(100, 50)
	if img.RGBAAt(0, 100) == bg || img.RGBAAt(235, 100) != bg {
		t.Error("missing left edge or light in the unplayed video")
	}
	// On pale footage the shadow fades to the picture within four pixels.
	background = ui.Hex("#d2d0de")
	for _, scale := range []int{1, 2} {
		tt.SetScale(float32(scale))
		tt.Frame()
		img := tt.Image()
		x, y := 100*scale, 100*scale
		picture := img.RGBAAt(x, y-10)
		line := mediaLuminance(img.RGBAAt(x, y))
		for _, step := range []int{-1, 1} {
			edge := y - 2
			if step > 0 {
				edge = y + scale
			}
			shade := mediaLuminance(img.RGBAAt(x, edge))
			if ratio := (line + 0.05) / (shade + 0.05); ratio < 3 {
				t.Errorf("%dx: line to shadow contrast %.2f:1", scale, ratio)
			}
			outer := mediaLuminance(img.RGBAAt(x, edge+3*step))
			if outer <= shade || outer >= mediaLuminance(picture) || img.RGBAAt(x, edge+4*step) != picture {
				t.Errorf("%dx: expected a four-pixel shadow fading outward", scale)
			}
		}
		if img.RGBAAt(170*scale, y) != picture {
			t.Errorf("%dx: progress shadow extends past the playhead", scale)
		}
	}
	tt.SetScale(1)
	v.pos = 0
	tt.Frame()
	if img := tt.Image(); img.RGBAAt(20, 100) != img.RGBAAt(20, 50) {
		t.Error("zero progress should leave no shadow")
	}
	// Reduced transparency keeps the same endpoints.
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	for _, end := range []int{170, 340} {
		v.pos = time.Minute * time.Duration(end) / 340
		tt.Frame()
		img := tt.Image()
		bg := img.RGBAAt(0, 50)
		if img.RGBAAt(0, 100) == bg || img.RGBAAt(end-1, 100) == bg || img.RGBAAt(end, 100) != bg || img.RGBAAt(100, 104) != bg {
			t.Errorf("expected an unblurred edge from 0 to %d", end)
		}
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

// The glint spreads around the track without changing the seek target.
func TestWatchGlintTransition(t *testing.T) {
	v := &fakeVideoPlayer{pos: 30 * time.Second, dur: time.Minute}
	bp := &biliPlayer{paused: true, pl: players{vp: v}}
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Justify(ui.End).PaddingBottom(watchTrackInset).Background(ui.Hex("#141525")).Children(func() {
			a.biliTimeline(bp, v.dur).draw(c)
		})
	}, 360, 150)
	tt.SetScale(2)
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatal("missing track")
	}
	x, y := bar.X+bar.W/2, bar.Y+bar.H/2
	// Measure the bright core, excluding the diffuse glow.
	height := func(after time.Duration) int {
		t.Helper()
		tt.Advance(after)
		tt.Frame()
		if r, ok := tt.Find("进度"); !ok || r != bar {
			t.Fatalf("track moved from %+v to %+v", bar, r)
		}
		img := tt.Image()
		// The six-pixel stroke at 2x is centered between pixel rows.
		for dy := int(bar.H); dy > 0; dy-- {
			above := img.RGBAAt(int(2*x), int(2*y)-dy).R
			below := img.RGBAAt(int(2*x), int(2*y)+dy-1).R
			if abs32(float32(above)-float32(below)) > 2 {
				t.Fatalf("glint off center at %d: above=%d below=%d", dy, above, below)
			}
			if above > 110 {
				return dy
			}
		}
		return 0
	}
	rest := height(0)
	tt.Move(x, y)
	start := height(0)
	mid := height(105 * time.Millisecond)
	peak := height(105 * time.Millisecond)
	tt.Move(x+30, y)
	fading := height(200 * time.Millisecond)
	held := height(300 * time.Millisecond)
	if rest == 0 || start != rest || !(rest < mid && mid < peak && peak > fading && fading > held) || held != rest {
		t.Fatalf("glint height: rest %d, hover %d → %d → %d → %d → %d", rest, start, mid, peak, fading, held)
	}
	tt.Press(x, y)
	drag := height(210 * time.Millisecond)
	end := height(500 * time.Millisecond)
	tt.Release(x, y)
	if drag != peak || end != rest {
		t.Fatalf("grab: peak %d, end %d, want %d and %d", drag, end, peak, rest)
	}
	tt.Move(x, y-50)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Move(x, y)
	if still := height(210 * time.Millisecond); still != rest {
		t.Fatalf("reduced motion: height %d, want %d", still, rest)
	}
}
