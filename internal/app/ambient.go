package app

import (
	"image"
	"log"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	scaledraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

// ambient fills the window around a player's picture with that picture: what is
// at its edges goes on outward, mirrored and drawn out, ever more blurred and
// darker, so that the video has no frame and what is over it can be read. The
// picture itself is left alone.
//
// Around a picture the system draws, the system draws this as well
// (media.Surround), from the video's own frames. Until it can, and elsewhere,
// the field is worked out on the CPU from a small picture (media.Glimpse), on
// a grid that is fine beside the picture and coarse further out, and the
// window's renderer stretches it.
type ambient struct {
	on      bool // this frame's page wants it
	stage   ui.Element
	player  *streamPlayer
	playing bool
	text    [4]float32 // how far there is text left of, over, right of and under the stage, from 0 to 1

	key       string // of the video: another one's starts from its own
	videoEdge int    // longer side in original video pixels, before downsampling
	border    int    // width in thumbnail pixels
	checked   bool   // checked a video frame for a thin black border
	source    *image.RGBA
	fresh     bool // source is newer than field
	seen      bool // the shade follows source already
	covered   bool // source is of the cover, for want of the video's
	tried     time.Time

	grid   ambientGrid
	field  *image.RGBA // what bmp shows, which is not to change
	spare  *image.RGBA // the next one's memory
	bmp    *ui.Bitmap
	turns  int
	drawn  bool            // bmp has field
	crop   image.Rectangle // region of field in bmp
	strips [2]*image.RGBA  // packed crops, alternating like field and spare
	lit    [4]float32      // text, in the last field
	k      float32         // units a point, in the last field
	luma   float32         // of the brightest part beside text
	shade  [2]float32
	reveal time.Time // when the stage began fading its poster out
	pyr    []ambientLevel
	light  ambientLight

	system   systemAmbient
	unshaded bool // the system does not have shade yet
}

// systemAmbient is what the system draws of the field.
type systemAmbient struct {
	layer  *media.Layer
	place  media.Surround // without its images
	text   [4]float32
	since  time.Time // when it first showed the video
	broken bool      // the system cannot
}

const (
	// ambientFPS is how often the field follows a playing video: it is a blur,
	// whose motion reads as smooth well below the video's own rate.
	ambientFPS  = 15
	ambientFade = 450 * time.Millisecond

	// ambientUnit is the picture's longer side in the units below.
	ambientUnit = 800
	// ambientStretch is how much further out than in the picture its mirror
	// image reaches.
	ambientStretch = 2
	// ambientNear is how far the fine part of the grid goes, in units.
	ambientNear = 48

	// The field is darkened over these many points out from the picture: all
	// of it softly, and once more where the video is too bright for text.
	ambientWide       = 170
	ambientBeside     = 100
	ambientUnder      = 64
	ambientDark       = 0.55
	ambientLeastShade = 0.5 // of the wide one, on the sides without text

	// ambientShadeOver is how long the second one takes to follow the video.
	ambientShadeOver = 700 * time.Millisecond
)

// ambientCurve is how much the field is blurred (a Gaussian's deviation) by
// the distance from the picture, in units. It begins slowly: what is right
// beside the picture is as sharp as that.
var ambientCurve = [...]struct{ at, blur float32 }{{0, 0}, {5, 1}, {14, 4}, {34, 12}, {100, 34}, {300, 64}}

func ambientBlur(d float32) float32 {
	last := len(ambientCurve) - 1
	for i := 1; i <= last; i++ {
		a, b := ambientCurve[i-1], ambientCurve[i]
		if d < b.at {
			return a.blur + (b.blur-a.blur)*max(0, d-a.at)/(b.at-a.at)
		}
	}
	return ambientCurve[last].blur
}

// ambientShades is how much of each of the two shades is one part of the way
// through the light at dx, dy points outside the picture, negative left of and
// over it: the light is the product of both axes' parts.
func ambientShades(d float32, before, after float32, near float32) (wide, close float32) {
	text := after
	if d < 0 {
		d, text = -d, before
	}
	return smoothstep(min(1, d/ambientWide)) * (ambientLeastShade + (1-ambientLeastShade)*text), smoothstep(min(1, d/near)) * text
}

// ambientShade is how strong the two are around a picture whose brightest part
// has luma: white text 70 points beside it, or 48 under it, reads at 4.5:1.
func ambientShade(luma float32) [2]float32 {
	const most, wide, near = 112, 1 - ambientDark*0.37, 0.784
	return [2]float32{ambientDark, min(0.9, max(0, (1-most/max(1, luma*wide))/near))}
}

// ambientLuma is the brightest luma of the parts of img that the field is of
// beside text: a part is a tenth of its longer side.
func ambientLuma(img *image.RGBA, turned bool) float32 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n := max(1, max(w, h)/10)
	brightest := 0
	for y0 := 0; y0 < h; y0 += n {
		for x0 := 0; x0 < w; x0 += n {
			if !turned && x0+n < w*3/4 && y0+n < h*3/4 {
				continue // it is mirrored beyond the window, or without text
			}
			sum, count := 0, 0
			for y := y0; y < min(h, y0+n); y += 2 {
				row := img.Pix[y*img.Stride:]
				for x := x0; x < min(w, x0+n); x += 2 {
					p := row[x*4 : x*4+3 : x*4+3]
					sum += 54*int(p[0]) + 183*int(p[1]) + 19*int(p[2])
					count++
				}
			}
			brightest = max(brightest, sum/max(1, count))
		}
	}
	return float32(brightest) / 256
}

