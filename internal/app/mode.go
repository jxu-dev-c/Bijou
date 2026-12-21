package app

import (
	"cmp"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// appMode selects which top-level product surface is active in the window.
type appMode uint8

const (
	modeBili appMode = iota
	modeYouTube
)

func (m appMode) String() string {
	switch m {
	case modeBili:
		return "bilibili"
	case modeYouTube:
		return "youtube"
	}
	return ""
}

func parseAppMode(s string) appMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bilibili", "bili":
		return modeBili
	case "youtube", "yt":
		return modeYouTube
	}
	return modeBili
}

func (a *app) windowTitle() string { return brandName }

func (a *app) brandLogo() *ui.Bitmap { return modeLogo(a.mode) }

func modeTitle(m appMode) string { return sourceLabel(m) }

func modeLogo(m appMode) *ui.Bitmap {
	switch m {
	case modeBili:
		return biliLogo
	case modeYouTube:
		return youtubeLogo
	}
	return logo
}

func (a *app) biliDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) biliConfig() bili.Config {
	return bili.Config{
		ProfileDir: a.biliDir(),
		Direct:     true,
		// mygo draws Windows video into 8-bit BGRA (mf_windows.go), so an HDR
		// tier only tone-maps to a darker SDR picture than 4K; the web player
		// hides it on SDR screens too.
		SDROnly: runtime.GOOS == "windows",
	}
}

// ensureBili lazily creates the MyBili state and pure-Go Bilibili client on
// first entry into MyBili mode.
func (a *app) ensureBili() *biliApp {
	if a.bili != nil {
		return a.bili
	}
	cfg := a.biliConfig()
	b := newBiliApp(cfg)
	newSvc := a.newBiliService
	if newSvc == nil {
		newSvc = func(c bili.Config) bili.Service {
			return bili.New(c)
		}
	}
	b.svc = newSvc(cfg)
	b.initImages(a)
	a.bili = b
	return b
}

// biliSuspend releases active Bilibili media playback when leaving MyBili mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) biliSuspend() {
	if a.bili != nil {
		a.bili.prefetch.clear()
		a.biliCloseLogin()
		if a.bili.player != nil {
			bp := a.bili.player
			if bp.pl.vp != nil && !bp.finished {
				bp.resume = bp.currentPos()
				a.biliReportProgress(bp, bp.resume, true)
			}
			bp.releasePlayer()
		}
		if a.bili.live != nil {
			a.biliReleaseLive()
		}
		a.bili.img.clear()
	}
	a.dropPicture(modeBili)
}

// biliClose cleans up Bilibili resources on window close.
func (a *app) biliClose() {
	a.biliSuspend()
	a.bili = nil
}

func (a *app) ytDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) ytConfig() yt.Config {
	return yt.Config{
		ProfileDir: a.ytDir(),
		ProxyURL:   strings.TrimSpace(a.proxyURL),
		AllowAV1:   ytSupportsAV1Hardware(),
		PreferH264: !ytSupportsAV1Hardware(),
		WebCookies: ytWebSignIn,
		Lang:       ytHL,
	}
}

// ensureYT lazily creates the MyYouTube state and pure-Go YouTube client on
// first entry into MyYouTube mode.
func (a *app) ensureYT() *ytApp {
	if a.yt != nil {
		return a.yt
	}
	cfg := a.ytConfig()
	y := newYTApp(cfg)
	newSvc := a.newYTService
	if newSvc == nil {
		newSvc = func(c yt.Config) yt.Service {
			return yt.New(c)
		}
	}
	y.svc = newSvc(cfg)
	a.ytWeb.a = a
	a.ytWeb.seedSigning(y.svc)
	y.initImages(a)
	y.loadDownloads()
	a.yt = y
	return y
}

// ytSuspend releases active YouTube media playback when leaving MyYouTube mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) ytSuspend() {
	if a.yt != nil {
		a.yt.prefetch.close()
		a.ytCloseLogin()
		a.ytCloseVerify()
		a.ytCheckpoint()
		if a.yt.player != nil {
			yp := a.yt.player
			if yp.pl.vp != nil && !yp.finished {
				yp.resume = yp.at()
			}
			yp.releasePlayer()
		}
		a.yt.img.clear()
	}
	a.dropPicture(modeYouTube)
}

