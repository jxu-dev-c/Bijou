package app

import (
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

var testViewMu sync.Mutex

func (a *app) testView(c *ui.Context) {
	testViewMu.Lock()
	defer testViewMu.Unlock()
	a.view(c)
}

func newTesterSized(a *app, width, height int) *ui.Tester {
	return ui.NewTester(a.testView, width, height)
}

func newPipTester(a *app, width, height int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		testViewMu.Lock()
		defer testViewMu.Unlock()
		a.pipView(c)
	}, width, height)
}

// newTester shows a's window at its usual size.
func newTester(a *app) *ui.Tester { return newTesterAt(a, time.Time{}) }

func newTesterAt(a *app, now time.Time) *ui.Tester {
	return ui.NewTesterWith(a.testView, 1100, 760, ui.TesterOptions{Now: now})
}

// ⌘= and ⌘- step 界面大小 up and down, ⌘0 puts it back, and the view lays
// out in the zoomed size; the choice is kept across a restart (#37).
func TestUIScale(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{settingsFile: file})
	tt := newTester(a)
	tt.SetSize(1400, 900) // room for the regular layout at 125%
	tt.Frame()
	step := func(mods ui.Modifiers, k ui.Key, want float32) {
		t.Helper()
		tt.Key(mods, k)
		tt.Frame()
		tt.Frame()
		if got := a.zoomScale(); got != want {
			t.Fatalf("scale = %v, want %v", got, want)
		}
		if w, exp := float64(a.regularSize[0]), float64(1400/want); math.Abs(w-exp) > 1 {
			t.Fatalf("at %v the view is %v wide, want %v", want, w, exp)
		}
	}
	step(ui.Cmd, ui.KeyEqual, 1.1)
	step(ui.Cmd|ui.Shift, ui.KeyEqual, 1.25) // ⌘+ on a US keyboard
	step(ui.Cmd, ui.KeyMinus, 1.1)
	step(ui.Cmd, ui.Key0, 1)
	step(ui.Cmd, ui.KeyMinus, 0.9)
	flushTestSettings(t, a)
	again := testApp(&app{})
	again.loadSettings(file)
	if got := again.zoomScale(); got != 0.9 {
		t.Fatalf("after restart scale = %v", got)
	}
}

func TestDanmakuLanesNeverOverlap(t *testing.T) {
	t.Parallel()
	const w = 800
	f := &dmField{}
	type flying struct {
		d    bullet
		tw   float32
		lane int
	}
	var all []flying
	for i := range 200 {
		d := bullet{At: time.Duration(i) * 45 * time.Millisecond, Text: fmt.Sprint(i)}
		tw := float32(40 + i*37%300) // mixed widths: wide ones fly faster
		if i == 150 {
			f.own = d
		}
		all = append(all, flying{d, tw, f.place(d, tw, w)})
	}
	placed := 0
	for _, f := range all {
		if f.lane >= 0 {
			placed++
		}
	}
	if placed < 20 || placed == len(all) || all[150].lane < 0 {
		t.Fatalf("placed %d of %d, own lane %d", placed, len(all), all[150].lane)
	}
	for at := time.Duration(0); at < 18*time.Second; at += 20 * time.Millisecond {
		for i, a := range all {
			for _, b := range all[i+1:] {
				if a.lane < 0 || a.lane != b.lane || a.d == f.own || b.d == f.own {
					continue
				}
				ageA, ageB := at-a.d.At, at-b.d.At
				if ageA < 0 || ageA >= flight || ageB < 0 || ageB >= flight {
					continue
				}
				xa := w - float32(ageA)/float32(flight)*(w+a.tw)
				xb := w - float32(ageB)/float32(flight)*(w+b.tw)
				if xb < xa+a.tw { // b set off later: its head must stay behind a's tail
					t.Fatalf("lane %d at %v: %q [%v,%v] overlaps %q from %v", a.lane, at, a.d.Text, xa, xa+a.tw, b.d.Text, xb)
				}
			}
		}
	}
}

func sameDanmaku(d bullet) bullet { return d }

