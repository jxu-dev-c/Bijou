package app

import (
	"fmt"
	"log"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	// barGutter is the room a scroll keeps clear for its bar, which MyGo
	// draws over the content 3 to 9 DIPs in from the edge: a list whose rows
	// keep this much clear themselves needs none.
	barGutter    = 12
	topBarHeight = 56
	// trafficLights is from macOS's window buttons to the window's edges.
	trafficLights = 20
)

// pal is the window's colors, light or dark as the user chose (a.view sets
// it as each frame starts); vid is what sits over a video, always pure cinema dark.
var pal, vid = darkPal, palette{
	dark:     true,
	bg:       ui.Hex("#000000"),
	raised:   ui.Hex("#1c1c1e"),
	popover:  ui.Hex("#2c2c2e"),
	well:     ui.Hex("#1c1c1e"),
	text:     ui.RGBA(255, 255, 255, 0.92),
	muted:    ui.RGBA(255, 255, 255, 0.60),
	faint:    ui.RGBA(255, 255, 255, 0.36),
	strong:   white,
	hairline: ui.RGBA(255, 255, 255, 0.10),
	hover:    ui.RGBA(255, 255, 255, 0.08),
	press:    ui.RGBA(255, 255, 255, 0.14),
	accent:   bijouAccentDark,
}

var appFont = func() string {
	if runtime.GOOS == "darwin" {
		return "system-ui"
	}
	return "MiSans, system-ui, Microsoft YaHei UI"
}()

var (
	white     = ui.RGB(255, 255, 255)
	baseDark  = *ui.DarkTheme()
	baseLight = *ui.LightTheme()
)

func (a *app) view(c *ui.Context) {
	defer a.publishNow()
	pal = paletteFor(a.orbitIsDark(), a.mode)
	if a.immersed() {
		pal = immersedPalette(a.mode)
		pal.flat = runtime.GOOS == "darwin" && !a.theater && !a.fullScreen()
	}
	t := onOff(pal.dark, baseDark, baseLight)
	t.Background, t.Text, t.TextMuted = ui.Color{}, pal.text, pal.muted
	if a.win != nil && a.winBg != pal.bgHex { // what shows as the window resizes, before a frame
		a.winBg = pal.bgHex
		a.win.SetBackgroundColor(pal.bgHex)
	}
	c.SetZoom(a.fitZoom())
	a.syncMinSize(c)
	a.winW, _ = a.roomSize(c)
	a.mainVideo.sidebarW = onOff(a.sidebarExpanded() && c.Vibrancy() && !c.Preferences().ReduceTransparency, bijouSidebarWidth, float32(0))
	pageTop := a.currentPage()
	blocked := a.pageBlocked()
	a.mainVideo.begin(a.win)
	a.videoRotation.show(a.rotationVideo())
	a.mainVideo.rotation = &a.videoRotation
	defer a.mainVideo.end()
	a.mainVideo.off = a.hideVideo() || !a.showsPlayer()
	if a.dragTrack.on && !a.split.on { // the drop zone goes over the picture, which would hide it
		a.mainVideo.off = true
	}
	a.syncAwake()
	t.Accent, t.AccentText = pal.accent, white
	t.Inverse, t.InverseText = onOff(pal.dark, white, ui.Hex("#11141e")), onOff(pal.dark, ui.Hex("#11141e"), white) // toasts': by default the text is the Background, clear here
	t.Selection = pal.accent.Alpha(0.35)
	t.Font = appFont
	c.SetTheme(&t)
	defer a.sweepModeImages(a.onPage(pageHub) || a.homeTab() != homeNone || a.favoritesOpen())
	defer a.saveSettings()

	biliSearchFocused := a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox)
	biliPlayerInputFocused := a.mode == modeBili && a.bili != nil &&
		((a.bili.player != nil && (c.Focused(a.bili.player.dmInputBox) || c.Focused(a.bili.player.cmInputBox))) ||
			(a.bili.live != nil && c.Focused(a.bili.live.chatBox)))
	ytSearchFocused := a.mode == modeYouTube && a.yt != nil && c.Focused(a.yt.searchBox)
	ytPlayerInputFocused := a.mode == modeYouTube && a.yt != nil && a.yt.player != nil && c.Focused(a.yt.player.cmInputBox)
	textFocused := c.Focused(a.chat.field) || biliSearchFocused || biliPlayerInputFocused || ytSearchFocused || ytPlayerInputFocused
	showHome := a.bijouHomeOpen && !a.split.on && !a.theater
	playerBlocked := blocked || textFocused || showHome
	a.playerKeys(c, playerBlocked) // platform defaults precede window defaults (M and T)
	if !blocked && !textFocused {
		c.OnShortcut(ui.Cmd, ui.Key1, func() { a.switchMode(modeBili) })
		c.OnShortcut(ui.Cmd, ui.Key2, func() { a.switchMode(modeYouTube) })
		for _, k := range a.bound(actCycleMode).combos {
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.cycleMode()
				}
			})
		}
		for _, k := range a.bound(actSplit).combos { // 分屏 (#288)
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.splitKey()
				}
			})
		}
	}
	c.OnShortcut(0, ui.KeyEscape, a.escape)
	// A mouse's back button goes back, after the player's keys: bound to an
	// action there (#331), the first shortcut registered takes it.
	if a.keyRec == nil { // the recorder consumes the button itself
		c.OnShortcut(0, ui.KeyBack, a.escape)
	}
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyT, func() {
		if !c.ShortcutRepeated() {
			a.toggleAlwaysOnTop()
		}
	})
	c.OnWindowShortcut(sidebarShortcut(runtime.GOOS), ui.KeyS, func() {
		if !c.ShortcutRepeated() {
			a.toggleSidebar()
		}
	})
	c.OnWindowShortcut(ui.Cmd, ui.KeyJ, func() {
		if !c.ShortcutRepeated() {
			a.chatKey()
		}
	})
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, func() { a.pickSeeThrough(a.seeThrough - 0.1) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, func() { a.pickSeeThrough(a.seeThrough + 0.1) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyEqual, func() { a.stepZoom(1) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { a.stepZoom(1) }) // ⌘+ where + takes Shift
	c.OnWindowShortcut(ui.Cmd, ui.KeyMinus, func() { a.stepZoom(-1) })
	c.OnWindowShortcut(ui.Cmd, ui.Key0, func() { a.stepZoom(0) })
	root := ui.Box(c).Fill()
	if pageTop == 0 {
		a.dragTrack.watch(root)
		if !a.split.on { // else each pane has its own
			a.agentObserve(root, func() appMode { return a.mode })
		}
	}
	if toggle := a.playPause(playerBlocked); toggle != nil {
		// 播放/暂停 works wherever the focus is, as in MySpotify: on the box
		// around everything it comes before a button the pointer focused,
		// which would take Space as a click; on the window, as nothing has
		// the focus.
		for _, k := range a.bound(actPlayPause).combos {
			root.OnShortcut(k.mods, k.key, func() { a.agentInput(a.mode); toggle() })
			a.playerKey(c, k.mods, k.key, toggle)
		}
	}
	content := func() {
		if tab := a.homeTab(); tab != homeNone && !a.theater {
			a.homeView(c, tab)
			return
		}
		if showHome {
			a.bijouHomeView(c)
			return
		}
		if a.mode == modeBili {
			a.biliView(c)
			return
		}
		if a.mode == modeYouTube {
			a.ytView(c)
			return
		}
	}
	root.Children(func() {
		if contentPage := a.contentPage(); contentPage != 0 {
			a.tickBehindPage(c, a.mode)
			if a.split.on {
				a.splitVideo.begin(a.win)
				a.splitVideo.off = true
				a.splitVideo.end()
				a.tickBehindPage(c, a.split.side)
			}
			a.secondaryView(c, contentPage)
			return
		}
		if a.split.on {
			a.splitView(c, content)
			return
		}
		content()
	})
	if pageTop == 0 {
		if a.split.search { // 副栏搜索 opened the side's picker
			a.split.search = false
			c.Resolve(a.split.picker.searchBox).Focus()
		}
		if a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox) {
			a.biliSearchList(c)
		}
		if a.mode == modeYouTube && a.yt != nil && c.Focused(a.yt.searchBox) {
			a.ytSearchList(c)
		}
		a.scopedSuggestions(c)
		a.brandMenu(c, a.brandMenuLeft())
		px, _, over := root.PointerPosition()
		// The left edge brings back the page's dock while it is away (#331),
		// which 网页全屏 does not draw: the mode dock waits.
		a.edgeDock(c, px, over, a.showsPlayer() && !a.longVideoPlaying() && !blocked && (a.theater || !a.dockAway()))
		a.modeDropZone(c)
		if a.dragTrack.settle() {
			c.Invalidate()
		}
	}
	a.chatView(c)
	if dialog := pageTop.dialog(); dialog != nil && a.onPage(pageTop) {
		dialog(a, c)
	}
	if pageTop != a.currentPage() {
		c.Invalidate()
	}
	a.indicatorElsewhere(c)
	a.settleSpeed(c)
	if a.toast != "" {
		log.Printf("toast: %s", a.toast)
		c.Toast(tl(a.toast))
		a.toast = ""
	}
	for _, t := range a.saveToasts {
		c.AddToast(t)
	}
	a.saveToasts = nil
}