// ytClose cleans up YouTube resources on window close.
func (a *app) ytClose() {
	a.ytSuspend()
	if a.yt != nil {
		for _, job := range a.yt.downloads {
			if job.cancel != nil {
				job.cancel()
			}
		}
	}
	a.yt = nil
}

func (a *app) switchMode(next appMode) {
	if int(next) >= modeCount {
		return
	}
	a.videos.active = false
	a.brandMenuOpen = false
	a.bijouHomeOpen = false
	if next == a.mode && (next == modeBili && a.bili != nil || next == modeYouTube && a.yt != nil) {
		return
	}
	a.closeAISubSession()
	for a.currentPage() != 0 {
		a.backPage()
	}
	if a.theater {
		a.setFullScreen(false)
	}

	out := a.mode
	if a.split.on && next == a.split.side { // 分屏: the side's mode comes here, this one goes beside it
		a.split.setSide(onOff(sideable(out), out, modeNone))
		a.muted, a.split.sideMuted = a.split.sideMuted, a.muted // each pane's sound goes with what it plays
		a.volume, a.split.sideVolume, a.split.sideVolumeSet = a.sideVolume(), a.volume, true
	}
	if !a.split.on || out != a.split.side {
		a.suspendMode(out)
	}
	if a.split.on { // the players changed panes: each surface places its own afresh, hiding none
		a.mainVideo.player, a.splitVideo.player = nil, nil
	}
	a.clearDanmakuCanvases()

	leftYouTube := a.mode == modeYouTube && next != modeYouTube && !(a.split.on && a.split.side == modeYouTube)
	a.agentMoved(a.mode, next)
	a.split.prev = a.mode
	a.mode = next
	if leftYouTube {
		a.ytWeb.touch() // shorten idle timeout after leaving YouTube
	}
	if a.win != nil {
		a.win.SetTitle(a.windowTitle())
	}
	a.enterMode(next)
	a.applyRate()
	if a.split.on {
		a.setVolume(a.volume, a.muted) // each player to the mute of the pane it is in now
		a.redrawerMode(next)
	}
	a.saveSettings()
	a.redraw()
}

const modeCount = int(modeYouTube) + 1

// modeLayout is the order the modes are listed in and the ones the lists
// leave out (#197), which the brand menu, the edge dock and 循环切换模式 go
// by alike. Its zero value lists every mode, in appMode's order.
type modeLayout struct {
	rank   [modeCount]int8 // where each mode is listed; ties keep appMode's order
	hidden [modeCount]bool
}

// ordered is every mode in the order the lists have them.
func (l modeLayout) ordered() []appMode {
	ms := make([]appMode, modeCount)
	for i := range ms {
		ms[i] = appMode(i)
	}
	slices.SortStableFunc(ms, func(x, y appMode) int { return cmp.Compare(l.rank[x], l.rank[y]) })
	return ms
}

// shown is the modes the lists show, in their order.
func (l modeLayout) shown() []appMode {
	return slices.DeleteFunc(l.ordered(), func(m appMode) bool { return l.hidden[m] })
}

// move swaps m with the mode d places from it, if there is one.
func (l *modeLayout) move(m appMode, d int) {
	ms := l.ordered()
	i := slices.Index(ms, m)
	if j := i + d; j >= 0 && j < len(ms) {
		ms[i], ms[j] = ms[j], ms[i]
	}
	for r, m := range ms {
		l.rank[m] = int8(r)
	}
}

// hide leaves m out of the lists, or puts it back; the last mode shown
// stays, so that the lists always offer one.
func (l *modeLayout) hide(m appMode, hidden bool) {
	if hidden && !l.hidden[m] && len(l.shown()) == 1 {
		return
	}
	l.hidden[m] = hidden
}

