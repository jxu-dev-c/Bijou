package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Each window owns one presentation slot. A frame hides its old picture first;
// only an element actually painted in this frame can show it again.
type nativeSurface struct {
	window            *mygo.Window
	player            *streamPlayer
	turns             int // of the picture, clockwise
	prevWindow        *mygo.Window
	prevPlayer        *streamPlayer
	element, viewport ui.Element
	cover             bool
	rotation          *videoRotation
	unrotatedCapture  bool
	// off keeps the picture out of this frame: it sits above the window's
	// web views, and one showing in a dialog would
	// show the video in its place.
	off               bool
	passInput         bool // let pointer events fall through video-bg to a parent DragWindow (小窗)
	radius            float32
	sidebarW          float32 // left strip left transparent for macOS VibrancySidebar
	root, frame, clip ui.Rect // last painted geometry, valid outside the build pass
	ambient           ambient // around the picture
	posterAlpha       float32 // opacity of the thumbnail covering the video this frame
}

func (s *nativeSurface) hide() {
	if s.window != nil && s.player != nil && s.player.layer != nil {
		s.player.layer.Hide(s.window.NativeHandle())
	}
	if s.prevWindow != nil && s.prevPlayer != nil && s.prevPlayer.layer != nil {
		s.prevPlayer.layer.Hide(s.prevWindow.NativeHandle())
	}
	s.player, s.prevWindow, s.prevPlayer = nil, nil, nil
}

func (s *nativeSurface) begin(w *mygo.Window) {
	s.ambient.begin()
	s.posterAlpha = 0
	if s.player != nil {
		s.prevWindow, s.prevPlayer = s.window, s.player
	}
	s.window, s.player, s.element, s.viewport = w, nil, ui.Element{}, ui.Element{}
}

// end hides the previous frame's video layer only if this frame did not
// keep presenting the same player in the same window, avoiding per-frame
// hide/unhide churn on AVPlayerLayer.
func (s *nativeSurface) end() {
	s.ambient.end()
	if s.prevWindow != nil && s.prevPlayer != nil && s.prevPlayer.layer != nil {
		if s.player != s.prevPlayer || s.window != s.prevWindow || s.off {
			s.prevPlayer.layer.Hide(s.prevWindow.NativeHandle())
		}
	}
	s.prevWindow, s.prevPlayer = nil, nil
}

func nativePlayer(p videoPlayer) bool {
	s, ok := p.(*streamPlayer)
	return ok && s.native && !s.closed
}

func videoPictureReady(p videoPlayer) bool {
	if s, ok := p.(*streamPlayer); ok {
		if s.engine != nil {
			return s.engine.Ready()
		}
		if s.native {
			return s.layer != nil && s.layer.Ready()
		}
		return s.bitmap != nil
	}
	return p != nil
}

func (s *nativeSurface) video(c *ui.Context, p videoPlayer, cover bool, viewport ui.Element, radius float32) ui.Element {
	turns := 0
	if s.rotation != nil {
		turns = s.rotation.angle(p)
	}
	s.turns = turns
	fit := onOff(cover, ui.Cover, ui.Contain)
	stream, ok := p.(*streamPlayer)
	if !ok || !stream.native || s.window == nil {
		return rotatedVideo(c, p, onOff(s.unrotatedCapture, 0, turns), fit)
	}
	if s.off {
		return ui.Box(c)
	}
	stream.enableNative()
	if stream.layer == nil {
		return rotatedVideo(c, p, onOff(s.unrotatedCapture, 0, turns), fit)
	}
	stream.update()
	s.player, s.cover, s.viewport, s.radius = stream, cover, viewport, radius
	box := ui.Box(c)
	s.element = box
	window, layer := s.window, stream.layer
	zoom := c.Zoom()
	box.Draw(func(painter *ui.Painter, r ui.Rect) {
		// Playback can end or switch after this element is built, before it paints.
		if s.player != stream || s.window != window || stream.layer != layer {
			return
		}
		clip := videoIntersection(r, painter.Visible())
		if clip.W <= 0 || clip.H <= 0 {
			return
		}
		// MyGo paints in zoomed content coordinates; the native layer uses window points.
		toWindow := func(rect ui.Rect) ui.Rect {
			return ui.Rect{X: rect.X * zoom, Y: rect.Y * zoom, W: rect.W * zoom, H: rect.H * zoom}
		}
		if err := layer.PlaceIn(window.NativeHandle(), toWindow(r), toWindow(clip), cover, radius*zoom, turns); err != nil {
			stream.fallback(err)
			s.player = nil
			window.Invalidate()
			return
		}
		s.frame, s.clip = r, clip
		stream.bitmap = nil
	})
	// AVPlayerLayer advances independently. UI wakes for seeking/readiness, the
	// progress clock, or real danmaku; it no longer redraws every decoded frame.
	delay := 500 * time.Millisecond
	if stream.playOnPicture || !stream.layer.Ready() {
		delay = 16 * time.Millisecond
	} else if stream.live.Seeking() || stream.Playing() && stream.live.UntilEnd() < time.Second {
		delay = 30 * time.Millisecond
	}
	c.After(delay)
	return box
}

