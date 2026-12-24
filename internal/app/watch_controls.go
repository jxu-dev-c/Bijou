package app

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	watchTarget              = iconLG + 16
	watchGroupPad            = 4
	watchGroupGap            = 2
	watchButtonInset float32 = 18 // button inset when the bar spans the window
	watchControlGap          = 8
	watchTrackHeight float32 = 30 // hit target, independent of the painted line
	watchTipGap              = 16
	watchTipHeight           = 20
	// At the window edge leave room for the floating clock even at rest.
	// The lower half of the seek target already supplies part of that room.
	watchTrackInset    = watchTipGap + watchTipHeight + 4 - watchTrackHeight/2
	watchControlHeight = panelBarH + watchTrackHeight + 4
	watchBarInset      = watchControlHeight + watchTrackInset
)

// watchStage keeps the native video cutout and the clipped overlays on the
// same radius.
func (a *app) watchStage(c *ui.Context, key string, vp videoPlayer, open bool) (ui.Element, float32) {
	radius := onOff(a.theater && open && !a.fullScreen(), float32(18), 0)
	box := ui.Box(c.Key(key)).Grow(1).MinHeight(0).Radius(radius).Clip().Background(ui.RGB(0, 0, 0))
	if nativePlayer(vp) || a.pictureInset > 0 {
		box.Background(ui.Color{})
	}
	return box, radius
}

func (a *app) watchBack(c *ui.Context) ui.Element {
	return watchIcon(c.Key("watch-exit"), iconBack, "返回", false).OnClick(func() {
		if a.fullScreen() || a.clear || !a.longVideoPlaying() {
			a.setFullScreen(false)
			return
		}
		a.videoBack(false)
	})
}

// Theater has no window toolbar. Its top edge stays draggable after the
// controls fade out, and the exit button has the same behavior on every site.
func (a *app) watchTheaterTop(c *ui.Context, title string, alpha float32, active bool) bool {
	if !a.theater {
		return false
	}
	if !a.fullScreen() {
		ui.Box(c.Key("watch-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
	}
	if a.clear && a.fullScreen() || alpha <= 0.01 && !active {
		return false
	}
	left, right := a.windowButtonsInset(c, 16)
	if !a.chat.hidden {
		right += chatCapsuleH + 16
	}
	row := ui.Row(c.Key("watch-top")).Absolute().Top(0).Left(0).Right(0).Padding(12, right, 24, left).Gap(10).ZIndex(16).
		AlignItems(ui.Center).Opacity(alpha).LinearGradient(mediaTopFade)
	if !active {
		row.PassThrough()
	} else if !a.fullScreen() {
		row.DragWindow()
	}
	hovered := false
	row.Children(func() {
		hovered = a.watchBack(c).Hovered()
		if a.clear {
			return
		}
		home := a.playerHomeButton(c, white)
		hovered = hovered || home.Hovered()
		if !a.fullScreen() {
			exit := watchIcon(c.Key("watch-exit-theater"), iconShrink, "退出剧场", false).OnClick(func() { a.theater = false })
			hovered = hovered || exit.Hovered()
		}
		ui.Text(c, tl(title)).FontSize(15).FontWeight(600).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
	})
	return hovered
}

// The played edge stays on the same baseline while the rest of the track fades.
func drawPlayedEdge(p *ui.Painter, r ui.Rect, alpha float32) {
	if r.W <= 0 {
		return
	}
	// Fade out vertically within four device pixels. Unlike a blur,
	// the shadow ends precisely at the playhead.
	pixel := 1 / p.Scale()
	shadow := ui.RGB(12, 12, 28)
	prefs := p.Preferences()
	if prefs.HighContrast || prefs.ReduceTransparency {
		p.Fill(ui.Rect{X: r.X, Y: r.Y - 2*pixel, W: r.W, H: r.H + 4*pixel}, shadow, 0)
		p.Fill(r, onOff(prefs.HighContrast, white, bijouAccentDark.Mix(mediaProgress, alpha)), 0)
		return
	}
	depth := 4 * pixel
	inner, outer := shadow.Alpha(0.76), shadow.Alpha(0)
	p.FillGradient(ui.Rect{X: r.X, Y: r.Y - depth, W: r.W, H: depth},
		ui.LinearGradient{Angle: 180, From: outer, To: inner}, 0)
	p.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H, W: r.W, H: depth},
		ui.LinearGradient{Angle: 180, From: inner, To: outer}, 0)
	p.FillGradient(r, ui.LinearGradient{Angle: 90, From: watchGlow.Mix(mediaProgress, 0.35), To: mediaProgress}, 0)
	tip := min(r.W, 36)
	p.FillGradient(ui.Rect{X: r.X + r.W - tip, Y: r.Y, W: tip, H: r.H},
		ui.LinearGradient{Angle: 90, From: white.Alpha(0), To: white.Alpha(0.60)}, 0)
}

