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
	tt.Move(300, 300) // over the stage: the controls show
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("进度"); !ok {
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
	if _, ok := tt.Find("迷你进度条"); !ok {
		t.Fatal("no mini progress with the controls hidden")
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
		pixel := tt.Image().RGBAAt(0, int(r.Y+r.H)-1)
		if r.X != 0 || ui.RGB(pixel.R, pixel.G, pixel.B) != bijouAccentDark {
			t.Errorf("progress does not reach the left edge at %+v", r)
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
		if !ok || r.Y < tab.Bounds.Y+tab.Bounds.H || r.Y+r.H != 760 {
			t.Errorf("progress %+v should be at the window bottom below %s %+v", r, label, tab.Bounds)
		}
	}
	a.theater = true
	if r := idle(); r.Y+r.H != 760 {
		t.Errorf("theater: progress left the window bottom: %+v", r)
	}
	for _, below := range []bool{false, true} {
		a.commentsBelow = below
		bp.drawerOpen = true
		if r := idle(); r.Y+r.H != 760 {
			t.Errorf("theater below=%t: progress left the window bottom: %+v", below, r)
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
	a := &app{pictureInset: 20}
	v := &bufferedTestVideo{loaded: time.Minute}
	v.pos = 30 * time.Second
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#12131a")).Children(func() {
			progress := watchProgress{vp: v, at: v.Position, dur: time.Minute, paused: true}
			if a.theater {
				ui.Box(c).FillWidth().Height(100).Clip().Children(func() {
					a.watchMiniProgress(c, progress, a.pictureInset, 0)
				})
			} else {
				a.watchMiniProgress(c, progress, a.pictureInset, 40)
			}
		})
	}, 360, 140)
	for _, mode := range []string{"window", "theater", "fullscreen"} {
		a.theater, a.winFS = mode != "window", mode == "fullscreen"
		tt.Frame()
		img := tt.Image()
		bg := img.RGBAAt(100, 50)
		if img.RGBAAt(100, 99) == bg || img.RGBAAt(100, 96) == bg {
			t.Errorf("%s: missing played edge or glow", mode)
		}
		if img.RGBAAt(0, 99) == bg || img.RGBAAt(235, 99) != bg {
			t.Errorf("%s: missing left edge or light in the unplayed video", mode)
		}
		if below := img.RGBAAt(100, 106) != bg; below == a.theater {
			t.Errorf("%s: unexpected glow below the video: %t", mode, below)
		}
	}
	a.theater, a.winFS = false, false
	v.pos = 0
	tt.Frame()
	if img := tt.Image(); img.RGBAAt(20, 99) != img.RGBAAt(20, 50) {
		t.Error("zero progress should leave no glow")
	}
	// With no diffusion the endpoints can be checked to the pixel.
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true})
	for _, end := range []int{170, 340} {
		v.pos = time.Minute * time.Duration(end) / 340
		tt.Frame()
		img := tt.Image()
		bg := img.RGBAAt(0, 50)
		if img.RGBAAt(0, 99) == bg || img.RGBAAt(end-1, 99) == bg || img.RGBAAt(end, 99) != bg || img.RGBAAt(100, 104) != bg {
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
