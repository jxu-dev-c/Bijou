package app

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// All long-form sources supply content and actions to the same watch surface.
// Playback, network requests and the lifetime of a video stay with its source.
type watchPage struct {
	key, title, meta, description                string
	creator, byline, creatorLabel                string
	avatar, openCreator, follow, actions, notice func()
	player                                       videoPlayer
	playing, leavingTheater                      bool
	stage                                        func()
	tabs                                         func(width float32) []watchTab
	selected                                     *int
	open, initialized, expanded                  *bool
	full                                         *theaterDrawer
	scroll                                       *ui.ScrollState
}

// Run navigation after the view is built so a click in a theater overlay
// cannot release the player while its controls are still being drawn.
func (a *app) playerHomeButton(c *ui.Context, ink ui.Color) ui.Element {
	return iconButton(c.Key("player-home"), iconHome, iconLG, ink, "首页").
		Tooltip(tl("首页")).FocusRing(true).OnClick(a.playerHome)
}

func (a *app) playerHome() {
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
	a.openVideos(a.mode)
}

func (a *app) longVideoPlaying() bool {
	return a.biliPlaying() || a.ytPlaying()
}

func (a *app) watchView(c *ui.Context, v watchPage) {
	a.pictureInset = 0
	w, h := c.Size()
	width := watchPanelW(w)
	switch {
	case a.commentsBelow:
		width = w - onOff[float32](a.theater, 32, 28)
	case a.theater:
		width = sideW(w)
	}
	// Fold the side panel as soon as video tabs are available, even if
	// comments arrive later. Keep the video actions if there are no tabs.
	tabs := v.tabs(width)
	fold := len(tabs) > 0 && !a.theater && !a.commentsBelow && !a.chat.player.open
	tabs = a.chatTab(c, v.selected, tabs)
	at := slices.IndexFunc(tabs, func(t watchTab) bool { return t.id == *v.selected })
	wide := w >= minWinW || a.commentsBelow
	if !*v.initialized && (fold || at >= 0 || !wide) {
		*v.open = v.full.start(a.theater, wide && !fold)
		*v.initialized = true
	}
	v.leavingTheater = v.full.theater && !a.theater
	v.full.follow(a.theater, v.open)
	if at < 0 && *v.open {
		// A refresh or episode change removed the tab. Keep the video
		// actions available and allow the list to return with its data.
		*v.open, *v.initialized = false, !wide
	}
	if !a.theater && !a.commentsBelow && at >= 0 && tabs[at].fit != nil {
		width = min(width, tabs[at].fit())
	}
	var panel func(float32)
	if len(tabs) > 0 {
		panel = func(offset float32) { a.watchPanel(c, width, offset, v, tabs, at) }
	} else {
		a.railGlass = nil
	}
	fixed := func() { panel(0) }
	below := a.commentsBelow && *v.open
	if a.theater {
		// Keep the track clear of the rounded video corners and above
		// the split handle when comments are below the picture.
		stage := func() {
			ui.Row(c.Key("watch-stage")).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.watchFooter = &watchFooter{host: watchControlHost(c)}
				v.stage()
				a.watchFooter = nil
			})
		}
		if below && !a.fullScreen() {
			a.theaterBelow(c, "watch-below", stage, fixed)
			return
		}
		ui.Row(c.Key("watch-theater")).Fill().AlignItems(ui.Stretch).Children(func() {
			stage()
			if a.fullScreen() || !*v.open || a.commentsBelow {
				return
			}
			if at < 0 { // The theater toggle explicitly opened the panel.
				if len(tabs) == 0 {
					*v.open = false
					return
				}
				at, *v.selected = 0, tabs[0].id
				*v.initialized = true
			}
			a.theaterSide(c, "watch-side", width, fixed)
		})
		return
	}
	// The controls can travel from the window edge to the picture even
	// when the comments below it have their own clipped pane.
	f := &watchFooter{}
	if !*v.open && *v.initialized {
		f.tabs = len(tabs)
	}
	a.watchFooter = f
	defer func() { a.watchFooter = nil }()
	if below {
		f.host = watchControlHost(c)
		ui.Column(c.Key("watch")).Fill().Children(func() {
			a.belowSplit(c, "watch-below", 340, func() { a.watchRoom(c, v, w, h-a.commentsH-12, watchPanelW(w), true, panel) }, func() {
				ui.Row(c).Fill().Padding(0, 14, 14, 14).AlignItems(ui.Stretch).Children(fixed)
			})
		})
		return
	}
	a.watchRoom(c, v, w, h, width, false, panel)
}

const (
	watchTop      float32 = 62 // over the picture: the window's buttons and what is beside them
	watchEdge     float32 = 28 // from the window's edge to the picture
	watchRailW    float32 = 44 // a button of the rail
	watchRailGap  float32 = 14 // from it to the window's edge
	watchInfoGap  float32 = 4
	watchInfoH    float32 = 118 // the title, who made it and a line about it
	watchTitleH   float32 = 32
	watchBylineH  float32 = 40
	watchRowGap   float32 = 8
	watchSummaryH float32 = 24
	watchBriefH   float32 = 52 // only who made it

	watchMinPanelW float32 = 136 // room for a short heading
	watchMaxPanelW float32 = 408

	// watchTitleShade is how much of the shade there is for text that the title
	// over the picture has, which has a shadow too: all of it is a dark band.
	watchTitleShade float32 = 0.35

	// The shapes a stage takes; a picture beyond them has black beside it.
	watchNarrow float32 = 0.4
	watchBroad  float32 = 4
)

