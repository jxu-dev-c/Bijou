package app

import (
	"fmt"
	"image"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	watchTarget      = 32
	watchTrackHeight = 28
	watchGlassBorder = 0.5
	watchGlassPad    = 1.5
	watchGlassHeight = watchTarget + 2*(watchGlassPad+watchGlassBorder)
	// Keep subtitles and the hover region aligned with the full control strip.
	watchBarInset = watchGlassHeight + watchTrackHeight + 12 + 4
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

// Theater has no window toolbar. Its top edge stays draggable after the
// controls fade out, and the exit button has the same behavior on every site.
func (a *app) watchTheaterTop(c *ui.Context, title string, alpha float32, active bool) bool {
	if !a.theater {
		return false
	}
	if !a.fullScreen() {
		ui.Box(c.Key("watch-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
	}
	if a.clear || alpha <= 0.01 && !active {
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
		exit := watchIcon(c.Key("watch-exit"), iconBack, "退出剧场模式", false)
		hovered = exit.Hovered()
		if exit.Clicked() {
			a.setFullScreen(false)
			if a.ytPlaying() {
				a.ytTheater = false
			}
		}
		home := a.playerHomeButton(c, white)
		hovered = hovered || home.Hovered()
		ui.Text(c, tl(title)).FontSize(15).FontWeight(600).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
	})
	return hovered
}

// Keep a quiet indication of progress in the window when the controls hide.
// Theater, picture-in-picture and clear mode leave the picture unobstructed.
func (a *app) watchMiniProgress(c *ui.Context, vp videoPlayer, at func() time.Duration, dur time.Duration, paused bool, alpha float32) {
	if a.theater || a.clear || a.pipOn || vp == nil || dur <= 0 || alpha >= 0.99 {
		return
	}
	ui.Box(c.Key("watch-mini-progress")).Absolute().Left(a.pictureInset).Right(a.pictureInset).Bottom(0).Height(2).
		Opacity(1 - alpha).PassThrough().Label(tl("迷你进度条")).Draw(func(p *ui.Painter, r ui.Rect) {
		pos := at()
		f := max(0, min(1, float32(pos)/float32(dur)))
		// Faint but for what has played: it is on the picture's edge, which a
		// line all along it would draw (ambient).
		p.Fill(r, mediaTrack.Alpha(0.3), 0)
		loaded := drawPlaybackBuffer(p, r, playbackBuffer(vp), pos, dur, paused, white.Alpha(0.35))
		if !paused {
			// Fill snaps both edges to device pixels. With no moving buffer
			// edge, only the next half-pixel crossing can change this bar.
			delay := miniProgressDelay(r, p.Scale(), pos, dur, a.rateOf(a.mode))
			if loaded && delay > time.Second/progressFPS {
				p.After(delay)
			} else {
				p.AnimationFrameRate(progressFPS)
			}
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * f, H: r.H}, white, 0)
	})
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
	source                                          appMode
	paused, live                                    bool
	width, alpha                                    float32
	active                                          bool
	panel, volume, speed                            *bool
	toggle, subtitle, settings, closeMenus, handoff func()
	danmaku                                         func(play ui.Element)
	vp                                              videoPlayer
	step                                            func(int)
	prev, next                                      bool
	timeline                                        watchTimeline
}

func watchControlBackground(c *ui.Context) ui.Color {
	if c.Preferences().ReduceTransparency {
		return ui.RGB(36, 36, 39)
	}
	return ui.RGBA(22, 22, 26, 0.78)
}

// watchScrim darkens the picture under the controls at its bottom. In the
// window the picture goes on past its edges (ambient), so there it ends before
// them: a line of it would be a frame again. The buttons and the track have
// their own dark backing, so little does.
func (a *app) watchScrim(bar ui.Element) {
	if a.theater || a.fullScreen() {
		bar.LinearGradient(mediaBottomFade)
		return
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		const side = watchScrimPixels / 2
		img, w, h := watchScrimImage(), min(watchScrimEdge, r.W/2), float32(watchScrimPixels-1)
		p.ImageRegion(img, ui.Rect{X: 0.5, Y: 0.5, W: side, H: h}, ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, ui.ImageOptions{})
		p.ImageRegion(img, ui.Rect{X: side, Y: 0.5, W: 1, H: h}, ui.Rect{X: r.X + w, Y: r.Y, W: r.W - 2*w, H: r.H}, ui.ImageOptions{})
		p.ImageRegion(img, ui.Rect{X: side + 0.5, Y: 0.5, W: side, H: h}, ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}, ui.ImageOptions{})
	})
}