func miniProgressDelay(r ui.Rect, scale float32, pos, dur time.Duration, speed float64) time.Duration {
	if r.W <= 0 || scale <= 0 || speed <= 0 || pos < 0 || pos >= dur {
		return 0
	}
	edge := float64((r.X + r.W*(float32(pos)/float32(dur))) * scale)
	pixels := float64(r.W * scale)
	return time.Duration((math.Round(edge) + 0.5 - edge) * float64(dur) / (pixels * speed))
}

type watchHUD struct {
	source                              appMode
	paused                              bool
	width, alpha                        float32
	active                              bool
	panel, volume                       *bool
	toggle, quality, subtitles, handoff func()
	settings                            *watchSettings
	danmaku                             func(play ui.Element, width float32)
	vp                                  videoPlayer
	step                                func(int)
	prev, next                          bool
	timeline                            watchTimeline
}

// The toolbar and playback controls share the search field's glass.
func watchGlass(c *ui.Context) ui.Element {
	return floatGlass(c, ui.Row(c).Height(panelBarH).Radius(panelBarH/2).
		PaddingX(watchGroupPad).Gap(watchGroupGap).AlignItems(ui.Center))
}

func watchIcon(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	return watchIconSized(c, icon, iconLG, label, active)
}

func watchIconSized(c *ui.Context, icon *ui.SVG, size float32, label string, active bool) ui.Element {
	b := iconButton(c, icon, size, pal.text, label).FocusRing(true).Tooltip(tl(label))
	if active {
		b.Background(ui.RGBA(255, 255, 255, 0.2))
	}
	return b
}

// The folded page shares its controls with the row of tabs. In a narrow
// window only the buttons move up a row, never the track or its hit target.
type watchFooter struct {
	host, danmaku                   ui.Element
	width, railBottom, left, right  float32
	tabs                            int
	needLeft, needRight, inputStart float32
}

func watchControlHost(c *ui.Context) ui.Element {
	return ui.Box(c.Key("watch-footer")).Absolute().Left(0).Right(0).Bottom(watchTrackInset).
		Height(watchControlHeight).ZIndex(16).PassThrough()
}

func (a *app) foldedWatch() bool {
	return a.watchFooter != nil && a.watchFooter.tabs > 0
}

func footerGroupWidth(n float32) float32 {
	return n*watchRailW + (n-1)*watchGroupGap
}

// Decide from the folded tabs, so hovering a label or fading the controls
// never switches rows. Keep the tabs centered and the input usable at rest.
func (f *watchFooter) buttonOffset(h watchHUD, external bool) float32 {
	const edge = watchButtonInset + railButtonGap
	folded := float32(f.tabs)*(watchRailW+railButtonGap) - railButtonGap
	f.needLeft = edge + footerGroupWidth(2)
	buttons := float32(2) // settings and fullscreen
	if h.danmaku != nil {
		const minDanmaku = 200
		n := onOff[float32](h.step != nil && h.width >= 690, 4, 2)
		f.inputStart = watchButtonInset + footerGroupWidth(n) + watchControlGap
		f.needLeft = f.inputStart + minDanmaku + railButtonGap
		buttons++ // picture in picture
	}
	if external {
		buttons++
	}
	f.needRight = edge + footerGroupWidth(buttons)
	if (f.width-folded)/2 < max(f.needLeft, f.needRight) {
		f.needLeft = 0
		return watchRailW + railButtonGap
	}
	return 0
}