// ambientSpan is a run of the grid's nodes along one side, evenly spread from
// one place to another, which are units from the picture's corner. Two spans
// that meet share the node there, so the field has no seams.
type ambientSpan struct {
	first, last int
	from, to    float32
	inside      bool
}

type ambientGrid struct {
	w, h                 float32        // the picture's size, in units
	out                  [4]float32     // how far the field goes left, top, right and below, in units
	cols, rows           [5]ambientSpan // far, near, the picture, near, far
	xs, ys               []float32      // where the nodes are
	horizontal, vertical []ambientSample
}

// newAmbientGrid is the grid around a picture w×h that reaches out beyond it.
func newAmbientGrid(w, h float32, out [4]float32) ambientGrid {
	g := ambientGrid{w: w, h: h, out: out}
	side := func(size, before, after float32) (spans [5]ambientSpan, at []float32) {
		edges := [6]float32{-max(before, ambientNear+1), -ambientNear, 0, size, size + ambientNear, size + max(after, ambientNear+1)}
		at = []float32{edges[0]}
		for i, step := range [5]float32{12, 2, 5, 2, 12} {
			from, to := edges[i], edges[i+1]
			n := max(1, int(math.Ceil(float64((to-from)/step))))
			first := len(at) - 1
			for j := 1; j <= n; j++ {
				at = append(at, from+(to-from)*float32(j)/float32(n))
			}
			spans[i] = ambientSpan{first, first + n, from, to, i == 2}
		}
		return spans, at
	}
	g.cols, g.xs = side(w, out[0], out[2])
	g.rows, g.ys = side(h, out[1], out[3])
	g.horizontal = make([]ambientSample, len(g.xs))
	g.vertical = make([]ambientSample, len(g.ys))
	return g
}

// ambientLevel is a picture half the size of the one before it, and blurred by
// about 0.7 of its own pixels.
type ambientLevel struct {
	w, h   int
	source *image.RGBA // the first level reads the original bytes
	pix    []float32   // r, g, b on subsequent levels
	rows   []float32   // four horizontally filtered rows for the next level
}

// horizontal halves one row with the same four taps at each level.
func (l *ambientLevel) horizontal(dst []float32, y int) {
	w := l.w
	if l.source != nil {
		s := l.source.Pix[y*l.source.Stride:][:w*4]
		for x := 0; x < w; x += 2 {
			a, b, c, e := max(0, x-1)*4, x*4, min(w-1, x+1)*4, min(w-1, x+2)*4
			for k := range 3 {
				dst[x/2*3+k] = float32(int(s[a+k])+3*int(s[b+k])+3*int(s[c+k])+int(s[e+k])) / 8
			}
		}
		return
	}
	s := l.pix[y*w*3 : (y+1)*w*3]
	for x := 0; x < w; x += 2 {
		a, b, c, e := max(0, x-1)*3, x*3, min(w-1, x+1)*3, min(w-1, x+2)*3
		for k := range 3 {
			dst[x/2*3+k] = (s[a+k] + 3*s[b+k] + 3*s[c+k] + s[e+k]) / 8
		}
	}
}

// ambientPyramid makes the levels of src into levels' memory.
func ambientPyramid(levels []ambientLevel, src *image.RGBA) []ambientLevel {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if len(levels) == 0 {
		levels = append(levels, ambientLevel{})
	}
	first := &levels[0]
	first.w, first.h, first.source = w, h, src
	n := 1
	for ; w > 2 && h > 2 && n < 8; n++ {
		nw, nh := (w+1)/2, (h+1)/2
		if len(levels) == n {
			levels = append(levels, ambientLevel{})
		}
		from, to := &levels[n-1], &levels[n]
		stride := nw * 3
		if to.w != nw || to.h != nh {
			*to = ambientLevel{w: nw, h: nh, pix: make([]float32, stride*nh)}
		}
		// Each output uses rows 2y-1 through 2y+2. Two survive for
		// the next row, so a four-row ring suffices at any height.
		if len(from.rows) != 4*stride {
			from.rows = make([]float32, 4*stride)
		}
		row := func(y int) []float32 { return from.rows[(y%4)*stride:][:stride] }
		next := 0
		for y := range nh {
			for ; next <= min(h-1, 2*y+2); next++ {
				from.horizontal(row(next), next)
			}
			a, b, c, e := row(max(0, 2*y-1)), row(2*y), row(min(h-1, 2*y+1)), row(min(h-1, 2*y+2))
			d := to.pix[y*stride : (y+1)*stride]
			for x := range d {
				d[x] = (a[x] + 3*b[x] + 3*c[x] + e[x]) / 8
			}
		}
		w, h = nw, nh
	}
	return levels[:n]
}

