// Package app is the window: the recommend feed, one video at a time, scrolled
// with the wheel or arrow keys, and searches opened over it.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/external"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/notes"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

type players struct {
	shownErr string
	vp       videoPlayer
	live     *media.Live // AVPlayer for a streamed video or live room
	stream   int
}

// close stops and lets go of whatever of pl there is.
func (pl players) close() {
	// Next may be waiting on a paused stream; stop it before VideoPlayer waits for it.
	if pl.live != nil {
		pl.live.Close()
	}
	if pl.vp != nil {
		pl.vp.Close() // closes its decoder, a stream with it
	}
}

var speeds = []float64{3, 2.5, 2, 1.75, 1.5, 1.25, 1, 0.75}

func (a *app) setClear(on bool) {
	a.clear = on
}

// app is read and changed on the main thread: by the view, and by goroutines through post.
type app struct {
	win                 *mygo.Window
	mainVideo, pipVideo nativeSurface
	splitVideo          nativeSurface // 分屏's side pane, in the main window (split.go)
	split               splitState
	videoRotation       videoRotation
	captureMu           sync.Mutex
	cacheDir            string // persistent cache root (empty in tests unless explicitly configured)
	query               string // the search box every mode shows, one text for all
	picViewer           picViewer
	toast               string    // a message to show once
	indicator           indicator // the speed or volume a key set, in the stage's middle (#26)
	saveToasts          []ui.Toast
	theme               string
	winBg               string // the window's background color, as last set (view)
	dmShapes            danmakuShapeCache
	biliLinks           map[string][]bili.CommentSegment
	now                 func() time.Time
	speeds              [modeCount]float64 // each mode's own speed (#217); 0 plays at 1x
	speedStep           float64            // 调速步进, one of speedSteps; 0 for the default
	keys                keyBindings        // every action's keys (shortcuts.go); zero for the defaults
	customKeys          map[keyCombo]bool  // custom bindings that take priority over platform defaults
	keyOverrides        map[string]string
	keyRec              *keyRecording // 快捷键 waiting for a key, nil otherwise
	speedBits           atomic.Uint64 // speed for the decoders
	speedDue            time.Time     // when the speed the keys set reaches the players; zero once it has
	fwd                 forward       // → held down (shortcuts.go)
	blurAction          string        // 切走窗口时, one of blurActions (#220)
	blurResume          func()        // plays on what leaving the app paused, as it comes back
	blurPip             bool          // 小窗 opened as the app was left, closed as it comes back
	loudnessNorm        bool          // 音量均衡: level every stream's loudness
	comp                companionSvc  // 客厅伴侣服务 (companion.go)
	agent               agentBridge   // 本机 Agent: the bijou CLI's socket (agent_bridge.go)
	links               appLinks      // bijou:// (deeplink.go)
	chat                chatState     // AI 对话 (chat.go)
	railScroll          railScroll    // of what is under a video's rail of tabs, which makes way for it
	railHUD             stageHUD      // of the rail while the panel is closed: it hides as the controls do
	railIdle            bool          // the pointer has rested long enough for the rail to be hidden
	railGlass           []ui.Element  // the rail's buttons of glass, as built last
	railShown           float32       // how far the rail shows, from 0 to 1
	cliInstall          cliInstall
	agentSeen           agentWatch   // what the agent was last told plays (agent_now.go)
	dmOff               bool         // bullet comments hidden
	dmStyle             danmakuStyle // bullet-comment speed, font size, stroke, opacity
	dmMergeOff          bool         // repeats each shown, rather than folded into one as 来了×12
	dmBlock             []string     // words whose bullet comments are not shown, kept on this computer
	dmBlockText         string       // the blocked word being written in the settings
	dmBlockBox          ui.Handle
	dmBadges            map[dmBadgeKey]*dmBadge // merged comments' count pills, by count and size
	dmSprites           dmSpriteCache           // cached GPU canvases for flying bullet comments
	ytQuality           int                     // MyYouTube's 固定画质: the height each video starts at, 0 for 自动 (#128)
	ytTheater           bool                    // MyYouTube opens videos in 剧场, as its 剧场 button last left it (#130)
	ytAudioLang         string                  // the language MyYouTube plays dubbed videos in, as a track last picked; "" for the original (#16)
	volume              float64                 // 0 to 1
	muted               bool
	clear               bool    // 清屏: the video alone, without its text, rail or bullet comments
	dockLabels          bool    // 侧栏显示文字: the dock's names stay under its icons (#151)
	theater             bool    // 网页全屏: the video fills the window, the dock and bars away
	pictureInset        float32 // from a stage's sides to the picture in it (watchPicture)
	wasFull, wasPlayer  bool    // full screen, and a player's page, in the last frame
	fullTheater         bool    // full screen brought theater
	theaterPrev         bool    // theater as it was when full screen came on, which leaving it by toggle restores (#24)
	winFS               bool    // window full-screen state when win is nil (tests)
	winW                float32 // current logical room width, updated each frame for responsive sidebar layout
	topLeftEnd          float32 // the top bar's left group's right edge, as laid out last (searchField)
	topRightX           float32 // the top-right buttons' left edge, as laid out last
	sidebarCollapsed    bool
	splitSources        bool
	videos              videoLibrary
	bijouHomeOpen       bool
	bijouHomeQuery      string
	bijouHomeSearch     ui.Handle
	autoTheater         bool         // 网页全屏 came on as the window shrank, and goes as it grows (syncMinSize)
	wasSmall            bool         // the window was smaller than the regular layout needs, as last laid out
	regularSize         [2]int       // the window's size as the regular layout last had it
	minSize             [2]int       // the least size last given the window
	pip                 *mygo.Window // 小窗, which shows the current video over other windows
	pipOn               bool
	pipHideAfterFS      bool    // minimize the main window once it finishes leaving full screen for 小窗
	pipRatio            float64 // the width/height of the picture 小窗 was last shaped to (fitPip), 0 for none yet
	alwaysOnTop         bool    // 窗口置顶: session-only, resets to false on restart
	seeThrough          float64 // how see-through the pinned window and 小窗 are, 0 (opaque) to maxSeeThrough (#15)
	// closeToTray keeps the app in the tray when the window closes (#33);
	// quitting is set once a quit is under way, which closes it all the same.
	closeToTray bool
	quitting    bool
	uiScale     float32 // 界面大小, one of uiScales; 0 for 100% (#37)
	tray        *mygo.Tray

	screenLocked bool
	screenLocks  uint64
	// 老板键 (#48): bossHidden while it hid the window, bossResume plays
	// on what it paused; bossAcc is the key it took system wide, bossErr
	// why it could not.
	bossHidden       bool
	bossResume       func()
	bossAcc, bossErr string
	quit             func()
	commentsBelow    bool    // 互动面板位置 下方: every mode's comments and live chat open under the video (#207, #325)
	commentsH        float32 // their height there; 0 until first laid out

	// 播放时隐藏侧栏: while a video plays the dock waits past the window's
	// left edge, and the page takes its room (dockAway, #331).
	dockAwayWhilePlaying bool
	posted               chan func() // what post runs, in a test without a window
	// sleeping until release; a test puts its own.
	keepAwake func(reason string, display bool) (release func())
	// awake releases what keeps the computer awake while a video plays,
	// which also kept the display on if awakeDisplay (syncAwake).
	awake               func()
	awakeDisplay        bool
	upd                 updates // checking for new versions and installing them (update.go)
	secondary           []secondaryPage
	settingsScroll      [len(settingsPageNames)]ui.ScrollState
	home                homeState
	homeScroll          struct{ body, upNext, recent, channels ui.ScrollState }
	sidebarScroll       ui.ScrollState
	settingsPage        settingsPage // the page of it shown
	settingsKeyQuery    string       // live search query on 快捷键
	settingsKeyBox      ui.Handle    // focus handle for 快捷键 search input
	settingsAISubOpen   bool         // collapsible AI 实时字幕接口 panel
	settingsExtAdvOpen  bool         // collapsible 外部播放器高级选项 panel
	settingsCompOpen    bool         // collapsible 客厅电视伴侣 panel
	settingsDAVOpen     bool         // collapsible WebDAV 云同步 panel
	settingsSponsorOpen bool         // collapsible B 站空降助手 panel (#278)
	sponsor             sponsorSettings
	settingsFile        string   // where the settings are kept, "" not to keep them
	saved               settings // latest settings queued for disk
	settingsSave        settingsWriter
	backup              backupState // the settings' 备份 page (#189)

	favorites hub.Favorites
	notes     notes.Store // written by the agent's commands (agent_notes.go)
	hub       *hub.Log    // the cross-mode watch timeline and recent searches (hub_ui.go)
	hubUI     hubUIState  // its 历史 / 收藏 / 全部来源搜索 panel
	hubRev    int         // counts what was recorded, so the panel reloads after one
	hubLast   hub.Item    // the item recorded last, which a relaunch for an update opens again (#131)

	mode            appMode
	brandMenuOpen   bool
	modes           modeLayout    // their order and the ones hidden from the lists (#197)
	edge            modeDock      // the mode switcher out of the window's left edge
	dockOff         bool          // 边缘浮窗 off: the left edge brings no dock out
	dragTrack       modeDragTrack // a mode dragged out of the menu or the dock, to go beside (split_drag.go)
	bili            *biliApp
	yt              *ytApp
	ytWeb           ytWeb
	proxyURL        string
	proxyDraft      string
	subtitlesOff    bool
	subSize         float32 // 字幕大小, a scale of subSizes; 0 for 标准
	subTranslate    bool    // 外语字幕自动译为中文; off unless enabled in player or settings
	aiSub           aiSubState
	newBiliService  func(bili.Config) bili.Service // test hook for lazy Bilibili service creation
	openBiliStream  func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)
	biliGridDensity string                     // "", "medium", or "compact" (MyBili wide feed grid density)
	biliBullets     bool                       // opt-in for this session
	biliWatchLayout string                     // "" (classic wide) or "immersive" (full-height player + integrated sidebar)
	newYTService    func(yt.Config) yt.Service // test hook for lazy YouTube service creation
	openYTStream    func(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error)
	prepareYTSABR   func(ctx context.Context, svc yt.Service, ws *yt.WatchSession) (string, []byte, error)
	// saveYTSABR is media.DownloadSABR; tests can supply a local downloader.
	saveYTSABR           func(ctx context.Context, client *http.Client, headers map[string]string, src media.SABRSource, dst string, progress func(done, total time.Duration)) error
	openExternalURL      func(rawURL string) error                                                                            // test hook for external browser launches
	launchExternalPlayer func(p external.ExternalPlayer, url, title string, headers map[string]string) error                  // defaults to external.LaunchExternalPlayer
	exposeStream         func(ctx context.Context, source string, opts media.StreamOptions, vod bool) (string, func(), error) // defaults to media.ExposeProxy
	ext                  extPlayback                                                                                          // external playback (ext_player.go)
}