func (f *watchFooter) placeRail(left, width float32) float32 {
	if f.needLeft == 0 {
		return left
	}
	left = min(f.width-f.needRight-width, max(left, f.needLeft))
	if f.danmaku.Valid() {
		f.danmaku.MaxWidth(left - railButtonGap - f.inputStart)
	}
	return left
}

func (a *app) overWatchBar(bounds ui.Rect, py float32, over bool) bool {
	if f := a.watchFooter; f != nil {
		_, _, over := f.host.PointerPosition()
		return over
	}
	return over && bounds.H > 0 && py >= bounds.H-watchBarInset
}

func (a *app) watchControl(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	if a.foldedWatch() {
		return watchIconSized(c, icon, iconRail, label, active).Size(watchRailW, watchRailW)
	}
	return watchIcon(c, icon, label, active)
}

func (a *app) watchControls(c *ui.Context, h watchHUD) {
	if f := a.watchFooter; f != nil {
		if f.width > 0 {
			h.width = f.width
		}
		f.host.Children(func() { a.drawWatchControls(c, h) })
		return
	}
	a.drawWatchControls(c, h)
}

func (a *app) drawWatchControls(c *ui.Context, h watchHUD) {
	buttonsH := panelBarH
	if a.foldedWatch() {
		f := a.watchFooter
		buttonsH = watchRailW + f.buttonOffset(h, a.ext.showInVideos)
		f.host.Height(buttonsH + watchTrackHeight + 4)
	}
	ui.Column(c.Key("watch-controls")).Absolute().Left(0).Right(0).Bottom(0).ZIndex(16).PassThrough().Children(func() {
		visible := h.alpha > 0.01 || h.active
		if visible {
			a.watchButtons(c, h, buttonsH)
		}
		if a.mainVideo.posterAlpha >= 1 {
			// Reserve the track while the poster covers the picture.
			ui.Box(c).Height(watchTrackHeight).PassThrough()
			return
		}
		// Without a resting light the whole track fades with the buttons.
		light := !a.clear && !a.pipOn && a.mainVideo.posterAlpha == 0 && h.timeline.ready && h.timeline.duration > 0
		if light || visible {
			alpha := onOff(light, h.alpha, 1)
			bar := h.timeline.drawTrack(c, alpha, a.rateOf(h.source))
			if !light {
				bar.Opacity(h.alpha)
			}
		}
	})
}

func (a *app) watchButtons(c *ui.Context, h watchHUD, buttonsH float32) {
	glass := func() ui.Element {
		g := watchGlass(c)
		if a.foldedWatch() {
			g.Height(watchRailW).Radius(watchRailW / 2).PaddingX(0)
		}
		return g
	}
	inset := onOff(a.foldedWatch(), watchButtonInset, 14)
	row := ui.Row(c.Key("watch-buttons")).Height(buttonsH).AlignItems(ui.Start).PaddingX(inset).Gap(watchControlGap).Opacity(h.alpha)
	if f := a.watchFooter; f != nil {
		row.Margin(0, f.right, 0, f.left)
	}
	if !h.active {
		row.PassThrough()
	}
	row.Children(func() {
		var play ui.Element
		glass().Children(func() {
			play = a.watchControl(c.Key("watch-play"), onOff(h.paused, iconPlay, iconPause), onOff(h.paused, "播放", "暂停"), false)
			if play.Clicked() {
				h.toggle()
			}
			if h.step != nil && h.width >= 690 {
				if a.watchControl(c.Key("watch-prev"), iconBack, "上一集", false).Disabled(!h.prev).Clicked() {
					h.step(-1)
				}
				if a.watchControl(c.Key("watch-next"), iconNext, "下一集", false).Disabled(!h.next).Clicked() {
					h.step(1)
				}
			}
			a.watchVolume(c, h.volume, h.settings)
		})
		if h.danmaku != nil && h.width >= 410 {
			dm := glass().Width(300).Shrink(1).MinWidth(0)
			if f := a.watchFooter; f != nil {
				f.danmaku = dm
			}
			dm.Children(func() { h.danmaku(play, h.width) })
		}
		ui.Spacer(c)
		glass().Children(func() {
			if h.width >= 350 {
				a.watchSettingsButton(c, h)
			}
			// Leave room for the panel and fit controls in a narrow theater.
			if a.ext.showInVideos && h.width >= 690 && h.handoff != nil && (!a.theater || h.width >= 780) {
				if player, ok := a.extPlayer(); ok {
					label := "用 " + player.Name + " 打开"
					if a.watchControl(c.Key("watch-output"), iconSpark, label, false).Tooltip(tl(label + "（超分、插帧在 设置 → 通用）")).Clicked() {
						h.handoff()
					}
				}
			}
			if h.source == modeBili && h.width >= 595 && a.watchControl(c.Key("watch-pip"), iconPip, onOff(a.pipOn, "关闭小窗", "小窗"), a.pipOn).Clicked() {
				a.setPip(!a.pipOn)
			}
			if a.theater && !a.fullScreen() {
				if h.width >= 710 {
					w, _ := c.Size()
					if fit := a.fitFor(c, h.vp, h.width, 600, a.drawerPanel(h.panel, sideW(w))); fit != nil &&
						a.watchControl(c.Key("watch-fit"), iconFitVideo, "去黑边：窗口贴合视频比例", false).Clicked() {
						a.fitWindow(c.Zoom(), fit)
					}
				}
				if a.watchControl(c.Key("watch-panel-toggle"), iconWatchPanel, onOff(*h.panel, "收起栏", "展开栏"), *h.panel).Label(tl("切换侧栏")).Clicked() {
					*h.panel = !*h.panel
				}
			}
			if a.watchControl(c.Key("watch-full"), onOff(a.fullScreen(), iconShrink, iconExpand), onOff(a.fullScreen(), "退出全屏", "全屏"), false).Clicked() {
				a.toggleFullScreen()
			}
		})
	})
}

