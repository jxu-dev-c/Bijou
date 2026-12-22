package app

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// testPicture is w×h of a gradient with hard edges in it.
func testPicture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{uint8(255 * x / w), uint8(255 * y / h), 120, 255}
			if (x/16+y/16)%2 == 0 {
				c.B = 220
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// ambientOf is the field around img as wide as 800 points, text beside and
// under it.
func ambientOf(img *image.RGBA, turns int) *ambient {
	w, h := float32(img.Rect.Dx()), float32(img.Rect.Dy())
	if turns%2 == 1 {
		w, h = h, w
	}
	k := ambientUnit / max(w, h)
	m := &ambient{source: img, fresh: true, text: [4]float32{2: 1, 3: 1}}
	at := ui.Rect{X: 100, Y: 100, W: w * k, H: h * k}
	m.work(ui.Rect{W: at.W + 600, H: at.H + 400}, at, turns)
	return m
}

// Where the field meets the picture it has the picture's own colors, whichever
// way that is turned.
func TestAmbientMeetsThePicture(t *testing.T) {
	img := testPicture(320, 180)
	for turns := range 4 {
		m := ambientOf(img, turns)
		g, dst := &m.grid, m.field
		y := (g.rows[2].first + g.rows[2].last) / 2
		for _, x := range []int{g.cols[2].first, g.cols[2].last} {
			u, v := g.xs[x]/g.w, g.ys[y]/g.h
			switch turns {
			case 1:
				u, v = v, 1-u
			case 2:
				u, v = 1-u, 1-v
			case 3:
				u, v = 1-v, u
			}
			want := img.RGBAAt(min(319, int(u*320)), min(179, int(v*180)))
			got := dst.RGBAAt(x, y)
			if d := math.Abs(float64(want.R)-float64(got.R)) + math.Abs(float64(want.G)-float64(got.G)); d > 12 {
				t.Errorf("%d turns: %v beside the picture's %v", turns, got, want)
			}
		}
	}
}

// White text reads at 4.5:1 where the page has it, even around a white
// picture, and the light nowhere falls in a step that would show as a line.
func TestAmbientKeepsTextReadable(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	m := ambientOf(img, 0)
	g := &m.grid
	for y, at := range g.ys {
		for x, across := range g.xs {
			if across < g.w+70 && at < g.h+48 {
				continue
			}
			if c := 1.05 / (mediaLuminance(m.field.RGBAAt(x, y)) + 0.05); c < 4.5 {
				t.Fatalf("%.1f:1 at %.0f, %.0f", c, across, at)
			}
		}
	}
	y := (g.rows[2].first + g.rows[2].last) / 2
	for x := g.cols[2].last + 1; x < len(g.xs); x++ {
		step := float32(m.field.RGBAAt(x-1, y).R) - float32(m.field.RGBAAt(x, y).R)
		if a := step / (g.xs[x] - g.xs[x-1]); a > 3.2 {
			t.Fatalf("%.1f darker a point at %.0f from the picture", a, g.xs[x]-g.w)
		}
	}
}

func BenchmarkAmbient(b *testing.B) {
	m := ambientOf(testPicture(320, 180), 0)
	at := ui.Rect{X: 100, Y: 100, W: 800, H: 450}
	b.ReportAllocs()
	for b.Loop() {
		m.fresh = true
		m.work(ui.Rect{W: 1400, H: 850}, at, 0)
	}
}

func BenchmarkAmbientMasks(b *testing.B) {
	for b.Loop() {
		ambientMasks(ui.Rect{W: 1400, H: 850}, ui.Rect{X: 100, Y: 100, W: 800, H: 450}, 1, [4]float32{2: 1, 3: 1})
	}
}

// The parts of the page neither overlap nor leave the window, whatever its
// size and the video's shape.
func TestPlaceWatch(t *testing.T) {
	for _, size := range [][2]float32{{960, 620}, {1224, 756}, {1680, 1000}, {2560, 1400}} {
		for _, shape := range []float32{9. / 16, 1, 16. / 9, 2.4} {
			for _, open := range []float32{0, 0.5, 1} {
				w, h := size[0], size[1]
				p := placeWatch(w, h, shape, watchInfoH, open, open, 0)
				r := p.stage
				if r.X < p.left-1 || r.X+r.W > p.left+p.w+1 || r.Y < watchTop || r.Y+r.H > p.info || r.Y+r.H > h {
					t.Errorf("%v, %.2f, open %v: %+v", size, shape, open, p)
				}
				if want := min(p.w, r.H*16/9); r.W < want-2 {
					t.Errorf("%v, %.2f: the controls have %v of %v", size, shape, r.W, want)
				}
				if math.Abs(float64((r.W-2*p.inset)/r.H-shape)) > 0.02 {
					t.Errorf("%v: the picture %.2f is %v", size, shape, r)
				}
				if open == 1 && (p.info < r.Y+r.H+watchInfoGap || p.left+p.w > w-watchPanelW(w) || p.info+100 > h) {
					t.Errorf("%v, %.2f: with the panel %+v", size, shape, p)
				}
				if open == 0 && p.left+p.w > w-watchRailW-watchRailGap {
					t.Errorf("%v: under the rail: %+v", size, p)
				}
			}
		}
	}
}