// watchPanelW is the maximum width of the panel beside a video.
// Text-only lists can fit into less space.
func watchPanelW(w float32) float32 {
	switch {
	case w >= 1500:
		return watchMaxPanelW
	case w >= 1200:
		return 356
	}
	return 320
}

// Chapter and part lists are replaced with their video metadata. Measure
// each list once, including offscreen titles, in the heaviest (current) style
// so playback and scrolling never change the space left for the picture.
type watchIndexWidth[T any] struct {
	first   *T
	count   int
	english bool
	width   float32
}

func (m *watchIndexWidth[T]) measure(c *ui.Context, items []T, labels func(T) (string, string)) float32 {
	english := uiEnglish.Load()
	if len(items) == 0 {
		return 0
	}
	if m.first == &items[0] && m.count == len(items) && m.english == english {
		return m.width
	}
	// The list and each row have their own padding.
	const padding = 2 * (panelPad + 8)
	width := watchMinPanelW
	for _, item := range items {
		title, stamp := labels(item)
		titleW, _ := c.MeasureText(0, ui.Span{Text: tl(title), Size: 14, Weight: 600})
		timeW, _ := c.MeasureText(0, ui.Span{Text: stamp, Size: 12})
		width = max(width, padding+max(titleW, timeW))
		if width >= watchMaxPanelW {
			break
		}
	}
	m.width = float32(math.Ceil(float64(width)))
	m.first, m.count, m.english = &items[0], len(items), english
	return m.width
}

// watchPlace is where the parts of the page are.
type watchPlace struct {
	stage   ui.Rect // of the picture and what is over it: wider than a narrow picture
	inset   float32 // from the stage's sides to the picture
	left, w float32 // of the column the picture is in the middle of
	info    float32 // its top
}

// placeWatch lays the page out in a window w×h: the picture whole, in its own
// shape, as large as its column and what is under it leave room for, infoH of
// that what is told about the video. open is how far the panel beside it is
// out, info how far that shows and more how far it is unfolded, from 0 to 1.
func placeWatch(w, h, shape, infoH, panelW, open, info, more float32) watchPlace {
	mix := func(from, to, t float32) float32 { return from + (to-from)*t }
	right := mix(watchEdge, panelW+4, open)
	p := watchPlace{left: watchEdge}
	p.w = float32(math.Round(float64(w - p.left - right)))
	under := mix(watchTop, watchInfoGap+mix(infoH, max(infoH, h*0.42), more), info)
	room := max(120, h-watchTop-under)
	pw := float32(math.Round(float64(min(p.w, room*shape))))
	ph := float32(math.Round(float64(pw / shape)))
	p.inset = pictureInset(p.w, pw, ph)
	pw += 2 * p.inset
	p.stage = ui.Rect{X: p.left + float32(math.Round(float64(p.w-pw)/2)), Y: watchTop + float32(math.Round(float64((1-info)*max(0, room-ph)/2))), W: pw, H: ph}
	p.info = p.stage.Y + ph + watchInfoGap
	return p
}

// pictureInset is how far a stage in a column w wide goes on beside a picture
// pw×ph, so that the controls and the bullet comments of a narrow video have
// the room of a 16:9 one's.
func pictureInset(w, pw, ph float32) float32 {
	// Rounding each side separately would shift the controls by a point as
	// a portrait video's width changes between even and odd during animation.
	stageW := min(w, float32(math.Round(float64(ph*16/9))))
	return max(0, stageW-pw) / 2
}

// Keep the selected card while the player resolves its stream and presents
// the first frame underneath. A later seek never brings the poster back.
type watchPoster struct {
	owner *players
	vp    videoPlayer
	card  *picture
	since time.Time
}