// The search field's room in the top bar, between what is at its left (back
// and the title, or the brand) and the buttons at the right, each as laid out
// the frame before: the buttons are as many and as wide as the mode, the
// login, the update and the OS make them, which no number kept here knows.
const (
	topGap      = 12  // the least between the field and either side
	searchMinW  = 260 // room for the source, editable text and the search button
	searchMaxW  = 460
	searchIconW = 300 // narrower, its 搜索 button an icon alone
)

// searchField is where the search field sits in the window: its left edge
// and width, centered over the content where it has the room, else as wide as
// the room allows, against the buttons at the right.
func (a *app) searchField(c *ui.Context) (left, width float32) {
	w, _ := a.roomSize(c)
	barLeft := a.contentBarLeft()
	pageL := a.pageLeft()
	l, r := a.topLeftEnd, a.topRightX
	if l <= 0 { // not laid out yet: the brand's width
		l = barLeft + 150
	}
	if r <= 0 {
		r = w - 330
	}
	l, r = l+topGap, r-topGap
	mid := pageL + (w-pageL)/2
	if width = min(searchMaxW, 2*min(mid-l, r-mid)); width >= searchMinW {
		return mid - width/2, width
	}
	width = max(0, min(searchMaxW, r-l))
	return r - width, width
}

// topLeftMax is the most the top bar's left group (back and the title) takes,
// so that the search field keeps enough width without forcing the fixed-width
// brand switcher and refresh button to overflow under the search field.
func (a *app) topLeftMax(c *ui.Context) float32 {
	w, _ := a.roomSize(c)
	barLeft := a.contentBarLeft()
	r := a.topRightX
	if r <= 0 {
		r = w - 330
	}
	minSearch := min(float32(searchMinW), max(120, r-barLeft-210))
	return max(80, r-2*topGap-minSearch-barLeft)
}

// measured keeps v, a size laid out last frame that the next one lays out
// by, and has that frame come once it changed.
func measured(c *ui.Context, at *float32, v float32) {
	if *at != v {
		*at = v
		c.Invalidate()
	}
}