const (
	watchScrimPixels         = 65
	watchScrimEdge   float32 = 72 // how long it takes to end at the sides
)

// watchScrimImage is dark in its middle and clear at its edges.
var watchScrimImage = sync.OnceValue(func() *ui.Bitmap {
	const n = watchScrimPixels
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		v := float32(y) / (n - 1)
		dark := 0.4 * smoothstep(min(1, v/0.32)) * smoothstep(min(1, (1-v)/0.4))
		for x := range n {
			u := 1 - abs32(float32(x)/(n-1)*2-1)
			img.Pix[img.PixOffset(x, y)+3] = uint8(dark*smoothstep(min(1, u))*255 + 0.5)
		}
	}
	return ui.NewBitmap(img)
})

func watchGlass(c *ui.Context) ui.Element {
	return ui.Row(c).Height(watchGlassHeight).Padding(watchGlassPad).Radius(watchGlassHeight/2).Gap(2).AlignItems(ui.Center).
		Background(watchControlBackground(c)).Border(watchGlassBorder, ui.RGBA(255, 255, 255, 0.14))
}

func watchIcon(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	b := iconButton(c, icon, iconLG, white, label).Size(watchTarget, watchTarget).FocusRing(true).Tooltip(tl(label))
	if active {
		b.Background(ui.RGBA(255, 255, 255, 0.2))
	}
	return b
}

func (a *app) watchControls(c *ui.Context, h watchHUD) {
	col := ui.Column(c.Key("watch-controls")).Absolute().Left(0).Right(0).Bottom(0).Padding(22, 0, 12, 0).
		Opacity(h.alpha).ZIndex(16)
	a.watchScrim(col)
	if !h.active {
		col.PassThrough()
	}
	col.Children(func() {
		if !h.live {
			h.timeline.draw(c)
		}
		ui.Row(c).PaddingX(14).Gap(8).AlignItems(ui.Center).Children(func() {
			var play ui.Element
			watchGlass(c).Children(func() {
				play = watchIcon(c.Key("watch-play"), onOff(h.paused, iconPlay, iconPause), onOff(h.paused, "播放", "暂停"), false)
				if play.Clicked() {
					h.toggle()
				}
				if h.step != nil && h.width >= 690 {
					if watchIcon(c.Key("watch-prev"), iconBack, "上一集", false).Disabled(!h.prev).Clicked() {
						h.step(-1)
					}
					if watchIcon(c.Key("watch-next"), iconNext, "下一集", false).Disabled(!h.next).Clicked() {
						h.step(1)
					}
				}
				a.watchVolume(c, h)
			})
			if h.live {
				ui.Text(c, tl("直播")).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
			} else if h.danmaku != nil && h.width >= 410 {
				watchGlass(c).Width(300).Shrink(1).MinWidth(0).Children(func() { h.danmaku(play) })
			}
			ui.Spacer(c)
			watchGlass(c).Children(func() {
				if h.subtitle != nil && h.width >= 380 {
					h.subtitle()
				}
				if !h.live && h.width >= 470 {
					a.watchSpeed(c, h)
				}
				if h.settings != nil && h.width >= 350 {
					h.settings()
				}
				// Leave room for the panel and fit controls in a narrow theater.
				if a.ext.showInVideos && h.width >= 690 && h.handoff != nil && (!a.theater || h.width >= 780) {
					if player, ok := a.extPlayer(); ok {
						label := "用 " + player.Name + " 打开"
						if watchIcon(c.Key("watch-output"), iconSpark, label, false).Tooltip(tl(label + "（超分、插帧在 设置 → 通用）")).Clicked() {
							h.handoff()
						}
					}
				}
				if h.source == modeBili && h.width >= 595 && watchIcon(c.Key("watch-pip"), iconPip, onOff(a.pipOn, "关闭小窗", "小窗"), a.pipOn).Clicked() {
					a.setPip(!a.pipOn)
				}
				if a.theater && !a.fullScreen() {
					if h.width >= 710 {
						w, _ := a.roomSize(c)
						if fit := a.fitFor(c, h.vp, h.width, 600, a.drawerPanel(h.panel, sideW(w))); fit != nil &&
							watchIcon(c.Key("watch-fit"), iconFitVideo, "去黑边：窗口贴合视频比例", false).Clicked() {
							a.fitWindow(c.Zoom(), fit)
						}
					}
					if watchIcon(c.Key("watch-panel-toggle"), iconWatchPanel, onOff(*h.panel, "收起栏", "展开栏"), *h.panel).Label(tl("切换侧栏")).Clicked() {
						*h.panel = !*h.panel
					}
				}
				if watchIcon(c.Key("watch-theater"), onOff(a.theater, iconTheaterExit, iconTheater), onOff(a.theater, "退出剧场", "剧场"), false).Clicked() {
					a.toggleTheater()
				}
				if watchIcon(c.Key("watch-full"), onOff(a.fullScreen(), iconShrink, iconExpand), onOff(a.fullScreen(), "退出全屏", "全屏"), false).Clicked() {
					a.toggleFullScreen()
				}
			})
		})
	})
}