func (s *nativeSurface) poster(c *ui.Context, pl *players, get func() *picture) {
	layer := ui.Box(c.Key("watch-poster")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough()
	p := ui.Local(layer, "poster", func() watchPoster { return watchPoster{} })
	if p.owner != pl || p.vp != nil && p.vp != pl.vp {
		*p = watchPoster{owner: pl}
	}
	p.vp = pl.vp
	if p.since.IsZero() {
		sp, _ := pl.vp.(*streamPlayer)
		if videoPictureReady(pl.vp) && (sp == nil || !sp.playOnPicture) {
			p.since = c.Now()
		}
	}
	m := &s.ambient
	m.reveal = p.since
	if p.card == nil {
		if !p.since.IsZero() {
			// A late image may fill an empty background, never the video.
			if m.on && m.source == nil && m.system.since.IsZero() {
				m.useCover(get())
			}
			return
		}
		card := get()
		if card == nil || card.bmp == nil {
			return
		}
		p.card = card
	}
	m.useCover(p.card)
	alpha := float32(1)
	if !p.since.IsZero() {
		alpha -= pictureFade(c.Now(), p.since, c.Preferences().ReduceMotion)
		if alpha <= 0 {
			p.card = nil
			return
		}
		c.AnimationFrame()
	}
	s.posterAlpha = alpha
	layer.Children(func() {
		ui.Image(c, p.card.bmp).Fill().Fit(ui.Cover).Opacity(alpha).PassThrough()
	})
}

func (a *app) watchPicture(c *ui.Context, pl *players, radius float32, get func() *picture) {
	if a.pipOn {
		var bmp *ui.Bitmap
		if card := get(); card != nil {
			bmp = card.bmp
			a.mainVideo.ambient.useCover(card)
		}
		a.inPip(c, bmp)
		return
	}
	box := ui.Box(c.Key("watch-picture")).Absolute().Top(0).Bottom(0).Left(a.pictureInset).Right(a.pictureInset)
	if a.pictureInset > 0 && !nativePlayer(pl.vp) {
		box.Background(ui.RGB(0, 0, 0))
	}
	box.Children(func() {
		if pl.vp != nil {
			cover := a.watchCovers(pl.vp)
			if m := &a.mainVideo.ambient; m.on && cover && m.border > 0 {
				box.Clip()
				// Extend uniformly to preserve the aspect ratio. Leave a
				// quarter thumbnail pixel for filtering at the boundary.
				short := min(m.source.Rect.Dx(), m.source.Rect.Dy())
				d := -100 * (float32(m.border) + 0.25) / float32(short)
				a.mainVideo.video(c, pl.vp, cover, box, radius).Absolute().
					LeftPercent(d).RightPercent(d).TopPercent(d).BottomPercent(d).Fit(ui.Cover)
			} else {
				a.mainVideo.video(c, pl.vp, cover, ui.Element{}, radius).Fill().Fit(onOff(cover, ui.Cover, ui.Contain))
			}
		}
		a.mainVideo.poster(c, pl, get)
	})
}

// watchShape is how wide the video is to its height: 16:9 until it is known.
func (a *app) watchShape(vp videoPlayer) float32 {
	if vp != nil && !a.pipOn {
		if vw, vh := vp.Size(); vw > 0 && vh > 0 {
			vw, vh = rotatedVideoSize(vw, vh, a.videoRotation.angle(vp))
			return min(watchBroad, max(watchNarrow, float32(vw)/float32(vh)))
		}
	}
	return 16. / 9
}

// watchCovers reports whether the picture fills a stage made to its shape,
// where fitting it in would leave black lines, a part of a pixel wide.
func (a *app) watchCovers(vp videoPlayer) bool {
	shape := a.watchShape(vp)
	return !a.theater && shape > watchNarrow && shape < watchBroad
}

// watchRoom is the page in a room w×h: the picture without a frame, what is
// around it made of it (ambient), and all else over that. The panel is beside
// it, unless below has it under the room.
func (a *app) watchRoom(c *ui.Context, v watchPage, w, h, panelW float32, below bool, panel func(float32)) {
	root := ui.Box(c.Key("watch")).Fill().Clip()
	beside := *v.open && !below
	still := c.Preferences().ReduceMotion
	move := func(key string, to float32) float32 {
		if still {
			return to
		}
		return root.AnimateTo(key, to, smooth)
	}
	// On return the regular page is new. Start its existing details
	// animation at the window edge, where the theater controls were.
	if v.leavingTheater && !still {
		root.Jump("info", 0)
		root.Jump("open", 0)
	}
	var open float32
	if *v.initialized {
		open = root.AnimateTo("open", onOff[float32](beside, 1, 0), ui.Animation{Duration: watchPanelSlide, Ease: smoothstep})
	}
	details := *v.open || !*v.initialized
	info := move("info", onOff[float32](details, 1, 0))
	more := move("more", onOff[float32](details && *v.expanded && !below, 1, 0))
	// Over a panel there may be room for no more than a line of it.
	brief := below && h < 620
	// Keep the title and action buttons accessible in a short window.
	// The description scrolls all the way to the edge, under the tabs.
	infoH := onOff(brief, watchBriefH, watchInfoH)
	if !below && panel != nil {
		infoH = watchTitleH + watchRowGap + watchBylineH + watchInfoPad + watchRailW + watchRailGap
	}
	at := placeWatch(w, h, move("shape", a.watchShape(v.player)), infoH, panelW, open, info, more)
	root.Children(func() {
		if a.watchStrip(c, v, at, w, onOff(brief, 1, 1-info), beside, details) {
			return
		}
		stage := ui.Column(c.Key("watch-stage")).Absolute().Left(at.stage.X).Top(at.stage.Y).Size(at.stage.W, at.stage.H).AlignItems(ui.Stretch)
		a.pictureInset = at.inset
		if !a.fullScreen() { // which is black around the picture
			picture := ui.Box(c.Key("watch-ambient")).Absolute().Left(at.stage.X+at.inset).Top(at.stage.Y).Size(at.stage.W-2*at.inset, at.stage.H).PassThrough()
			a.mainVideo.ambient.show(v.key, picture, v.player, v.playing && !a.pipOn, [4]float32{1: watchTitleShade * onOff(brief, 1, 1-info), 2: open, 3: info})
		}
		// Follow the same animation as the picture and details. The footer's
		// parent spans the window even if h only covers the top pane.
		_, windowH := c.Size()
		// Extend the timeline to the window edge, keeping the buttons
		// aligned with the picture and the right edge clear of comments.
		left := at.stage.X * info
		right := (w - at.stage.X - at.stage.W) * info
		trackRight := right * open
		inset := watchTrackInset * (1 - info)
		bottom := (windowH-at.stage.Y-at.stage.H)*info + inset
		f := a.watchFooter
		if !below {
			// Share stacking order with the tabs so they remain clickable.
			f.host = watchControlHost(c)
		}
		f.host.Right(trackRight).Bottom(max(watchTrackInset, bottom))
		f.left, f.right = left, right-trackRight
		f.width = w - left - right
		f.railBottom = watchTrackHeight + (watchRailGap-watchTrackHeight)*info + inset
		stage.Children(v.stage)
		// If a picture is already visible, move it smoothly when late
		// comments open the panel. Empty stages start at their final size.
		if !*v.initialized && a.mainVideo.ambient.on && a.mainVideo.ambient.source != nil {
			root.Jump("open", 0)
		}
		// On a native surface the glass needs the ambient pixels painted
		// behind the text. Painting them on top would erase it in each lens.
		if !below && panel != nil {
			ui.Box(c.Key("watch-under-glass")).Fill().Absolute().Top(0).Left(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				a.mainVideo.ambient.paintUnder(p, r, a.mainVideo.turns, a.railGlass)
			})
		}
		if details {
			a.watchInfo(c, v, at, h-at.info, info, more, brief)
		}
		if !below && panel != nil {
			panel((1 - open) * panelW)
		}
	})
}