// volumeNow is the volume streams play at, which the player of a stream
// reads as it plays; the view sets it.
var volumeNow atomicFloat

// loudnessNormNow is whether streams level their loudness (音量均衡): a
// stream takes it as it opens, and again whenever its sound is set.
var loudnessNormNow atomic.Bool

// atomicFloat is a float64 that goroutines read and write.
type atomicFloat struct{ bits atomic.Uint64 }

func (f *atomicFloat) Load() float64   { return math.Float64frombits(f.bits.Load()) }
func (f *atomicFloat) Store(v float64) { f.bits.Store(math.Float64bits(v)) }

// loudness is the gain the sound plays at: the volume, or none when muted.
func (a *app) loudness() float64 {
	if a.muted {
		return 0
	}
	return a.volume
}

// setVolume sets the sound of every video, muted or at v from 0 to 1.
func (a *app) setVolume(v float64, muted bool) {
	a.volume, a.muted = max(0, min(1, v)), muted
	g := a.loudness()
	volumeNow.Store(g)
	a.biliApplyVolume(a.sound(modeBili))
	a.ytApplyVolume(a.sound(modeYouTube))
}

// setLoudnessNorm turns 音量均衡 on or off for every stream, open or not.
func (a *app) setLoudnessNorm(on bool) {
	a.loudnessNorm = on
	loudnessNormNow.Store(on)
	a.setVolume(a.volume, a.muted) // each player sets its sound with loudnessNormNow
}

