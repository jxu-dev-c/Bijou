package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	watchTarget      = iconLG + 16
	watchGroupPad    = 4
	watchGroupGap    = 2
	watchTrackHeight = 28
	// Keep subtitles and the hover region aligned with the full control strip.
	watchBarInset = panelBarH + watchTrackHeight + 12 + 4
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
	back := watchIcon(c.Key("watch-exit"), iconBack, "返回", false)
	if back.Clicked() {
		a.setFullScreen(false)
		if a.ytPlaying() {
			a.ytTheater = false
		}
	}
	return back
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
		ui.Text(c, tl(title)).FontSize(15).FontWeight(600).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
	})
	return hovered
}

// The stage reports playback after updating its controls. The page decides
// where the light belongs, including outside the clipped video.
type watchProgress struct {
	vp     videoPlayer
	at     func() time.Duration
	dur    time.Duration
	paused bool
	alpha  float32
}

func (a *app) watchMiniProgress(c *ui.Context, progress watchProgress, right, bottom float32) {
	dur := progress.dur
	if a.clear || a.pipOn || progress.vp == nil || dur <= 0 || progress.alpha >= 0.99 || a.mainVideo.posterAlpha > 0 {
		return
	}
	ui.Box(c.Key("watch-mini-progress")).Absolute().Left(0).Right(right).Bottom(bottom).Height(2).
		Opacity(1 - progress.alpha).PassThrough().Label(tl("迷你进度条")).Draw(func(p *ui.Painter, r ui.Rect) {
		pos := progress.at()
		if !progress.paused {
			// Redraw when the edge reaches the next device pixel.
			delay := miniProgressDelay(r, p.Scale(), pos, dur, a.rateOf(a.mode))
			if delay > time.Second/progressFPS {
				p.After(delay)
			} else {
				p.AnimationFrameRate(progressFPS)
			}
		}
		r.W *= min(1, max(0, float32(pos)/float32(dur)))
		if r.W <= 0 {
			return
		}
		if p.Preferences().ReduceTransparency {
			p.Fill(r, bijouAccentDark, 0)
			return
		}
		// Scatter more light into the blurred surround below than into the video.
		r.Y++
		r.H = 1
		p.Shadow(r, 0, 0, 4, 20, 6, bijouAccentDark.Alpha(0.38))
		p.Shadow(r, 0, 0, 1, 7, 2, watchGlow.Alpha(0.52))
		p.FillGradient(r, ui.LinearGradient{Angle: 90, From: watchGlow.Alpha(0.58), To: mediaProgress.Alpha(0.86)}, 0)
		tip := min(r.W, 48)
		p.FillGradient(ui.Rect{X: r.X + r.W - tip, Y: r.Y, W: tip, H: r.H},
			ui.LinearGradient{Angle: 90, From: white.Alpha(0), To: white.Alpha(0.92)}, 0)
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
	source                              appMode
	paused                              bool
	width, alpha                        float32
	active                              bool
	panel, volume                       *bool
	toggle, quality, subtitles, handoff func()
	settings                            *watchSettings
	danmaku                             func(play ui.Element)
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
	b := iconButton(c, icon, iconLG, pal.text, label).FocusRing(true).Tooltip(tl(label))
	if active {
		b.Background(ui.RGBA(255, 255, 255, 0.2))
	}
	return b
}

func (a *app) watchControls(c *ui.Context, h watchHUD) {
	col := ui.Column(c.Key("watch-controls")).Absolute().Left(0).Right(0).Bottom(0).Padding(22, 0, 12, 0).
		Opacity(h.alpha).ZIndex(16)
	if !h.active {
		col.PassThrough()
	}
	col.Children(func() {
		if a.mainVideo.posterAlpha < 1 {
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
				a.watchVolume(c, h.volume, h.settings)
			})
			if h.danmaku != nil && h.width >= 410 {
				watchGlass(c).Width(300).Shrink(1).MinWidth(0).Children(func() { h.danmaku(play) })
			}
			ui.Spacer(c)
			watchGlass(c).Children(func() {
				if h.width >= 350 {
					a.watchSettingsButton(c, h)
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
						w, _ := c.Size()
						if fit := a.fitFor(c, h.vp, h.width, 600, a.drawerPanel(h.panel, sideW(w))); fit != nil &&
							watchIcon(c.Key("watch-fit"), iconFitVideo, "去黑边：窗口贴合视频比例", false).Clicked() {
							a.fitWindow(c.Zoom(), fit)
						}
					}
					if watchIcon(c.Key("watch-panel-toggle"), iconWatchPanel, onOff(*h.panel, "收起栏", "展开栏"), *h.panel).Label(tl("切换侧栏")).Clicked() {
						*h.panel = !*h.panel
					}
				}
				if watchIcon(c.Key("watch-full"), onOff(a.fullScreen(), iconShrink, iconExpand), onOff(a.fullScreen(), "退出全屏", "全屏"), false).Clicked() {
					a.toggleFullScreen()
				}
			})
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
	btn := h.settings.draw(c, h.volume, watchTrackHeight, []watchSettingTab{
		{"清晰度", h.quality}, {"字幕", h.subtitles}, {"倍速", speed},
	})
	if sp != 1 {
		rate := fmt.Sprintf("%g×", sp)
		btn.Value(rate).Tooltip(tl("播放设置 · " + rate))
	}
}

func (m *watchSettings) draw(c *ui.Context, volume *bool, trackHeight float32, tabs []watchSettingTab) ui.Element {
	btn := watchIcon(c.Key("watch-settings-button"), iconSettings, "播放设置", m.open)
	if btn.Clicked() {
		*volume, m.open = false, !m.open
	}
	panel := barMenu(c, "watch-settings-menu", btn, &m.open, 268, func() {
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
		ui.Scroll(c.Key(current.label)).MaxHeight(min(340, max(40, height-120-trackHeight))).Gap(2).AlignItems(ui.Stretch).Children(current.draw)
	})
	if m.open {
		panel.Margin(0, 0, trackHeight+8, 0)
	}
	return btn
}

func (a *app) toggleMute() {
	if a.volume == 0 {
		a.volume = 0.5
	}
	a.setVolume(a.volume, !a.muted)
}

func (a *app) watchVolume(c *ui.Context, volume *bool, settings *watchSettings) {
	btn := watchIcon(c.Key("watch-volume"), onOff(a.muted || a.volume == 0, iconMuted, iconVolume), "音量", *volume)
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

func drawPlaybackBuffer(p *ui.Painter, track ui.Rect, buffer bufferedPlayback, at, dur time.Duration, paused bool) {
	if buffer == nil || dur <= 0 {
		return
	}
	end := min(buffer.BufferedUntil(at), dur)
	if paused && end < dur-100*time.Millisecond {
		p.After(500 * time.Millisecond)
	}
	if end > at {
		track.W *= min(1, float32(end)/float32(dur))
		p.Fill(track, mediaBuffered, track.H/2)
	}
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
	emphasis := bar.AnimateTo("scrub", onOff[float32](hot, 1, 0), ui.Animation{Duration: 140 * time.Millisecond})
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
		height := 6 + 4*emphasis
		y := r.Y + (r.H-height)/2
		track := ui.Rect{X: r.X, Y: y, W: r.W, H: height}
		// Keep both the buffered and empty portions legible on a white frame.
		p.Shadow(track, height/2, 0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.4))
		p.Fill(track, watchTrack, height/2)
		drawPlaybackBuffer(p, track, t.buffer, pos, t.duration, !t.playing)
		if hot && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: height}, white.Alpha(0.12), height/2)
		}
		if f > 0 {
			played := ui.Rect{X: r.X, Y: y, W: r.W * f, H: height}
			p.FillGradient(played, ui.LinearGradient{Angle: 90, From: mediaProgress, To: white}, height/2)
		}
		drawSponsorMarks(p, r, y, height, t.marks)
		for _, at := range t.chapters {
			if at > 0 && at < t.duration {
				x := r.X + r.W*float32(at)/float32(t.duration)
				p.Fill(ui.Rect{X: x - 1.5, Y: y, W: 3, H: height}, ui.RGBA(0, 0, 0, 0.75), 1)
			}
		}
		if emphasis > 0 {
			thumb := ui.Rect{X: r.X + r.W*f - 4, Y: r.Y + r.H/2 - 9, W: 8, H: 18}
			p.Shadow(thumb, 4, 0, 1, 4, 1, ui.RGBA(0, 0, 0, 0.48*emphasis))
			p.Fill(thumb, white.Alpha(emphasis), 4)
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