// watchStrip is what is over the picture, beside the window's own buttons:
// with the panel closed the way back and the title alone. It returns true when
// navigation dismissed the page, so its released media never gets another stage
// or subtitle overlay in the same frame.
func (a *app) watchStrip(c *ui.Context, v watchPage, at watchPlace, w, title float32, beside, details bool) bool {
	leftPage := false
	left, right := brandBarLeft(), w-at.left-at.w
	if !beside {
		right = watchEdge + windowTitleBarRight(c)
	}
	const icons = 3*watchTarget + 2*watchGroupGap + 2*watchGroupPad
	// The search is there where it leaves the title 200 points.
	searchW := min(320, videoSearchWidth(w-left-right-2*(panelBarH+8)-icons-8-onOff[float32](title > 0.5, 200, 24)))
	ui.Row(c.Key("watch-toolbar")).Absolute().Top(0).Left(0).Right(right).Height(windowBarHeight(c, topBarHeight)).Padding(0, 0, 0, left).Gap(8).AlignItems(ui.Center).ZIndex(30).DragWindow().Children(func() {
		if roundGlass(c.Key("watch-back"), iconBack, "返回").Clicked() {
			a.videoBack(false)
			leftPage = true
			return
		}
		roundGlass(c.Key("player-home"), iconHome, "首页").OnClick(a.playerHome)
		if title > 0.01 {
			rawText(c, v.title).FontSize(16).FontWeight(600).TextColor(pal.strong).TextShadow(0, 1, 8, ui.RGBA(0, 0, 0, 0.45)).
				SingleLine().Shrink(1).MinWidth(0).Margin(0, 0, 0, 6).Opacity(title).Tooltip(rawStr(v.title))
		}
		if !details {
			return // the picture alone: no search, no links
		}
		ui.Spacer(c)
		if searchW > 0 {
			search := floatingSearch(c.Key("video-search")).Width(searchW)
			a.videoSearchField(search, c, searchW)
		}
		a.watchLinks(c)
	})
	return leftPage
}

func (a *app) watchLinks(c *ui.Context) {
	watchGlass(c.Key("watch-links")).Shrink(0).Children(func() {
		if watchIcon(c.Key("watch-history"), iconHistory, "历史", false).Tooltip(tl("观看历史")).Clicked() {
			a.openHubHistory()
		}
		a.watchAccount(c)
		if watchIcon(c.Key("watch-settings"), iconSettings, "设置", false).Clicked() {
			a.pushPage(pageSettings)
		}
	})
}

// Keep the active account reachable without adding a second navigation rail.
func (a *app) watchAccount(c *ui.Context) {
	var name string
	var signedIn bool
	var account secondaryPage
	var login func()
	switch {
	case a.mode == modeBili && a.bili != nil:
		b := a.bili
		name, signedIn, account, login = b.account.Name, b.signedIn, pageBiliAccount, a.biliOpenLogin
	case a.mode == modeYouTube && a.yt != nil:
		y := a.yt
		name, signedIn, account, login = y.account.Name, y.signedIn, pageYTAccount, a.ytOpenLogin
	default:
		return
	}
	label := onOff(signedIn, cmp.Or(name, "已登录"), "登录")
	if watchIcon(c.Key("watch-account"), iconUser, label, false).Clicked() {
		if signedIn {
			a.pushPage(account)
		} else {
			login()
		}
	}
}

