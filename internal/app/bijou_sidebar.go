package app

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"douyin/internal/hub"

	"github.com/egoist/mygo/ui"
)

// sidebarExpanded reports whether the full 220px Apple TV macOS sidebar is
// active: there is room for it and 隐藏侧栏 has not put it away.
func (a *app) sidebarExpanded() bool {
	return !a.sidebarCollapsed && a.sidebarRoom()
}

// sidebarHidden reports whether only 隐藏侧栏 keeps the wide sidebar away,
// so a page's toolbar offers 显示侧栏 to bring it back (#11).
func (a *app) sidebarHidden() bool {
	return a.sidebarCollapsed && a.sidebarRoom()
}

// sidebarRoom reports whether the window size and playback state leave room
// for the wide sidebar. Narrow windows (< 1180) and active video playback /
// split / theater states yield it so the cinema stage takes priority. Creator
// pages also use the full window; their background must not leave a
// transparent sidebar strip.
func (a *app) sidebarRoom() bool {
	if !a.bijouHomeOpen {
		switch a.mode {
		case modeBili:
			if a.bili != nil && a.bili.top() != nil && a.bili.top().kind == biliPageSpace {
				return false
			}
		case modeYouTube:
			if a.yt != nil && a.yt.top() != nil && a.yt.top().kind == ytPageChannel {
				return false
			}
		}
	}
	return a.winW >= bijouSidebarBreakpoint && !a.showsPlayer() && !a.dockAway() && !a.split.on && !a.theater
}

// sidebarShortcut is the modifier set of 显示/隐藏侧栏 with S: ⌃⌘ on macOS,
// Ctrl+Alt elsewhere, where Cmd is Ctrl and Ctrl+S alone would be save.
func sidebarShortcut(goos string) ui.Modifiers {
	return ui.Ctrl | onOff(goos == "darwin", ui.Super, ui.Alt)
}

// toggleSidebar collapses or expands the Apple TV sidebar (⌃⌘S).
func (a *app) toggleSidebar() {
	a.sidebarCollapsed = !a.sidebarCollapsed
}

// contentBarLeft is the left inset of a page's top toolbar: right of the 220px
// sidebar when expanded, or clear of macOS traffic lights / left rail otherwise.
func (a *app) contentBarLeft() float32 {
	if a.sidebarExpanded() {
		return bijouSidebarPageLeft
	}
	return brandBarLeft()
}

// openBijouHome switches the main stage to the full-page Apple TV Up Next view.
func (a *app) openBijouHome() {
	a.hubCheckpointActive()
	a.hubUI.open = false
	a.hubUI.searchSource = ""
	a.bijouHomeOpen = true
}

// openActiveDownloads opens the downloads dialog appropriate for the active channel.
func (a *app) openActiveDownloads() {
	if a.mode == modeYouTube && a.yt != nil {
		a.yt.downloadsOpen = true
		return
	}
	a.dl.open = true
}

// openBijouSearch opens the cross-source search experience from the sidebar.
func (a *app) openBijouSearch() {
	a.hubUI.searchSource = ""
	a.bijouHomeOpen = true
	a.bijouHomeFocusSearch = true
}

// navigationTitle names the visible page without loading inactive channels.
// The two shared destinations take precedence over the source beneath them.
func (a *app) navigationTitle() string {
	switch {
	case a.bijouHomeOpen:
		return "继续观看"
	case a.videoRoot():
		return "长视频"
	case a.isShortVideo() && len(a.pages) > 0:
		return a.cur().title
	case a.mode == modeHongguo && a.hg != nil:
		if p := a.hg.top(); p != nil {
			return p.title
		}
		return a.hg.root.title()
	case a.mode == modeBili && a.bili != nil:
		if p := a.bili.top(); p != nil {
			return p.title
		}
		return a.bili.root.title()
	case a.mode == modeYouTube && a.yt != nil:
		if p := a.yt.top(); p != nil {
			return p.title
		}
		return a.yt.root.title()
	case a.mode == modeRenren && a.rr != nil:
		if p := a.rr.top(); p != nil {
			return p.title
		}
		return a.rr.root.title()
	case a.mode == modeTVBox && a.tv != nil:
		if p := a.tv.top(); p != nil {
			return p.title
		}
		for _, item := range tvRoots {
			if item.root == a.tv.root {
				return item.label
			}
		}
	case a.mode == modeFanqie && a.fq != nil:
		if p := a.fq.top(); p != nil {
			return p.title
		}
		for _, item := range fqRoots {
			if item.root == a.fq.root {
				return item.label
			}
		}
	}
	return sourceLabel(a.mode)
}