// at is the level's color at u, v, from 0 to 1 across the picture: between its
// pixels a quadratic spline, which has no corners as a linear one has, but at
// the first level, whose pixels must join the picture's.
func (l *ambientLevel) at(u, v float32) (r, g, b float32) {
	x, y := u*float32(l.w)-0.5, v*float32(l.h)-0.5
	var wx, wy [3]float32
	var x0, y0 int
	if l.source != nil {
		fx, fy := float32(math.Floor(float64(x))), float32(math.Floor(float64(y)))
		x0, y0 = int(fx), int(fy)
		wx, wy = [3]float32{1 - (x - fx), x - fx}, [3]float32{1 - (y - fy), y - fy}
		for j, hy := range wy[:2] {
			line := min(max(y0+j, 0), l.h-1) * l.source.Stride
			for i, hx := range wx[:2] {
				k := line + min(max(x0+i, 0), l.w-1)*4
				p := l.source.Pix[k : k+3 : k+3]
				r, g, b = r+float32(p[0])*hx*hy, g+float32(p[1])*hx*hy, b+float32(p[2])*hx*hy
			}
		}
		return r, g, b
	}
	fx, fy := float32(math.Floor(float64(x+0.5))), float32(math.Floor(float64(y+0.5)))
	x0, y0 = int(fx)-1, int(fy)-1
	tx, ty := x-fx, y-fy
	wx = [3]float32{0.5 * (0.5 - tx) * (0.5 - tx), 0.75 - tx*tx, 0.5 * (0.5 + tx) * (0.5 + tx)}
	wy = [3]float32{0.5 * (0.5 - ty) * (0.5 - ty), 0.75 - ty*ty, 0.5 * (0.5 + ty) * (0.5 + ty)}
	for j, hy := range wy {
		if hy == 0 {
			continue
		}
		line := min(max(y0+j, 0), l.h-1) * l.w
		for i, hx := range wx {
			k := (line + min(max(x0+i, 0), l.w-1)) * 3
			p := l.pix[k : k+3 : k+3]
			r, g, b = r+p[0]*hx*hy, g+p[1]*hx*hy, b+p[2]*hx*hy
		}
	}
	return r, g, b
}

// On straight edges every node of a column or row uses the same two
// levels. Only corners need a separate level calculation for each node.
type ambientSample struct {
	u, d, t float32
	level   int
}

// draw works out the field of a picture turned clockwise by turns quarters
// into dst. Far out, where a cut would light up the whole window at once, it
// comes in over a few of them from last, the one before it, unless nil. light
// is what is left of the light at each of the grid's columns and rows, for
// both shades.
func (g *ambientGrid) draw(dst, last *image.RGBA, levels []ambientLevel, turns int, light ambientLight) {
	long := float32(max(levels[0].w, levels[0].h))
	pixel := long / max(g.w, g.h) // the source's pixels a unit
	inward := func(at, size float32) (u, d float32) {
		switch {
		case at < 0:
			return min(-at/ambientStretch, size) / size, -at
		case at > size:
			return 1 - min((at-size)/ambientStretch, size)/size, at - size
		}
		return at / size, 0
	}
	level := func(d float32) (n int, t float32) {
		// Level n, drawn with the spline, is blurred by √½·2ⁿ pixels.
		t = ambientBlur(d) * pixel / math.Sqrt2
		if t >= 1 {
			lod := math.Log2(float64(t)) + 1
			n = int(lod)
			t = float32(lod) - float32(n)
		}
		if n >= len(levels)-1 {
			n, t = len(levels)-1, 0
		}
		return n, t
	}
	prepare := func(samples []ambientSample, coords []float32, size float32) {
		for i, at := range coords {
			u, d := inward(at, size)
			n, t := level(d)
			samples[i] = ambientSample{u: u, d: d, level: n, t: t}
		}
	}
	prepare(g.horizontal, g.xs, g.w)
	prepare(g.vertical, g.ys, g.h)
	line := func(y int) {
		row := g.vertical[y]
		inside := y > g.rows[2].first && y < g.rows[2].last
		out, was := dst.Pix[y*dst.Stride:], []uint8(nil)
		if last != nil {
			was = last.Pix[y*last.Stride:]
		}
		for x := 0; x < len(g.xs); x++ {
			if inside && x == g.cols[2].first+1 {
				x = g.cols[2].last // the picture is there
			}
			col := g.horizontal[x]
			d, n, t := col.d, col.level, col.t
			if col.d == 0 {
				d, n, t = row.d, row.level, row.t
			} else if row.d > 0 {
				d = float32(math.Hypot(float64(col.d), float64(row.d)))
				n, t = level(d)
			}
			lit := light.at(x, y)
			u, v := col.u, row.u
			su, sv := u, v
			switch turns {
			case 1:
				su, sv = v, 1-u
			case 2:
				su, sv = 1-u, 1-v
			case 3:
				su, sv = 1-v, u
			}
			cr, cg, cb := levels[n].at(su, sv)
			if t > 0 {
				r2, g2, b2 := levels[n+1].at(su, sv)
				cr, cg, cb = cr+(r2-cr)*t, cg+(g2-cg)*t, cb+(b2-cb)*t
			}
			p := out[x*4 : x*4+4 : x*4+4]
			mix := 1 - 0.65*min(1, d/110)
			for k, c := range [3]float32{cr, cg, cb} {
				c = min(255, c*lit)
				if was != nil {
					old := float32(was[x*4+k])
					c = old + (c-old)*mix
				}
				p[k] = uint8(c + 0.5)
			}
			p[3] = 255
		}
	}
	// A few rows at a time on as many threads: a frame waits for this.
	const parts = 4
	var wg sync.WaitGroup
	for i := range parts {
		wg.Go(func() {
			for y := i; y < len(g.ys); y += parts {
				line(y)
			}
		})
	}
	wg.Wait()
}