// watchInfo is what is told about the video, under its controls: h of it shows.
// Room the picture leaves over is shared evenly by the gaps between the timeline,
// the rows and the tabs, until the description unfolds into it (more).
func (a *app) watchInfo(c *ui.Context, v watchPage, at watchPlace, h, alpha, more float32, brief bool) {
	foot := ui.Scroll(c.Key("watch-info:"+v.key)).Absolute().Left(at.left-watchInfoPad).Top(at.info-2).Width(at.w+2*watchInfoPad).Height(max(0, h+2)).
		TrackScroll(v.scroll).Padding(2, watchInfoPad, watchRailGap, watchInfoPad).Gap(watchRowGap).AlignItems(ui.Stretch).Opacity(alpha)
	whoH := ui.Local(foot, "who", func() float32 { return watchBylineH })
	if !brief {
		rest := h - watchTitleH - *whoH - watchSummaryH - 3*watchRowGap - watchRailGap
		if !a.commentsBelow {
			rest -= watchRailW
		}
		gap := max(0, rest/4) * (1 - more)
		foot.Padding(2+gap, watchInfoPad, watchRailGap, watchInfoPad).Gap(watchRowGap + gap)
	}
	narrow := at.w < 575
	foot.Children(func() {
		if brief {
			a.watchByline(c, v, narrow)
			return
		}
		ui.Row(c.Key("watch-title")).Gap(16).AlignItems(ui.Center).MinHeight(watchTitleH).Children(func() {
			rawText(c, v.title).FontSize(onOff[float32](narrow, 18, 21)).FontWeight(600).TextColor(pal.strong).TextShadow(0, 1, 8, watchTextShadow).
				SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(rawStr(v.title)).Selectable()
		})
		who := ui.Column(c.Key("watch-who")).Gap(watchRowGap).AlignItems(ui.Stretch).Children(func() {
			if v.notice != nil {
				v.notice()
			}
			a.watchByline(c, v, narrow)
		})
		measured(c, whoH, max(watchBylineH, who.LayoutBounds().H))
		a.watchDesc(c, v)
	})
}

// watchByline is who made the video and what can be done with it.
func (a *app) watchByline(c *ui.Context, v watchPage, narrow bool) {
	if v.creator == "" && v.actions == nil && v.follow == nil {
		return
	}
	row := ui.Row(c.Key("watch-byline")).Gap(10).MinHeight(watchBylineH).AlignItems(ui.Center)
	if narrow {
		row.Wrap()
	}
	row.Children(func() {
		if v.creator != "" {
			var creator ui.Element
			if v.openCreator != nil {
				creator = ui.ButtonBase(c.Key("watch-profile")).Row().Label(tl(v.creatorLabel))
			} else {
				creator = ui.Row(c.Key("watch-creator"))
			}
			creator.AlignItems(ui.Center).Gap(10).Shrink(1).MinWidth(0).Children(func() {
				if v.avatar != nil {
					v.avatar()
				}
				ui.Column(c).Gap(1).Shrink(1).MinWidth(0).Children(func() {
					rawText(c, v.creator).FontSize(14.5).FontWeight(600).TextColor(onOff(v.openCreator != nil && creator.Hovered(), white, pal.strong)).TextShadow(0, 1, 8, watchTextShadow).SingleLine()
					if v.byline != "" {
						ui.Text(c, tl(v.byline)).FontSize(12.5).TextColor(pal.muted).TextShadow(0, 1, 8, watchTextShadow).SingleLine()
					}
				})
			})
			if v.openCreator != nil && creator.Clicked() {
				v.openCreator()
			}
		}
		if v.follow != nil {
			v.follow()
		}
		if v.actions != nil {
			if !narrow && (v.creator != "" || v.follow != nil) {
				ui.Spacer(c)
			}
			ui.Row(c.Key("watch-actions")).Gap(8).Wrap().AlignItems(ui.Center).Children(v.actions)
		}
	})

}

// watchInfoPad keeps focus rings and shadows of what is in the column whole.
const watchInfoPad float32 = 6

var watchTextShadow = ui.RGBA(0, 0, 0, 0.4)