// A single popover remembers the last tab used for this video.
type watchSettings struct {
	open bool
	tab  string
}

type watchSettingTab struct {
	label string
	draw  func()
}

func (a *app) watchSettingsButton(c *ui.Context, h watchHUD) {
	sp := a.speedOf(h.source)
	speed := func() {
		for _, s := range speeds {
			if choice(c, fmt.Sprintf("%gx", s), s == sp).Clicked() {
				h.settings.open = false
				a.setSpeed(h.source, s)
			}
		}
	}
	btn := a.drawWatchSettings(c, h.settings, h.volume, []watchSettingTab{
		{"清晰度", h.quality}, {"字幕", h.subtitles}, {"倍速", speed},
	})
	if sp != 1 {
		rate := fmt.Sprintf("%g×", sp)
		btn.Value(rate).Tooltip(tl("播放设置 · " + rate))
	}
}

func (a *app) drawWatchSettings(c *ui.Context, m *watchSettings, volume *bool, tabs []watchSettingTab) ui.Element {
	btn := a.watchControl(c.Key("watch-settings-button"), iconSettings, "播放设置", m.open)
	if btn.Clicked() {
		*volume, m.open = false, !m.open
	}
	barMenu(c, "watch-settings-menu", btn, &m.open, 268, func() {
		current := tabs[0]
		for _, tab := range tabs {
			if tab.label == m.tab {
				current = tab
			}
		}
		ui.Row(c.Key("watch-setting-tabs")).Padding(3).Gap(3).Margin(3, 3, 6, 3).Radius(11).Background(ui.RGBA(0, 0, 0, 0.22)).Children(func() {
			for _, tab := range tabs {
				selected := current.label == tab.label
				b := ui.ButtonBase(c.Key(tab.label)).Grow(1).Basis(0).Height(34).Radius(8).Center().AccessSelected(selected).Label(tl(tab.label))
				if selected || b.Hovered() {
					b.Background(onOff(selected, ui.RGBA(255, 255, 255, 0.22), vid.press))
				}
				b.Children(func() {
					ui.Text(c, tl(tab.label)).FontSize(14).FontWeight(600).TextColor(onOff(selected, white, vid.muted)).SingleLine()
				})
				if b.Clicked() {
					m.tab, current = tab.label, tab
				}
			}
		})
		_, height := c.Size()
		ui.Scroll(c.Key(current.label)).MaxHeight(min(340, max(40, height-120-watchTrackHeight))).Gap(2).AlignItems(ui.Stretch).Children(current.draw)
	})
	return btn
}