// names is l as the settings keep it, by appMode.String: nil for the
// order and the hidden of the zero layout.
func (l modeLayout) names() (order, hidden []string) {
	ms := l.ordered()
	for i, m := range ms {
		if m != appMode(i) {
			order = make([]string, len(ms))
			for i, m := range ms {
				order[i] = m.String()
			}
			break
		}
	}
	for _, m := range ms {
		if l.hidden[m] {
			hidden = append(hidden, m.String())
		}
	}
	return order, hidden
}

// parseModeLayout reads a layout as names writes it. Modes it does not
// list come after those it does, as one added in an update; a name it
// does not know is left out; and with every mode hidden, the first shows.
func parseModeLayout(order, hidden []string) modeLayout {
	byName := func(s string) (appMode, bool) {
		for i := range modeCount {
			if appMode(i).String() == s {
				return appMode(i), true
			}
		}
		return 0, false
	}
	var ms []appMode
	listed := [modeCount]bool{}
	for _, s := range order {
		if m, ok := byName(s); ok && !listed[m] {
			listed[m] = true
			ms = append(ms, m)
		}
	}
	for i := range modeCount {
		if !listed[i] {
			ms = append(ms, appMode(i))
		}
	}
	var l modeLayout
	for r, m := range ms {
		l.rank[m] = int8(r)
	}
	for _, s := range hidden {
		if m, ok := byName(s); ok {
			l.hidden[m] = true
		}
	}
	if len(l.shown()) == 0 {
		l.hidden[l.ordered()[0]] = false
	}
	return l
}

func (a *app) cycleMode() {
	ms := a.modes.shown()
	i := slices.Index(ms, a.mode)
	for n := 1; n <= len(ms); n++ {
		next := ms[(i+n)%len(ms)]
		if a.split.on && next == a.split.side {
			continue
		}
		if a.switchMode(next); a.mode == next {
			return
		}
	}
}

// suspendMode lets m's players and streams go as it leaves the window,
// keeping where each got to for when it comes back.
func (a *app) suspendMode(m appMode) {
	switch m {
	case modeBili:
		if m == a.mode { // 小窗 shows the main pane's video (#297)
			a.setPip(false)
		}
		a.biliSuspend()
	case modeYouTube:
		a.ytSuspend()
	}
}

// enterMode makes m ready to show: its service made once, what it shows
// loaded, its player opened again where it was left.
func (a *app) enterMode(m appMode) {
	switch m {
	case modeBili:
		a.ensureBili()
		a.biliEnsureActiveLoaded()
	case modeYouTube:
		a.ensureYT()
		a.ytEnsureActiveLoaded()
		a.ytPrewarm()
	}
}

func brandBarLeftFor(goos string) float32 {
	if goos == "windows" || goos == "linux" {
		return 20
	}
	return contentLeft + 8
}

func brandBarLeft() float32 {
	return brandBarLeftFor(runtime.GOOS)
}

// windowButtonsInset is how far in from the left and right edges a strip
// along a player's top edge keeps, pad clear of the window's own buttons:
// macOS's traffic lights on the left, Windows' on the right. Only 网页全屏
// puts the player under them; full screen hides them, and TitleBar is zero.
func (a *app) windowButtonsInset(c *ui.Context, pad float32) (left, right float32) {
	if !a.theater {
		return pad, pad
	}
	bar := c.TitleBar()
	rightInset := bar.Right
	if a.splitHorizontal() {
		rightInset = 0
	}
	return bar.Left + pad, rightInset + pad
}

func (a *app) brandMenuLeft() float32 {
	return a.contentBarLeft()
}