// sanitizeWindowStateFile clears any persisted full-screen or maximized flags
// from the mini player's saved window state so a previously poisoned entry in
// window-state.json never reopens 小窗 in full screen.
func sanitizeWindowStateFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var states map[string]mygo.WindowState
	if err := json.Unmarshal(data, &states); err != nil {
		return
	}
	st, ok := states["pip"]
	if !ok || (!st.FullScreen && !st.Maximized) {
		return
	}
	st.FullScreen, st.Maximized = false, false
	states["pip"] = st
	out, err := json.MarshalIndent(states, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		_ = os.WriteFile(path, out, 0o644)
	}
}

func (a *app) pipWindowOptions() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:             tl("Bijou 小窗"),
		Width:             480,
		Height:            270,
		MinWidth:          240,
		MinHeight:         135,
		StateKey:          "pip",
		Frameless:         true,
		Panel:             true,
		DisableFullScreen: true,
		DisableMaximize:   true,
		AlwaysOnTop:       true,
		Opacity:           1 - a.seeThrough,
		BackgroundColor:   "#000000",
		Content:           ui.View(a.pipView),
	}
}

func (a *app) minimizeMainForPip() {
	if a.win == nil {
		return
	}
	if a.win.IsFullScreen() {
		if mygo.App.IsActive() {
			a.pipHideAfterFS = true
			a.win.SetFullScreen(false)
		}
		return
	}
	a.win.Minimize()
}

