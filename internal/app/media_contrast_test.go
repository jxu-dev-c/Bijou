package app

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"testing"
	"time"

	"douyin/internal/hub"
	"github.com/egoist/mygo/ui"
)

// Measure composited pixels, since an opaque white cover can hide a gradient
// even when the declared colors have plenty of contrast.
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

// Both fixtures have progressed past the first quarter but not the third.
// Sample the two segments directly so the outline cannot mask a lost fill.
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

func TestBijouHeroWhiteCover(t *testing.T) {
	a := newHubApp(t)
	a.pages[0].grid = true
	a.img = newImages(nil, nil)
	a.img.m["white"] = solidCover(color.RGBA{255, 255, 255, 255})
	a.openBijouHome()
	tt := newTesterSized(a, 960, 620)
	now := time.Now()
	for i, src := range hub.Sources() {
		t.Run(string(src), func(t *testing.T) {
			item := hub.Item{Source: src, ID: "snow", Cover: "white", Author: "雪原摄影",
				Title: strings.Repeat("白雪覆盖的山谷和冰川", 4), Episode: 12,
				Progress: 18 * time.Minute, Duration: 42 * time.Minute, WatchedAt: now.Add(time.Duration(i) * time.Second)}
			a.hub.Record(item)
			for _, theme := range []string{"dark", "light"} {
				a.orbit.theme = theme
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

func TestPlayerWhiteFrame(t *testing.T) {
	frame := image.NewRGBA(image.Rect(0, 0, 96, 65))
	draw.Draw(frame, frame.Bounds(), image.White, image.Point{}, draw.Src)
	vp, err := ui.NewVideoPlayer(quadrantVideo{frame})
	if err != nil {
		t.Fatal(err)
	}
	defer vp.Close()
	p := stub("视频标题", 1)
	s := p.list[0]
	s.vp, s.loading, s.v.Duration, s.resume = vp, false, time.Minute, 30*time.Second
	a := withRoots(&app{pages: []*page{p}, theater: true, paused: true})
	tt := newTesterSized(a, 960, 650)
	tt.Frame()
	tt.Frame()
	if got := tt.Image().RGBAAt(380, 325); got.R < 250 {
		t.Fatalf("expected an unobscured white video frame, got %v", got)
	}
	for _, label := range []string{p.title, "@作者", "00:30 / 01:00"} {
		checkMediaContrast(t, tt, label, 4.5)
	}
	for _, label := range []string{"首页", "退出剧场模式", "点赞"} {
		checkMediaContrast(t, tt, label, 3)
	}
	checkProgressContrast(t, tt)
}