// sidebarToggleButton renders the macOS sidebar toggle icon button (⌃⌘S).
func (a *app) sidebarToggleButton(c *ui.Context, key string) {
	label := onOff(a.sidebarExpanded(), "隐藏侧栏", "显示侧栏")
	tip := label + onOff(runtime.GOOS == "darwin", " (⌃⌘S)", " (Ctrl+Alt+S)")
	btn := iconButton(c.Key(key), iconSidebar, iconMD, pal.muted, label)
	btn.Tooltip(tl(tip))
	if btn.Clicked() {
		a.toggleSidebar()
	}
}

// renderSideNav renders either the full Apple TV macOS-native sidebar (when
// window width >= 1180 and expanded) or the compact floating icon rail (narrow
// windows, collapsed state, or dockAway playback).
func (a *app) renderSideNav(c *ui.Context, key string, winH float32, rows, divs int, railBody func(dockLook), channelRoots func(dockLook)) {
	if !a.sidebarExpanded() {
		addUpNext := !a.bijouHomeOpen
		totalRows := rows
		if addUpNext {
			totalRows++
		}
		dock, look := a.dockFrame(c, key, winH, totalRows, divs)
		dock.Children(func() {
			if addUpNext {
				if dockRow(c, key+":upnext", iconPlayNow, "继续观看", false, pal.accent, look, "") {
					a.openBijouHome()
				}
			}
			railBody(look)
		})
		return
	}
	a.bijouSidebar(c, key, channelRoots)
}