func (a *app) onMainLeaveFullScreen() {
	if !a.pipHideAfterFS {
		return
	}
	a.pipHideAfterFS = false
	if a.pipOn && a.win != nil {
		a.win.Minimize()
	}
}

func (a *app) setPip(on bool) {
	if on == a.pipOn {
		return
	}
	a.pipOn = on
	if !on {
		a.pipHideAfterFS = false
		a.pipVideo.hide()
		if a.pip != nil {
			w := a.pip
			a.pip = nil
			w.Close()
		}
		a.redraw()
		return
	}
	a.pipRatio = 0 // shaped to the picture as it first shows
	a.mainVideo.hide()
	if a.win == nil { // a test's view
		return
	}
	a.pip = mygo.NewWindow(a.pipWindowOptions())
	w := a.pip
	w.OnClosed(func() {
		if a.pip == w { // closed from its own window
			a.pipHideAfterFS = false
			a.pipVideo.hide()
			a.pip, a.pipOn = nil, false
			a.showMain()
			a.redraw()
		}
	})
	a.minimizeMainForPip()
	a.redraw()
}

// pipMinSide is the least 小窗's shorter side can be.
const pipMinSide = 135

// fitPip shapes 小窗 to a picture w×h as it shows, and again as another of
// another shape plays or a live stream's size comes (#252): a portrait
// picture gets a portrait window, not a landscape one with bars beside it,
// and resizing keeps that shape.
func (a *app) fitPip(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	r := float64(w) / float64(h)
	if math.Abs(r-a.pipRatio) < 0.01 {
		return
	}
	a.pipRatio = r
	if a.pip == nil || a.pip.IsFullScreen() {
		return
	}
	cw, ch := a.pip.ContentSize()
	nw, nh := pipFit(cw, ch, w, h)
	a.pip.SetMinimumSize(onOff(w >= h, pipMinSide*16/9, pipMinSide), onOff(w >= h, pipMinSide, pipMinSide*16/9))
	a.pip.SetAspectRatio(r)
	a.pip.SetContentSize(nw, nh)
}

// pipFit is the size 小窗 of cw×ch takes for a picture w×h: its longer side
// kept, so a 小窗 made bigger stays so, the other one to the picture's
// shape, never under pipMinSide.
func pipFit(cw, ch, w, h int) (int, int) {
	long := max(cw, ch, pipMinSide*16/9)
	if w >= h {
		return long, max(pipMinSide, long*h/w)
	}
	return max(pipMinSide, long*w/h), long
}

// leavePip, from 小窗's 回到主窗口 and Escape, plays the video in the main
// window again, brought back from where setPip minimized it.
func (a *app) leavePip() {
	a.setPip(false)
	a.showMain()
}

// showMain brings the main window back up, minimized or not.
func (a *app) showMain() {
	if a.win != nil {
		a.win.Restore()
		a.win.Focus()
	}
}

// syncAlwaysOnTop applies the main window's always-on-top state without
// changing workspace visibility (stays on the current macOS Space).
// A pinned window is as see-through as the user set, an unpinned one opaque.
func (a *app) syncAlwaysOnTop() {
	if a.win != nil {
		a.win.SetAlwaysOnTop(a.alwaysOnTop)
		a.win.SetOpacity(1 - onOff(a.alwaysOnTop, a.seeThrough, 0))
	}
	if a.pip != nil {
		a.pip.SetOpacity(1 - a.seeThrough)
	}
}

const maxSeeThrough = 0.7

// seeThroughSteps are the pin button's menu's, opaque first.
var seeThroughSteps = []float64{0, 0.2, 0.4, 0.6}

func seeThroughLabel(v float64) string {
	if v == 0 {
		return "不透明"
	}
	return fmt.Sprintf("透明度 %d%%", int(math.Round(v*100)))
}

// setSeeThrough makes the windows on top v see-through, in tenths, for
// watching over other work (#15), as the keys, the pin button's menu and
// the settings' slider do.
func (a *app) setSeeThrough(v float64) {
	a.seeThrough = min(maxSeeThrough, max(0, math.Round(v*10)/10))
	a.syncAlwaysOnTop()
}

// pickSeeThrough sets it from the keys or the pin button's menu, and out of
// 小窗 pins the main window if it is to be see-through, as one under the
// others has no use for it.
func (a *app) pickSeeThrough(v float64) {
	if a.pip == nil && v > 0.05 {
		a.alwaysOnTop = true
	}
	a.setSeeThrough(v)
	a.toast = seeThroughLabel(a.seeThrough)
}

