package app

import "douyin/internal/hub"

// The provider stack owns the player. Remember the screen that opened it
// separately, since search, history and Up Next can all span providers.
type videoOrigin struct {
	mode         appMode
	home, videos bool
	query        string
	search       *hubSearchResults
	history      bool
	filter       hub.Source
	unfinished   bool
}

func (a *app) videoOrigin() *videoOrigin {
	from := &videoOrigin{mode: a.mode, home: a.bijouHomeOpen, videos: a.videos.active, query: a.query}
	if a.onPage(pageHub) {
		if a.hubUI.mode == hubPanelSearch {
			from.search = a.hubUI.hubSearchResults
		} else {
			from.history, from.filter, from.unfinished = true, a.hubUI.filter, a.hubUI.unfinished
		}
	}
	return from
}

func (a *app) restoreVideoOrigin(from *videoOrigin) {
	if from == nil {
		return
	}
	a.switchMode(from.mode)
	a.bijouHomeOpen, a.videos.active, a.query = from.home, from.videos, from.query
	switch {
	case from.search != nil:
		a.hubUI.mode, a.hubUI.hubSearchResults = hubPanelSearch, from.search
		a.pushPage(pageHub)
	case from.history:
		a.hubUI.mode, a.hubUI.clearAsk = hubPanelHistory, false
		a.hubUI.filter, a.hubUI.unfinished = from.filter, from.unfinished
		a.pushPage(pageHub)
	}
}

// A selection from a list adds a level. Changing episodes, recommendations
// or playback sources replaces the player at that level.
func (a *app) openVideoDestination(m appMode, open func()) {
	from := a.videoOrigin()
	a.dropPage(pageHub)
	a.switchMode(m)
	a.videos.active = !a.split.on && (from.videos || from.mode != m || from.home)
	a.videos.opening = from
	defer func() { a.videos.opening = nil }()
	open()
}

// Dismiss only the top visible layer. A hidden player's menus must not
// intercept Back on a creator page or in search.
func (a *app) videoBack() {
	switch {
	case a.biliPlaying() && a.bili.player != nil && a.bili.player.watchMenuOpen():
		a.bili.player.closeWatchMenus()
		return
	case a.biliLivePlaying() && a.bili.live != nil:
		lp := a.bili.live
		if lp.qualityOpen || lp.volumeOpen || lp.dmSettingsOpen {
			lp.qualityOpen, lp.volumeOpen, lp.dmSettingsOpen = false, false, false
			return
		}
	case a.ytPlaying() && a.yt.player != nil:
		yp := a.yt.player
		if yp.qualityOpen || yp.speedOpen || yp.volumeOpen || yp.subtitleOpen {
			yp.qualityOpen, yp.speedOpen, yp.volumeOpen, yp.subtitleOpen = false, false, false, false
			return
		}
	case a.rrPlaying():
		if a.rrPlayerEscape() {
			return
		}
	case a.tvPlaying() || a.tvLivePlaying():
		if a.tvPlayerEscape() {
			return
		}
	}
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
		return
	}
	if a.videoRoot() {
		from := a.videos.parent
		a.videos.parent = nil
		a.restoreVideoOrigin(from)
		return
	}
	switch {
	case a.mode == modeBili && a.bili.top() != nil:
		a.biliPop()
	case a.mode == modeYouTube && a.yt.top() != nil:
		a.ytPop()
	case a.mode == modeRenren && a.rr.top() != nil:
		a.rrPop()
	case a.mode == modeTVBox && a.tv.top() != nil:
		a.tvPop()
	case a.mode == modeTVBox && a.tvFolderBack():
		return
	case a.videos.active && !a.split.on:
		a.openVideos(a.mode)
	}
}
