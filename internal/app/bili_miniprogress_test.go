package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// #335: when the controls hide, a thin progress line stays at the foot of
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
			a.watchMiniProgress(c, v, bp.at, time.Minute, true, 0)
		})
	}, 640, 100)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"进度", "迷你进度条"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		img := tt.Image()
		light := func(f float32) float64 { return mediaLuminance(img.RGBAAt(int(r.X+r.W*f), int(r.Y+r.H/2))) }
		played, buffered, empty := light(.125), light(.5), light(.875)
		if !(played > buffered && buffered > empty) {
			t.Fatalf("%s: played=%g buffered=%g empty=%g", label, played, buffered, empty)
		}
	}
	v.loaded = 0
	tt.Frame()
	r, _ := tt.Find("进度")
	img := tt.Image()
	if img.RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2)) != img.RGBAAt(int(r.X+7*r.W/8), int(r.Y+r.H/2)) {
		t.Fatal("stale buffered section after losing the loaded range")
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