// toggleAlwaysOnTop pins the main window over the others, or not, for this
// session.
func (a *app) toggleAlwaysOnTop() {
	a.alwaysOnTop = !a.alwaysOnTop
	a.syncAlwaysOnTop()
	a.toast = onOff(a.alwaysOnTop, "已置顶窗口，"+seeThroughKeyName+" 调透明度", "已取消置顶")
}

// minSpeed and maxSpeed bound the speed; the menus' speeds are presets in it.
const minSpeed, maxSpeed = 0.25, 4.0

// setSpeed plays m's videos at s, kept within the bounds to the hundredth,
// and the ones to come; the other modes keep their own (#217). What is not a
// speed plays at 1x.
func (a *app) setSpeed(m appMode, s float64) {
	a.speeds[m] = clampSpeed(s)
	a.speedDue = time.Time{}
	a.applyRate()
}

func clampSpeed(s float64) float64 {
	if math.IsNaN(s) || math.IsInf(s, 0) || s <= 0 {
		return 1
	}
	return math.Round(min(max(s, minSpeed), maxSpeed)*100) / 100
}

// speedSettle is how long the speed keys wait for another press before the
// players take the speed, so a run of presses changes each rate once (#26).
const speedSettle = 120 * time.Millisecond

// keySpeed records the speed a key chose; settleSpeed plays it once the
// presses stop.
func (a *app) keySpeed(s float64) {
	a.speeds[a.mode] = clampSpeed(s)
	a.speedDue = time.Now().Add(speedSettle)
}

// settleSpeed plays the speed the keys chose once speedSettle has passed
// since the last press. Run every frame.
func (a *app) settleSpeed(c *ui.Context) {
	if a.speedDue.IsZero() {
		return
	}
	if wait := time.Until(a.speedDue); wait > 0 {
		c.After(wait)
		return
	}
	a.speedDue = time.Time{}
	a.applyRate()
}

// applyRate plays every mode's videos at its rateOf, and the ones to come.
func (a *app) applyRate() {
	a.speedBits.Store(math.Float64bits(a.rate()))
	a.biliApplySpeed(a.rateOf(modeBili))
	a.ytApplySpeed(a.rateOf(modeYouTube))
}

func (a *app) escape() {
	if a.chat.open && a.chatFloats() {
		a.toggleChat()
		return
	}
	if tab := a.homeTab(); tab != homeNone && tab != homeResults && a.currentPage().dialog() == nil && a.homeSearching(tab) {
		a.homeCloseSearch(tab)
		return
	}
	if a.currentPage() != 0 {
		a.backPage()
		return
	}
	if a.brandMenuOpen {
		a.brandMenuOpen = false
		return
	}
	if a.edge.open {
		a.edge = modeDock{}
		return
	}
	if a.homeTab() == homeSaved {
		a.closeFavorites()
		return
	}
	if a.favoritesOpen() {
		a.openBijouHome()
		return
	}
	if a.bijouHomeOpen {
		a.bijouHomeOpen = false
		return
	}
	if a.split.on && a.split.menu != sideMenuNone { // the side bar's menu, before the side's full screen
		a.split.menu = sideMenuNone
		return
	}
	if a.split.on && a.splitPickerBack() {
		return
	}
	if a.split.zoomed {
		a.split.zoomed = false
		return
	}
	a.videoBack(true)
}

func (a *app) post(fn func()) {
	if a.win == nil { // a test's view without a window: its own queue, if it keeps one
		if a.posted != nil {
			a.posted <- fn
		}
		return
	}
	a.win.Update(func() {
		fn()
		if a.pip != nil {
			a.pip.Invalidate()
		}
	})
}

// fileName is a video's name in Downloads: its platform, author and id,
// without the characters a file name cannot have.
func fileName(platform, author, id string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return '_'
		}
		return r
	}, author)
	return platform + "-" + name + "-" + id + ".mp4"
}

func (a *app) syncAwake() {
	on, display := false, false
	switch {
	case a.biliPlaying() && a.bili.player != nil:
		vp := a.bili.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.biliLivePlaying() && a.bili.live != nil:
		vp := a.bili.live.pl.vp
		on, display = vp != nil && vp.Playing(), true
	case a.ytPlaying() && a.yt.player != nil:
		vp := a.yt.player.pl.vp
		on, display = vp != nil && vp.Playing(), true
	}
	if sp, ok := a.sidePlayback(); !on && ok && sp.vp != nil && sp.vp.Playing() { // 分屏's side plays on
		on, display = true, true
	}
	if on == (a.awake != nil) && (!on || display == a.awakeDisplay) {
		return
	}
	if a.awake != nil {
		a.awake()
		a.awake = nil
	}
	hold := a.keepAwake
	if hold == nil && a.win != nil {
		hold = mygo.Power.KeepAwake
	}
	if on && hold != nil {
		a.awake, a.awakeDisplay = hold("播放视频", display), display
	}
}