// topLeft is the top bar's left group, its right edge measured for the
// search field.
func (a *app) topLeft(c *ui.Context, key string, children func()) {
	g := ui.Row(c.Key(key)).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).MaxWidth(a.topLeftMax(c))
	if b := g.Bounds(); b.W > 0 {
		measured(c, &a.topLeftEnd, b.X+b.W)
	}
	g.Children(children)
}

// searchButton is the field's 搜索, an icon alone in a narrow field.
func searchButton(c *ui.Context, key string, fieldW float32) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(14).Gap(6).AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮")).Radius(0, 10, 10, 0)
	if fieldW > 0 && fieldW < searchMinW {
		b.PaddingX(7)
	}
	if b.Hovered() {
		b.Background(pal.hover)
	}
	return b.Children(func() {
		ui.Icon(c, iconSearch).Size(iconMD, iconMD).TextColor(pal.text)
		if fieldW >= searchIconW {
			ui.Text(c, tl("搜索")).FontSize(13.5).FontWeight(600).TextColor(pal.text)
		}
	})
}

// controlsHideAfter is how long the bottom playback bar stays visible after
// pointer activity or switching to a video before fading out during playback.
const controlsHideAfter = 2500 * time.Millisecond

// inPip is where the main window's player was while 小窗 plays it: the
// cover, dimmed, and a way back.
func (a *app) inPip(c *ui.Context, cover *ui.Bitmap) {
	if cover != nil {
		ui.Image(c, cover).Fill().Fit(ui.Contain).Opacity(0.3)
	}
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(14).Children(func() {
		ui.Icon(c, iconPip).Size(iconDisplay, iconDisplay).TextColor(white)
		ui.Text(c, tl("小窗播放中")).FontSize(15).FontWeight(600).TextColor(white)
		if ui.Button(c.Key("pip-back"), tl("回到这里播放")).Clicked() {
			a.setPip(false)
		}
	})
}

func (a *app) pipView(c *ui.Context) {
	defer a.publishNow()
	var (
		bp *biliPlayer
		lp *biliLivePlayer
	)
	switch {
	case a.biliPlaying() && a.bili.player != nil:
		bp = a.bili.player
	case a.biliLivePlaying() && a.bili.live != nil:
		lp = a.bili.live
	}
	toggle := func() {}
	switch {
	case bp != nil:
		toggle = a.biliTogglePlay
	case lp != nil:
		toggle = a.biliToggleLivePlay
	}
	c.OnShortcut(0, ui.KeyEscape, func() { a.leavePip(); a.redraw() })
	for _, k := range a.bound(actPlayPause).combos {
		a.playerKey(c, k.mods, k.key, func() { toggle(); a.redraw() })
	}
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, func() { a.pickSeeThrough(a.seeThrough - 0.1); a.redraw() })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, func() { a.pickSeeThrough(a.seeThrough + 0.1); a.redraw() })
	t := *ui.DarkTheme()
	t.Background = ui.Color{}
	t.Font = appFont
	c.SetTheme(&t)
	a.syncAwake() // paused here while the main window builds no frame
	a.pipVideo.passInput = true
	a.pipVideo.begin(a.pip)
	defer a.pipVideo.end()
	box := a.agentObserve(ui.Box(c).Fill().DragWindow(), func() appMode { return a.mode })
	if box.WindowDoubleClicked() {
		toggle()
		a.redraw()
	}
	box.Children(func() {
		a.pipVideo.background(c, ui.RGB(0, 0, 0))
		paused, title := false, ""
		// What the bar has for what plays: the progress, the step to the
		// previous (-1) or next (+1) one, and the comments flying at w×h.
		var (
			progress             func()
			step                 func(d int)
			canPrev, canNext     bool
			prevLabel, nextLabel = "上一个", "下一个"
			fly                  func(w, h float32, late time.Duration) ([]dmFlying, time.Duration)
		)
		switch {
		case bp != nil:
			paused, title = bp.paused, biliPipTitle(bp)
			if bp.pl.vp != nil {
				a.pipVideo.video(c, bp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(bp.pl.vp.Size())
			}
			if !videoPictureReady(bp.pl.vp) { // the next part or episode loading, not nothing to play
				a.biliPipWaiting(c, bp.video.Cover, "正在解析 B 站播放流…")
			}
			at, dur := bp.at(), bp.duration()
			progress = func() { a.biliProgress(c, bp, at, dur) }
			if hasPrev, hasNext, hasMulti := bp.episodeNav(); hasMulti {
				step = a.biliStepPart
				canPrev, canNext = hasPrev, hasNext
				prevLabel, nextLabel = "上一集", "下一集"
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliFly(bp, w, h, late, dmPointer{})
			}
		case lp != nil:
			paused, title = lp.paused, lp.room.Title
			if lp.pl.vp != nil {
				a.pipVideo.video(c, lp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(lp.pl.vp.Size())
			}
			if !videoPictureReady(lp.pl.vp) {
				a.biliPipWaiting(c, lp.room.Cover, "正在连接 B 站直播流…")
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliLiveFly(lp, w, h, late, dmPointer{})
			}
		default:
			box.Center().Children(func() {
				ui.Text(c, tl("在主窗口里选一个视频播放")).FontSize(13).TextColor(vid.muted)
			})
			return
		}
		if fly != nil && !a.clear && (bp == nil || a.biliBullets) {
			layer := a.danmakuLayer
			if bp != nil && a.biliBullets {
				layer = a.drawDanmakuLayer
			}
			layer(c, "pip-danmaku", !paused, func(w, h float32, late time.Duration, _ dmPointer) ([]dmFlying, time.Duration) {
				return fly(w, h, late)
			})
		}
		if !box.Hovered() && !paused {
			return
		}
		ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).LinearGradient(mediaBottomFade).Children(func() {
			if progress != nil {
				progress()
			}
			ui.Row(c).Height(36).PaddingX(8).Gap(4).AlignItems(ui.Center).Children(func() {
				stepButton := func(key string, icon *ui.SVG, label string, can bool, d int) {
					b := iconButton(c.Key(key), icon, iconLG, onOff(can, white, vid.faint), label)
					if !can {
						b.Disabled(true)
					} else if b.Clicked() {
						step(d)
						a.redraw()
					}
				}
				if step != nil {
					stepButton("pip-prev", iconBack, prevLabel, canPrev, -1)
				}
				if iconButton(c.Key("pip-toggle"), onOff(paused, iconPlay, iconPause), iconLG, white, onOff(paused, "播放", "暂停")).Clicked() {
					toggle()
					a.redraw()
				}
				if step != nil {
					stepButton("pip-next", iconNext, nextLabel, canNext, 1)
				}
				ui.Text(c, tl(title)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("pip-back"), iconPipBack, iconLG, white, "回到主窗口").Clicked() {
					a.leavePip()
					a.redraw()
				}
				if iconButton(c.Key("pip-close"), iconClose, iconLG, white, "关闭小窗").Clicked() {
					if !paused {
						toggle()
					}
					a.setPip(false)
					a.redraw()
				}
			})
		})
	})
}