// Dense traffic must keep entering at the right, even with over 40 older
// comments still crossing the video. Lane spacing already bounds the crowd.
func TestDanmakuCrowdFillsWidth(t *testing.T) {
	t.Parallel()
	for _, width := range []float32{800, 1280} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			s := &bulletFixture{}
			for i := range 300 {
				s.danmaku = append(s.danmaku, bullet{
					At:   time.Duration(i) * 45 * time.Millisecond,
					Text: fmt.Sprintf("弹幕%d", i),
				})
			}
			a := &app{}
			for at := 250 * time.Millisecond; at <= 12*time.Second; at += 250 * time.Millisecond {
				flying, _ := flyDanmaku(a, &s.dm, s.danmaku, sameDanmaku, at, width)
				if at < flight {
					continue
				}
				if !slices.ContainsFunc(flying, func(f dmFlying) bool { return f.x >= width*0.9 && f.x < width }) {
					t.Fatalf("at %v: no comments entering the rightmost 10%% of width %v", at, width)
				}
			}
		})
	}
}

// A bullet comment flies from its time for flight, and not before or after;
// those flown are let go, and the one still flying keeps its lane.
func TestDanmakuFlight(t *testing.T) {
	t.Parallel()
	s := &bulletFixture{danmaku: []bullet{{At: time.Second, Text: "早了"}, {At: 3 * time.Second, Text: "正在飞"}, {At: 9 * time.Second, Text: "还没到"}}}
	a := &app{}
	fly := func(at time.Duration) (map[string]dmFlying, time.Duration) {
		flying, next := flyDanmaku(a, &s.dm, s.danmaku, sameDanmaku, at, 800)
		m := map[string]dmFlying{}
		for _, f := range flying {
			m[f.d.Text] = f
		}
		return m, next
	}
	at5, next := fly(5 * time.Second)
	if _, ok := at5["早了"]; !ok || len(at5) != 2 || next != 4*time.Second {
		t.Fatalf("at 5s: %v, next in %v", at5, next)
	}
	at10, next := fly(10 * time.Second)
	if _, ok := at10["早了"]; ok || len(at10) != 2 || next != -1 {
		t.Fatalf("at 10s: %v, next in %v", at10, next)
	}
	if at10["正在飞"].x >= at5["正在飞"].x {
		t.Fatalf("did not fly left: %v -> %v", at5["正在飞"].x, at10["正在飞"].x)
	}
}

// Flying comments repaint the layer on their own, without building the view
// again, and stop asking for frames once paused or turned off; then the
// layer paints nothing.
func TestDanmakuLayerPaintsWithoutBuildingTheView(t *testing.T) {
	s := &bulletFixture{danmaku: []bullet{{At: 0, Text: "前方高能弹幕"}}}
	a := &app{}
	at, moving, builds := 2*time.Second, true, 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() {
			a.danmakuLayer(c, "dm", moving, func(w, h float32, _ time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				return flyDanmakuArea(a, &s.dm, s.danmaku, sameDanmaku, at, w, h, pt)
			})
		})
	}, 800, 200)
	ink := func() (n int) {
		img := tt.Image()
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 200 && img.Pix[i+1] > 200 && img.Pix[i+2] > 200 {
				n++
			}
		}
		return n
	}
	before, first := builds, tt.Image()
	if ink() == 0 || !tt.FramePending() {
		t.Fatalf("flying: %d white pixels, frame pending %v", ink(), tt.FramePending())
	}
	frame0 := slices.Clone(first.Pix)
	at += 500 * time.Millisecond
	tt.Advance(time.Second / 60)
	if builds != before || slices.Equal(frame0, tt.Image().Pix) {
		t.Fatalf("moving took %d builds of the view, picture changed %v", builds-before, !slices.Equal(frame0, tt.Image().Pix))
	}
	moving = false
	tt.Frame()
	if ink() == 0 || tt.FramePending() {
		t.Fatalf("paused: %d white pixels, frame pending %v", ink(), tt.FramePending())
	}
	a.dmOff = true
	tt.Frame()
	if ink() != 0 {
		t.Fatalf("turned off: %d white pixels", ink())
	}
}