// play plays pl's picture, and its sound if sound, else none of it.
func (pl players) play(sound bool) {
	if pl.vp != nil {
		pl.vp.Play()
	}
	if pl.live != nil {
		pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		pl.live.SetMuted(!sound)
		pl.live.SetVolume(volumeNow.Load())
		pl.live.Play()
	}
}

func (pl players) pause() {
	if pl.vp != nil {
		pl.vp.Pause()
	}
	if pl.live != nil {
		pl.live.Pause()
	}
}

const minimizedTick = 250 * time.Millisecond

// followWhileMinimized follows the feed's video while w is minimized, as
// its stage does each frame, which a minimized window builds none of
// (#153): the sound Windows plays apart from the picture keeps with it and
// starts again as it loops, rather than falling silent until the window
// shows and seeking there, and 连播 moves on as the video ends, not as
// the window shows again.
func (a *app) followWhileMinimized(w *mygo.Window) {
	var stop chan struct{}
	w.OnMinimize(func() {
		if stop != nil {
			return
		}
		stop = make(chan struct{})
		go func(stop chan struct{}) {
			t := time.NewTicker(minimizedTick)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					a.post(a.followVideo)
				}
			}
		}(stop)
	})
	w.OnRestore(func() {
		if stop != nil {
			close(stop)
			stop = nil
		}
	})
}

// followVideo keeps playback state up to date when the window is minimized.
func (a *app) followVideo() {
	defer a.publishNow()
	follow := func(vp videoPlayer) {
		if s, ok := vp.(*streamPlayer); ok {
			// A minimized window never draws the next part's first frame.
			if s.playOnPicture {
				s.enableNative()
			}
			s.update()
		}
	}
	switch {
	case a.ytPlaying():
		if yp := a.yt.player; yp != nil {
			follow(yp.pl.vp)
		}
	case a.biliPlaying():
		if bp := a.bili.player; bp != nil {
			follow(bp.pl.vp)
			a.biliTick(bp, bp.at(), bp.duration()) // the next part, episode or 合集 video, and the progress, with 小窗 playing it (#297)
		}
	case a.biliLivePlaying():
		if lp := a.bili.live; lp != nil {
			follow(lp.pl.vp)
		}
	}
}