// redraw has both windows build again, after a change in the other one.
func (a *app) redraw() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.pip != nil {
		a.pip.Invalidate()
	}
}

// The window's least size: what the dock, bars and rails need, or while a
// video plays, what the video alone and its bar need (网页全屏), so that a
// portrait video can take a window as narrow as itself (#12).
const (
	minWinW, minWinH         = 960, 620
	theaterMinW, theaterMinH = 400, 200 // a side panel, 360, floats in it
)

// theaterSide is a panel w wide in 网页全屏, the comments or the episodes: beside
// the video where the window leaves it theaterVideoW, else over it at the
// right, as a phone's sheet, the window as narrow as the user made it.
func (a *app) theaterSide(c *ui.Context, key string, w float32, panel func()) ui.Element {
	// Inset 16 all round: apart from the video beside it as from the window's
	// edges. Where the window's own buttons sit over its top (Windows' on the
	// right, or macOS's when the window leaves no room left of it), it starts
	// below them, so its own close button stays in reach.
	winW, _ := a.roomSize(c)
	top := float32(16)
	if bar := c.TitleBar(); (!a.splitHorizontal() && bar.Right > 0) || winW-16-w < bar.Left {
		top = max(top, bar.Bottom+8)
	}
	box := ui.Row(c.Key(key)).Padding(top, 16, 16, 16).AlignItems(ui.Stretch)
	if !panelBeside(winW, w) {
		box.Absolute().Top(0).Right(0).Bottom(0).ZIndex(40)
	}
	return box.Children(panel)
}

// theaterVideoW is the least the video keeps beside a panel in 网页全屏: room
// for a bar's always-shown controls and 去黑边.
const theaterVideoW = 360

// panelBeside tells whether theaterSide lays a panel w wide beside the video
// in a window winW wide, rather than over it.
func panelBeside(winW, w float32) bool { return winW >= theaterVideoW+w+32 }

// commentsMinH is the least the comments keep under the video, for their
// tabs and a comment or two (#207).
const commentsMinH = 160