// bijouSidebar draws the full-height translucent Apple TV macOS sidebar:
// window-drag header clearing traffic lights, Library items (Up Next, Search,
// Watch History, Downloads), Channels list with expandable active-channel roots,
// drag-to-split, context menus, and a clean utility footer.
func (a *app) bijouSidebar(c *ui.Context, key string, channelRoots func(dockLook)) {
	useVibrancy := c.Vibrancy() && !c.Preferences().ReduceTransparency
	sbBg := onOff(useVibrancy, pal.sidebarTint, pal.sidebarBg)
	topPad := float32(14)
	if runtime.GOOS == "darwin" {
		topPad = 52
	}

	ui.Row(c.Key(key + "-sidebar-wrap")).Absolute().Top(0).Bottom(0).Left(0).Width(bijouSidebarWidth).ZIndex(36).
		AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key(key + "-sidebar")).Grow(1).MinWidth(0).Background(sbBg).Children(func() {
			// Window-drag header with macOS traffic-light clearance and sidebar toggle.
			ui.Row(c.Key("sb-header")).Height(topPad).Padding(0, 10, 0, 14).AlignItems(ui.Center).
				Justify(ui.End).DragWindow().Children(func() {
				if runtime.GOOS == "darwin" {
					a.sidebarToggleButton(c, "sb-collapse")
				}
			})

			ui.Row(c.Key("sb-page")).Padding(2, 14, 10, 14).Gap(9).AlignItems(ui.Center).DragWindow().Children(func() {
				brandBadge(c, logo, badgeMD)
				title := a.navigationTitle()
				ui.Text(c, tl(title)).FontSize(15).FontWeight(700).TextColor(pal.strong).
					SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(tl(title))
				if runtime.GOOS != "darwin" {
					a.sidebarToggleButton(c, "sb-collapse")
				}
			})

			// Scrollable Library + Channels navigation
			ui.Scroll(c.Key("sb-scroll")).Grow(1).MinHeight(0).Padding(2, 10, 12, 10).Gap(2).Children(func() {
				// Library section
				sidebarSectionLabel(c, "资料库", false)
				if sidebarNavRow(c, "sb-upnext", iconPlayNow, "继续观看", a.bijouHomeOpen && !a.hubUI.open, pal.accent) {
					a.openBijouHome()
				}
				if sidebarNavRow(c, "sb-search", iconSearch, "搜索", a.hubUI.open && a.hubUI.mode == hubPanelSearch, pal.accent) {
					a.openBijouSearch()
				}
				if sidebarNavRow(c, "sb-history", iconHistory, "历史", a.hubUI.open && a.hubUI.mode == hubPanelHistory, pal.accent) {
					a.openHubHistory()
				}
				dlOpen := a.dl.open || (a.mode == modeYouTube && a.yt != nil && a.yt.downloadsOpen)
				if sidebarNavRow(c, "sb-downloads", iconDownload, "下载列表", dlOpen, pal.accent) {
					a.openActiveDownloads()
				}

				// Channels section
				sidebarSectionLabel(c, "来源", true)
				shown := a.navigationModes()
				for _, m := range shown {
					if longVideoMode(m) && !a.split.on {
						btn := sidebarNavButton(c, "sb-videos", iconPlayNow, "长视频", longVideoMode(a.mode) && !a.bijouHomeOpen, pal.accent).Drag(modeDrag{mode: m})
						btn.ContextMenu(func(menu *ui.Menu) {
							for _, source := range a.modes.shown() {
								if longVideoMode(source) && sideable(source) && menu.Item(tl("在副栏打开")+" · "+tl(sourceLabel(source))).Chosen() {
									a.bijouHomeOpen = false
									a.splitOpenMode(source)
								}
							}
						})
						if btn.Clicked() {
							a.openVideos(m)
						}
						if !a.videos.active && longVideoMode(a.mode) && channelRoots != nil && !a.bijouHomeOpen {
							ui.Column(c.Key("sb-video-roots")).Padding(2, 0, 6, 16).Gap(1).Children(func() { channelRoots(dockLook{sidebar: true}) })
						}
						continue
					}
					a.sidebarChannelRow(c, m, len(shown) > 1, channelRoots)
				}
			})

			// Hairline divider + subtle utility footer
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Row(c.Key("sb-footer")).Padding(8, 10).Gap(4).AlignItems(ui.Center).Children(func() {
				sb := ui.ButtonBase(c.Key("sb-settings")).Row().Grow(1).Height(32).PaddingX(8).Gap(8).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("设置"))
				switch {
				case a.settingsOpen:
					sb.Background(pal.sidebarActive)
				case sb.Hovered():
					sb.Background(pal.sidebarHover)
				}
				sb.Children(func() {
					ui.Icon(c, iconSettings).Size(iconMD, iconMD).TextColor(onOff(a.settingsOpen, pal.accent, pal.muted))
					ui.Text(c, tl("设置")).FontSize(bijouTypeSidebarItem).FontWeight(onOff(a.settingsOpen, 600, 500)).
						TextColor(onOff(a.settingsOpen, pal.strong, pal.text)).SingleLine().Grow(1)
					if a.upd.found != nil && a.upd.dismissed && !a.upd.busy {
						ui.Box(c).Size(7, 7).Radius(4).Background(pal.accent)
					}
				})
				if sb.Clicked() {
					a.settingsOpen = true
				}

				themeIcon := onOff(pal.dark, iconSun, iconMoon)
				themeLabel := onOff(pal.dark, "切换浅色主题", "切换深色主题")
				if iconButton(c.Key("sb-theme"), themeIcon, iconMD, pal.muted, themeLabel).Clicked() {
					a.toggleOrbitTheme()
				}
				if a.pinButton(c).Clicked() {
					a.toggleAlwaysOnTop()
				}
			})
		})
		// Subtle 1px macOS sidebar separator
		ui.Box(c).Width(1).Background(pal.sidebarBorder)
	})
}

func sidebarSectionLabel(c *ui.Context, title string, topSpace bool) {
	top := float32(4)
	if topSpace {
		top = 14
	}
	ui.Text(c, tl(title)).FontSize(bijouTypeSidebarSection).FontWeight(600).
		TextColor(pal.faint).Padding(top, 8, 4, 8).SingleLine()
}

func sidebarNavRow(c *ui.Context, key string, icon *ui.SVG, label string, active bool, accent ui.Color) bool {
	return sidebarNavButton(c, key, icon, label, active, accent).Clicked()
}

