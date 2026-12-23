package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

func TestNativeVideoLayerReleasedBeforePaint(t *testing.T) {
	surface := nativeSurface{window: &mygo.Window{}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			stream := &streamPlayer{native: true, layer: &media.Layer{}, err: errors.New("playback failed")}
			surface.video(c, stream, false, ui.Element{}, 0).Size(100, 100)
			stream.layer = nil
		})
	}, 200, 160)
	tt.Frame()
}

func TestNativeBackgroundMasksWebPageAndScrollCorners(t *testing.T) {
	surface := nativeSurface{player: &streamPlayer{layer: &media.Layer{}}, radius: 12}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Right(0).Background(ui.Hex("#ff0000")).ZIndex(-2) // page under the app
			surface.background(c, pal.bg)
			ui.Box(c).Size(12, 12).Background(ui.Hex("#00ff00")) // ordinary foreground UI, above the mask
			surface.viewport = ui.Box(c).Absolute().Left(70).Top(20).Size(100, 100)
			surface.element = ui.Box(c).Absolute().Left(50).Top(40).Size(100, 100)
		})
	}, 200, 160)
	tt.Frame()
	image := tt.Image()
	if foreground := image.RGBAAt(5, 5); foreground.G < 250 || foreground.R > 5 {
		t.Fatalf("background mask covered foreground UI: %v", foreground)
	}
	hidden := image.RGBAAt(180, 70)
	for _, point := range [][2]int{{60, 70}, {80, 130}, {149, 41}} {
		if got := image.RGBAAt(point[0], point[1]); got != hidden {
			t.Fatalf("page escaped video viewport/corner at %v: %v", point, got)
		}
	}
	if hole := image.RGBAAt(80, 70); hole.R < 250 || hole.G > 5 {
		t.Fatalf("video viewport was painted over: %v", hole)
	}
	surface.player = nil
	tt.Frame()
	if got := tt.Image().RGBAAt(80, 70); got != hidden {
		t.Fatalf("hidden video left the page exposed: %v", got)
	}
}

// A late cover must never obscure an already visible video. A seek on that
// stream should leave it visible too, even if the buffer needs refilling.
func TestWatchPosterFollowsTheFirstPicture(t *testing.T) {
	raw, err := fakeCover("wide:#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	bmp, err := ui.DecodeBitmap(raw)
	if err != nil {
		t.Fatal(err)
	}
	card := &picture{bmp: bmp, encoded: raw}
	var available *picture
	var s nativeSurface
	stream := &streamPlayer{bitmap: bmp}
	pl := &players{vp: stream}
	tt := ui.NewTester(func(c *ui.Context) {
		s.begin(nil)
		defer s.end()
		ui.Box(c).Fill().Children(func() {
			s.background(c, ui.RGB(0, 0, 0))
			stage := ui.Box(c).Absolute().Left(20).Top(20).Size(160, 90).Background(ui.RGB(0, 0, 255))
			s.ambient.show("clip", stage, pl.vp, false, [4]float32{})
			stage.Children(func() { s.poster(c, pl, func() *picture { return available }) })
		})
	}, 200, 130)
	check := func(red bool) {
		t.Helper()
		tt.Frame()
		got := tt.Image().RGBAAt(100, 65)
		if red && got.R < 140 || !red && got.B != 255 {
			t.Fatalf("red poster=%v, got %v", red, got)
		}
	}
	check(false)
	available = card
	tt.Advance(50 * time.Millisecond)
	check(false)
	// Reopening the same ID starts from this card, including the blur.
	pl = &players{}
	check(true)
	if got := tt.Image().RGBAAt(10, 65); got.R < 80 {
		t.Fatalf("missing blur after reopening: %v", got)
	}
	stream = &streamPlayer{bitmap: bmp, playOnPicture: true}
	pl.vp = stream
	tt.Advance(time.Second)
	check(true)
	stream.playOnPicture = false
	check(true)
	tt.Advance(ambientFade)
	check(false)
	stream.playOnPicture = true
	check(false)

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	pl = &players{}
	check(true)
	pl.vp = &fakeVideoPlayer{}
	check(false)
}