func (a *app) ytCheck(ids []string) {
	time.Sleep(2 * time.Second) // the window up
	wait := func(what string, start time.Time, limit time.Duration, done func(yp *ytPlayer) bool) bool {
		for time.Since(start) < limit {
			var ok bool
			var msg string
			a.call(func() {
				if yp := a.yt.player; yp != nil {
					ok, msg = done(yp), yp.errMsg
				}
			})
			if ok {
				log.Printf("yt check: %s after %v", what, time.Since(start).Round(10*time.Millisecond))
				return true
			}
			if msg != "" {
				log.Printf("yt check: %s failed after %v: %s", what, time.Since(start).Round(10*time.Millisecond), msg)
				return false
			}
			time.Sleep(20 * time.Millisecond)
		}
		log.Printf("yt check: %s not within %v", what, limit)
		return false
	}
	if shot := os.Getenv("BIJOU_YT_SHOT"); shot != "" { // the home, once its avatars are in
		a.call(func() { mygo.App.Focus(); a.switchMode(modeYouTube) })
		for start := time.Now(); time.Since(start) < 20*time.Second; time.Sleep(200 * time.Millisecond) {
			var n, with int
			a.call(func() {
				for _, v := range a.yt.home.items {
					n++
					if v.AuthorAvatar != "" {
						with++
					}
				}
			})
			if n > 0 && with == n {
				break
			}
		}
		time.Sleep(2 * time.Second) // the avatar pictures down
		b, err := a.capture(a.win)
		if err == nil {
			err = os.WriteFile(shot, b, 0o644)
		}
		log.Println("yt check: home shot", err)
	}
	for _, id := range ids {
		start := time.Now()
		a.call(func() {
			mygo.App.Focus()
			a.switchMode(modeYouTube)
			a.ytOpenVideo(yt.Video{ID: id})
		})
		if !wait(id+" first picture", start, time.Minute, func(yp *ytPlayer) bool { return videoPictureReady(yp.pl.vp) }) {
			os.Exit(1)
		}
		if os.Getenv("BIJOU_YT_SAVE") != "" {
			start := time.Now()
			a.call(func() { a.ytCheckDownload(a.yt.player) })
			for saving := true; saving && time.Since(start) < time.Hour; time.Sleep(200 * time.Millisecond) {
				a.call(func() { saving = a.yt.downloading(id) })
			}
			continue
		}
		if sec, err := strconv.Atoi(os.Getenv("BIJOU_YT_PLAY")); err == nil {
			until := time.Duration(sec) * time.Second
			if !wait(fmt.Sprintf("%s plays to %v", id, until), time.Now(), until+30*time.Second, func(yp *ytPlayer) bool {
				return yp.pl.live != nil && yp.pl.live.Position() > until
			}) {
				os.Exit(1)
			}
			continue
		}
		time.Sleep(3 * time.Second)
		var target time.Duration
		start = time.Now()
		a.call(func() {
			yp := a.yt.player
			target = yp.duration() * 6 / 10
			if sec, err := strconv.Atoi(os.Getenv("BIJOU_YT_SEEK")); err == nil {
				target = time.Duration(sec) * time.Second
			}
			yp.jump(target)
		})
		shot := os.Getenv("BIJOU_YT_SEEK_SHOT") // the window as the seek waits, once its spinner shows
		if !wait(fmt.Sprintf("%s plays on from %v", id, target.Round(time.Second)), start, time.Minute, func(yp *ytPlayer) bool {
			if yp.seekWait.waits && time.Since(start) > seekSpinnerAfter+150*time.Millisecond && shot != "" {
				b, err := a.capture(a.win)
				if err == nil {
					err = os.WriteFile(shot, b, 0o644)
				}
				log.Printf("yt check: seek shot at %v: %v", time.Since(start).Round(10*time.Millisecond), err)
				shot = ""
			}
			return !yp.seeking && !yp.seekWait.waits && yp.pl.live != nil && yp.pl.live.Position() > target+time.Second
		}) {
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func Run() error {
	if !mygo.App.RequestSingleInstanceLock() {
		log.Println("bijou: already running")
		return nil
	}
	mygo.App.OnSecondInstance(func([]string, string) { mygo.App.Focus() })
	a := new(app)
	// Before Run, so the link the app is started by comes too.
	mygo.App.OnOpenURL(func(raw string) { mygo.RunOnMain(func() { a.clickedLink(raw) }) })
	startLog(logDir()) // after the lock: a second instance would rotate the first's log
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	a.cacheDir = filepath.Join(cache, "Bijou")
	a.ytWeb.a = a
	a.loadSettings(settingsFile())
	a.videos.active = longVideoMode(a.mode)
	a.openHubLog()
	a.setCompanion(a.comp.on, false)
	a.agent.app = a
	a.startAgent()
	a.installZoomMenu()
	mygo.App.WhenReady(func() {
		setCrashLog(logDir())
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			sanitizeWindowStateFile(filepath.Join(dir, "window-state.json"))
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     tl(a.windowTitle()),
			Width:     1280,
			Height:    820,
			MinWidth:  minWinW,
			MinHeight: minWinH,
			StateKey:  "main",
			// As MySpotify's: no title bar, the window buttons inset at the top left.
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       topBarHeight,
			TrafficLightPosition: &mygo.Point{X: trafficLights, Y: trafficLights},
			Vibrancy:             onOff(runtime.GOOS == "darwin", mygo.VibrancySidebar, mygo.VibrancyNone),
			BackgroundColor:      onOff(a.theme == "dark" || a.theme == "" && mygo.Theme.IsDark(), darkPal.bgHex, lightPal.bgHex),
			Content:              ui.View(a.view),
		})
		// loadSettings ran before the window, when applyThemeSource could not
		// reach the native parts: without this, Windows' caption buttons are
		// drawn for the system's appearance, black on a dark page (#57, #59).
		a.applyThemeSource()
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
		a.quit = mygo.App.Quit
		a.applyBossKey()
		if runtime.GOOS == "windows" {
			offLock := mygo.Power.OnLockScreen(a.pauseOnScreenLock)
			offUnlock := mygo.Power.OnUnlockScreen(func() { a.screenLocked = false })
			a.win.OnClosed(func() {
				offLock()
				offUnlock()
			})
		}
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.keepInTray() {
				e.PreventDefault()
				a.hideToTray()
			}
		})
		// 切走窗口时 (#220): Windows reports no app going inactive, so the
		// window's blur, and the app no longer active once things settle.
		a.win.OnBlur(func() {
			if a.blurAction != blurKeep {
				time.AfterFunc(blurSettle, func() {
					a.post(func() {
						if !mygo.App.IsActive() {
							a.leftApp()
						}
					})
				})
			}
		})
		a.win.OnFocus(a.cameBack)
		a.followWhileMinimized(a.win)
		if a.agent.srv != nil {
			go a.agent.follow(a.agent.done)
		}
		a.win.OnClosed(func() {
			a.biliClose()
			a.ytClose()
			a.stopCompanion()
			a.agent.close()
			a.chatClose()
			if a.hub != nil {
				_ = a.hub.Flush()
			}
			a.ytWeb.closed = true
			a.ytWeb.destroy()
			a.closeAISubSession()
			a.setPip(false)
			if err := a.flushSettings(); err != nil {
				log.Printf("settings: %v", err)
			}
		})
		a.win.OnLeaveFullScreen(func() {
			a.syncAlwaysOnTop()
			a.onMainLeaveFullScreen()
		})
		a.enterMode(a.mode)
		a.resumeLaunch(os.Args[1:])
		a.linksReady()
		a.watchUpdates()
		if f := stallFile(); f != "" {
			go watchMainThread(context.Background(), func(fn func()) { go mygo.RunOnMain(fn) }, f, mainStallAfter)
		}
		mygo.Theme.OnUpdated(func() { a.post(func() {}) })
		if ids := os.Getenv("BIJOU_YT_CHECK"); ids != "" {
			go a.ytCheck(strings.Split(ids, ","))
		}
	})
	log.Println("bijou: running")
	return mygo.App.Run()
}