func sidebarNavButton(c *ui.Context, key string, icon *ui.SVG, label string, active bool, accent ui.Color) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Row().Height(32).PaddingX(8).Gap(9).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	bg := ui.Transparent
	switch {
	case active:
		bg = pal.sidebarActive
	case b.Hovered():
		bg = pal.sidebarHover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.Children(func() {
		ui.Icon(c, icon).Size(iconMD, iconMD).TextColor(onOff(active, accent, pal.muted))
		ui.Text(c, tl(label)).FontSize(bijouTypeSidebarItem).FontWeight(onOff(active, 600, 500)).
			TextColor(onOff(active, pal.strong, pal.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
	})
	return b
}

func (a *app) sidebarChannelRow(c *ui.Context, m appMode, canHide bool, channelRoots func(dockLook)) {
	active := !a.bijouHomeOpen && a.mode == m
	inSide := a.split.on && a.split.side == m
	b := ui.ButtonBase(c.Key("sb-ch:" + m.String())).Row().Height(32).PaddingX(8).Gap(9).Radius(8).
		AlignItems(ui.Center).FocusRing(false).
		Label(tl("切换到 " + modeTitle(m))).
		Tooltip(tl(sourceLabel(m) + " (" + modeKeyName(m) + ")")).
		Drag(modeDrag{mode: m})
	bg := ui.Transparent
	switch {
	case active:
		bg = pal.sidebarActive
	case b.Hovered():
		bg = pal.sidebarHover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.ContextMenu(func(menu *ui.Menu) {
		if sideable(m) && (!a.split.on || a.split.side != m) {
			if menu.Item(tl("在副栏打开")).Chosen() {
				a.bijouHomeOpen = false
				a.splitOpenMode(m)
			}
		}
		if canHide {
			if menu.Item(tl("隐藏此频道")).Chosen() {
				a.modes.hide(m, true)
				if a.mode == m {
					if shown := a.modes.shown(); len(shown) > 0 {
						a.openChannel(shown[0])
					}
				}
				a.saveSettings()
			}
		}
	})
	b.Children(func() {
		brandBadge(c, modeLogo(m), badgeSM)
		ui.Text(c, tl(sourceLabel(m))).FontSize(bijouTypeSidebarItem).FontWeight(onOff(active, 600, 500)).
			TextColor(onOff(active, pal.strong, pal.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if inSide {
			ui.Text(c, tl("副栏")).FontSize(10).FontWeight(600).TextColor(pal.accent).SingleLine()
		}
	})
	if b.Clicked() {
		a.bijouHomeOpen = false
		a.hubUI.open = false
		a.switchMode(m)
	}
	if active && channelRoots != nil {
		ui.Column(c.Key("sb-roots-"+m.String())).Padding(2, 0, 6, 16).Gap(1).Children(func() {
			channelRoots(dockLook{sidebar: true})
		})
	}
}

// splitOpenMode opens mode m in the split-view side pane using the shared
// split drop machinery so requested channel selection, main/side guards, and
// volume state stay consistent with drag-to-split.
func (a *app) splitOpenMode(m appMode) {
	a.dropMode(m)
}

// sidebarSubRow draws one active-channel root inside the expanded Apple TV sidebar.
func sidebarSubRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, dot string) bool {
	b := ui.ButtonBase(c.Key(key)).Row().Height(28).PaddingX(8).Gap(8).Radius(7).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	bg := ui.Transparent
	switch {
	case on:
		bg = pal.sidebarActive
	case b.Hovered():
		bg = pal.sidebarHover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.Children(func() {
		ui.Icon(c, icon).Size(iconSM, iconSM).TextColor(onOff(on, pal.accent, pal.muted))
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(on, 600, 400)).
			TextColor(onOff(on, pal.strong, pal.muted)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Size(7, 7).Radius(4).Background(pal.accent).Label(tl(dot))
		}
	})
	return b.Clicked()
}

// bijouPageTitleBar renders a clean macOS top-left header in expanded sidebar
// mode (when brandSwitcher is replaced by the sidebar's channel list), showing
// the current channel name, or rail-mode brandSwitcher + sidebar toggle when narrow.
func (a *app) channelHeaderControl(c *ui.Context) {
	if a.sidebarExpanded() {
		ui.Row(c.Key("channel-header")).Height(34).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(sourceLabel(a.mode))).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
		})
		return
	}
	if a.sidebarHidden() {
		a.sidebarToggleButton(c, "tb-sidebar-show")
	}
	a.brandSwitcher(c)
}

// formatHubRemaining formats remaining playback time cleanly for Up Next cards.
func formatHubRemaining(it hub.Item) string {
	if it.Duration <= 0 {
		if it.Episode > 0 {
			return fmt.Sprintf("第%d集", it.Episode)
		}
		return it.Author
	}
	rem := it.Duration - it.Progress
	if rem < time.Second {
		rem = 0
	}
	parts := make([]string, 0, 2)
	if it.Episode > 0 {
		parts = append(parts, fmt.Sprintf("第%d集", it.Episode))
	}
	if it.Progress > 0 && rem > 0 {
		if rem >= time.Minute {
			parts = append(parts, fmt.Sprintf("剩余 %d 分钟", max(1, int(rem.Minutes()))))
		} else {
			parts = append(parts, fmt.Sprintf("剩余 %d 秒", max(1, int(rem.Seconds()))))
		}
	} else {
		parts = append(parts, formatDurShort(it.Duration))
	}
	return strings.Join(parts, " · ")
}

func formatDurShort(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