func (a *app) toggleMute() {
	if a.volume == 0 {
		a.volume = 0.5
	}
	a.setVolume(a.volume, !a.muted)
}

func (a *app) watchVolume(c *ui.Context, volume *bool, settings *watchSettings) {
	btn := a.watchControl(c.Key("watch-volume"), onOff(a.muted || a.volume == 0, iconMuted, iconVolume), "音量", *volume)
	if btn.Clicked() {
		settings.open, *volume = false, !*volume
	}
	barMenu(c, "watch-volume-menu", btn, volume, 60, func() {
		ui.Text(c, tl(fmt.Sprint(int(math.Round(a.loudness()*100))))).FontSize(12).TextColor(vid.text).AlignSelf(ui.Center).Margin(4, 0)
		const knob, track = 14, 4
		v := onOff(a.muted, 0, a.volume)
		sl := ui.SliderBase(c.Key("watch-volume-slider"), &v, 0, 1).Vertical().Size(knob+12, 110).PaddingY(knob / 2).Step(0.01).
			AlignSelf(ui.Center).Label(tl("音量大小"))
		if sl.Changed() {
			a.setVolume(v, false)
		}
		sl.Draw(func(p *ui.Painter, r ui.Rect) {
			top, foot := r.Y+knob/2, r.Y+r.H-knob/2
			x := r.X + (r.W-track)/2
			y := foot - (foot-top)*float32(v)
			p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, vid.press, track/2)
			p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, white, track/2)
			p.Fill(ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
		})
		if watchIcon(c.Key("watch-mute"), onOff(a.muted, iconMuted, iconVolume), onOff(a.muted, "取消静音", "静音"), false).AlignSelf(ui.Center).Clicked() {
			a.toggleMute()
		}
	})
}

// The retained painter reads the current media clock between view rebuilds.
// Drag position belongs to the individual player so cancellation never seeks.
type watchTimeline struct {
	buffer         bufferedPlayback
	duration       time.Duration
	at             func() time.Duration
	ready, playing bool
	dragging       *bool
	dragAt         *float32
	seek           func(time.Duration)
	chapters       []time.Duration
	chapter        func(time.Duration) string
	marks          []biliSponsorMark
}

func drawPlaybackBuffer(p *ui.Painter, track ui.Rect, buffer bufferedPlayback, at, dur time.Duration, paused bool, alpha float32) {
	if buffer == nil || dur <= 0 {
		return
	}
	end := min(buffer.BufferedUntil(at), dur)
	if paused && end < dur-100*time.Millisecond {
		p.After(500 * time.Millisecond)
	}
	if end > at {
		track.W *= min(1, float32(end)/float32(dur))
		p.Fill(track, mediaBuffered.Alpha(alpha), 0)
	}
}

// The small window only shows a timeline with the buttons visible.
func (t watchTimeline) draw(c *ui.Context) {
	t.drawTrack(c, 1, 1)
}

const watchKnobRadius float32 = 11

// Keep the entire knob inside the window. Compress only the last few
// points at each end so the rest of the track maps directly to the clock.
func watchKnobX(f, w float32) float32 {
	r := min(watchKnobRadius, w/6)
	x := w * f
	return x + max(0, r-x/3) - max(0, r-(w-x)/3)
}

// The inverse mapping gives each endpoint a full radius of landing room.
func watchTrackFraction(x, w float32) float32 {
	r := min(watchKnobRadius, w/6)
	x += max(0, (3*r-(w-x))/2) - max(0, (3*r-x)/2)
	return min(1, max(0, x/max(1, w)))
}

// Cache the light falloff once. A diffuse violet glow and narrow, crossing
// streaks brighten to white where they meet. There is no hard outer edge.
var watchGlint = sync.OnceValue(func() *ui.Bitmap {
	const size = 192
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for j := range size {
		for i := range size {
			x := (float64(i)+0.5)*2/size - 1
			y := (float64(j)+0.5)*2/size - 1
			r2 := x*x + y*y
			glow := 0.40*math.Exp(-10*r2) + 0.65*math.Exp(-85*r2)
			rays := math.Exp(-4*x*x-1600*y*y) + math.Exp(-1600*x*x-4*y*y)
			light := min(1, glow+0.78*rays)
			img.SetNRGBA(i, j, color.NRGBA{R: uint8(145 + 110*light), G: uint8(144 + 111*light), B: 255, A: uint8(255 * light)})
		}
	}
	return ui.NewBitmap(img)
})

