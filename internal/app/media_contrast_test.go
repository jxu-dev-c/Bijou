package app

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func mediaLuminance(c color.RGBA) float64 {
	linear := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func checkMediaContrast(t *testing.T, tt *ui.Tester, label string, minimum float64) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	img := tt.Image()
	// Sample inside the label, excluding the button's border and shadow.
	lo, hi := 1.0, 0.0
	for y := int(r.Y + r.H*0.25); y < int(r.Y+r.H*0.75); y++ {
		for x := int(r.X + 6); x < int(r.X+r.W-6); x++ {
			l := mediaLuminance(img.RGBAAt(x, y))
			lo, hi = min(lo, l), max(hi, l)
		}
	}
	if ratio := (hi + 0.05) / (lo + 0.05); ratio < minimum {
		t.Errorf("%q contrast %.2f:1, want at least %.1f:1", label, ratio, minimum)
	}
}

// Sample the played and unplayed segments directly.
func checkProgressContrast(t *testing.T, tt *ui.Tester) {
	t.Helper()
	r, ok := tt.Find("进度")
	if !ok {
		t.Fatal("missing progress bar")
	}
	img := tt.Image()
	y := int(r.Y + r.H/2)
	played := mediaLuminance(img.RGBAAt(int(r.X+r.W/4), y))
	track := mediaLuminance(img.RGBAAt(int(r.X+3*r.W/4), y))
	if ratio := (played + 0.05) / (track + 0.05); ratio < 3 {
		t.Errorf("progress contrast %.2f:1, want at least 3:1", ratio)
	}
}

func TestWatchControlsContrast(t *testing.T) {
	testViewMu.Lock()
	defer testViewMu.Unlock()
	old := pal
	defer func() { pal = old }()
	pal = immersedPalette(modeBili)
	for _, flat := range []bool{false, true} {
		pal.flat = flat
		for _, bg := range []ui.Color{white, ui.Hex("#13151a")} {
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Center().Background(bg).Children(func() {
					watchGlass(c).Children(func() {
						watchIcon(c.Key("play"), iconPlay, "播放", false)
						watchIcon(c.Key("settings"), iconSettings, "播放设置", false)
						watchIcon(c.Key("full"), iconExpand, "全屏", false)
					})
				})
			}, 180, 80)
			for _, prefs := range []ui.Preferences{{}, {ReduceTransparency: true}, {HighContrast: true}} {
				tt.SetPreferences(prefs)
				tt.Frame()
				for _, name := range []string{"播放", "播放设置", "全屏"} {
					checkMediaContrast(t, tt, name, 3)
				}
			}
		}
	}
}

func TestWatchTimelineContrast(t *testing.T) {
	v := &bufferedTestVideo{loaded: 45 * time.Second}
	v.pos = 15 * time.Second
	bp := &biliPlayer{pl: players{vp: v}, paused: true}
	a := &app{}
	for _, bg := range []ui.Color{white, ui.Hex("#11131b")} {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(bg).Children(func() {
				a.biliTimeline(bp, time.Minute).draw(c)
			})
		}, 640, 100)
		tt.Frame()
		r, ok := tt.Find("进度")
		if !ok {
			t.Fatal("missing progress bar")
		}
		y := int(r.Y + r.H/2)
		for _, hovered := range []bool{false, true} {
			if hovered {
				tt.Move(r.X+r.W*0.65, float32(y))
				tt.Frame()
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			}
			img := tt.Image()
			picture := mediaLuminance(img.RGBAAt(320, 80))
			// Test the buffered section under the pointer preview as well as the tail.
			for _, f := range []float32{0.5, 0.875} {
				x := int(r.X + r.W*f)
				center := img.RGBAAt(x, y)
				l := mediaLuminance(center)
				if ratio := (max(l, picture) + 0.05) / (min(l, picture) + 0.05); ratio < 3 {
					t.Errorf("at %.1f%% on %v: contrast %.2f:1", f*100, bg, ratio)
				}
				if img.RGBAAt(x, y-2) != center || img.RGBAAt(x, y-1) != center || img.RGBAAt(x, y+1) != center ||
					img.RGBAAt(x, y-3) == center || img.RGBAAt(x, y+2) == center {
					t.Errorf("expected a centered 4-pixel track at 1x on %v (hovered=%t)", bg, hovered)
				}
			}
		}
	}
}

func TestBijouHeroWhiteCover(t *testing.T) {
	a := newHubApp(t)

	a.openBijouHome()
	tt := newTesterSized(a, 960, 620)
	now := time.Now()
	for i, src := range hub.Sources() {
		a.hubEnsure(src)
		a.hubImages(src).m["white"] = solidCover(color.RGBA{255, 255, 255, 255})
		t.Run(string(src), func(t *testing.T) {
			item := hub.Item{Source: src, ID: "snow", Cover: "white", Author: "雪原摄影",
				Title: strings.Repeat("白雪覆盖的山谷和冰川", 4), Episode: 12,
				Progress: 18 * time.Minute, Duration: 42 * time.Minute, WatchedAt: now.Add(time.Duration(i) * time.Second)}
			a.hub.Record(item)
			for _, theme := range []string{"dark", "light"} {
				a.theme = theme
				for _, reduce := range []bool{false, true} {
					tt.SetPreferences(ui.Preferences{ReduceTransparency: reduce})
					tt.Frame()
					tt.Frame()
					for _, label := range []string{sourceLabel(hubSourceMode(src)), item.Author, item.Title, formatHubRemaining(item), "继续播放 第12集", "从头播放"} {
						checkMediaContrast(t, tt, label, 4.5)
					}
					checkProgressContrast(t, tt)
				}
			}
		})
	}
}

func solidCover(c color.RGBA) *picture {
	img := image.NewRGBA(image.Rect(0, 0, 90, 160))
	for i := range img.Pix {
		img.Pix[i] = []uint8{c.R, c.G, c.B, 255}[i%4]
	}
	return &picture{bmp: ui.NewBitmap(img)}
}