// watchDesc is a line about the video, which 展开 shows whole, the picture
// making room.
func (a *app) watchDesc(c *ui.Context, v watchPage) {
	desc, open := strings.TrimSpace(v.description), v.expanded
	if desc == "" && v.meta == "" {
		return
	}
	ui.Column(c.Key("watch-desc")).Gap(6).AlignItems(ui.Stretch).Label(tl("简介")).Children(func() {
		toggle := func() ui.Element {
			b := quietButton(c.Key("watch-desc:toggle"), nil, onOff(*open, "收起", "展开"), onOff(*open, "收起", "展开"), pal.strong).Shrink(0)
			if b.Clicked() {
				*open = !*open
				v.scroll.Y = 0
			}
			return b
		}
		if *open && desc != "" {
			if v.meta != "" {
				ui.Text(c, tl(v.meta)).FontSize(13).LineHeight(1.6).FontWeight(600).TextColor(pal.text).SingleLine()
			}
			a.descRuns(c, desc, 0)
			// At the end the last line can scroll fully above the glass.
			toggle().AlignSelf(ui.Start).Height(watchRailW).Margin(0, 0, 0, -8)
			return
		}
		ui.Row(c.Key("watch-summary")).Gap(14).MinHeight(watchSummaryH).AlignItems(ui.Center).Children(func() {
			if v.meta != "" {
				ui.Text(c, tl(v.meta)).FontSize(13).TextColor(pal.text).TextShadow(0, 1, 8, watchTextShadow).SingleLine().Shrink(onOff[float32](desc == "", 1, 0)).MinWidth(0)
			}
			if desc == "" {
				return
			}
			text := a.descRuns(c, strings.Join(strings.Fields(desc), " "), 1).Shrink(1).MinWidth(0)
			ui.Spacer(c)
			if text.Truncated() || strings.Contains(desc, "\n") {
				toggle().Margin(0, -8, 0, 0)
			}
		})
	})
}

func watchAction(c *ui.Context, key string, icon *ui.SVG, label, text string, active, busy bool) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).Height(32).PaddingX(13).Gap(6).Radius(16).AlignItems(ui.Center).Disabled(busy).Label(tl(label)).Tooltip(tl(label))
	ink := pal.strong // what is on is filled
	btn.Background(onOff(btn.Hovered() || btn.Pressed(), pal.pillHoverBg, pal.pillBg)).Children(func() {
		ui.Icon(c, icon).Size(iconMD, iconMD).TextColor(ink)
		if text != "" {
			ui.Text(c, tl(text)).FontSize(13).FontWeight(600).TextColor(ink).SingleLine().MaxWidth(124)
		}
	})
	return btn
}

func (a *app) watchShare(c *ui.Context, link string) {
	if link != "" && watchAction(c, "watch-share", iconWatchShare, "分享", "分享", false, false).Clicked() {
		a.biliCopy(link, "已复制视频链接")
	}
}

// A watch tab supplies the list and, optionally, a composer below it.
type watchTab struct {
	id           int
	icon         *ui.SVG // on the rail; the AI's is its gem
	label, count string
	gem, busy    bool           // the AI's, and at work
	fit          func() float32 // preferred width of a text-only side panel
	body         func(in panelInsets)
	foot         func()
}

func (t watchTab) name() string { return strings.TrimSpace(t.label + " " + t.count) }

// watchCount is the number in a count of comments: some sources return a
// localized sentence instead.
func watchCount(count string) string {
	n := strings.FieldsFunc(count, func(r rune) bool { return !(r >= '0' && r <= '9' || strings.ContainsRune(".,万亿KkMm", r)) })
	for _, part := range n {
		if part[0] >= '0' && part[0] <= '9' {
			return part
		}
	}
	return ""
}

const watchPanelSlide = 200 * time.Millisecond

// watchPanel is the panel of a watch page. Beside the video it has no frame of
// its own: its list lies on what is around the picture, from the window's top
// to its bottom. With the panel closed its tabs fade with the controls.
// Under the video, and in a window the video fills, it is a
// floatPanel. The selected tab can disappear when an episode or its metadata
// changes.
func (a *app) watchPanel(c *ui.Context, width, offset float32, v watchPage, tabs []watchTab, at int) {
	open, selected := v.open, v.selected
	defer func() { a.chat.player.open = *open && *selected == chatTabID }()
	w, _ := c.Size()
	if *open && at >= 0 && (a.theater || a.commentsBelow) {
		tab := tabs[at]
		a.floatPanel(c, floatPanel{
			key: "watch-panel", width: width,
			over:       a.theater && !a.commentsBelow && !panelBeside(w, width),
			head:       func() { panelTabs(c.Key("watch-tabs"), tabs, selected) },
			closeLabel: "收起侧栏",
			close:      func() { *open = false },
			body:       tab.body,
			foot:       tab.foot,
		})
		return
	}
	if *open && at >= 0 {
		tab := tabs[at]
		panel := ui.Column(c.Key("watch-panel")).Absolute().Top(0).Right(-offset).Bottom(0).Width(width).MinHeight(0).AlignItems(ui.Stretch).
			Transition(ui.ElementTransition{Duration: watchPanelSlide, Ease: smoothstep, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0, X: width}})
		footH := ui.Local(panel, "foot", func() float32 { return 60 })
		panel.Children(func() {
			in := panelInsets{top: 14, bottom: 16}
			if windowTitleBarRight(c) > 0 {
				in.top = topBarHeight
			}
			if tab.foot != nil {
				in.bottom = *footH + panelPad
			}
			ui.Column(c.Key(tab.id)).Fill().MinHeight(0).AlignItems(ui.Stretch).Children(func() { tab.body(in) })
			if tab.foot != nil {
				foot := ui.Column(c.Key("panel-foot")).Absolute().Left(0).Right(0).Bottom(0).Padding(panelPad, watchRailGap, watchRailGap, panelPad).AlignItems(ui.Center).PassThrough()
				foot.Children(tab.foot)
				if h := foot.Bounds().H; h > 0 {
					measured(c, footH, h)
				}
			}
		})
	}
	a.watchRail(c, width, tabs, v)
}

