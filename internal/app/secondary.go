package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// Pages and dialogs sit on top of the active mode's navigation stack. They
// share a stack because settings can open another service's pages without
// switching modes. The mode's top() still identifies the playing item.
type secondaryPage uint8

const (
	pageSettings secondaryPage = iota + 1
	pageUpdate
	pageHub
	pagePictures
	pageBiliLogin
	pageBiliAccount
	pageBiliFav
	pageYTLogin
	pageYTAccount
	pageYTVerify
	pageYTDownloads
)

func (a *app) currentPage() secondaryPage {
	if n := len(a.secondary); n > 0 {
		return a.secondary[n-1]
	}
	return 0
}

func (a *app) onPage(p secondaryPage) bool { return a.currentPage() == p }

func (a *app) hasPage(p secondaryPage) bool { return slices.Contains(a.secondary, p) }

func (a *app) pushPage(p secondaryPage) {
	if a.hasPage(p) {
		return
	}
	if p == pageSettings {
		a.settingsPage = settingsWatch
		a.settingsScroll = [len(settingsPageNames)]ui.ScrollState{}
	}
	a.secondary = append(a.secondary, p)
	if a.playbackCovered() {
		a.pausePlayback()
	}
}

// Browsing can cover a watch page without popping it. Account and login
// dialogs belong to the player, and picture-in-picture stays visible.
func (a *app) playbackCovered() bool {
	if a.pipOn {
		return false
	}
	switch a.contentPage() {
	case pageHub, pageYTDownloads, pageSettings, pageUpdate:
		return true
	}
	return a.bijouHomeOpen
}

// A request may finish after another page opened. Remove only its own entry.
func (a *app) dropPage(p secondaryPage) {
	i := slices.Index(a.secondary, p)
	if i < 0 {
		return
	}
	a.secondary = slices.Delete(a.secondary, i, i+1)
	switch p {
	case pageSettings:
		a.closeSettings()
	case pageHub:
		a.hubUI.hubSearchResults = nil
	}
}

func (a *app) backPage() {
	p := a.currentPage()
	switch p {
	case pageHub:
		if r := a.hubUI.hubSearchResults; a.hubUI.mode == hubPanelSearch && r != nil && r.parent != nil {
			a.hubUI.hubSearchResults = r.parent
			return
		}
		a.dropPage(p)
	case pageBiliLogin:
		a.biliCloseLogin()
	case pageYTLogin:
		a.ytCloseLogin()
	case pageYTVerify:
		a.ytCloseVerify()
	default:
		a.dropPage(p)
	}
}

func (a *app) pageBlocked() bool {
	return a.currentPage() != 0 || a.overlayOpen()
}

func (a *app) overlayOpen() bool {
	return a.brandMenuOpen
}

// A dialog acts on the item or account in the view underneath it. Only the
// top dialog is drawn, so creating a folder replaces the picker in place.
func (p secondaryPage) dialog() func(*app, *ui.Context) {
	switch p {
	case pagePictures:
		return (*app).picViewerDialog
	case pageBiliLogin:
		return (*app).biliLoginDialog
	case pageBiliAccount:
		return (*app).biliAccountDialog
	case pageBiliFav:
		return (*app).biliFavDialog
	case pageYTAccount:
		return (*app).ytAccountDialog
	}
	return nil
}

func (a *app) contentPage() secondaryPage {
	for _, p := range slices.Backward(a.secondary) {
		if p.dialog() == nil {
			return p
		}
	}
	return 0
}

// Dialogs block player input but keep the picture visible. The lightbox
// takes over the picture, as do pages with their own native web views.
func (a *app) hideVideo() bool {
	return a.contentPage() != 0 || a.onPage(pagePictures) || a.overlayOpen()
}

func (a *app) secondaryView(c *ui.Context, p secondaryPage) {
	if tab := a.homeTab(); tab == homeHistory || tab == homeDownloads || tab == homeResults {
		a.homeView(c, tab)
		return
	}
	switch p {
	case pageSettings:
		a.settingsView(c)
	case pageUpdate:
		a.updatePage(c)
	case pageHub:
		a.hubPage(c)
	case pageYTLogin:
		a.ytLoginPage(c)
	case pageYTVerify:
		a.ytVerifyPage(c)
	case pageYTDownloads:
		w, _ := c.Size()
		w -= a.pageLeft()
		a.pageBody(c, "yt-downloads", "下载列表", w, func(ui.Element) {
			a.homeDownloadsList(c, w)
		})
	}
}