// Bilibili groups captions and quality in a single popover.
// Captions remain available on trailers and single-stream sources.
type watchSettings struct {
	open, subtitles bool
}

func (m *watchSettings) draw(c *ui.Context, closeMenus, quality, subtitles func()) {
	btn := watchIcon(c.Key("watch-settings-button"), iconSettings, "播放设置", m.open)
	if btn.Clicked() {
		open := !m.open
		closeMenus()
		m.open = open
	}
	panel := barMenu(c, "watch-settings-menu", btn, &m.open, 244, func() {
		if quality != nil {
			ui.Row(c.Key("watch-setting-tabs")).Padding(3).Gap(3).Margin(3, 3, 6, 3).Radius(11).Background(ui.RGBA(0, 0, 0, 0.22)).Children(func() {
				for i, label := range []string{"清晰度", "字幕"} {
					selected := m.subtitles == (i == 1)
					tab := ui.ButtonBase(c.Key(label)).Grow(1).Basis(0).Height(34).Radius(8).Center().AccessSelected(selected).Label(tl(label))
					if selected || tab.Hovered() {
						tab.Background(onOff(selected, ui.RGBA(255, 255, 255, 0.22), vid.press))
					}
					tab.Children(func() {
						ui.Text(c, tl(label)).FontSize(14).FontWeight(600).TextColor(onOff(selected, white, vid.muted)).SingleLine()
					})
					if tab.Clicked() {
						m.subtitles = i == 1
					}
				}
			})
		}
		captions := quality == nil || m.subtitles
		ui.Scroll(c.Key(onOff(captions, "watch-caption-options", "watch-quality-options"))).MaxHeight(274).Gap(2).AlignItems(ui.Stretch).Children(onOff(captions, subtitles, quality))
	})
	if m.open {
		panel.Margin(0, 0, watchTrackHeight+8, 0)
	}
}

func (a *app) watchSpeed(c *ui.Context, h watchHUD) {
	sp := a.speedOf(h.source)
	label := fmt.Sprintf("%g×", sp)
	btn := ui.ButtonBase(c.Key("watch-speed")).MinWidth(watchTarget).Height(watchTarget).PaddingX(7).
		Radius(watchTarget / 2).Center().Label(tl("倍速")).Value(label).Tooltip(tl("倍速"))
	if btn.Hovered() || *h.speed {
		btn.Background(vid.press)
	}
	btn.Children(func() {
		if sp == 1 {
			// A square 1× mark keeps all four insets equal on every system font.
			ui.Icon(c, iconNormalSpeed).Size(iconLG, iconLG).TextColor(white)
			return
		}
		// Center the digits optically and align the multiplication sign to their height.
		ui.Text(c, tl(label)).FontSize(14).FontWeight(600).FontFeatures("case").TextColor(white).SingleLine().Translate(0.25, -0.5)
	})
	if btn.Clicked() {
		open := !*h.speed
		h.closeMenus()
		*h.speed = open
	}
	barMenu(c, "watch-speed-menu", btn, h.speed, 88, func() {
		for _, s := range speeds {
			if choice(c, fmt.Sprintf("%gx", s), s == sp).Clicked() {
				*h.speed = false
				a.setSpeed(h.source, s)
			}
		}
	})
}