const (
	railButtonGap float32 = 10
	watchRailFont float32 = 14
	watchLabelMax float32 = 400 // more than a tab's name takes
)

// watchRail centers the tabs at the bottom of the window. Clicking the
// selected tab closes the panel without hiding the tabs.
func (a *app) watchRail(c *ui.Context, panelW float32, tabs []watchTab, v watchPage) {
	open, selected := v.open, v.selected
	a.railGlass = a.railGlass[:0]
	if a.foldedWatch() && !a.watchFooter.railVisible {
		return
	}
	rail := ui.Row(c.Key("watch-rail")).Role(ui.RoleTabList).Orientation(ui.Horizontal).
		Absolute().Bottom(watchRailGap).Gap(railButtonGap).ZIndex(35).PassThrough()
	// A click belongs to the button, a wheel gesture to the description
	// underneath it, just as in the gaps between the buttons.
	if scroll := v.scroll; *open && scroll != nil && scroll.MaxY > 0 {
		rail.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll || ev.DY == 0 || ev.Mods&ui.Shift != 0 {
				return false
			}
			scroll.Y = min(scroll.MaxY, max(0, scroll.Y+ev.DY))
			return true
		})
	}
	w, _ := c.Size()
	right := w - watchRailGap - onOff(*open, panelW, 0)
	var width, minLeft float32
	maxLeft := w
	rail.Children(func() {
		for i, tab := range tabs {
			if i > 0 {
				width += railButtonGap
			}
			b, bw := railButtonSized(c.Key(tab.id), tab, *open && *selected == tab.id, railStart)
			if b.Hovered() {
				// Keep the previous hit area inside the expanding button.
				// Otherwise a longer neighbor folding can steal the hover.
				r := b.Bounds()
				minLeft, maxLeft = r.X+r.W-width-bw, r.X-width
			}
			width += bw
			a.railGlass = append(a.railGlass, b)
			if b.Clicked() {
				if *open && *selected == tab.id {
					*open = false
				} else {
					*open, *selected = true, tab.id
				}
				if *open && tab.id == chatTabID {
					a.chatLook()
					a.chat.player.focus = true
				}
			}
		}
	})
	center := (w - width) / 2
	// Ease back to center when the pointer leaves a displaced button.
	left := max(minLeft, min(maxLeft, center))
	if left != center {
		rail.Jump("offset", left-center)
	} else {
		left += rail.AnimateTo("offset", 0, snappy)
	}
	if f := a.watchFooter; f != nil {
		rail.Bottom(f.railBottom)
		if f.tabs > 0 {
			rail.Opacity(f.railAlpha)
			left = f.placeRail(left, width)
		}
	}
	rail.Left(max(watchRailGap, min(right-width, left)))
}

// railSide is the end of the button that holds its icon.
type railSide uint8

const (
	railEnd railSide = iota
	railStart
	railStacked
)

// railButton is a round button of glass. It unfolds to its name under the
// pointer or the keyboard's focus.
func railButton(c *ui.Context, tab watchTab, on bool, side railSide) ui.Element {
	b, _ := railButtonSized(c, tab, on, side)
	return b
}

// The bottom row needs this frame's animated widths to center the buttons.
func railButtonSized(c *ui.Context, tab watchTab, on bool, side railSide) (ui.Element, float32) {
	b := ui.ButtonBase(c).Role(ui.RoleTab).AccessSelected(on)
	return styleRailButton(c, b, tab, on, side, b.Hovered() || b.FocusVisible())
}

func styleRailButton(c *ui.Context, b ui.Element, tab watchTab, on bool, side railSide, out bool) (ui.Element, float32) {
	b.Label(tl(tab.name())).FocusRing(true).
		Row().Height(watchRailW).MinWidth(watchRailW).Radius(watchRailW / 2).Justify(onOff(side == railEnd, ui.End, ui.Start)).AlignItems(ui.Center)
	railGlass(c, b, on)
	ink := onOff(on, onOff(pal.dark, watchOnInk, pal.bg), pal.strong)
	if side == railStacked {
		b.Column().Width(watchRailW).Radius(16).Gap(2).Justify(ui.Center).Children(func() {
			pressedIcon(c, b, tab.icon, iconMD).TextColor(ink)
			dockCaption(c, tab.label, on, ink)
		})
		return b, watchRailW
	}
	labelW := ui.Local(b, "label", func() float32 { return float32(len([]rune(tab.name())))*15 + 4 })
	room := b.AnimateTo("out", onOff(out, *labelW+18, 0), snappy)
	name := func() {
		if room <= 0.5 {
			room = 0
			return
		}
		ui.Box(c.Key("label")).Width(room).Height(watchRailW).Clip().PassThrough().Children(func() {
			// Whole in a room of its own: cut to what is unfolded so far, its
			// width would hold back what the button unfolds to.
			whole := ui.Row(c.Key("whole")).Absolute().Top(0).Width(watchLabelMax).PassThrough()
			if side == railEnd {
				whole.Right(0).Justify(ui.End)
			} else {
				whole.Left(0)
			}
			whole.Children(func() {
				text := ui.Text(c, tl(tab.name())).Shrink(0).Height(watchRailW).LineHeight(watchRailW / watchRailFont).FontSize(watchRailFont).FontWeight(600).TextColor(ink).SingleLine().Opacity(min(1, room / *labelW))
				if w := text.LayoutBounds().W; w > 0 {
					measured(c, labelW, w)
				}
			})
		})
	}
	b.Children(func() {
		if side == railEnd {
			name()
		}
		ui.Box(c.Key("icon")).Size(watchRailW, watchRailW).Shrink(0).Center().PassThrough().Children(func() {
			if tab.gem {
				gem(c, iconRail, on || out, tab.busy && !on)
				return
			}
			pressedIcon(c, b, tab.icon, iconRail).TextColor(ink)
		})
		if side == railStart {
			name()
		}
	})
	return b, watchRailW + room
}