// ambientLight is what the shades leave of the light by column and row.
type ambientLight struct {
	w, h   float32
	shade  [2]float32
	xs, ys [2][]float32 // the light through each at full strength
}

func (l *ambientLight) at(x, y int) float32 {
	lit := float32(1)
	for i, s := range l.shade {
		lit *= 1 - s*(1-l.xs[i][x]*l.ys[i][y])
	}
	return lit
}

// ambientLighted is the light at points along both axes, which pictured says
// how many points they are outside the picture.
func ambientLighted(xs, ys []float32, x, y func(float32) float32, text [4]float32) (l ambientLight) {
	for i := range l.xs {
		l.xs[i], l.ys[i] = make([]float32, len(xs)), make([]float32, len(ys))
	}
	for i, at := range xs {
		wide, near := ambientShades(x(at), text[0], text[2], ambientBeside)
		l.xs[0][i], l.xs[1][i] = 1-wide, 1-near
	}
	for i, at := range ys {
		wide, near := ambientShades(y(at), text[1], text[3], ambientUnder)
		l.ys[0][i], l.ys[1][i] = 1-wide, 1-near
	}
	return l
}

// outside is how far at is outside of what goes from 0 to size.
func outside(at, size float32) float32 {
	switch {
	case at < 0:
		return at
	case at > size:
		return at - size
	}
	return 0
}

// begin is called as a frame is built, before what says whether it shows.
func (m *ambient) begin() { m.on, m.playing = false, false }

// show places the ambient field around stage. text marks the sides with text.
func (m *ambient) show(key string, stage ui.Element, p videoPlayer, playing bool, text [4]float32) {
	s, _ := p.(*streamPlayer)
	replaced := m.player != nil && m.player != s
	if replaced {
		m.player.endGlimpse()
	}
	if key != m.key || replaced {
		if len(m.pyr) > 0 {
			m.pyr[0].source = nil
		}
		*m = ambient{key: key, pyr: m.pyr, system: systemAmbient{layer: m.system.layer, broken: m.system.broken}}
	}
	m.on, m.stage, m.player, m.playing, m.text = true, stage, s, playing, text
	if s != nil {
		w, h := s.Size()
		m.videoEdge = max(w, h)
	}
}

// Sample three points per side. A thin border is dark along the edge
// and ends abruptly within three pixels of the thumbnail.
func ambientBorder(img *image.RGBA) int {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	limit := min(3, min(w, h)/50) // at most 2% of the short side
	brightness := func(x, y int) byte {
		c := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
		return max(c.R, c.G, c.B)
	}
	var done [4]bool
	border := 0
	for d := 0; d <= limit; d++ {
		var peak [4]byte
		for i := 1; i <= 3; i++ {
			x, y := w*i/4, h*i/4
			peak[0] = max(peak[0], brightness(d, y))
			peak[1] = max(peak[1], brightness(w-1-d, y))
			peak[2] = max(peak[2], brightness(x, d))
			peak[3] = max(peak[3], brightness(x, h-1-d))
		}
		for side, level := range peak {
			if !done[side] && level > 24 {
				done[side] = true
				if level > 48 {
					border = d
				}
			}
		}
	}
	return border
}

// Scale the measured border or, for the reflection alone, five source pixels.
func (m *ambient) inset(long float64) float64 {
	if m.border > 0 {
		return long * float64(m.border) / float64(max(m.source.Rect.Dx(), m.source.Rect.Dy()))
	}
	if m.videoEdge <= 0 {
		return 5
	}
	return 5 * long / float64(m.videoEdge)
}