func (a *app) toggleMute() {
	if a.volume == 0 {
		a.volume = 0.5
	}
	a.setVolume(a.volume, !a.muted)
}

func (a *app) watchVolume(c *ui.Context, h watchHUD) {
	btn := watchIcon(c.Key("watch-volume"), onOff(a.muted || a.volume == 0, iconMuted, iconVolume), "音量", *h.volume)
	if btn.Clicked() {
		open := !*h.volume
		h.closeMenus()
		*h.volume = open
	}
	barMenu(c, "watch-volume-menu", btn, h.volume, 60, func() {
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

// The edge separates the track from both the white picture and its fade.
func drawMediaTrack(p *ui.Painter, x, y, width, height float32) {
	p.Fill(ui.Rect{X: x - 1, Y: y - 1, W: width + 2, H: height + 2}, ui.RGBA(0, 0, 0, 0.82), height/2+1)
	p.Fill(ui.Rect{X: x, Y: y, W: width, H: height}, mediaTrack, height/2)
}

func drawPlaybackBuffer(p *ui.Painter, track ui.Rect, buffer bufferedPlayback, at, dur time.Duration, paused bool, color ui.Color) (fullyBuffered bool) {
	if buffer == nil || dur <= 0 {
		return true
	}
	end := min(buffer.BufferedUntil(at), dur)
	if paused && end < dur-100*time.Millisecond {
		p.After(500 * time.Millisecond)
	}
	if end > at {
		track.W *= float32(end) / float32(dur)
		p.Fill(track, color, track.H/2)
	}
	return end == dur
}

func (t watchTimeline) draw(c *ui.Context) {
	bar := ui.Box(c.Key("watch-progress")).Height(watchTrackHeight).Margin(0, 18).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 { return min(1, max(0, x/max(1, w))) }
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && t.ready && t.duration > 0 && w > 0:
			*t.dragging, *t.dragAt = true, frac(ev.X)
		case ev.Kind == ui.InputPointerMove && *t.dragging:
			*t.dragAt = frac(ev.X)
		case ev.Kind == ui.InputPointerUp && *t.dragging:
			*t.dragging = false
			if !ev.Canceled && t.ready {
				t.seek(time.Duration(float64(t.duration) * float64(frac(ev.X))))
			}
		default:
			return false
		}
		return true
	})
	px, _, over := bar.PointerPosition()
	hot := over || *t.dragging
	pointer := onOff(*t.dragging, *t.dragAt, frac(px))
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
				p.AnimationFrameRate(progressFPS)
			}
		}
		height := onOff[float32](hot, 6, 4)
		y := r.Y + (r.H-height)/2
		drawMediaTrack(p, r.X, y, r.W, height)
		drawPlaybackBuffer(p, ui.Rect{X: r.X, Y: y, W: r.W, H: height}, t.buffer, pos, t.duration, !t.playing, mediaBuffered)
		if hot && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: height}, ui.RGBA(255, 255, 255, 0.36), height/2)
		}
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: height}, white, height/2)
		drawSponsorMarks(p, r, y, height, t.marks)
		for _, at := range t.chapters {
			if at > 0 && at < t.duration {
				x := r.X + r.W*float32(at)/float32(t.duration)
				p.Fill(ui.Rect{X: x - 1.5, Y: y, W: 3, H: height}, ui.RGBA(0, 0, 0, 0.75), 1)
			}
		}
		if hot {
			p.Fill(ui.Rect{X: r.X + r.W*f - 6, Y: r.Y + r.H/2 - 6, W: 12, H: 12}, white, 6)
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
		tipW := min(w, 280, max(116, float32(len([]rune(tip))*9+24)))
		x := max(0, min(w-tipW, w*pointer-tipW/2))
		bar.Children(func() {
			ui.Box(c.Key("watch-tip")).Absolute().Bottom(watchTrackHeight).Left(x).Width(tipW).Height(32).PaddingX(9).Radius(9).Center().
				Background(ui.RGBA(20, 20, 24, 0.88)).PassThrough().Children(func() {
				ui.Text(c, tl(tip)).FontSize(14).FontWeight(600).TextColor(white).SingleLine()
			})
		})
	}
}