func videoIntersection(a, b ui.Rect) ui.Rect {
	x, y := max(a.X, b.X), max(a.Y, b.Y)
	return ui.Rect{X: x, Y: y, W: max(0, min(a.X+a.W, b.X+b.W)-x), H: max(0, min(a.Y+a.H, b.Y+b.H)-y)}
}

func (s *nativeSurface) bounds() (ui.Rect, ui.Rect) {
	frame := s.element.Bounds()
	clip := videoIntersection(frame, s.root)
	if s.viewport.Valid() {
		clip = videoIntersection(clip, s.viewport.Bounds())
	}
	return frame, clip
}

// Paint after the hidden web view's hole, before controls. Everything outside
// the video stays opaque, including rounded corners: login/write pages cannot
// show through a transparent parent, and scroll clipping stays aligned on resize.
func (s *nativeSurface) background(c *ui.Context, color ui.Color) {
	bg := ui.Box(c.Key("video-bg")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(-1)
	if s.passInput {
		bg.PassThrough()
	} else {
		bg.HandleInput(func(ev ui.InputEvent) bool {
			return ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputScroll
		})
	}
	zoom := c.Zoom()
	bg.Draw(func(p *ui.Painter, r ui.Rect) {
		s.root = r
		// Leave the left sidebar column transparent when macOS VibrancySidebar
		// is active so the native frosted material shows cleanly behind it.
		fill := r
		if s.sidebarW > 0 && s.sidebarW < fill.W {
			fill.X += s.sidebarW
			fill.W -= s.sidebarW
		}
		if s.ambient.on {
			shown := s.ambient.inSystem(p, s, fill, zoom)
			if shown > 0 {
				s.ambient.watch(p, s.turns)
				s.frame, s.clip = s.bounds()
				if shown < 1 {
					s.ambient.paint(p, fill, s.turns, 1-shown)
				}
				return
			}
			defer s.ambient.paint(p, fill, s.turns, 1)
		}
		if s.player == nil || s.player.layer == nil {
			p.Fill(fill, color, 0)
			return
		}
		frame, clip := s.bounds()
		s.frame, s.clip = frame, clip
		if clip.W <= 0 || clip.H <= 0 {
			p.Fill(fill, color, 0)
			return
		}
		p.Fill(ui.Rect{X: fill.X, Y: fill.Y, W: fill.W, H: clip.Y - fill.Y}, color, 0)
		p.Fill(ui.Rect{X: fill.X, Y: clip.Y + clip.H, W: fill.W, H: fill.Y + fill.H - clip.Y - clip.H}, color, 0)
		if leftW := clip.X - fill.X; leftW > 0 {
			p.Fill(ui.Rect{X: fill.X, Y: clip.Y, W: leftW, H: clip.H}, color, 0)
		}
		if rightW := fill.X + fill.W - (clip.X + clip.W); rightW > 0 {
			p.Fill(ui.Rect{X: clip.X + clip.W, Y: clip.Y, W: rightW, H: clip.H}, color, 0)
		}
		radius := min(s.radius, frame.W/2, frame.H/2)
		if radius <= 0 {
			return
		}
		p.Clip(clip, 0, func() {
			for _, corner := range [][4]float32{{frame.X, frame.Y, 1, 1}, {frame.X + frame.W, frame.Y, -1, 1}, {frame.X, frame.Y + frame.H, 1, -1}, {frame.X + frame.W, frame.Y + frame.H, -1, -1}} {
				x, y, sx, sy := corner[0], corner[1], corner[2], corner[3]
				var path ui.Path
				path.MoveTo(x, y).LineTo(x+sx*radius, y).CubeTo(x+sx*radius*0.447715, y, x, y+sy*radius*0.447715, x, y+sy*radius).Close()
				p.FillPath(&path, color)
			}
		})
	})
}