func (m *ambient) useCover(card *picture) {
	if !m.on || m.source != nil || card == nil || card.bmp == nil {
		return
	}
	if img := card.ambientPixels(); img != nil {
		m.source, m.fresh, m.covered = img, true, true
	}
}

// end lets go of what the field takes once it does not show.
func (m *ambient) end() {
	if m.on {
		return
	}
	if m.player != nil {
		m.player.endGlimpse()
		m.player = nil
	}
	m.system.end()
	m.key = ""
}

func (s *systemAmbient) end() {
	if s.layer != nil {
		if l, ok := any(s.layer).(surrounder); ok {
			l.EndSurround()
		}
	}
	*s = systemAmbient{broken: s.broken}
}

// surrounder is a layer whose surroundings the system can draw: macOS's.
type surrounder interface {
	Surround(media.Surround) error
	SurroundReady() bool
	Shade([2]float32, time.Duration)
	EndSurround()
}

// look takes the player's picture, at most fps times a second, and says how
// much is to be darkened for it.
func (m *ambient) look(now time.Time, fps float64) {
	if m.player == nil || !m.tried.IsZero() && now.Sub(m.tried) < time.Duration(float64(time.Second)/fps)-4*time.Millisecond {
		return
	}
	m.tried = now
	into := m.source
	if m.covered {
		into = nil
	}
	// Attach the native video output before playback. Adding it during
	// playback can make AVPlayer briefly show its first frame again.
	img := m.player.glimpse(into)
	if img == nil || m.covered && (m.reveal.IsZero() || m.system.layer != nil && now.Sub(m.reveal) < ambientFade) {
		return
	}
	m.source, m.fresh, m.seen, m.covered = img, true, false, false
}

// follow has the shade follow the source, at once if it is the first.
func (m *ambient) follow(turns int, now time.Duration) {
	luma := ambientLuma(m.source, turns != 0)
	if !m.covered && !m.checked && luma > 48 {
		m.border, m.checked = ambientBorder(m.source), true
	}
	if m.luma == 0 || now <= 0 {
		m.luma = luma
	} else {
		m.luma += (luma - m.luma) * min(1, float32(now)/float32(ambientShadeOver))
	}
	if to := ambientShade(m.luma); abs32(to[1]-m.shade[1]) > 0.02 || m.shade[0] == 0 {
		m.shade, m.unshaded = to, true
	}
}

// inSystem has the system draw the field over window, whose points are zoom of
// the view's, and returns how far that shows, from 0 to 1.
func (m *ambient) inSystem(p *ui.Painter, s *nativeSurface, window ui.Rect, zoom float32) float32 {
	sys := &m.system
	if sys.broken || s.off || s.player == nil || s.player != m.player || s.window == nil || s.player.layer == nil || !s.player.layer.VisibleIn(s.window.NativeHandle()) {
		if sys.layer != nil && !sys.broken {
			sys.end()
		}
		return 0
	}
	layer := s.player.layer
	l, ok := any(layer).(surrounder)
	if !ok {
		sys.broken = true
		return 0
	}
	at := m.stage.Bounds()
	if at.W < 1 || at.H < 1 || window.W < 1 || window.H < 1 {
		return 0
	}
	scaled := func(r ui.Rect) ui.Rect { return ui.Rect{X: r.X * zoom, Y: r.Y * zoom, W: r.W * zoom, H: r.H * zoom} }
	place := media.Surround{Room: scaled(window), Picture: scaled(at), Turns: s.turns, Stretch: ambientStretch}
	place.Inset = m.inset(float64(max(place.Picture.W, place.Picture.H)))
	if sys.layer != layer || sys.place != place || sys.text != m.text {
		if sys.layer != layer {
			sys.end()
		}
		full := place
		masks := ambientMaskPool.Get().(*ambientMaskSet)
		full.Radius, full.Blur, full.Shades = masks.render(window, at, zoom, m.text)
		err := l.Surround(full) // copies the pixels before returning
		ambientMaskPool.Put(masks)
		if err != nil {
			log.Printf("ambient: %v", err)
			l.EndSurround()
			*sys = systemAmbient{broken: true}
			return 0
		}
		m.unshaded = m.unshaded || sys.layer != layer
		sys.layer, sys.place, sys.text = layer, place, m.text
	}
	if m.shade[0] == 0 {
		m.shade, m.unshaded = ambientShade(m.luma), true
	}
	now := p.Now()
	if sys.since.IsZero() {
		if m.covered && m.reveal.IsZero() || !l.SurroundReady() {
			p.AnimationFrameRate(30)
			return 0
		}
		sys.since = now
		if m.covered && now.Sub(m.reveal) < ambientFade {
			sys.since = m.reveal
		}
	}
	shown := pictureFade(now, sys.since, p.Preferences().ReduceMotion)
	if m.unshaded {
		l.Shade(m.shade, onOff(shown < 1, 0, ambientShadeOver))
		m.unshaded = false
	}
	if shown < 1 {
		p.AnimationFrame()
	}
	return shown
}