// brandSwitcher renders the unified top-left brand pill button that opens the
// mode-switching popover menu. Using ui.ButtonBase ensures clicks are handled
// instead of being swallowed by a parent DragWindow region.
func (a *app) brandSwitcher(c *ui.Context) {
	b := ui.ButtonBase(c.Key("brand-switcher")).Row().Height(34).Padding(0, 10, 0, 6).Gap(7).Radius(10).
		AlignItems(ui.Center).Shrink(1).MinWidth(0).FocusRing(false).Label(tl("切换模式"))
	switch {
	case a.brandMenuOpen:
		b.Background(pal.press).Border(1, pal.hairline)
	case b.Hovered():
		b.Background(pal.hover)
	}
	b.Children(func() {
		badge, title := a.brandLogo(), tl(a.navigationTitle())
		if a.bijouHomeOpen {
			badge = logo
		} else if !a.splitHorizontal() {
			title = joinMeta(tl(sourceLabel(a.mode)), title)
		}
		brandBadge(c, badge, badgeMD)
		name := rawText(c, title).FontSize(15.5).FontWeight(700).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0)
		if name.Truncated() {
			b.Tooltip(rawStr(title))
		}
		ui.Icon(c, iconChevronDown).Size(iconSM, iconSM).TextColor(onOff(a.brandMenuOpen || b.Hovered(), pal.text, pal.muted))
	})
	if b.Clicked() {
		a.brandMenuOpen = !a.brandMenuOpen
	}
}

// modeAbout is what the brand menu says under each mode's name, and the
// short name the edge dock gives it.
var modeAbout = [modeCount]struct{ short, sub string }{
	modeBili:    {"B站", "B站首页 · 热门 · 弹幕"},
	modeYouTube: {"YouTube", "YouTube · 双语字幕 · 订阅"},
}

// modeKeyName is the window key that switches to m, ⌘1 to ⌘2 in appMode's
// order whatever order the lists have.
func modeKeyName(m appMode) string {
	return onOff(runtime.GOOS == "darwin", "⌘", "Ctrl+") + strconv.Itoa(int(m)+1)
}

// brandMenu renders the floating glass mode-switcher popover and an outside
// click-catcher backdrop while a.brandMenuOpen is true.
func (a *app) brandMenu(c *ui.Context, x float32) {
	if !a.brandMenuOpen {
		return
	}
	ui.Box(c.Key("brand-menu-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(70).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				a.brandMenuOpen = false
				return true
			}
			return false
		})

	ui.Column(c.Key("brand-menu")).Absolute().Top(50).Left(x).Width(272).Padding(6).Gap(4).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow).ZIndex(75).Children(func() {
		for _, m := range a.modes.shown() {
			active := a.mode == m
			name, label, subtitle, badge := modeTitle(m), "切换到 "+modeTitle(m), modeAbout[m].sub, modeLogo(m)
			if a.split.on && m == a.split.side {
				subtitle = "在副栏播放 · 点这里换到主栏"
			}
			b := ui.ButtonBase(c.Key("mode:"+m.String())).Row().Padding(9, 10).Gap(10).Radius(10).
				AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Drag(modeDrag{mode: m})
			switch {
			case b.Hovered():
				b.Background(pal.hover)
			case active:
				b.Background(pal.press)
			}
			b.Children(func() {
				brandBadge(c, badge, badgeLG)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(name)).FontSize(13.5).FontWeight(onOff(active, 700, 600)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
					ui.Text(c, tl(subtitle)).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(modeKeyName(m))).FontSize(11).TextColor(pal.faint).SingleLine()
					ui.Box(c).Size(14, 14).Center().Children(func() {
						if active {
							ui.Icon(c, iconCheck).Size(iconSM, iconSM).TextColor(pal.accent)
						}
					})
				})
			})
			if b.Clicked() {
				a.openChannel(m)
			}
			if b.Dragging() { // the menu and its backdrop go, for the drop targets under them
				a.brandMenuOpen = false
			}
		}
		ui.Box(c).Height(1).Margin(2, 6).Background(pal.hairline)
		// 分屏 (#166): what plays in a long-video mode goes beside the main pane.
		// keys is the shortcut that does the same, shown at its right (#288).
		action := func(key string, icon *ui.SVG, title, sub, keys string) bool {
			b := ui.ButtonBase(c.Key(key)).Row().Padding(8, 10).Gap(10).Radius(10).AlignItems(ui.Center).FocusRing(false).Label(tl(title))
			if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Box(c).Size(28, 28).Center().Children(func() { ui.Icon(c, icon).Size(iconLG, iconLG).TextColor(pal.text) })
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
					ui.Text(c, tl(sub)).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
				if keys != "" {
					ui.Text(c, tl(keys)).FontSize(11).TextColor(pal.faint).SingleLine()
				}
			})
			return b.Clicked()
		}
		if !a.split.on && !a.splitSources && action("videos", iconPlayNow, "长视频", "影片与剧集", "") {
			a.openVideos(a.mode)
		}
		_, playing := a.playback(a.mode)
		splitKey, pinKey, closeKey := a.splitKeyName(), "", ""
		if sideable(a.mode) && playing { // what splitKey does now
			pinKey = splitKey
		} else {
			closeKey = splitKey
		}
		if !a.split.on {
			sub := "副栏接着播上次的长视频，主栏照常用"
			if playing {
				sub = "这里在播的挪到副栏，主栏回到上一个模式"
			}
			if action("split-open", iconLayers, "分屏", sub, splitKey) {
				a.brandMenuOpen = false
				a.splitOpen()
			}
		} else {
			if sideable(a.mode) && action("split-pin", iconPin, "固定到分屏", "把这里在播的挪到副栏", pinKey) {
				a.brandMenuOpen = false
				a.splitPin()
			}
			if action("split-close", iconClose, "退出分屏", "副栏停止播放，只留主栏", closeKey) {
				a.brandMenuOpen = false
				a.splitClose()
			}
		}
		// Quit (#261): the frameless window has no close button of its own.
		if action("quit", iconLogout, "退出 Bijou", "关闭窗口并退出程序", "") {
			a.brandMenuOpen = false
			a.quit()
		}
	})
}

