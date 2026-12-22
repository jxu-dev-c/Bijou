package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// gemFacets are the facets of the gem in the app's icon (resources/icon.svg),
// in its coordinates, crown then pavilion and each from left to right. The
// first color is lighter than the icon's only where that is on black.
var gemFacets = [...]struct {
	points [][2]float32
	light  ui.LinearGradient
	turn   float32 // where the light passes it, going round
}{
	{[][2]float32{{358, 288}, {446, 288}, {378, 442}, {232, 442}}, gemLight("#B4CCFF", "#8E7CFF", 135), 0},
	{[][2]float32{{446, 288}, {578, 288}, {646, 442}, {378, 442}}, gemLight("#B7A8FF", "#6A78FB", 150), 1. / 6},
	{[][2]float32{{578, 288}, {666, 288}, {792, 442}, {646, 442}}, gemLight("#FF9FD0", "#C86BF0", 135), 2. / 6},
	{[][2]float32{{232, 442}, {378, 442}, {512, 768}}, gemLight("#62DCFF", "#5B62E8", 150), 5. / 6},
	{[][2]float32{{378, 442}, {646, 442}, {512, 768}}, gemLight("#8F7CFF", "#5140D0", 180), 4. / 6},
	{[][2]float32{{646, 442}, {792, 442}, {512, 768}}, gemLight("#FFC474", "#E45CC0", 200), 3. / 6},
}

var gemOutline = [][2]float32{{358, 288}, {666, 288}, {792, 442}, {512, 768}, {232, 442}}

func gemLight(from, to string, angle float32) ui.LinearGradient {
	return ui.LinearGradient{From: ui.Hex(from), To: ui.Hex(to), Angle: angle, Oklab: true}
}

// gem is the AI's mark, the gem of the app's icon: the one thing of many
// colors on a page of neutral ones, so it stays as small as an icon. A glint
// crosses it as it turns hot, and light goes round its facets while the AI is
// at work, in a spinner's place. At rest it is still, and asks for no frames.
func gem(c *ui.Context, size float32, hot, busy bool) ui.Element {
	e := ui.Box(c.Key("gem")).Size(size, size).Shrink(0).PassThrough()
	glint := e.AnimateTo("glint", onOff[float32](hot, 1, 0), ui.Animation{Duration: 700 * time.Millisecond, Ease: ui.EaseInOut})
	still := c.Preferences().ReduceMotion
	turn := float32(0)
	if busy && !still {
		turn = e.Loop("turn", 1500*time.Millisecond, ui.Linear)
	}
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		k := r.W / 560
		x, y := r.X-232*k, r.Y+(r.H-480*k)/2-288*k
		shape := func(points [][2]float32) *ui.Path {
			var path ui.Path
			for i, pt := range points {
				if i == 0 {
					path.MoveTo(x+pt[0]*k, y+pt[1]*k)
				} else {
					path.LineTo(x+pt[0]*k, y+pt[1]*k)
				}
			}
			return path.Close()
		}
		outline := shape(gemOutline)
		p.FillPath(outline, ui.Hex("#8478F5")) // no seams between the facets
		for _, f := range gemFacets {
			path := shape(f.points)
			p.FillPathGradient(path, f.light)
			if busy && !still {
				near := math.Cos(2 * math.Pi * float64(turn-f.turn))
				p.FillPath(path, white.Alpha(float32(0.7*math.Pow(max(0, near), 3))))
			}
		}
		if glint > 0 && glint < 1 {
			p.ClipPath(outline, func() {
				w := r.W * 0.7
				at := r.X - w + (r.W+w)*glint
				p.FillGradient(ui.Rect{X: at, Y: r.Y, W: w, H: r.H}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: white.Alpha(0), At: 0}, {Color: white.Alpha(0.9), At: 0.5}, {Color: white.Alpha(0), At: 1}}}, 0)
			})
		}
	})
}