// Play once on entry or a new grab. Moving along the track never restarts
// the pulse, and a press during the initial flare lets it finish.
func watchGlintPulse(bar ui.Element, hot, dragging bool) float32 {
	type trigger struct {
		hot, dragging bool
		run           uint64
	}
	state := ui.Local(bar, "glint", func() trigger { return trigger{} })
	if (hot && !state.hot || dragging && !state.dragging) && bar.Settled("flare") {
		state.run++
	}
	state.hot, state.dragging = hot, dragging
	if state.run == 0 {
		return 0
	}
	return bar.Keyframes("flare", []ui.Keyframe{
		{Value: 0},
		{At: 210 * time.Millisecond, Value: 1, Ease: smoothstep},
		{At: 620 * time.Millisecond, Value: 0, Ease: smoothstep},
	}, ui.KeyframeOptions{Run: state.run})
}

func drawWatchGlint(p *ui.Painter, track ui.Rect, f, alpha, pulse float32) {
	x := track.X + watchKnobX(f, track.W)
	if p.Preferences().ReduceTransparency {
		p.Fill(ui.Rect{X: x - 1, Y: track.Y - 4, W: 2, H: track.H + 8}, white.Alpha(alpha), 1)
		return
	}
	// Expand both edges of the stroke by the same number of device pixels.
	// This keeps the light centered even as the renderer rounds its bounds.
	pad := float32(math.Round(float64((11+9*pulse)*p.Scale()))) / p.Scale()
	size := track.H + 2*pad
	dst := ui.Rect{X: x - size/2, Y: track.Y - pad, W: size, H: size}
	p.ImageRegion(watchGlint(), ui.Rect{}, dst, ui.ImageOptions{Tint: white.Alpha(0.82 * alpha)})
}