// What floats over what is around a picture, whatever colors that has.
var (
	watchOnFill = ui.Hex("#f1f3f6")
	watchOnInk  = ui.Hex("#14161a")
	watchGlow   = ui.RGB(150, 165, 255)
)

func watchComment(c *ui.Context, key string, avatar, content func()) {
	ui.Row(c.Key(key)).Padding(11, cmPadX).Gap(cmGap).AlignItems(ui.Start).Children(func() {
		avatar()
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(content)
	})
}

// watchThread is the replies under a comment.
func watchThread(c *ui.Context, key string, replies func()) {
	ui.Column(c.Key(key)).Margin(4, 0, 0, 0).Padding(12, 12, 6, 12).Gap(12).Radius(16).Background(pal.hover).Children(replies)
}

// watchReply is one of them.
func watchReply(c *ui.Context, key string, avatar, content func()) {
	ui.Row(c.Key(key)).Gap(10).AlignItems(ui.Start).Children(func() {
		avatar()
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(content)
	})
}

// commentComposer lives with the player so a draft stays with its video.
// Bilibili uses numeric comment IDs and YouTube uses strings.
type commentComposer[ID comparable] struct {
	cmDraft       string
	cmInputBox    ui.Handle
	cmSending     bool
	cmReplyRoot   ID
	cmReplyParent ID
	cmReplyToName string
	cmOpen        bool
	cmWantFocus   bool
}

func (cc *commentComposer[ID]) openComposer() {
	cc.cmOpen, cc.cmWantFocus = true, true
}

func (cc *commentComposer[ID]) collapseComposer() {
	cc.cmOpen, cc.cmWantFocus = false, false
}

func (cc *commentComposer[ID]) cancelReply() {
	var zero ID
	cc.cmReplyRoot, cc.cmReplyParent, cc.cmReplyToName = zero, zero, ""
	cc.collapseComposer()
}

func (cc *commentComposer[ID]) replyButton(c *ui.Context, key string, root, parent ID, author string) {
	if quietButton(c.Key(key), nil, "回复评论", "回复", pal.muted).Disabled(cc.cmSending).Clicked() {
		cc.cmReplyRoot, cc.cmReplyParent, cc.cmReplyToName = root, parent, author
		cc.openComposer()
	}
}

func (cc *commentComposer[ID]) drawComposer(c *ui.Context, key string, post func()) {
	if !cc.cmOpen {
		ui.Row(c.Key("comment-action")).FillWidth().MaxWidth(panelMaxW).Justify(ui.End).PassThrough().Children(func() {
			railButton(c.Key("write-comment"), watchTab{icon: iconWatchComments, label: "写评论"}, false, railEnd).
				Role(ui.RoleButton).OnClick(cc.openComposer)
		})
		return
	}
	c.OnShortcut(0, ui.KeyEscape, cc.collapseComposer)
	var zero ID
	v := composer{
		key: key, hint: "发一条友善的评论…", label: "评论输入框", send: "发布",
		draft: &cc.cmDraft, field: &cc.cmInputBox, focus: &cc.cmWantFocus, sending: cc.cmSending, submit: post,
		inline: func() {
			quietButton(c.Key("collapse"), iconChevronDown, "收起评论框", "", pal.muted).
				Height(roundSize).Tooltip(tl("收起评论框")).OnClick(cc.collapseComposer)
		},
	}
	if cc.cmReplyRoot != zero {
		v.hint = "写下回复内容…"
		v.over = func() {
			ui.Row(c.Key("reply")).Padding(0, 0, 0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				name := cmp.Or(strings.TrimPrefix(cc.cmReplyToName, "@"), "用户")
				ui.Text(c, tl("回复 @"+name)).FontSize(12).FontWeight(600).TextColor(pal.accent).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("cancel"), iconClose, iconXS, pal.muted, "取消回复").FocusRing(true).Disabled(cc.cmSending).Clicked() {
					cc.cancelReply()
				}
			})
		}
	}
	v.draw(c)
}