func (a *app) clockNow() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// call runs fn on the UI goroutine and waits for it; not from there.
// On a real window it uses RunOnMain so non-visual state updates (web busy/idle)
// do not trigger redundant full UI frame redraws.
func (a *app) call(fn func()) {
	if a.win != nil {
		mygo.RunOnMain(fn)
		return
	}
	done := make(chan struct{})
	a.post(func() { fn(); close(done) })
	<-done
}

type playbackClock interface {
	Position() time.Duration
	Duration() time.Duration
	Seeking() bool
	Seek(time.Duration)
	SetVolume(float64)
	SetMuted(bool)
	SetSpeed(float64)
}

// stageHUD tracks auto-hide state for video controls and the cursor.
type stageHUD struct {
	key            string
	activeAt       time.Time
	pointerX       float32
	pointerY       float32
	wasOver        bool
	overlayHovered bool
}

func (h *stageHUD) want(key string, now time.Time, px, py float32, over, pinned bool) (show bool, hideIn time.Duration) {
	return h.wantClear(key, now, px, py, over, pinned, false)
}

// wantClear keeps 清屏 enabled between videos (#247):
// with clear on, a new episode does not wake the controls, so auto-next
// in 全屏 stays picture-only until the pointer moves (#330).
func (h *stageHUD) wantClear(key string, now time.Time, px, py float32, over, pinned, clear bool) (show bool, hideIn time.Duration) {
	if h.key != key {
		h.key = key
		if !clear {
			h.activeAt = now
		}
	}
	switch {
	case over && (!h.wasOver || px != h.pointerX || py != h.pointerY):
		h.activeAt = now
		h.pointerX, h.pointerY = px, py
	case !over && h.wasOver:
		h.activeAt = time.Time{}
	}
	h.wasOver = over
	if pinned {
		return true, 0
	}
	if h.activeAt.IsZero() {
		return false, 0
	}
	elapsed := now.Sub(h.activeAt)
	if elapsed < controlsHideAfter {
		return true, controlsHideAfter - elapsed
	}
	return false, 0
}

func (a *app) openVideoStream(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
	return openStreamPlayers(ctx, rawURL, opts, native, true)
}

// openStreamPlayers opens rawURL paused: natively where the platform can, a
// VOD (seekable) or a live stream as vod says.
func openStreamPlayers(ctx context.Context, rawURL string, opts media.StreamOptions, native, vod bool) (players, error) {
	var pl players
	var err error
	opts.LoudnessNorm = loudnessNormNow.Load()
	if native {
		pl.live, err = media.OpenNativeWithOptions(ctx, rawURL, opts, vod)
	} else if vod {
		pl.live, err = media.OpenVideoWithOptions(ctx, rawURL, opts)
	} else {
		pl.live, err = media.OpenLiveWithOptions(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	stream := pl.live
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(stream, false)
	stop()
	if err == nil {
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	if vod {
		vp.prepareBuffer(opts)
	}
	pl.vp.Pause()
	stream.Pause()
	return pl, nil
}