func TestDanmakuPlaybackSpeedCompensation(t *testing.T) {
	// 1. Speed compensation: after 4 real seconds (4s video at 1x, 8s video at 2x),
	// a bullet starting at 0s must be at the exact same x position.
	dm := []bullet{{At: 0, Text: "倍速弹幕测试"}}
	a1 := &app{speeds: [modeCount]float64{1}}
	f1 := &dmField{}
	at1x, _ := flyDanmaku(a1, f1, dm, sameDanmaku, 4*time.Second, 800)

	a2 := &app{speeds: [modeCount]float64{2}}
	f2 := &dmField{}
	at2x, _ := flyDanmaku(a2, f2, dm, sameDanmaku, 8*time.Second, 800)

	if len(at1x) != 1 || len(at2x) != 1 || math.Abs(float64(at1x[0].x-at2x[0].x)) > 0.01 {
		t.Fatalf("2x playback speed did not preserve real-time danmaku speed: 1x=%+v 2x=%+v", at1x, at2x)
	}

	// Slowing danmaku speed to 0.5x doubles crossing duration: at 4s it has only
	// crossed half as far as at 1x.
	aSlow := &app{speeds: [modeCount]float64{1}, dmStyle: danmakuStyle{Speed: 0.5}}
	fSlow := &dmField{}
	atSlow, _ := flyDanmaku(aSlow, fSlow, dm, sameDanmaku, 4*time.Second, 800)
	if len(atSlow) != 1 || atSlow[0].x <= at1x[0].x {
		t.Fatalf("0.5x danmaku speed should lag behind 1x: slow=%+v 1x=%+v", atSlow, at1x)
	}
}

func TestPipFit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		cw, ch, vw, vh int
		w, h           int
	}{
		{"portrait live in the first 小窗", 480, 270, 1080, 1920, 270, 480},
		{"landscape after portrait", 270, 480, 1920, 1080, 480, 270},
		{"a 小窗 made bigger stays so", 800, 450, 720, 1280, 450, 800},
		{"a very wide picture keeps the least height", 240, 135, 2560, 800, 240, 135},
		{"a tiny 小窗 grows to the least", 100, 100, 1080, 1920, 135, 240},
	} {
		if w, h := pipFit(tc.cw, tc.ch, tc.vw, tc.vh); w != tc.w || h != tc.h {
			t.Errorf("%s: %d×%d for %d×%d in %d×%d; want %d×%d", tc.name, w, h, tc.vw, tc.vh, tc.cw, tc.ch, tc.w, tc.h)
		}
	}
}

func TestPipWindowOptions(t *testing.T) {
	t.Parallel()
	a := &app{seeThrough: 0.2}
	opts := a.pipWindowOptions()
	if !opts.Frameless || !opts.Panel || !opts.DisableFullScreen || !opts.DisableMaximize || !opts.AlwaysOnTop {
		t.Fatalf("pipWindowOptions must stay a floating non-fullscreen panel: %+v", opts)
	}
	if opts.StateKey != "pip" {
		t.Fatalf("StateKey = %q, want %q", opts.StateKey, "pip")
	}
	if math.Abs(opts.Opacity-0.8) > 1e-6 {
		t.Fatalf("Opacity = %v, want 0.8", opts.Opacity)
	}
}

func TestSanitizeWindowStateFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "window-state.json")

	// Missing file is a no-op.
	sanitizeWindowStateFile(path)

	raw := `{
  "main": {
    "x": 0,
    "y": 33,
    "width": 1492,
    "height": 929,
    "fullScreen": true
  },
  "pip": {
    "x": 662,
    "y": 391,
    "width": 595,
    "height": 335,
    "maximized": true,
    "fullScreen": true
  }
}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	sanitizeWindowStateFile(path)

	gotRaw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read sanitized file: %v", err)
	}
	var states map[string]mygo.WindowState
	if err := json.Unmarshal(gotRaw, &states); err != nil {
		t.Fatalf("unmarshal sanitized file: %v", err)
	}
	if !states["main"].FullScreen || states["main"].Width != 1492 {
		t.Fatalf("main window state should stay intact: %+v", states["main"])
	}
	pip := states["pip"]
	if pip.FullScreen || pip.Maximized {
		t.Fatalf("pip window state kept fullScreen/maximized: %+v", pip)
	}
	if pip.X != 662 || pip.Y != 391 || pip.Width != 595 || pip.Height != 335 {
		t.Fatalf("pip bounds changed unexpectedly: %+v", pip)
	}
}

func TestNativeSurfaceEndKeepsPlayerAndHideClearsIt(t *testing.T) {
	t.Parallel()
	var s nativeSurface
	sp := &streamPlayer{}
	s.begin(nil)
	s.player = sp
	s.end()
	if s.player != sp {
		t.Fatal("nativeSurface.end cleared active player before paint")
	}
	s.hide()
	if s.player != nil {
		t.Fatal("nativeSurface.hide left active player set")
	}
}

type fakeVideoPlayer struct {
	mu      sync.Mutex
	url     string
	opts    media.StreamOptions
	playing bool
	closed  bool
	err     error
	pos     time.Duration
	dur     time.Duration
	seeking bool
	volume  float64
	muted   bool
	speed   float64
	seeks   []time.Duration
}

func (f *fakeVideoPlayer) Play() {
	f.mu.Lock()
	f.playing = true
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) Pause() {
	f.mu.Lock()
	f.playing = false
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) Playing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.playing && !f.closed && f.err == nil
}

func (f *fakeVideoPlayer) Close() {
	f.mu.Lock()
	f.closed = true
	f.playing = false
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeVideoPlayer) Size() (int, int) { return 720, 1280 }

func (f *fakeVideoPlayer) Position() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pos
}

func (f *fakeVideoPlayer) Duration() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dur
}

func (f *fakeVideoPlayer) Seeking() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seeking
}

func (f *fakeVideoPlayer) Seek(t time.Duration) {
	f.mu.Lock()
	f.pos = t
	f.seeks = append(f.seeks, t)
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) SetVolume(v float64) {
	f.mu.Lock()
	f.volume = v
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) SetMuted(m bool) {
	f.mu.Lock()
	f.muted = m
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) SetSpeed(s float64) {
	f.mu.Lock()
	f.speed = s
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) setPos(d time.Duration) {
	f.mu.Lock()
	f.pos = d
	f.mu.Unlock()
}

func (f *fakeVideoPlayer) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func postFrames(a *app, tt *ui.Tester, n int) {
	for range n {
	drain:
		for {
			select {
			case fn := <-a.posted:
				fn()
			default:
				break drain
			}
		}
		tt.Frame()
	}
}

func (f *fakeVideoPlayer) seekLog() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.seeks...)
}

// clickScrolled scrolls the page, as a user would, until label
// is on screen, then clicks it.
func clickScrolled(t *testing.T, a *app, tt *ui.Tester, label string) {
	t.Helper()
	for range 40 {
		err := tt.Click(label)
		if err == nil {
			return
		}
		if msg := err.Error(); !strings.Contains(msg, "outside the window") && !strings.Contains(msg, "no visible area") {
			t.Fatal(err)
		}
		tt.Scroll(550, 200, 0, 80)
		tt.Advance(100 * time.Millisecond)
		postFrames(a, tt, 1)
	}
	t.Fatalf("could not scroll %q into view", label)

}

func waitUntil(t *testing.T, a *app, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case fn := <-a.posted:
			fn()
			tt.Frame()
		case <-time.After(5 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timed out waiting for %s; texts=%q", desc, tt.Texts())
		}
	}
}

// testApp keeps UI fixtures offline even when navigation initializes the other channel.
func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
	}
	tt.Frame()
}

// shot writes the window to $BIJOU_UI_SHOT, if set.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("BIJOU_UI_SHOT")
	if dir == "" {
		return
	}
	img := tt.Image()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func testApp(a *app) *app {
	if a.posted == nil {
		a.posted = make(chan func(), 256)
	}
	if a.newBiliService == nil {
		a.newBiliService = func(bili.Config) bili.Service { return &stubBiliService{} }
	}
	if a.newYTService == nil {
		a.newYTService = func(yt.Config) yt.Service { return &stubYTService{} }
	}
	return a
}

type bulletFixture struct {
	dm      dmField
	danmaku []bullet
}