// modeDock is the mode switcher that comes out of the window's left edge
// while a player shows (#197), so that another mode is a click away however
// deep the page: the pointer resting dockDwell at the edge brings it out, and
// it goes once the pointer has been dockLinger away from it.
type modeDock struct {
	edgeAt time.Time // when the pointer came to the edge; zero away from it
	awayAt time.Time // when the pointer left the dock out; zero near it
	open   bool
}

const (
	dockEdge   = 6  // how near the left edge the pointer brings the dock out
	dockReach  = 96 // how near it the pointer keeps the dock out: its width and a margin
	dockDwell  = 150 * time.Millisecond
	dockLinger = 400 * time.Millisecond
)

var dockMotion = ui.ElementTransition{
	Duration: 160 * time.Millisecond,
	Ease:     smoothstep,
	Enter:    &ui.Motion{X: -12},
	Exit:     &ui.Motion{X: -12},
}

// edgeDock brings the dock out, or puts it away, by where the pointer is
// in the window (px, over), and draws it while it is out. offered is false
// where it has no place: no player showing, or a dialog or menu over it.
func (a *app) edgeDock(c *ui.Context, px float32, over, offered bool) {
	d := &a.edge
	if !offered || a.dockOff {
		*d = modeDock{}
		return
	}
	now := c.Now()
	wait := func(since *time.Time, d time.Duration) bool {
		if since.IsZero() {
			*since = now
		}
		left := d - now.Sub(*since)
		if left > 0 {
			c.After(left)
		}
		return left > 0
	}
	switch {
	case !d.open && over && px <= dockEdge:
		if !wait(&d.edgeAt, dockDwell) {
			*d = modeDock{open: true}
		}
	case !d.open:
		d.edgeAt = time.Time{}
	case over && px <= dockReach:
		d.awayAt = time.Time{}
	case !wait(&d.awayAt, dockLinger):
		*d = modeDock{}
	}
	_, h := c.Size()
	ui.Column(c.Key("mode-dock-rail")).Absolute().Top(0).Bottom(0).Left(8).Justify(ui.Center).ZIndex(65).
		HitTest(func(float32, float32, ui.Rect) bool { return false }).Children(func() {
		if !d.open {
			return
		}
		dockPanel := ui.Scroll(c.Key("mode-dock")).MaxHeight(h-16).Padding(6).Gap(4).Radius(14).
			Shadow(0, 12, 32, -8, pal.cardShadow).
			Transition(dockMotion).Label(tl("切换模式"))
		bijouApplyGlass(c, dockPanel, pal.dark)
		dockPanel.Children(func() {
			for _, m := range a.modes.shown() {
				a.dockItem(c, m)
			}
		})
	})
}