// The hidden players still advance their progress clocks and handle retries.
func (a *app) tickBehindPage(c *ui.Context) {
	follow := func(vp videoPlayer) {
		if s, ok := vp.(*streamPlayer); ok {
			s.update()
		}
	}
	paused := true
	switch {
	case a.mode == modeBili && a.bili != nil:
		if top := a.bili.top(); top != nil && top.kind == biliPageLive && a.bili.live != nil {
			follow(a.bili.live.pl.vp)
			paused = a.bili.live.paused
		} else if bp := a.bili.player; bp != nil {
			follow(bp.pl.vp)
			a.biliTick(bp, bp.at(), bp.duration())
			paused = bp.paused
		}
	case a.mode == modeYouTube && a.yt != nil && a.yt.player != nil:
		yp := a.yt.player
		follow(yp.pl.vp)
		a.ytUpdatePlayback(yp, yp.at(), yp.duration())
		paused = yp.paused
	}
	if !paused {
		c.After(minimizedTick)
	}
}

func (a *app) pageBody(c *ui.Context, key, title string, maxWidth float32, body func(ui.Element)) {
	a.pageBodyWithToolbar(c, key, title, maxWidth, nil, body)
}

func (a *app) pageBodyWithToolbar(c *ui.Context, key, title string, maxWidth float32, toolbar func(), body func(ui.Element)) {
	w, h := c.Size()
	bar := c.TitleBar()
	left := float32(0)
	if a.libraryPage() {
		left = a.pageLeft()
		w -= left
		defer a.libraryNav(c, h)
	}
	theme := *c.Theme()
	theme.Background = pal.popover
	ui.Themed(c.Key(key), &theme).Fill().Background(pal.bg).PaddingStart(left).AlignItems(ui.Center).Children(func() {
		back := false
		ui.Row(c.Key(key+"-bar")).FillWidth().Height(windowBarHeight(c, max(topBarHeight, bar.Bottom))).
			Padding(0, 16+windowTitleBarRight(c), 0, max(float32(16), bar.Left+8-left)).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			if left > 0 && a.sidebarHidden() {
				a.sidebarToggleButton(c, "library-expand")
			}
			back = iconButton(c.Key(key+"-back"), iconBack, iconLG, pal.strong, "返回").Tooltip(tl("返回")).Clicked()
			ui.Text(c, tl(title)).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if toolbar != nil {
				toolbar()
			}
		})
		if back {
			a.escape()
			return
		}
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		panel := ui.Column(c.Key(key + "-body")).Width(min(w, maxWidth)).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
		panel.Children(func() { body(panel) })
	})
}

func formScroll(c *ui.Context) ui.Element {
	return ui.Scroll(c).Grow(1).MinHeight(0).Padding(28, 24).Gap(16).AlignItems(ui.Stretch)
}

func dialogScroll(c *ui.Context) ui.Element {
	return ui.Scroll(c).Shrink(1).MinHeight(0).Gap(14).AlignItems(ui.Stretch)
}

func (a *app) dialog(c *ui.Context, key string, body func(back, panel ui.Element)) {
	p, open := a.currentPage(), true
	ui.DialogBase(c.Key(key), &open, func(back, panel ui.Element) {
		if panel.OverlayShortcut(0, ui.KeyBack) {
			open = false
		}
		body(back, panel)
	})
	if !open && a.onPage(p) {
		a.backPage()
	}
}

func (a *app) actionDialog(c *ui.Context, key, title string, width float32, body func()) {
	w, h := c.Size()
	a.dialog(c, key, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(min(width, w-32)).MaxHeight(h-32).Padding(18, 20).Gap(12).Radius(panelRadius).
			AlignItems(ui.Stretch).Label(tl(title))
		floating(c, panel, a.showsPlayer())
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0).SingleLine()
			if iconButton(c.Key(key+"-close"), iconClose, iconMD, pal.muted, "关闭").Clicked() {
				a.backPage()
			}
		})
		body()
	})
}