// belowSplit lays stage over panel, the comments or live chat under the
// video while 互动面板位置 is 下方 (#207, #325): the divider between them
// sizes the panel, its height kept in a.commentsH for every mode, and a
// double click on it puts back the default. stageMin is the least the video
// side keeps. The panel fills its pane's width (panelWidth): a width of its
// own, as the last frame's, would hold the page that wide as the window
// narrows.
func (a *app) belowSplit(c *ui.Context, key string, stageMin float32, stage func(), panel func()) {
	_, roomH := a.roomSize(c)
	def := max(commentsMinH, float32(math.Round(float64(roomH*0.42))))
	if a.commentsH <= 0 {
		a.commentsH = def
	}
	// Each pane is a row, as the stage and the panel are laid out beside each
	// other: they take the room's width, not their content's, which a stage
	// first laid out sizes to all its bar's buttons (barFit).
	ui.SplitVertical(c, &a.commentsH, func() {
		ui.Row(c.Key(key + "-stage")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(stage)
	}, func() {
		ui.Row(c.Key(key + "-pane")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(panel)
	}).SplitSecond().SplitReset(def).SplitLimits(ui.SplitLimits{FirstMin: stageMin, SecondMin: commentsMinH}).
		SplitGap(12).Label(tl("互动面板分隔条")).Grow(1).AlignSelf(ui.Stretch).MinWidth(0).MinHeight(0)
}

// theaterBelow is belowSplit in 网页全屏: the video over the panel, which
// keeps 16 from the window's edges.
func (a *app) theaterBelow(c *ui.Context, key string, stage, panel func()) {
	a.belowSplit(c, key, theaterMinH, stage, func() {
		ui.Row(c).Fill().Padding(0, 16, 16, 16).AlignItems(ui.Stretch).Children(panel)
	})
}

// panelWidth sizes a comments or chat panel: w wide beside the video, or its
// pane's whole width under it (belowSplit).
func (a *app) panelWidth(panel ui.Element, w float32) ui.Element {
	if a.commentsBelow {
		return panel.Grow(1).MinWidth(0)
	}
	return panel.Width(w)
}

// theaterDragH is how far down a player's stage moves the window in 网页全屏,
// which draws no top bar.
const theaterDragH = 44

// syncMinSize fits the window's least size, and 网页全屏, to what it shows.
// While a video plays the window shrinks past what the dock, bars and rails
// need, and the video then fills it on its own (#16); grown back, the
// regular layout returns. Out of 网页全屏 by hand while that small, or with
// the video gone, the window takes back the size the regular layout last had.
func (a *app) syncMinSize(c *ui.Context) {
	player := a.showsPlayer()
	w, h := c.Size()
	small := w < minWinW || h < minWinH
	full := a.fullScreen()
	switch {
	case full && !a.wasFull && player && a.wasPlayer && !a.theater && !a.split.on: // by the window's own button
		a.theater, a.theaterPrev, a.fullTheater = true, false, true
	case !full && a.fullTheater:
		a.theater, a.fullTheater = false, false
	}
	a.wasFull, a.wasPlayer = full, player
	switch {
	case a.autoTheater && !a.theater: // left by hand
		a.autoTheater = false
	case a.autoTheater && (!small || !player):
		a.theater, a.autoTheater = false, false
	case !a.theater && player && small && !a.wasSmall: // shrunk just now
		a.theater, a.autoTheater = true, true
	}
	a.wasSmall = small
	videoOnly := a.theater && player
	if !videoOnly && !small {
		a.regularSize = [2]int{int(w), int(h)}
	}
	if a.win == nil {
		return
	}
	// The window's sizes are in its own units, z times the view's.
	z := c.Zoom()
	zoomed := func(w, h int) [2]int {
		return [2]int{int(math.Ceil(float64(float32(w) * z))), int(math.Ceil(float64(float32(h) * z)))}
	}
	least := zoomed(minWinW, minWinH)
	if player {
		least = zoomed(theaterMinW, theaterMinH)
	}
	if least != a.minSize {
		a.minSize = least
		a.win.SetMinimumSize(least[0], least[1])
	}
	if !videoOnly && small {
		size := zoomed(max(a.regularSize[0], minWinW), max(a.regularSize[1], minWinH))
		a.win.SetSize(size[0], size[1])
	}
}

// uiScales are 界面大小's steps (#37): the whole view zooms, text, icons
// and spacing alike, as a browser zooms a page.
var uiScales = []float32{0.9, 1, 1.1, 1.25, 1.5}

// zoomScale is 界面大小, 1 unless chosen.
func (a *app) zoomScale() float32 { return onOff(a.uiScale > 0, a.uiScale, 1) }

// stepZoom moves 界面大小 d steps; 0 puts it back to 100%.
func (a *app) stepZoom(d int) {
	z := float32(1)
	if d != 0 {
		i := 1
		for j, s := range uiScales {
			if s == a.zoomScale() {
				i = j
			}
		}
		z = uiScales[min(len(uiScales)-1, max(0, i+d))]
	}
	a.uiScale = z
	a.toast = fmt.Sprintf("界面大小 %d%%", int(math.Round(float64(z)*100)))
}

// installZoomMenu makes the zoom items of macOS's 显示 menu step 界面大小.
// The default menu's items zoom web pages only and do nothing here, yet
// take ⌘= ⌘- ⌘0 before the view sees them. Elsewhere there is no menu and
// the view's own shortcuts take the keys.
func (a *app) installZoomMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	zoom := func(d int) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.post(func() { a.stepZoom(d) }) }
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			{Label: tl("显示侧栏"), Accelerator: "Control+Command+S", Click: func(*mygo.MenuItem, *mygo.Window) { a.post(a.toggleSidebar) }},
			{Label: tl("外观"), Click: func(*mygo.MenuItem, *mygo.Window) { a.post(a.toggleOrbitTheme) }},
			{Label: tl("窗口置顶"), Accelerator: "Command+Shift+T", Click: func(*mygo.MenuItem, *mygo.Window) { a.post(a.toggleAlwaysOnTop) }},
			mygo.Separator(),
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleResetZoom, Click: zoom(0)},
			{Role: mygo.RoleZoomIn, Click: zoom(1)},
			{Role: mygo.RoleZoomOut, Click: zoom(-1)},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}

