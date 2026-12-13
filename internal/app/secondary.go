package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// Secondary pages sit on top of the active mode's navigation stack. They
// share a stack because settings can open another service's pages without
// switching modes. The mode's top() still identifies the playing item.
type secondaryPage uint8

const (
	pageSettings secondaryPage = iota + 1
	pageUpdate
	pageHub
	pageDownloads
	pagePictures
	pageLogin
	pageTikTokWeb
	pageRelations
	pageGroup
	pageShare
	pageGifts
	pageCollectFolders
	pageNewCollectFolder
	pageLocalManage
	pageHGLogin
	pageHGAccount
	pageBiliLogin
	pageBiliAccount
	pageBiliFav
	pageYTLogin
	pageYTAccount
	pageYTVerify
	pageYTDownloads
	pageYTDownloadOptions
	pageRRLogin
	pageRRWebLogin
	pageRRAccount
	pageTVSites
	pageTVSubs
	pageTVRemote
	pageTVPanLogin
	pageFQAuth
	pageFQSources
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
		switch a.mode {
		case modeHongguo, modeTVBox, modeFanqie:
			a.settingsPage = settingsChannels
		default:
			a.settingsPage = settingsWatch
		}
		a.settingsScroll = [len(settingsPageNames)]ui.ScrollState{}
	}
	a.secondary = append(a.secondary, p)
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
	case pageShare:
		a.shareSlot = nil
	case pageHub:
		a.hubUI.searchSource = ""
	case pageTikTokWeb:
		a.ttWeb.pageGen++
		a.ttWeb.login, a.ttWeb.importOpen, a.ttWeb.title = false, false, ""
		a.ttWeb.cookieDraft = ""
	}
}

func (a *app) backPage() {
	p := a.currentPage()
	switch p {
	case pageLogin:
		a.cancelLogin()
	case pageHGLogin:
		a.hgCloseLogin()
	case pageBiliLogin:
		a.biliCloseLogin()
	case pageYTLogin:
		a.ytCloseLogin()
	case pageYTVerify:
		a.ytCloseVerify()
	case pageYTDownloadOptions:
		a.ytCloseDownloadOptions()
	case pageRRWebLogin:
		a.rrCloseWebLogin()
	case pageRRLogin:
		a.rrCloseLogin()
	case pageTVSubs, pageTVRemote:
		a.tvCloseSourcePage()
	case pageTVPanLogin:
		a.tvClosePanLogin()
	case pageFQAuth:
		a.fqCloseAuthPage()
	case pageFQSources:
		a.fqCloseSourcesPage()
	default:
		a.dropPage(p)
	}
}

func (a *app) pageBlocked() bool {
	return a.currentPage() != 0 || a.brandMenuOpen || a.tvPromptOpen() || a.isShortVideo() && a.lv.confirm != nil
}

func (a *app) secondaryView(c *ui.Context, p secondaryPage) {
	switch p {
	case pageSettings:
		a.settingsView(c)
	case pageUpdate:
		a.updatePage(c)
	case pageHub:
		a.hubPage(c)
	case pageDownloads:
		a.downloadsPage(c)
	case pagePictures:
		a.picViewerPage(c)
	case pageLogin:
		a.loginPanel(c)
	case pageTikTokWeb:
		a.tikTokWebPage(c)
	case pageRelations:
		a.relationsPage(c)
	case pageGroup:
		a.commentGroupPage(c)
	case pageShare:
		a.sharePage(c)
	case pageGifts:
		a.liveGiftPage(c)
	case pageCollectFolders, pageNewCollectFolder:
		a.collectFoldersPage(c)
	case pageLocalManage:
		a.localManagePage(c)
	case pageHGLogin:
		a.hgLoginPage(c)
	case pageHGAccount:
		a.hgAccountPage(c)
	case pageBiliLogin:
		a.biliLoginPage(c)
	case pageBiliAccount:
		a.biliAccountPage(c)
	case pageBiliFav:
		a.biliFavPage(c)
	case pageYTLogin:
		a.ytLoginPage(c)
	case pageYTAccount:
		a.ytAccountPage(c)
	case pageYTVerify:
		a.ytVerifyPage(c)
	case pageYTDownloads:
		a.ytDownloadsPage(c)
	case pageYTDownloadOptions:
		a.ytDownloadOptionsPage(c)
	case pageRRLogin:
		a.rrLoginPage(c)
	case pageRRWebLogin:
		a.rrWebLoginPage(c)
	case pageRRAccount:
		a.rrAccountPage(c)
	case pageTVSites:
		a.tvSitesPage(c)
	case pageTVSubs:
		a.tvSubPage(c)
	case pageTVRemote:
		a.tvRemotePage(c, a.tv)
	case pageTVPanLogin:
		a.tvPanLoginPage(c, a.tv)
	case pageFQAuth:
		a.fqAuthPage(c)
	case pageFQSources:
		a.fqSourcesPage(c)
	}
}

// The hidden players still advance their progress clocks and handle retries.
func (a *app) tickBehindPage(c *ui.Context, m appMode) {
	if m == modeDouyin || m == modeTikTok {
		if s := a.shownVideo(); s != nil && !a.paused {
			if s.albumOpen() {
				if wait := a.tickAlbum(s, a.clockNow()); wait > 0 {
					c.After(wait)
				}
			} else if s.vp != nil {
				a.followVideo()
				c.After(minimizedTick)
			}
		}
		return
	}
	if sp, ok := a.playback(m); ok && sp.tick != nil {
		sp.tick()
		if !sp.paused {
			c.After(minimizedTick)
		}
	}
}

func (a *app) pageBody(c *ui.Context, key, title string, maxWidth float32, body func(ui.Element)) {
	w, _ := c.Size()
	bar := c.TitleBar()
	theme := *c.Theme()
	theme.Background = pal.popover
	ui.Themed(c.Key(key), &theme).Fill().Background(pal.bg).AlignItems(ui.Center).Children(func() {
		back := false
		ui.Row(c.Key(key+"-bar")).FillWidth().Height(max(float32(topBarHeight), bar.Bottom)).
			Padding(0, 16+windowTitleBarRight(c), 0, max(float32(16), bar.Left+8)).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			back = iconButton(c.Key(key+"-back"), iconBack, iconLG, pal.strong, "返回").Tooltip(tl("返回")).Clicked()
			ui.Text(c, tl(title)).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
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
