package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	scaledraw "golang.org/x/image/draw"
)

// captured is a surface of the window captured whose picture the system
// draws, and that picture.
type captured struct {
	surface *nativeSurface
	player  *streamPlayer
	picture *image.RGBA
}

// capture combines the real UI scene with on-demand video frames: the main
// pane's, and 分屏's side's beside it. The window renderer cannot read
// AVPlayerLayer, which belongs to the system compositor.
// Call from a worker: Snapshot may wait for a decoded picture.
func (a *app) capture(w *mygo.Window) ([]byte, error) {
	a.captureMu.Lock()
	defer a.captureMu.Unlock()
	var shots []captured
	var rotated []*nativeSurface // without a native picture: the UI draws theirs
	mygo.RunOnMain(func() {
		surfaces := []*nativeSurface{&a.mainVideo, &a.splitVideo}
		if w == a.pip {
			surfaces = []*nativeSurface{&a.pipVideo}
		}
		for _, s := range surfaces {
			if s.player != nil && s.player.layer != nil && s.player.layer.VisibleIn(w.NativeHandle()) {
				shots = append(shots, captured{surface: s, player: s.player})
			} else if s.rotation != nil && s.rotation.turns != 0 {
				rotated = append(rotated, s)
			}
		}
	})
	for i := range shots {
		var err error
		if shots[i].picture, err = shots[i].player.live.Snapshot(); err != nil {
			return nil, err
		}
	}
	unrotate := func(on bool) {
		if len(rotated) > 0 {
			w.Update(func() {
				for _, s := range rotated {
					s.unrotatedCapture = on
				}
			})
		}
	}
	unrotate(true)
	raw, err := w.CapturePage()
	unrotate(false)
	if err != nil || len(shots) == 0 {
		return raw, err
	}
	type place struct {
		frame, clip, root ui.Rect
		cover             bool
		ambient           *ambient // of what the system draws around it
	}
	places := make([]place, len(shots))
	changed := false
	mygo.RunOnMain(func() {
		for i, shot := range shots {
			s := shot.surface
			changed = changed || s.player != shot.player || shot.player.layer == nil
			places[i] = place{frame: s.frame, clip: s.clip, root: s.root, cover: s.cover}
			if !s.ambient.system.since.IsZero() {
				places[i].ambient = &ambient{text: s.ambient.text}
			}
		}
	})
	if changed {
		return nil, errors.New("video changed during capture")
	}
	overlay, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(overlay.Bounds())
	for i, p := range places {
		if p.root.W <= 0 || p.root.H <= 0 {
			return nil, errors.New("video window has no layout")
		}
		if p.ambient != nil {
			p.ambient.drawOn(canvas, shots[i].picture, p.root, p.frame, 0)
		}
		drawVideo(canvas, shots[i].picture, p.frame, p.clip, p.root, p.cover)
	}
	draw.Draw(canvas, canvas.Bounds(), overlay, overlay.Bounds().Min, draw.Over)
	var out bytes.Buffer
	err = png.Encode(&out, canvas)
	return out.Bytes(), err
}

// drawVideo puts picture where frame has it in a window of root's size,
// drawn at canvas's. It keeps exactly the displayed fit and scroll clip;
// opaque UI paint then covers the rounded corners and all controls,
// including half-transparent dialogs.
func drawVideo(canvas, picture *image.RGBA, frame, clip, root ui.Rect, cover bool) {
	sx, sy := float64(canvas.Bounds().Dx())/float64(root.W), float64(canvas.Bounds().Dy())/float64(root.H)
	pixels := func(r ui.Rect) image.Rectangle {
		return image.Rect(int(math.Round(float64(r.X-root.X)*sx)), int(math.Round(float64(r.Y-root.Y)*sy)), int(math.Round(float64(r.X+r.W-root.X)*sx)), int(math.Round(float64(r.Y+r.H-root.Y)*sy)))
	}
	target, visible := pixels(frame), pixels(clip).Intersect(canvas.Bounds())
	if visible.Empty() || picture.Bounds().Empty() {
		return
	}
	dst := canvas.SubImage(visible).(*image.RGBA)
	draw.Draw(dst, visible, &image.Uniform{C: color.Black}, image.Point{}, draw.Src)
	fitX, fitY := float64(target.Dx())/float64(picture.Bounds().Dx()), float64(target.Dy())/float64(picture.Bounds().Dy())
	factor := math.Min(fitX, fitY)
	if cover {
		factor = math.Max(fitX, fitY)
	}
	width, height := int(math.Round(float64(picture.Bounds().Dx())*factor)), int(math.Round(float64(picture.Bounds().Dy())*factor))
	left, top := target.Min.X+(target.Dx()-width)/2, target.Min.Y+(target.Dy()-height)/2
	scaledraw.ApproxBiLinear.Scale(dst, image.Rect(left, top, left+width, top+height), picture, picture.Bounds(), draw.Src, nil)
}
