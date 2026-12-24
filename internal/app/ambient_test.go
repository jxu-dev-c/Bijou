package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
	"time"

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

// A landscape player crops the black bars out of a 4:3 thumbnail. The
// field along the top of the picture must start at the same visible row.
func TestAmbientUsesVisibleThumbnailEdges(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := 30; y < 210; y++ {
		for x := 0; x < 320; x++ {
			cover.SetRGBA(x, y, color.RGBA{G: 230, A: 255})
		}
	}
	m := &ambient{source: cover, fresh: true, covered: true}
	m.work(ui.Rect{W: 960, H: 620}, ui.Rect{X: 80, Y: 62, W: 800, H: 450}, 0)
	g := m.grid
	if edge := m.field.RGBAAt((g.cols[2].first+g.cols[2].last)/2, g.rows[2].first); edge.G < 200 {
		t.Fatalf("black bar leaked into the field: %v", edge)
	}
}

func TestAmbientSkipsVideoBorder(t *testing.T) {
	for _, tc := range []struct{ videoEdge, border int }{{320, 5}, {1280, 2}, {1920, 1}} {
		img := image.NewRGBA(image.Rect(0, 0, 320, 180))
		// A one-pixel green line marks the first row and column after
		// the black border. Sampling too far inside would show red.
		inside := img.Rect.Inset(tc.border)
		draw.Draw(img, img.Rect, image.Black, image.Point{}, draw.Src)
		draw.Draw(img, inside, image.NewUniform(color.RGBA{G: 230, A: 255}), image.Point{}, draw.Src)
		draw.Draw(img, inside.Inset(1), image.NewUniform(color.RGBA{R: 230, A: 255}), image.Point{}, draw.Src)
		m := ambient{source: img, videoEdge: tc.videoEdge, fresh: true}
		m.work(ui.Rect{W: 960, H: 620}, ui.Rect{X: 80, Y: 62, W: 800, H: 450}, 0)
		x, y := m.grid.cols[2], m.grid.rows[2]
		midX, midY := (x.first+x.last)/2, (y.first+y.last)/2
		for _, pt := range []image.Point{{x.first, midY}, {x.last, midY}, {midX, y.first}, {midX, y.last}} {
			if got := m.field.RGBAAt(pt.X, pt.Y); got.G != 230 {
				t.Fatalf("%dpx video: reflection at %v is %v, want green", tc.videoEdge, pt, got)
			}
		}
	}
}

func TestAmbientThinBorder(t *testing.T) {
	for _, width := range []int{0, 1, 2, 3, 12} {
		img := image.NewRGBA(image.Rect(0, 0, 320, 180))
		draw.Draw(img, img.Rect, image.Black, image.Point{}, draw.Src)
		m := ambient{source: img}
		m.follow(0, 0) // a black opening frame gives no information
		draw.Draw(img, img.Rect.Inset(width), image.White, image.Point{}, draw.Src)
		m.follow(0, 0)
		want := width
		if width > 3 {
			want = 0 // leave wide letterboxing alone
		}
		if m.border != want {
			t.Fatalf("%dpx border: got %d, want %d", width, m.border, want)
		}
		draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
		m.follow(0, 0)
		if m.border != want {
			t.Fatal("a scene change resized the video")
		}
	}
}

// The reflection follows the picture's colors whichever way it is turned.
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
	var masks ambientMaskSet
	b.ReportAllocs()
	for b.Loop() {
		masks.render(ui.Rect{W: 1400, H: 850}, ui.Rect{X: 100, Y: 100, W: 800, H: 450}, 1, [4]float32{2: 1, 3: 1})
	}
}