func (t watchTimeline) drawTrack(c *ui.Context, alpha float32, speed float64) ui.Element {
	bar := ui.Box(c.Key("watch-progress")).Height(watchTrackHeight).Cursor(ui.CursorPointer).
		Label(tl(onOff(alpha > 0, "进度", "迷你进度条")))
	w := bar.Bounds().W
	// Preserve the grab point when picking up the knob off-center.
	// Release that offset near the edges so either end is always reachable.
	type grip struct{ pointer, position float32 }
	grab := ui.Local(bar, "grab", func() grip { return grip{} })
	drag := func(x float32) float32 {
		f := watchTrackFraction(x, w)
		// Interpolate on either side of the initial grab, including the
		// exact endpoints even if the mouse leaves the window.
		if f == 0 || f == 1 || grab.pointer == grab.position {
			return f
		}
		if f < grab.pointer {
			return grab.position * (f / grab.pointer)
		}
		if f > grab.pointer {
			return grab.position + (1-grab.position)*((f-grab.pointer)/(1-grab.pointer))
		}
		return grab.position
	}
	canSeek := t.ready && t.duration > 0 && w > 0
	nearKnob := func(x float32) (float32, bool) {
		if !canSeek {
			return 0, false
		}
		f := min(1, max(0, float32(t.at())/float32(t.duration)))
		return f, abs32(x-watchKnobX(f, w)) <= watchKnobRadius+2
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && canSeek:
			f := watchTrackFraction(ev.X, w)
			*grab = grip{f, f}
			if pos, hit := nearKnob(ev.X); hit && f > 0 && f < 1 {
				grab.position = pos
			}
			*t.dragging, *t.dragAt = true, grab.position
		case ev.Kind == ui.InputPointerMove && *t.dragging:
			*t.dragAt = drag(ev.X)
		case ev.Kind == ui.InputPointerUp && *t.dragging:
			*t.dragging = false
			if !ev.Canceled && canSeek {
				t.seek(time.Duration(float64(t.duration) * float64(drag(ev.X))))
			}
		default:
			return false
		}
		return true
	})
	px, _, over := bar.PointerPosition()
	hot := over || *t.dragging
	pointer := watchTrackFraction(px, w)
	if *t.dragging {
		pointer = *t.dragAt
		bar.Cursor(ui.CursorGrabbing)
	} else if over {
		if _, hit := nearKnob(px); hit {
			bar.Cursor(ui.CursorGrab)
		}
	}
	emphasis := bar.AnimateTo("scrub", onOff[float32](hot, 1, 0), ui.Animation{Duration: 160 * time.Millisecond, Ease: smoothstep})
	var pulse float32
	if canSeek && !c.Preferences().ReduceTransparency {
		pulse = watchGlintPulse(bar, hot, *t.dragging)
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		f := float32(0)
		var pos time.Duration
		if t.duration > 0 {
			pos = t.at()
		}
		if *t.dragging {
			f = *t.dragAt
		} else if t.duration > 0 {
			f = min(1, max(0, float32(pos)/float32(t.duration)))
			if t.playing && t.ready {
				// Between interactions only redraw when the tip crosses a pixel.
				var delay time.Duration
				if alpha == 0 {
					delay = miniProgressDelay(r, p.Scale(), pos, t.duration, speed)
				}
				if delay > time.Second/progressFPS {
					p.After(delay)
				} else {
					p.AnimationFrameRate(progressFPS)
				}
			}
		}
		// Center the stroke in the full hit area, leaving room for the glow
		// on both sides even when the controls touch the window edge.
		restHeight := 1 + 1/p.Scale()
		height := restHeight * (1 + alpha)
		y := r.Y + (r.H-height)/2
		track := ui.Rect{X: r.X, Y: y, W: r.W, H: height}
		if alpha > 0 {
			p.Fill(track, watchTrack.Alpha(alpha), 0)
			drawPlaybackBuffer(p, track, t.buffer, pos, t.duration, !t.playing, alpha)
			if hot && pointer > f {
				p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: height}, white.Alpha(0.09*alpha*emphasis), 0)
			}
		}
		played := track
		played.W *= f
		drawPlayedEdge(p, played, alpha)
		if alpha == 0 {
			return
		}
		drawSponsorMarks(p, r, y, height, t.marks, alpha)
		for _, at := range t.chapters {
			if at > 0 && at < t.duration {
				x := r.X + r.W*float32(at)/float32(t.duration)
				p.Fill(ui.Rect{X: x - 1, Y: y, W: 2, H: height}, ui.RGBA(0, 0, 0, 0.62*alpha), 0)
			}
		}
		if t.ready && t.duration > 0 {
			drawWatchGlint(p, track, f, alpha, pulse)
		}
	})
	if hot && t.duration > 0 && w > 0 {
		at := time.Duration(float64(t.duration) * float64(pointer))
		tip := formatClock(at) + " / " + formatClock(t.duration)
		if t.chapter != nil {
			tip = joinMeta(tip, t.chapter(at))
		}
		if name := sponsorMarkAt(t.marks, pointer, w); name != "" {
			tip = joinMeta(tip, tl(name))
		}
		const pad = 10
		textW, _ := c.MeasureText(0, ui.Span{Text: tl(tip), Size: 13, Weight: 600})
		tipW := min(w, 280, float32(math.Ceil(float64(textW)))+2*pad)
		x := max(0, min(w-tipW, watchKnobX(pointer, w)-tipW/2))
		// Follow the track through layout changes without moving the details
		// or intercepting a drag over the label.
		bar.Children(func() {
			anchor := ui.Box(c.Key("watch-tip-anchor")).Absolute().Left(x).Top(watchTrackHeight/2 + watchTipGap).
				Width(tipW).Height(0).PassThrough()
			ui.Overlay(c, func() {
				ui.Box(c.Key("watch-tip")).AttachTo(anchor, ui.AnchorBottom, ui.AnchorTop).
					Width(tipW).Height(watchTipHeight).PaddingX(pad).Radius(7).Center().
					Background(ui.RGBA(20, 20, 24, 0.88)).PassThrough().Children(func() {
					ui.Text(c, tl(tip)).FontSize(13).FontWeight(600).TextColor(white).SingleLine().PassThrough()
				})
			})
		})
	}
	return bar
}