// fitZoom is the zoom the view takes: 界面大小, but no larger than lets the
// regular layout fit on the window's screen.
func (a *app) fitZoom() float32 {
	z := a.zoomScale()
	if z <= 1 || a.win == nil {
		return z
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	room := min(float32(work.Width-(b.Width-cb.Width))/minWinW, float32(work.Height-(b.Height-cb.Height))/minWinH)
	return max(1, min(z, room))
}

// showsPlayer tells whether the mode plays a video, which 网页全屏 fills.
func (a *app) showsPlayer() bool {
	switch a.mode {
	case modeBili:
		return a.biliPlaying() || a.biliLivePlaying()
	case modeYouTube:
		return a.ytPlaying()
	}
	return false
}

// immersed reports whether the window, or its main pane, is a player's page,
// which is dark in either theme: what is around the picture is made of it
// (ambient).
func (a *app) immersed() bool {
	return a.showsPlayer() && !a.bijouHomeOpen && a.contentPage() == 0
}

// immersedPalette is dark, with text for colors under it rather than black.
func immersedPalette(mode appMode) palette {
	p := paletteFor(true, mode)
	p.muted, p.faint = white.Alpha(0.78), white.Alpha(0.56)
	return p
}

// canFit tells whether 贴合视频 shows: in 网页全屏, where the window is the
// video's to size.
func (a *app) canFit() bool { return a.theater && !a.fullScreen() }

// fitButtonW is what 去黑边 takes of a bar, with the gap before it.
const fitButtonW float32 = 80

// theaterPanel is the panel theaterSide shows beside the video, which
// 去黑边 plans around: w wide while open, 0 while closed, and how it closes.
type theaterPanel struct {
	w     float32
	close func()
}

// sidePanel is the theaterPanel w wide that open shows.
func sidePanel(open *bool, w float32) theaterPanel {
	return theaterPanel{w: onOff(*open, w, 0), close: func() { *open = false }}
}

// drawerPanel is sidePanel for a panel 互动面板位置 can put under the video,
// where 去黑边 plans for the video alone (#325).
func (a *app) drawerPanel(open *bool, w float32) theaterPanel {
	if a.commentsBelow {
		return theaterPanel{}
	}
	return sidePanel(open, w)
}

// fitPlan is what 去黑边 does: the window's content size it takes, in the
// view's units, and whether the panel closes first, as at that size it would
// float over the picture.
type fitPlan struct {
	w, h       float32
	closePanel bool
}

// pixels is the plan's content size in the window's DIPs, the view zoomed by z.
func (p fitPlan) pixels(z float32) (int, int) {
	return int(math.Round(float64(p.w * z))), int(math.Round(float64(p.h * z)))
}

// planFit is 去黑边 for a window win (content, in the view's units) in
// 网页全屏, a picture of shape r on its stage and a panel side wide beside it
// (0 while closed), with room for the content on the screen: the stage takes
// the picture's shape, the window kept within theaterMinW×theaterMinH, by
// growing the other way, and room. The panel stays where it leaves the
// picture theaterVideoW beside it, else closes. gain is how many px of black
// bars it takes away.
func planFit(win [2]float32, r, side float32, room [2]float32) (p fitPlan, gain float32) {
	beside := float32(0)
	if side > 0 && panelBeside(win[0], side) {
		beside = side + 32
	}
	sw, sh := win[0]-beside, win[1]
	tw, th := sw, sh
	if sw > sh*r {
		tw = sh * r
	} else {
		th = sw / r
	}
	if side > 0 && (beside == 0 || tw < theaterVideoW) {
		p.closePanel, beside = true, 0
	}
	if tw+beside < theaterMinW {
		tw = theaterMinW - beside
		th = tw / r
	}
	if th < theaterMinH {
		th = theaterMinH
		tw = th * r
	}
	tw, th = min(tw, room[0]-beside), min(th, room[1])
	p.w, p.h = tw+beside, th
	return p, blackBars(sw, sh, r) - blackBars(tw, th, r)
}

// blackBars is how many px a stage w×h leaves beside or above a picture of
// shape r.
func blackBars(w, h, r float32) float32 { return max(w-h*r, h-w/r) }

// fitFor is 去黑边 for a bar under a stage sw wide whose always-shown
// controls take base, beside side: nil while it does not show, which is
// outside 网页全屏, where it would take away less than 8 px of black bars,
// and where the bar has no room for it.
func (a *app) fitFor(c *ui.Context, vp videoPlayer, sw, base float32, side theaterPanel) *fitAction {
	if vp == nil {
		return nil
	}
	vw, vh := vp.Size()
	vw, vh = rotatedVideoSize(vw, vh, a.videoRotation.angle(vp))
	return a.fitSize(c, vw, vh, sw, base, side)
}

// fitSize sizes the window for a video frame of vw by vh.
func (a *app) fitSize(c *ui.Context, vw, vh int, sw, base float32, side theaterPanel) *fitAction {
	if !a.canFit() || sw-base < fitButtonW {
		return nil
	}
	winW, winH := a.roomSize(c) // in 网页全屏 the stage is the window's height
	if vw <= 0 || vh <= 0 || winW <= 0 || winH <= 0 {
		return nil
	}
	win := [2]float32{winW, winH}
	p, gain := planFit(win, float32(vw)/float32(vh), side.w, a.contentRoom(c, win))
	if gain < 8 {
		return nil
	}
	return &fitAction{fitPlan: p, close: side.close}
}

// fitAction is a 去黑边 that shows: its plan, and how the panel closes.
type fitAction struct {
	fitPlan
	close func()
}

// width is what 去黑边 takes of its bar: nothing while it does not show.
func (f *fitAction) width() float32 { return onOff(f != nil, fitButtonW, 0) }

// contentRoom is the most content the window can have on its screen, in the
// view's units: the screen's work area less the window's frame, never less
// than win, the content now. Without a screen to ask, it is win.
func (a *app) contentRoom(c *ui.Context, win [2]float32) [2]float32 {
	if a.win == nil {
		return win
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	z := c.Zoom()
	return [2]float32{
		max(win[0], float32(work.Width-(b.Width-cb.Width))/z),
		max(win[1], float32(work.Height-(b.Height-cb.Height))/z),
	}
}

// fitButton is 去黑边 in a bar, while fit shows: it sizes the window so that
// the stage takes the picture's shape, the black bars gone. Named for what it
// does and there only when it can, so that it says what it is for.
func (a *app) fitButton(c *ui.Context, key string, fit *fitAction) {
	if fit == nil {
		return
	}
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(9).Gap(5).Radius(13).AlignItems(ui.Center).
		FocusRing(false).Label(tl("去黑边：窗口贴合视频比例"))
	b.Background(ui.RGBA(255, 255, 255, onOff(b.Hovered(), float32(0.26), 0.14))).Children(func() {
		ui.Icon(c, iconFitVideo).Size(iconSM, iconSM).TextColor(white)
		ui.Text(c, tl("去黑边")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
	})
	if b.Clicked() {
		a.fitWindow(c.Zoom(), fit)
	}
}

// fitWindow carries out fit, the view zoomed by z.
func (a *app) fitWindow(z float32, fit *fitAction) {
	if fit.closePanel {
		fit.close()
	}
	if a.win == nil {
		return
	}
	if a.win.IsMaximized() {
		a.win.Unmaximize()
	}
	a.win.SetContentSize(fit.pixels(z))
}

// fullScreen tells whether the window fills the screen.
func (a *app) fullScreen() bool {
	if a.win != nil {
		return a.win.IsFullScreen()
	}
	return a.winFS
}

// toggleFullScreen enters full screen, or leaves it for the layout it came
// from: 网页全屏, its window fitted to the video, stays so (#24). Escape and
// the back buttons leave both, through setFullScreen.
func (a *app) toggleFullScreen() {
	on := !a.fullScreen()
	if on {
		a.theaterPrev = a.theater
	}
	if a.win != nil {
		a.win.SetFullScreen(on)
	}
	a.theater = on || a.theaterPrev
}

// wheelVolume is how much a turn of the wheel, or a trackpad's swipe, ev
// turns the sound up (above 0) or down; false for an event that turns none.
func wheelVolume(ev ui.InputEvent) (float64, bool) {
	if ev.Kind != ui.InputScroll || ev.DY == 0 || ev.Momentum {
		return 0, false
	}
	const step = 0.1
	if ev.Precise {
		return min(step, max(-step, -float64(ev.DY)*step/40)), true
	}
	return math.Copysign(step, -float64(ev.DY)), true
}

// videoInput is what the pointer does over a long video's picture (#194): a
// click plays or pauses it; a double click goes full screen or back, the
// first click's pause undone; the wheel turns the sound up or down rather
// than going to another episode.
func (a *app) videoInput(toggle func()) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0:
			return true
		case ev.Kind == ui.InputPointerUp && !ev.Canceled && ev.Button == 0:
			toggle()
			if ev.Clicks == 2 {
				a.toggleFullScreen()
			}
			return true
		}
		if d, ok := wheelVolume(ev); ok {
			a.nudgeVolume(d)
			return true
		}
		return false
	}
}