func pictureFade(now, start time.Time, reduceMotion bool) float32 {
	if reduceMotion {
		return 1
	}
	return smoothstep(min(1, float32(now.Sub(start))/float32(ambientFade)))
}

// watch keeps the shade right for what the system draws.
func (m *ambient) watch(p *ui.Painter, turns int) {
	const every = 500 * time.Millisecond
	m.look(p.Now(), float64(time.Second/every))
	if m.fresh && !m.seen && m.source != nil {
		m.seen = true
		m.follow(turns, every)
	}
	if m.playing {
		p.After(every)
	}
}

// Keep scratch pixels across a resize or panel animation, without pinning
// a window-sized allocation for the rest of playback.
type ambientMaskSet struct {
	blur   image.Alpha
	shades [2]image.Alpha
}

var ambientMaskPool = sync.Pool{New: func() any { return new(ambientMaskSet) }}

func resizeMask(m *image.Alpha, w, h int) {
	if cap(m.Pix) < w*h {
		m.Pix = make([]byte, w*h)
	}
	m.Pix, m.Rect, m.Stride = m.Pix[:w*h], image.Rect(0, 0, w, h), w
}

// render computes blur and shade at the original sample centers. All rows
// through the picture have identical blur. Only corners need a radial distance.
func (m *ambientMaskSet) render(room, at ui.Rect, zoom float32, text [4]float32) (float64, *image.Alpha, [2]*image.Alpha) {
	points := func(size, from, per float32) []float32 {
		at := make([]float32, max(2, int(math.Ceil(float64(size/per)))))
		for i := range at {
			at[i] = (float32(i)+0.5)*size/float32(len(at)) - from
		}
		return at
	}
	k := ambientUnit / max(at.W, at.H)
	last := ambientCurve[len(ambientCurve)-1]
	most := last.blur
	value := func(d float32) byte { return uint8(ambientBlur(d)/most*255 + 0.5) }
	xs, ys := points(room.W, at.X-room.X, 2), points(room.H, at.Y-room.Y, 2)
	resizeMask(&m.blur, len(xs), len(ys))
	left, right := 0, len(xs)
	for x, u := range xs {
		xs[x] = abs32(outside(u, at.W) * k)
		if u < 0 {
			left++
		} else if u > at.W {
			right--
		}
	}
	var middle []byte
	for y, v := range ys {
		dy := abs32(outside(v, at.H) * k)
		row := m.blur.Pix[y*len(xs) : (y+1)*len(xs)]
		if dy == 0 {
			if middle != nil {
				copy(row, middle)
				continue
			}
			for x, dx := range xs {
				row[x] = value(dx)
			}
			middle = row
			continue
		}
		side := value(dy)
		for x := left; x < right; x++ {
			row[x] = side
		}
		// Squaring a float32 distance in float64 loses no precision.
		yy := float64(dy) * float64(dy)
		corner := func(out []byte, distances []float32) {
			for x, dx := range distances {
				d2 := float64(dx)*float64(dx) + yy
				if d2 >= float64(last.at*last.at) {
					out[x] = 255
				} else {
					out[x] = value(float32(math.Sqrt(d2)))
				}
			}
		}
		corner(row[:left], xs[:left])
		corner(row[right:], xs[right:])
	}
	xs, ys = points(room.W, at.X-room.X, 3), points(room.H, at.Y-room.Y, 3)
	light := ambientLighted(xs, ys, func(u float32) float32 { return outside(u, at.W) }, func(v float32) float32 { return outside(v, at.H) }, text)
	for i := range m.shades {
		shade := &m.shades[i]
		resizeMask(shade, len(xs), len(ys))
		var prev []byte
		for y, ly := range light.ys[i] {
			row := shade.Pix[y*len(xs) : (y+1)*len(xs)]
			if y > 0 && ly == light.ys[i][y-1] {
				copy(row, prev)
				continue
			}
			for x, lx := range light.xs[i] {
				row[x] = uint8((1-lx*ly)*255 + 0.5)
			}
			prev = row
		}
	}
	return float64(most / k * zoom), &m.blur, [2]*image.Alpha{&m.shades[0], &m.shades[1]}
}

// Match ui.Cover on stage, including a 4:3 YouTube thumbnail with bars
// or a portrait season poster in a landscape player.
func posterCrop(src *image.RGBA, at ui.Rect) *image.RGBA {
	r := src.Bounds()
	scale := min(float32(r.Dx())/at.W, float32(r.Dy())/at.H)
	size := image.Pt(max(1, int(at.W*scale+0.5)), max(1, int(at.H*scale+0.5)))
	if size == r.Size() {
		return src
	}
	start := r.Min.Add(r.Size().Sub(size).Div(2))
	return src.SubImage(image.Rectangle{Min: start, Max: start.Add(size)}).(*image.RGBA)
}

