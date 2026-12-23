package app

import "github.com/jxu-dev-c/Bijou/internal/hub"

// Pending opens follow the visible page. Edits to the search field don't
// change that page, but a new search or a different history filter does.
type videoLocation struct {
	mode               appMode
	home, videos       bool
	search             *hubSearchResults
	history, favorites bool
	downloads          bool
	filter             hub.Source
	unfinished         bool
	historyQuery       string
}

func (a *app) videoLocation() videoLocation {
	from := videoLocation{
		mode: a.mode, home: a.bijouHomeOpen, videos: a.videos.active,
		favorites: a.favoritesOpen(), downloads: a.onPage(pageYTDownloads),
	}
	if a.onPage(pageHub) {
		if a.hubUI.mode == hubPanelSearch {
			from.search = a.hubUI.hubSearchResults
		} else {
			from.history, from.filter, from.unfinished = true, a.hubUI.filter, a.hubUI.unfinished
			from.historyQuery = a.hubUI.historyQuery
		}
	}
	return from
}

// The provider stack owns the player. Keep the state needed to return to
// the list separately, including the library beneath Up Next.
type videoOrigin struct {
	videoLocation
	query  string
	parent *videoOrigin
}

func (a *app) videoOrigin() *videoOrigin {
	from := &videoOrigin{videoLocation: a.videoLocation(), query: a.query}
	if from.videos {
		from.parent = a.videos.parent
	}
	return from
}

func (a *app) restoreVideoOrigin(from *videoOrigin) {
	if from == nil {
		return
	}
	a.switchMode(from.mode)
	a.bijouHomeOpen, a.videos.active, a.query = from.home, from.videos, from.query
	a.videos.parent = from.parent
	a.hubUI.favorites.open = from.favorites
	switch {
	case from.downloads:
		a.pushPage(pageYTDownloads)
	case from.search != nil:
		a.hubUI.mode, a.hubUI.hubSearchResults = hubPanelSearch, from.search
		a.pushPage(pageHub)
	case from.history:
		a.hubUI.mode, a.hubUI.clearAsk = hubPanelHistory, false
		a.hubUI.filter, a.hubUI.unfinished = from.filter, from.unfinished
		a.hubUI.historyQuery = from.historyQuery
		a.pushPage(pageHub)
	}
}

// A selection from a list adds a level. Changing episodes, recommendations
// or playback sources replaces the player at that level.
func (a *app) openVideoDestination(m appMode, open func()) {
	from := a.videoOrigin()
	a.leaveLibraryPage()
	a.switchMode(m)
	a.videos.active = from.videos || from.mode != m || from.home
	a.videos.opening = from
	defer func() { a.videos.opening = nil }()
	open()
}

// Dismiss only the top visible layer. Escape can leave OS window fullscreen,
// while the toolbar's Back button always navigates within the window.
func (a *app) videoBack(escape bool) {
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
	}
	if a.theater || escape && a.fullScreen() {
		a.setFullScreen(false)
		return
	}
	if a.videoRoot() {
		a.restoreVideoOrigin(a.videos.parent)
		return
	}
	switch {
	case a.mode == modeBili && a.bili.top() != nil:
		a.biliPop()
	case a.mode == modeYouTube && a.yt.top() != nil:
		a.ytPop()
	case a.inVideoLibrary():
		a.openVideos(a.mode)
	}
}