// setFullScreen has the video fill the screen, or not: the window full
// screen, and the video filling it.
func (a *app) setFullScreen(on bool) {
	if a.win != nil {
		a.win.SetFullScreen(on)
	} else {
		a.winFS = on
	}
	a.theater = on
}

// progressFPS is how often the bar's fill moves on as the video plays: a few
// px a second, smooth at it.
const progressFPS = 30

func toggleChip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(8).Gap(6).Radius(999).AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Role(ui.RoleSwitch).Checked(on)
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.12))
	}
	return b.Children(func() {
		ui.Box(c).Width(26).Height(15).Radius(8).Background(onOff(on, vid.accent, ui.RGBA(255, 255, 255, 0.28))).Children(func() {
			ui.Box(c).Absolute().Top(2).Left(onOff[float32](on, 13, 2)).Size(11, 11).Radius(6).Background(white)
		})
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(on, white, ui.RGBA(255, 255, 255, 0.78)))
	})
}

// barMenu is a menu that rises from a chip of the bar.
func barMenu(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func()) ui.Element {
	return barMenuRect(c, key, anchor, open, width, items, nil)
}

// barMenuRect is barMenu with an optional report of the panel's box, as laid
// out last, so a menu that opens on hover can treat its anchor and itself as
// one target.
func barMenuRect(c *ui.Context, key string, anchor ui.Element, open *bool, width float32, items func(), rect *ui.Rect) ui.Element {
	return ui.PopoverBase(c.Key(key), anchor, open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 8, 0).Padding(5).Gap(2).Width(width).
			Radius(bijouPopoverRadius).Background(ui.Hex("#2c2c2e")).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Shadow(0, 12, 32, -6, ui.RGBA(0, 0, 0, 0.52)).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).
			Transition(ui.ElementTransition{Animation: &snappy, Enter: &ui.Motion{Scale: 0.96, Y: 4}, Exit: &ui.Motion{Scale: 0.98}})
		if rect != nil && panel.Bounds().W > 0 {
			*rect = panel.Bounds()
		}
		panel.Children(items)
	})
}

// choice is an item of a bar's menu, marked while chosen.
func choice(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItemRadio).Checked(on).Label(tl(label)).Height(30).PaddingX(10).Radius(8).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		// One line, cut short where the menu is too narrow: a wrapped label
		// would spill over the items under it.
		ui.Text(c, tl(label)).FontSize(13).FontWeight(onOff(on, 600, 500)).TextColor(onOff(on, vid.accent, vid.text)).
			SingleLine().Shrink(1).MinWidth(0)
	})
}

var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

func smoothstep(x float32) float32 { return x * x * (3 - 2*x) }

// onOff is yes when on, else no.
func onOff[T any](on bool, yes, no T) T {
	if on {
		return yes
	}
	return no
}

// liveBadge marks a live room's cover, at its top left.
func liveBadge(c *ui.Context) {
	ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Gap(4).Radius(5).AlignItems(ui.Center).Background(pal.accent).Children(func() {
		ui.Box(c).Size(5, 5).Radius(3).Background(white)
		ui.Text(c, tl("直播中")).FontSize(11).FontWeight(700).TextColor(white)
	})
}

// chip is a small capsule text button of the control bar, bright while on.
func chip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(11).Radius(999).Center().FocusRing(false).Label(tl(label))
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.14))
	}
	color := ui.RGBA(255, 255, 255, 0.85)
	if on {
		color = white
	}
	return b.Children(func() { ui.Text(c, tl(label)).FontSize(12.5).FontWeight(600).TextColor(color) })
}

func iconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, icon, size, color, label, pressedIcon)
}