// work makes the CPU's field of a room around at.
func (m *ambient) work(window, at ui.Rect, turns int) {
	if m.covered {
		turns = 0 // rotation applies to the video, never the static card
	}
	k := ambientUnit / max(at.W, at.H) // units a point
	// The grid stays while the picture moves and the window is dragged a
	// little: only the shape and how far it reaches make another.
	reach := func(v float32) float32 { return float32(math.Ceil(float64(max(0, v*k)/100))) * 100 }
	w, h := float32(math.Round(float64(at.W*k))), float32(math.Round(float64(at.H*k)))
	out := [4]float32{reach(at.X - window.X), reach(at.Y - window.Y), reach(window.X + window.W - at.X - at.W), reach(window.Y + window.H - at.Y - at.H)}
	moved := abs32(m.grid.w-w) > 2 || abs32(m.grid.h-h) > 2
	for i := range out {
		moved = moved || out[i] > m.grid.out[i] || out[i] < m.grid.out[i]-300
	}
	if m.field == nil || moved {
		m.grid = newAmbientGrid(w, h, out)
		m.field, m.spare = nil, nil
	}
	if m.field != nil && !m.fresh && m.turns == turns && m.k == k && m.lit == m.text {
		return
	}
	if !m.seen {
		m.follow(turns, onOff(m.field == nil, 0, time.Second/ambientFPS))
	}
	last := m.field
	if m.field, m.spare = m.spare, last; m.field == nil {
		m.field = image.NewRGBA(image.Rect(0, 0, len(m.grid.xs), len(m.grid.ys)))
	}
	// The pyramid depends only on the incoming picture. Conversely, the
	// falloff along each axis depends on layout, not the video's colors.
	if m.fresh || len(m.pyr) == 0 || m.pyr[0].source == nil || m.covered && moved {
		src := m.source
		inset := 1 // a scaler can mix transparent black into the outermost pixels
		if m.covered {
			src = posterCrop(src, at)
		} else {
			inset = int(math.Ceil(m.inset(float64(max(src.Rect.Dx(), src.Rect.Dy())))))
		}
		if min(src.Rect.Dx(), src.Rect.Dy()) > 2*inset {
			src = src.SubImage(src.Rect.Inset(inset)).(*image.RGBA)
		}
		m.pyr = ambientPyramid(m.pyr, src)
	}
	if last == nil || m.k != k || m.lit != m.text || m.light.w != w || m.light.h != h {
		m.light = ambientLighted(m.grid.xs, m.grid.ys, func(u float32) float32 { return outside(u, w) / k }, func(v float32) float32 { return outside(v, h) / k }, m.text)
		m.light.w, m.light.h = w, h
	}
	m.turns, m.k, m.lit = turns, k, m.text
	m.light.shade = m.shade
	m.grid.draw(m.field, last, m.pyr, turns, m.light)
	m.fresh, m.drawn = false, false
}

// regions calls draw for each part of the field around at: from is in the
// field's pixels.
func (g *ambientGrid) regions(at ui.Rect, draw func(from, to ui.Rect)) {
	for _, row := range g.rows {
		for _, col := range g.cols {
			if row.inside && col.inside {
				continue
			}
			x0, y0 := at.X+col.from/g.w*at.W, at.Y+row.from/g.h*at.H
			x1, y1 := at.X+col.to/g.w*at.W, at.Y+row.to/g.h*at.H
			draw(ui.Rect{X: float32(col.first) + 0.5, Y: float32(row.first) + 0.5, W: float32(col.last - col.first), H: float32(row.last - row.first)},
				ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0})
		}
	}
}

// paint draws the field over window but for the stage, by alpha. What it does
// not reach yet keeps what was painted under it.
func (m *ambient) paint(p *ui.Painter, window ui.Rect, turns int, alpha float32) {
	at := m.stage.Bounds()
	if at.W < 1 || at.H < 1 {
		return
	}
	m.look(p.Now(), ambientFPS)
	if m.playing || m.source == nil || m.covered {
		p.AnimationFrameRate(ambientFPS)
	}
	if m.source == nil {
		return
	}
	m.work(window, at, turns)
	m.upload(m.field.Bounds())
	tint := ui.Color{}
	if alpha < 1 {
		tint = ui.RGBA(255, 255, 255, alpha)
	}
	p.Clip(window, 0, func() {
		m.grid.regions(at, func(from, to ui.Rect) { p.ImageRegion(m.bmp, from, to, ui.ImageOptions{Tint: tint}) })
	})
}

// upload keeps the full field for temporal blending, but when the system
// draws the background only the strip behind the glass needs a texture.
func (m *ambient) upload(area image.Rectangle) {
	if m.drawn && area.In(m.crop) {
		return // also keeps the full texture throughout the crossfade
	}
	img := m.field
	if area != img.Bounds() {
		// A subimage keeps the original stride, which would force the
		// renderer to allocate a packed copy on every update.
		m.strips[0], m.strips[1] = m.strips[1], m.strips[0]
		r := area.Sub(area.Min)
		if m.strips[0] == nil || m.strips[0].Rect != r {
			m.strips[0] = image.NewRGBA(r)
		}
		img = m.strips[0]
		scaledraw.Draw(img, r, m.field, area.Min, scaledraw.Src)
	}
	if m.bmp == nil {
		m.bmp = ui.NewBitmap(img)
	} else {
		m.bmp.Update(img)
	}
	m.drawn, m.crop = true, area
}