// dockItem is m in the edge dock: its logo and short name, a click from
// switching to it as the brand menu does.
func (a *app) dockItem(c *ui.Context, m appMode) {
	active := m == a.mode
	name, about := modeAbout[m].short, modeAbout[m].sub
	if a.split.on && m == a.split.side {
		name, about = name+"·副", "在副栏播放 · 点这里换到主栏"
	}
	b := ui.ButtonBase(c.Key("dock:" + m.String())).Column().Width(60).PaddingY(7).Gap(4).Radius(10).
		AlignItems(ui.Center).Label(tl("切换到 " + modeTitle(m))).Tooltip(tl(modeTitle(m) + " · " + about + "（" + modeKeyName(m) + "）")).
		Drag(modeDrag{mode: m})
	switch {
	case b.Hovered():
		b.Background(pal.hover)
	case active:
		b.Background(pal.press)
	}
	b.Children(func() {
		brandBadge(c, modeLogo(m), badgeLG)
		ui.Text(c, tl(name)).FontSize(11).FontWeight(onOff(active, 600, 400)).TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
	})
	if b.Clicked() {
		a.edge = modeDock{}
		a.openChannel(m)
	}
	if b.Dragging() {
		a.edge = modeDock{}
	}
}

// modeSettings is 设置 → 频道与账号's mode ordering, visibility, launch page
// and edge dock controls (#197).
func (a *app) modeSettings(c *ui.Context, group func(string, func()), row func(string, string, func()), seg func(string, string, string, []string, func(string))) {
	group("频道顺序与显示", func() {
		row("侧栏来源", "聚合为「长视频」，或分开显示各频道", func() {
			seg("sidebarSources", "侧栏来源", onOff(a.splitSources, "分开", "聚合"), []string{"聚合", "分开"}, func(v string) {
				a.splitSources = v == "分开"
			})
		})
		ms := a.modes.ordered()
		lastShown := len(a.modes.shown()) == 1
		moveBtn := func(key string, icon *ui.SVG, label string, disabled bool) bool {
			b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().FocusRing(false).
				Disabled(disabled).Label(tl(label)).Border(1, pal.hairline)
			if disabled {
				b.Opacity(0.32)
			} else if b.Hovered() || b.FocusVisible() {
				b.Background(pal.press)
			} else {
				b.Background(pal.pillBg)
			}
			b.Children(func() {
				ui.Icon(c, icon).Size(iconSM, iconSM).TextColor(onOff(b.Hovered() && !disabled, pal.strong, pal.muted))
			})
			return !disabled && b.Clicked()
		}
		for i, m := range ms {
			row(modeTitle(m), modeAbout[m].sub, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if moveBtn("mode-up:"+m.String(), iconChevronUp, modeTitle(m)+" 上移", i == 0) {
						a.modes.move(m, -1)
					}
					if moveBtn("mode-down:"+m.String(), iconChevronDown, modeTitle(m)+" 下移", i == len(ms)-1) {
						a.modes.move(m, 1)
					}
					shown := !a.modes.hidden[m]
					sw := ui.Switch(c.Key("mode-shown:"+m.String()), &shown).Label(tl("显示 " + modeTitle(m))).Disabled(shown && lastShown)
					if sw.Changed() {
						a.modes.hide(m, !shown)
					}
				})
			})
		}
		row("恢复默认", "顺序和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个", func() {
			order, hidden := a.modes.names()
			if ui.Button(c.Key("modes-reset"), tl("恢复默认")).Disabled(order == nil && hidden == nil && !a.splitSources).Clicked() {
				a.modes = modeLayout{}
				a.splitSources = false
			}
		})
	})
	group("启动与快捷切换", func() {
		row("左边缘呼出频道浮窗", "播放时把鼠标停在窗口最左边，弹出频道列表", func() {
			on := !a.dockOff
			if ui.Switch(c.Key("edgeDock"), &on).Label(tl("左边缘模式浮窗开关")).Changed() {
				a.dockOff = !on
			}
		})
	})
}