// The parts of the page neither overlap nor leave the window, whatever its
// size and the video's shape.
func TestPlaceWatch(t *testing.T) {
	for _, size := range [][2]float32{{960, 620}, {1100, 760}, {1224, 756}, {1680, 1000}, {2560, 1400}} {
		for _, shape := range []float32{9. / 16, 1, 16. / 9, 2.4} {
			for _, open := range []float32{0, 0.5, 1} {
				w, h := size[0], size[1]
				p := placeWatch(w, h, shape, watchInfoH, watchPanelW(w), open, open, 0)
				r := p.stage
				if r.X < p.left || r.X+r.W > p.left+p.w || r.Y < watchTop || r.Y+r.H > p.info || r.Y+r.H > h {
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
				if open == 0 && abs32(r.X-(w-r.W)/2) > 1 {
					t.Errorf("%v: picture not centered: %+v", size, p)
				}
			}
		}
	}
}

// Compare pooled masks, including a resize, with the per-pixel equations.
func TestAmbientMaskPixels(t *testing.T) {
	var masks ambientMaskSet
	text := [4]float32{.5, .2, 1, .33}
	room := ui.Rect{X: 7, W: 1399, H: 851}
	for _, at := range []ui.Rect{
		{X: 100, Y: 100, W: 800, H: 450},
		{X: -15.25, Y: 32.125, W: 466.8, H: 700},
		{W: 1399, H: 850},
	} {
		k := ambientUnit / max(at.W, at.H)
		radius, blur, shades := masks.render(room, at, 1.25, text)
		most := ambientCurve[len(ambientCurve)-1].blur
		if radius != float64(most/k*1.25) {
			t.Fatal("blur radius changed")
		}
		for i, mask := range []*image.Alpha{blur, shades[0], shades[1]} {
			w, h := mask.Rect.Dx(), mask.Rect.Dy()
			for y := range h {
				dy := outside((float32(y)+.5)*room.H/float32(h)-(at.Y-room.Y), at.H)
				wideY, closeY := ambientShades(dy, text[1], text[3], ambientUnder)
				for x := range w {
					dx := outside((float32(x)+.5)*room.W/float32(w)-(at.X-room.X), at.W)
					wideX, closeX := ambientShades(dx, text[0], text[2], ambientBeside)
					var want float32
					switch i {
					case 0:
						want = ambientBlur(float32(math.Hypot(float64(dx*k), float64(dy*k)))) / most
					case 1:
						want = 1 - (1-wideX)*(1-wideY)
					case 2:
						want = 1 - (1-closeX)*(1-closeY)
					}
					if got := mask.AlphaAt(x, y).A; got != byte(want*255+.5) {
						t.Fatalf("mask %d at (%d,%d): got %d, want %d", i, x, y, got, byte(want*255+.5))
					}
				}
			}
		}
		room.W -= 77
	}
}

// Every level uses exactly the original four taps on each axis, with edge
// extension. Exercise odd dimensions, narrow inputs and a non-packed source.
func TestAmbientPyramidPixels(t *testing.T) {
	var levels []ambientLevel
	for _, size := range []image.Point{{319, 181}, {4, 7}, {21, 13}, {3, 3}, {1, 6}} {
		src := testPicture(size.X+3, size.Y+2).SubImage(image.Rectangle{Min: image.Pt(1, 1), Max: size.Add(image.Pt(1, 1))}).(*image.RGBA)
		levels = ambientPyramid(levels, src)
		w, h := size.X, size.Y
		prev := make([]float32, w*h*3)
		for y := range h {
			for x := range w {
				offset := y*src.Stride + 4*x
				for c := range 3 {
					prev[(y*w+x)*3+c] = float32(src.Pix[offset+c])
				}
			}
		}
		for i, l := range levels[1:] {
			for y := range l.h {
				for x := range l.w {
					for c := range 3 {
						var rows [4]float32
						for j := range rows {
							s := prev[min(max(0, 2*y+j-1), h-1)*w*3:]
							at := func(col int) float32 { return s[min(max(0, col), w-1)*3+c] }
							rows[j] = (at(2*x-1) + 3*at(2*x) + 3*at(2*x+1) + at(2*x+2)) / 8
						}
						want := (rows[0] + 3*rows[1] + 3*rows[2] + rows[3]) / 8
						if got := l.pix[(y*l.w+x)*3+c]; got != want {
							t.Fatalf("%v level %d at (%d,%d): %v != %v", size, i+1, x, y, got, want)
						}
					}
				}
			}
			prev, w, h = l.pix, l.w, l.h
		}
	}
}

func TestAmbientGlassTexture(t *testing.T) {
	for _, tc := range []struct {
		name    string
		source  image.Point
		picture ui.Rect
		scale   float32
	}{
		{"wide", image.Pt(320, 180), ui.Rect{X: 28, Y: 62, W: 892, H: 502}, 1},
		{"portrait", image.Pt(180, 320), ui.Rect{X: 330, Y: 62, W: 342, H: 608}, 2},
		{"square", image.Pt(319, 319), ui.Rect{X: 192.5, Y: 62.5, W: 581, H: 581}, 1.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &ambient{on: true, source: testPicture(tc.source.X, tc.source.Y), fresh: true}
			m.system.since = time.Now()
			top := 820 - watchRailGap - watchRailW
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Children(func() {
					at := tc.picture
					m.stage = ui.Box(c).Absolute().Left(at.X).Top(at.Y).Size(at.W, at.H)
					button := ui.Box(c).Absolute().Left(640-watchRailW/2).Top(top).Size(watchRailW, watchRailW)
					ui.Box(c).Fill().Draw(func(p *ui.Painter, window ui.Rect) {
						m.paintUnder(p, window, 0, []ui.Element{button})
					})
				})
			}, 1280, 820)
			tt.SetScale(tc.scale)
			tt.Frame()
			tt.Frame()
			w, h := m.bmp.Size()
			if 4*w*h > m.field.Rect.Dx()*m.field.Rect.Dy() {
				t.Fatalf("glass uses %dx%d of %v", w, h, m.field.Bounds())
			}
			t.Logf("glass %dx%d of %v", w, h, m.field.Bounds())
			if tt.Image().RGBAAt(int(640*tc.scale), int((top+watchRailW/2)*tc.scale)).A == 0 {
				t.Fatal("missing background behind glass")
			}
			cropped := bytes.Clone(tt.Image().Pix)
			m.upload(m.field.Bounds())
			tt.Frame()
			if !bytes.Equal(cropped, tt.Image().Pix) {
				t.Fatal("cropping changed the glass background")
			}
			m.fresh = true
			tt.Frame()
			if m.crop == m.field.Bounds() {
				t.Fatal("still uploading the entire field")
			}
			top = tc.picture.Y + tc.picture.H + 10
			tt.Frame()
			if m.crop != m.field.Bounds() {
				t.Fatal("missing adjacent span after moving the button")
			}
		})
	}
}

func BenchmarkAmbientPyramidStorage(b *testing.B) {
	src := testPicture(320, 180)
	b.ReportAllocs()
	for b.Loop() {
		ambientPyramid(nil, src)
	}
}