// glassArea keeps whole grid spans including both interpolation endpoints.
// Use the full axis whenever a button straddles a seam or the renderer
// might sample a smaller mip level. The inset allows for pixel snapping.
func (g *ambientGrid) glassArea(at ui.Rect, glass []ui.Element, scale float32) image.Rectangle {
	area := image.Rect(0, 0, len(g.xs), len(g.ys))
	col, row := g.cols[2], g.rows[4]
	start := at.Y + row.from/g.h*at.H
	end := at.Y + row.to/g.h*at.H
	below := (end-start)*scale >= float32(row.last-row.first)
	middle := at.W*scale >= float32(col.last-col.first)
	pad := 2 / scale
	for _, el := range glass {
		r := el.Bounds()
		below = below && r.Y > start+pad
		middle = middle && r.X > at.X+pad && r.X+r.W < at.X+at.W-pad
	}
	if below {
		area.Min.Y = row.first
		if middle {
			area.Min.X, area.Max.X = col.first, col.last+1
		}
	}
	return area
}

// paintUnder draws the field where glass of these shapes, round at their ends,
// is to lie on it. Glass shows what the window has painted under it, which is
// nothing where the system draws the field: it would be black there.
func (m *ambient) paintUnder(p *ui.Painter, window ui.Rect, turns int, glass []ui.Element) {
	at := m.stage.Bounds()
	if !m.on || m.system.since.IsZero() || m.source == nil || at.W < 1 || at.H < 1 {
		return
	}
	m.work(window, at, turns)
	m.upload(m.grid.glassArea(at, glass, p.Scale()))
	for _, el := range glass {
		if r := el.Bounds(); r.W > 0 && r.H > 0 {
			p.Clip(r, r.H/2, func() {
				m.grid.regions(at, func(from, to ui.Rect) {
					from.X -= float32(m.crop.Min.X)
					from.Y -= float32(m.crop.Min.Y)
					if from.X >= 0 && from.Y >= 0 && from.X+from.W <= float32(m.crop.Dx()) {
						p.ImageRegion(m.bmp, from, to, ui.ImageOptions{})
					}
				})
			})
		}
	}
}

// drawOn is paint for a capture of the window, root, of what the system draws
// around a picture at at, which a capture has nothing of.
func (m *ambient) drawOn(canvas *image.RGBA, picture *image.RGBA, root, at ui.Rect, turns int) {
	c := ambient{text: m.text, source: shrunk(picture, thumbEdge), fresh: true, border: m.border, checked: true}
	c.videoEdge = max(picture.Rect.Dx(), picture.Rect.Dy())
	c.work(root, at, turns)
	sx, sy := float64(canvas.Rect.Dx())/float64(root.W), float64(canvas.Rect.Dy())/float64(root.H)
	c.grid.regions(at, func(from, to ui.Rect) {
		scaledraw.ApproxBiLinear.Transform(canvas, f64.Aff3{
			float64(to.W/from.W) * sx, 0, (float64(to.X-root.X) - float64(from.X*to.W/from.W)) * sx,
			0, float64(to.H/from.H) * sy, (float64(to.Y-root.Y) - float64(from.Y*to.H/from.H)) * sy,
		}, c.field, image.Rect(int(from.X), int(from.Y), int(from.X+from.W)+1, int(from.Y+from.H)+1), scaledraw.Src, nil)
	})
}

func abs32(v float32) float32 { return max(v, -v) }

// glimpser is a stream that gives small pictures of what it shows, as macOS's
// does. Elsewhere the video stays on the GPU, and the field is the cover's.
type glimpser interface {
	Glimpse(*image.RGBA) *image.RGBA
	EndGlimpse()
}

func (p *streamPlayer) glimpse(into *image.RGBA) *image.RGBA {
	if p.closed || p.live == nil {
		return nil
	}
	if g, ok := any(p.live).(glimpser); ok && p.native {
		return g.Glimpse(into)
	}
	img := p.small // of the pixels update draws
	p.small, p.wantSmall = nil, true
	return img
}

func (p *streamPlayer) endGlimpse() {
	p.small, p.wantSmall = nil, false
	if g, ok := any(p.live).(glimpser); ok && !p.closed && p.live != nil {
		g.EndGlimpse()
	}
}

// shrunk is img at most edge pixels long.
func shrunk(img image.Image, edge int) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if long := max(w, h); long > edge {
		w, h = max(1, w*edge/long), max(1, h*edge/long)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	scaledraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), scaledraw.Src, nil)
	return small
}