// iconButtonWith is iconButton, drawing its icon with draw, so a refresh
// button can turn its icon instead of shrinking it.
func iconButtonWith(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string, draw func(*ui.Context, ui.Element, *ui.SVG, float32) ui.Element) ui.Element {
	b := ui.ButtonBase(c).Size(size+16, size+16).Center().Radius(999).Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	return b.Children(func() { draw(c, b, icon, size) })
}

// pressedIcon is icon in b, shrinking while b is pressed. The icon shrinks,
// not b, whose shrinking took its edge from a press soon after the last
// (2026-11-19: 50 ms after) and, on the rail, would shrink the count with it.
func pressedIcon(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, snappy)
}

// refreshSpinAnim turns a refresh glyph one full circle after a click.
var refreshSpinAnim = ui.Animation{Duration: 480 * time.Millisecond, Ease: ui.EaseInOut}

// refreshSpin is the accumulated turn of a refresh button. MyGo can build a
// frame more than once after a click; last filters the repeats so one click
// is one turn.
type refreshSpin struct {
	turn float32
	last time.Time
}

// spinningRefresh draws icon in b, turning it a full circle on each click.
// The angle accumulates, so a second click adds another turn instead of
// undoing the first. Every refresh button uses it, so the feedback is the
// same on 换一换, 刷新, 换一批 and the rest.
func spinningRefresh(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	s := ui.Local(b, "refresh-spin", func() refreshSpin { return refreshSpin{} })
	if n := b.Clicks(); n > 0 && time.Since(s.last) > 100*time.Millisecond {
		s.turn += float32(n) * 360
		s.last = time.Now()
	}
	pose := ui.Pose{Rotate: s.turn}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, refreshSpinAnim)
}

// refreshIconButton is iconButton for iconRefresh, whose icon turns a full
// circle when clicked.
func refreshIconButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, iconRefresh, size, color, label, spinningRefresh)
}

// ago is when something was posted, in relative time: minutes, hours or
// days ago within a week, then the day, with the year if not this one.
func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero() || t.Unix() <= 0:
		return ""
	case uiEnglish.Load():
		return agoEnglish(t, now, d)
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d天前", int(d.Hours()/24))
	case t.Year() == now.Year():
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	default:
		return fmt.Sprintf("%d年%d月%d日", t.Year(), t.Month(), t.Day())
	}
}

// clock is a length as 07:24, or 1:02:03 past an hour.
func clock(d time.Duration) string {
	s := int(max(0, d).Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func count(n int) string {
	if uiEnglish.Load() {
		return countEnglish(int64(n))
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	return fmt.Sprint(n)
}

const (
	cmAvatar      = 36
	cmReplyAvatar = 24
	cmText        = 15
	cmReplyText   = 14
	cmSmall       = 12   // when and where from, 回复, like counts
	cmLink        = 12.5 // 展开, 共 N 条回复, 加载更多
	cmLineHeight  = 1.55
	cmPadX        = 16
	cmGap         = 12 // from the avatar to the text

)

// emojiPics are the pictures of a text's emoji, by the rune of their object.
type emojiPics map[int]*ui.Bitmap

func (e emojiPics) draw(p *ui.Painter, at int, r ui.Rect) { p.Image(e[at], r, ui.Contain) }

func hoverLinkInk(ink ui.Color, hovered bool) ui.Color {
	if hovered {
		return ink.Mix(pal.strong, 0.5)
	}
	return ink
}

func sideW(winW float32) float32 {
	switch {
	case winW >= 1500:
		return 420
	case winW > 0 && winW < 1200:
		return 340
	}
	return 380
}

func sideRow(c *ui.Context, key, title string, hasCover bool, cover *ui.Bitmap, length string, panelW float32, active bool, sub func()) ui.Element {
	thumbW := float32(int(min(max((panelW-36)*0.46, 132), 184)))
	btn := ui.ButtonBase(c.Key(key)).Row().FillWidth().Padding(8).Gap(12).Radius(16).
		AlignItems(ui.Start).Justify(ui.Start).FocusRing(true).Label(tl(title))
	switch {
	case active:
		// The fill and the bold title show it; screen readers say "current".
		btn.Background(pal.press).Current(ui.CurrentItem)
	case btn.Hovered():
		btn.Background(pal.hover)
	}
	btn.Children(func() {
		if hasCover {
			ui.Box(c).Size(thumbW, thumbW*9/16).Shrink(0).Radius(10).Clip().Background(pal.press).Children(func() {
				if cover != nil {
					ui.Image(c, cover).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
				if length != "" {
					ui.Box(c).Absolute().Right(5).Bottom(5).Padding(1, 6).Radius(7).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
						ui.Text(c, tl(length)).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
					})
				}
			})
		}
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			tc := pal.text
			if active || btn.Hovered() {
				tc = pal.strong
			}
			ui.Text(c, tl(title)).FontSize(14).FontWeight(onOff(active, 600, 400)).LineHeight(1.4).TextColor(tc).MaxLines(2)
			sub()
		})
	})
	return btn
}

var coverFade = ui.ElementTransition{Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}}

func nearby(r ui.Rect, x, y, pad float32) bool {
	return x >= r.X-pad && x < r.X+r.W+pad && y >= r.Y-pad && y < r.Y+r.H+pad
}

// fitBar is which of a bar's items show in w: as many as fit after base,
// what always shows, in their order, the first kept longest. widths are each
// one's with the gap before it, 0 for one the bar has not now. Before the bar
// is laid out (w 0) all show.
func fitBar(w, base float32, widths []float32) []bool {
	show := make([]bool, len(widths))
	room := w - base
	for i, iw := range widths {
		if w > 0 && room < iw {
			break
		}
		room -= iw
		show[i] = true
	}
	return show
}

// External titles and names are not translatable app strings.
func rawText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s)
}

func rawStr(s string) string {
	return s
}
