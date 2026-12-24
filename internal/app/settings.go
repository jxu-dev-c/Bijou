package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/profile"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// settings are what the app keeps between launches: the choices of the
// settings page, and of the bar under the video that are the same ones
// (bullet comments, video quality and volume). They live beside
// the login's cookies.
type settings struct {
	LoudnessNorm   bool          `json:"loudnessNorm,omitempty"` // 音量均衡
	Danmaku        bool          `json:"danmaku"`
	DanmakuSpeed   float64       `json:"danmakuSpeed,omitempty"`
	DanmakuSize    float32       `json:"danmakuSize,omitempty"`
	DanmakuWeight  int           `json:"danmakuWeight,omitempty"`
	DanmakuStroke  string        `json:"danmakuStroke,omitempty"`
	DanmakuOpacity float32       `json:"danmakuOpacity,omitempty"`
	DanmakuArea    float32       `json:"danmakuArea,omitempty"`
	DanmakuMerge   *bool         `json:"danmakuMerge,omitempty"` // nil or true folds repeats into one, as 来了×12
	DanmakuBlock   []string      `json:"danmakuBlock,omitempty"` // words whose bullet comments are not shown
	Volume         float64       `json:"volume"`
	PlaybackSpeed  float64       `json:"playbackSpeed"`
	SpeedStep      float64       `json:"speedStep,omitempty"` // 调速步进 of the speed keys
	Muted          bool          `json:"muted"`
	AutoUpdate     bool          `json:"autoUpdate"`
	Theme          string        `json:"theme,omitempty"` // "", "light", or "dark"
	Mode           string        `json:"mode,omitempty"`
	ModeOrder      []string      `json:"modeOrder,omitempty"`     // the modes' order in the lists, by appMode.String; nil for appMode's (#197)
	HiddenModes    []string      `json:"hiddenModes,omitempty"`   // the modes the lists leave out
	EdgeDockOff    bool          `json:"edgeDockOff,omitempty"`   // the window's left edge brings no mode dock out
	ExtPlayer      string        `json:"extPlayer,omitempty"`     // 外部播放器's ID, "" for the first found (#185)
	ExtPlayerPath  string        `json:"extPlayerPath,omitempty"` // the player program picked by hand
	ExtPlayerArgs  string        `json:"extPlayerArgs,omitempty"` // the options it starts with: 超分, 插帧
	VideoExtButton bool          `json:"videoExtButton,omitempty"`
	ProxyURL       string        `json:"proxyUrl,omitempty"`       // YouTube's proxy, http(s):// or socks5://; "" finds the system's
	Subtitles      *bool         `json:"subtitles,omitempty"`      // nil or true shows WebVTT subtitles on YouTube
	SubTranslate   *bool         `json:"subTranslate,omitempty"`   // true translates non-Chinese subtitles to Chinese; nil or false keeps them as they are
	SubtitleSize   float32       `json:"subtitleSize,omitempty"`   // 字幕大小, a scale of subSizes; 0 for 标准
	SeeThrough     float64       `json:"seeThrough,omitempty"`     // the pinned window's and 小窗's 透明度, 0 to maxSeeThrough
	CloseToTray    bool          `json:"closeToTray,omitempty"`    // 关闭窗口时缩到托盘 rather than quit
	BlurAction     string        `json:"blurAction,omitempty"`     // 切走窗口时: "", "pause" or "pip" (#220)
	ClearScreen    bool          `json:"clearScreen,omitempty"`    // 清屏模式: video alone, no title/rail/danmaku or bar flash on switch (#247)
	CommentsBelow  bool          `json:"commentsBelow,omitempty"`  // 互动面板位置 下方: every mode's comments and live chat open under the video (#207, #325)
	CommentsHeight float32       `json:"commentsHeight,omitempty"` // their height there, as the divider left it; 0 for the default
	SplitSources   bool          `json:"splitSources,omitempty"`   // 分开: list individual channels in the sidebar
	DockLabels     bool          `json:"dockLabels,omitempty"`     // 侧栏显示文字: each dock entry's name under its icon (#151)
	DockAway       bool          `json:"dockAway,omitempty"`       // 播放时隐藏侧栏: the dock out of the way while a video plays (#331)
	Companion      bool          `json:"companion,omitempty"`      // 客厅伴侣服务: serve paired Bijou TVs on the LAN
	UIScale        float32       `json:"uiScale,omitempty"`        // 界面大小, one of uiScales; 0 for 100%
	YTQuality      int           `json:"ytQuality,omitempty"`      // MyYouTube's 固定画质, a height of ytQualities; 0 for 自动 (#128)
	YTTheater      bool          `json:"ytTheater"`                // MyYouTube opens videos in 剧场 (#130)
	YTAudioLang    string        `json:"ytAudioLang,omitempty"`    // MyYouTube plays dubbed videos in this language, "" in the original (#16)
	AISub          *aisub.Config `json:"aiSub,omitempty"`          // AI 实时字幕用户自填接口配置
	AISubAuto      bool          `json:"aiSubAuto,omitempty"`      // 无自带字幕时自动启用 AI 字幕
	Lang           string        `json:"lang,omitempty"`           // 界面语言: "" for Chinese, "en" for English (#228)
	AgentRead      bool          `json:"agentRead,omitempty"`      // 允许本机 Agent 读取: the bijou CLI may read (#20)
	AgentControl   bool          `json:"agentControl,omitempty"`   // 允许本机 Agent 控制播放 (#20)
	ChatOff        bool          `json:"chatOff,omitempty"`        // 显示 AI 对话 is off
	ChatAgent      string        `json:"chatAgent,omitempty"`      // the agent AI 对话 uses, "" for the first found

	ChatPicks map[string]map[string]string `json:"chatPicks,omitempty"` // the model and such chosen for each agent

	HomeGridDensity string `json:"homeGridDensity,omitempty"`
	YTGridDensity   string `json:"ytGridDensity,omitempty"`
	BiliGridDensity string `json:"biliGridDensity,omitempty"`
	BiliWatchLayout string `json:"biliWatchLayout,omitempty"` // MyBili watch page layout: "" (classic wide) or "immersive"

	// 空降助手 (#278): off with no server until the user fills one in, and
	// each category's policy where not its default.
	BiliSponsor       bool              `json:"biliSponsor,omitempty"`
	BiliSponsorServer string            `json:"biliSponsorServer,omitempty"`
	BiliSponsorPolicy map[string]string `json:"biliSponsorPolicy,omitempty"`

	// KeyBindings are the shortcuts bound to other keys than their defaults,
	// by keyAction id, as "speedUp": "Shift+Period"; "" for none.
	KeyBindings map[string]string `json:"keyBindings,omitempty"`

	// ModeSpeeds are each mode's speed by appMode.String, 1x left out (#217).
	// nil, as written before, plays every mode at PlaybackSpeed.
	ModeSpeeds map[string]float64 `json:"modeSpeeds,omitempty"`
}

func (s settings) equal(other settings) bool {
	eqBoolPtr := func(a, b *bool, def bool) bool {
		va, vb := def, def
		if a != nil {
			va = *a
		}
		if b != nil {
			vb = *b
		}
		return va == vb
	}
	eqAISub := func(a, b *aisub.Config) bool {
		var va, vb aisub.Config
		if a != nil {
			va = a.Normalized()
		}
		if b != nil {
			vb = b.Normalized()
		}
		return va == vb
	}
	return s.LoudnessNorm == other.LoudnessNorm &&
		s.Danmaku == other.Danmaku &&
		s.DanmakuSpeed == other.DanmakuSpeed &&
		s.DanmakuSize == other.DanmakuSize &&
		s.DanmakuWeight == other.DanmakuWeight &&
		s.DanmakuStroke == other.DanmakuStroke &&
		s.DanmakuOpacity == other.DanmakuOpacity &&
		s.DanmakuArea == other.DanmakuArea &&
		eqBoolPtr(s.DanmakuMerge, other.DanmakuMerge, true) &&
		slices.Equal(s.DanmakuBlock, other.DanmakuBlock) &&
		s.Volume == other.Volume &&
		s.PlaybackSpeed == other.PlaybackSpeed &&
		maps.Equal(s.ModeSpeeds, other.ModeSpeeds) &&
		s.SpeedStep == other.SpeedStep &&
		s.Muted == other.Muted &&
		s.AutoUpdate == other.AutoUpdate &&
		s.Theme == other.Theme &&
		s.Mode == other.Mode &&
		slices.Equal(s.ModeOrder, other.ModeOrder) &&
		slices.Equal(s.HiddenModes, other.HiddenModes) &&
		s.EdgeDockOff == other.EdgeDockOff &&
		s.ExtPlayer == other.ExtPlayer && s.ExtPlayerPath == other.ExtPlayerPath && s.ExtPlayerArgs == other.ExtPlayerArgs &&
		s.VideoExtButton == other.VideoExtButton &&
		s.ProxyURL == other.ProxyURL &&
		eqBoolPtr(s.Subtitles, other.Subtitles, true) &&
		eqBoolPtr(s.SubTranslate, other.SubTranslate, false) &&
		s.SubtitleSize == other.SubtitleSize &&
		s.SeeThrough == other.SeeThrough &&
		s.CloseToTray == other.CloseToTray &&
		s.BlurAction == other.BlurAction &&
		s.ClearScreen == other.ClearScreen &&
		s.CommentsBelow == other.CommentsBelow &&
		s.CommentsHeight == other.CommentsHeight &&
		s.SplitSources == other.SplitSources &&
		s.DockLabels == other.DockLabels &&
		s.DockAway == other.DockAway &&
		s.Companion == other.Companion &&
		s.UIScale == other.UIScale &&
		s.YTQuality == other.YTQuality &&
		s.YTTheater == other.YTTheater &&
		s.YTAudioLang == other.YTAudioLang &&
		eqAISub(s.AISub, other.AISub) &&
		s.AISubAuto == other.AISubAuto &&
		s.Lang == other.Lang &&
		s.AgentRead == other.AgentRead &&
		s.AgentControl == other.AgentControl &&
		s.ChatOff == other.ChatOff &&
		s.ChatAgent == other.ChatAgent &&
		maps.EqualFunc(s.ChatPicks, other.ChatPicks, maps.Equal[map[string]string, map[string]string]) &&
		s.HomeGridDensity == other.HomeGridDensity &&
		s.YTGridDensity == other.YTGridDensity &&
		s.BiliGridDensity == other.BiliGridDensity &&
		s.BiliWatchLayout == other.BiliWatchLayout &&
		s.BiliSponsor == other.BiliSponsor &&
		s.BiliSponsorServer == other.BiliSponsorServer &&
		maps.Equal(s.BiliSponsorPolicy, other.BiliSponsorPolicy) &&
		maps.Equal(s.KeyBindings, other.KeyBindings)
}

var defaultSettings = settings{Danmaku: true, Volume: 1, PlaybackSpeed: 1, AutoUpdate: true, YTTheater: true}

// settingsFile is where they are kept; "" without a configuration
// directory, as in a test.
func settingsFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(profile.Dir(dir), "settings.json")
}

func (a *app) loadSettings(file string) {
	s := defaultSettings
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &s) // a damaged file leaves the defaults
	} else if !errors.Is(err, os.ErrNotExist) {
		a.toast = "设置没读出来：" + err.Error()
	}
	setUILang(s.Lang)
	a.dmOff, a.upd.auto = !s.Danmaku, s.AutoUpdate
	a.setDanmakuStyle(danmakuStyle{
		Speed:   s.DanmakuSpeed,
		Size:    s.DanmakuSize,
		Weight:  s.DanmakuWeight,
		Stroke:  s.DanmakuStroke,
		Opacity: s.DanmakuOpacity,
		Area:    s.DanmakuArea,
	})
	a.dmMergeOff = s.DanmakuMerge != nil && !*s.DanmakuMerge
	a.setDanmakuBlock(s.DanmakuBlock)
	a.theme = s.Theme
	a.mode = parseAppMode(s.Mode)
	a.modes, a.dockOff = parseModeLayout(s.ModeOrder, s.HiddenModes), s.EdgeDockOff
	if a.modes.hidden[a.mode] {
		a.mode = a.modes.shown()[0]
	}
	a.ext.id, a.ext.path, a.ext.args = s.ExtPlayer, s.ExtPlayerPath, s.ExtPlayerArgs
	a.ext.showInVideos = s.VideoExtButton
	a.applyThemeSource()
	a.loudnessNorm = s.LoudnessNorm
	loudnessNormNow.Store(a.loudnessNorm)
	a.setVolume(s.Volume, s.Muted)
	for i := range modeCount {
		m := appMode(i)
		sp := s.ModeSpeeds[m.String()] // 0, read as 1x, for one left out
		if s.ModeSpeeds == nil {       // kept before #217: one speed for all
			sp = s.PlaybackSpeed
		}
		a.speeds[m] = clampSpeed(sp)
	}
	a.applyRate()
	a.speedStep = s.SpeedStep
	a.setKeyBindings(resolveKeys(s.KeyBindings))
	a.subtitlesOff = s.Subtitles != nil && !*s.Subtitles
	a.subTranslate = s.SubTranslate != nil && *s.SubTranslate
	a.subSize = s.SubtitleSize
	a.seeThrough = min(maxSeeThrough, max(0, s.SeeThrough))
	a.closeToTray = s.CloseToTray
	if slices.ContainsFunc(blurActions, func(b struct{ value, label string }) bool { return b.value == s.BlurAction }) {
		a.blurAction = s.BlurAction
	}
	a.setClear(s.ClearScreen)
	a.commentsBelow, a.commentsH = s.CommentsBelow, max(0, s.CommentsHeight)
	a.splitSources = s.SplitSources
	a.dockLabels, a.dockAwayWhilePlaying = s.DockLabels, s.DockAway
	a.comp.on = s.Companion // started once the hub's log is open (Run)
	if slices.Contains(uiScales, s.UIScale) {
		a.uiScale = s.UIScale
	}
	if slices.Contains(ytQualities, s.YTQuality) {
		a.ytQuality = s.YTQuality
	}
	a.ytTheater = s.YTTheater
	a.ytAudioLang = s.YTAudioLang
	if s.AISub != nil {
		a.aiSub.cfg = s.AISub.Normalized()
	} else {
		a.aiSub.cfg = aisub.Config{}
	}
	a.aiSub.autoEnable = s.AISubAuto
	a.homeGridDensity = gridViewFor(s.HomeGridDensity).key
	a.ytGridDensity = gridViewFor(s.YTGridDensity).key
	a.biliGridDensity = gridViewFor(s.BiliGridDensity).key
	a.biliWatchLayout = normalizeBiliWatchLayout(s.BiliWatchLayout)
	a.sponsor.on, a.sponsor.server, a.sponsor.policy = s.BiliSponsor, s.BiliSponsorServer, loadSponsorPolicy(s.BiliSponsorPolicy)
	if s.ProxyURL != "" {
		if err := a.applyProxySetting(s.ProxyURL); err != nil {
			a.toast = "代理设置无效：" + err.Error()
		}
	}
	a.agent.read, a.agent.control = s.AgentRead, s.AgentControl
	a.chat.agent, a.chat.picks = s.ChatAgent, s.ChatPicks
	a.chatHide(s.ChatOff)
	a.backup.dav = loadWebDAV(webdavFile(file))
	a.backup.saved = a.backup.dav
	a.settingsFile, a.saved = file, a.current()
}

// current is the settings as they are now.
func (a *app) current() settings {
	dm := a.danmakuStyle()
	var subs, subTr, dmMerge *bool
	if a.dmMergeOff {
		f := false
		dmMerge = &f
	}
	if a.subtitlesOff {
		f := false
		subs = &f
	}
	if a.subTranslate {
		t := true
		subTr = &t
	}
	var aiSubCfg *aisub.Config
	if norm := a.aiSub.cfg.Normalized(); !norm.IsZero() {
		aiSubCfg = &norm
	}
	modeOrder, hiddenModes := a.modes.names()
	return settings{
		LoudnessNorm:   a.loudnessNorm,
		Danmaku:        !a.dmOff,
		DanmakuSpeed:   dm.Speed,
		DanmakuSize:    dm.Size,
		DanmakuWeight:  dm.Weight,
		DanmakuStroke:  dm.Stroke,
		DanmakuOpacity: dm.Opacity,
		DanmakuArea:    dm.Area,
		DanmakuMerge:   dmMerge,
		DanmakuBlock:   a.dmBlock,
		Volume:         a.volume,
		PlaybackSpeed:  a.playSpeed(),
		ModeSpeeds:     a.modeSpeeds(),
		SpeedStep:      a.playSpeedStep(),
		Muted:          a.muted,
		AutoUpdate:     a.upd.auto,
		Theme:          a.theme,
		Mode:           a.mode.String(),
		ModeOrder:      modeOrder,
		HiddenModes:    hiddenModes,
		EdgeDockOff:    a.dockOff,
		ExtPlayer:      a.ext.id,
		ExtPlayerPath:  a.ext.path,
		ExtPlayerArgs:  a.ext.args,
		VideoExtButton: a.ext.showInVideos,
		ProxyURL:       a.proxyURL,
		Subtitles:      subs,
		SubTranslate:   subTr,
		SubtitleSize:   a.subSize,
		SeeThrough:     a.seeThrough,
		CloseToTray:    a.closeToTray,
		BlurAction:     a.blurAction,
		ClearScreen:    a.clear,
		CommentsBelow:  a.commentsBelow,
		CommentsHeight: a.commentsH,
		SplitSources:   a.splitSources,
		DockLabels:     a.dockLabels,
		DockAway:       a.dockAwayWhilePlaying,
		Companion:      a.comp.on,
		UIScale:        onOff(a.uiScale == 1, 0, a.uiScale),
		YTQuality:      a.ytQuality,
		YTTheater:      a.ytTheater,
		YTAudioLang:    a.ytAudioLang,
		AISub:          aiSubCfg,
		AISubAuto:      a.aiSub.autoEnable,
		Lang:           uiLang(),
		AgentRead:      a.agent.read,
		AgentControl:   a.agent.control,
		ChatOff:        a.chat.hidden,
		ChatAgent:      a.chat.agent,
		ChatPicks:      a.chat.picks,
		KeyBindings:    a.keyOverrides,

		HomeGridDensity: gridViewFor(a.homeGridDensity).key,
		YTGridDensity:   gridViewFor(a.ytGridDensity).key,
		BiliGridDensity: gridViewFor(a.biliGridDensity).key,
		BiliWatchLayout: normalizeBiliWatchLayout(a.biliWatchLayout),

		BiliSponsor:       a.sponsor.on,
		BiliSponsorServer: strings.TrimSpace(a.sponsor.server),
		BiliSponsorPolicy: cloneSponsorPolicy(a.sponsor.policy),
	}
}

type settingsWriter struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	pending *settings
	timer   *time.Timer
}

// saveSettings queues the latest changed settings at the end of a frame.
func (a *app) saveSettings() {
	if a.settingsFile == "" {
		return
	}
	s := a.current()
	if s.equal(a.saved) {
		return
	}
	if a.win != nil && (s.Lang != a.saved.Lang || s.SplitSources != a.saved.SplitSources ||
		!slices.Equal(s.ModeOrder, a.saved.ModeOrder) || !slices.Equal(s.HiddenModes, a.saved.HiddenModes)) {
		a.installAppMenu()
	}
	s.DanmakuBlock = slices.Clone(s.DanmakuBlock)
	s.KeyBindings = maps.Clone(s.KeyBindings)
	a.saved = s
	a.publishAgent(s)
	w := &a.settingsSave
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &s
	if w.timer == nil {
		path, win := a.settingsFile, a.win
		var timer *time.Timer
		timer = time.AfterFunc(1500*time.Millisecond, func() {
			if err := w.write(path, timer); err != nil && win != nil {
				win.Update(func() { a.toast = "设置没存上：" + err.Error() })
			}
		})
		w.timer = timer
	}
}

func (a *app) flushSettings() error {
	a.saveSettings()
	return a.settingsSave.write(a.settingsFile, nil)
}

func (w *settingsWriter) write(path string, timer *time.Timer) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	if timer != nil && w.timer != timer || w.pending == nil {
		w.mu.Unlock()
		return nil
	}
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	s := w.pending
	w.pending = nil
	w.mu.Unlock()

	err := writeSettings(path, s)
	if err != nil {
		w.mu.Lock()
		if w.pending == nil {
			w.pending = s
		}
		w.mu.Unlock()
	}
	return err
}

func writeSettings(path string, s *settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// settingsPage is a page of the settings, listed in the sidebar.
type settingsPage int

const (
	settingsWatch settingsPage = iota
	settingsLook
	settingsChannels
	settingsKeys
	settingsChat
	settingsGeneral
)

var settingsPageNames = [...]string{"观影", "外观与窗口", "频道与账号", "快捷键", "AI 对话", "通用"}

var settingsPageIcons = [...]*ui.SVG{
	settingsWatch:    iconSettingsWatch,
	settingsLook:     iconSettingsLook,
	settingsChannels: iconGrid,
	settingsKeys:     iconSettingsKeys,
	settingsChat:     iconSpark,
	settingsGeneral:  iconSettings,
}

// openSettings opens the settings on page p rather than the mode's own.
func (a *app) openSettings(p settingsPage) {
	a.pushPage(pageSettings)
	a.settingsPage = p
}

// openAISubSettings opens 观影 with the AI 实时字幕接口 panel expanded.
func (a *app) openAISubSettings() {
	a.settingsAISubOpen = true
	a.openSettings(settingsWatch)
}

func (a *app) settingsView(c *ui.Context) {
	w, _ := c.Size()
	a.pageBody(c, "settings", "设置", w, func(panel ui.Element) {
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			settingsTileColors := [...]ui.Color{
				bijouAccentDark,   // 观影 (Playback)
				ui.Hex("#5E5CE6"), // 外观与窗口 (Appearance)
				ui.Hex("#0A84FF"), // 频道与账号 (Channels)
				ui.Hex("#FF9F0A"), // 快捷键 (Shortcuts)
				ui.Hex("#34C759"), // AI 对话 (AI chat)
				ui.Hex("#8E8E93"), // 通用 (General)
			}
			ui.Column(c.Key("settings-nav")).Width(min(240, max(174, w*0.21))).Padding(18, 12, 14, 12).Gap(3).
				Background(pal.sidebarBg).Role(ui.RoleTabList).Children(func() {
				for i, name := range settingsPageNames {
					p := settingsPage(i)
					on := p == a.settingsPage
					b := ui.ButtonBase(c.Key("settings-nav-"+name)).Role(ui.RoleTab).AccessSelected(on).Label(tl(name)).
						Row().Height(36).Padding(0, 10, 0, 8).Gap(10).Radius(8).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
					switch {
					case on:
						b.Background(pal.sidebarActive)
					case b.Hovered() || b.FocusVisible():
						b.Background(pal.sidebarHover)
					}
					b.Children(func() {
						ui.Box(c).Size(24, 24).Radius(6).Center().Background(settingsTileColors[i]).Children(func() {
							ui.Icon(c, settingsPageIcons[p]).Size(iconSM, iconSM).TextColor(white)
						})
						ui.Text(c, tl(name)).FontSize(13).FontWeight(onOff(on, 600, 500)).TextColor(onOff(on, pal.strong, pal.text)).SingleLine()
					})
					if b.Clicked() {
						a.settingsPage = p
						if p != settingsKeys {
							a.keyRec = nil
						}
					}
				}
				ui.Spacer(c)
				ui.Box(c).Height(1).Margin(8, 4, 8, 4).Background(pal.hairline)
				verTag := "开发版"
				if v := mygo.App.Version(); v != "" {
					verTag = "v" + v
				}
				vb := ui.ButtonBase(c.Key("settings-nav-version")).Row().Height(30).PaddingX(10).Gap(6).Radius(7).
					AlignItems(ui.Center).FocusRing(false).Label(tl("关于与更新"))
				if vb.Hovered() || vb.FocusVisible() {
					vb.Background(pal.hover)
				}
				vb.Children(func() {
					ui.Text(c, tl(brandName)).FontSize(12).TextColor(pal.muted).Grow(1)
					if a.upd.found != nil || a.upd.ready {
						ui.Box(c).Size(6, 6).Radius(3).Background(pal.accent)
					}
					ui.Text(c, tl(verTag)).FontSize(12).TextColor(pal.muted).SingleLine()
				})
				if vb.Clicked() {
					a.settingsPage = settingsGeneral
					a.keyRec = nil
				}
			})
			ui.Box(c).Width(1).Background(pal.hairline)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Height(54).AlignItems(ui.Center).Padding(0, 18, 0, 24).Gap(8).Children(func() {
					ui.Text(c, tl(settingsPageNames[a.settingsPage])).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1)
					if a.settingsPage == settingsKeys {
						rst := ui.Button(c.Key("keys-reset"), tl("恢复默认"))
						if a.keyOverrides == nil {
							rst.Disabled(true)
						} else if rst.Clicked() {
							a.resetKeys()
						}
					}
				})
				ui.Box(c).Height(1).Background(pal.hairline)
				ui.Scroll(c.Key(fmt.Sprint("settings-page", a.settingsPage))).TrackScroll(&a.settingsScroll[a.settingsPage]).
					Grow(1).MinHeight(0).Padding(12, 24, 24, 24).Children(func() {
					a.settingsBody(c)
				})
			})
		})
	})
}

func (a *app) closeSettings() {
	a.keyRec = nil
	if err := a.saveWebDAV(); err != nil {
		a.toast = err.Error()
	}
}

// settingsBody renders the chosen settings page in grouped cards.
func (a *app) settingsBody(c *ui.Context) {
	rows := 0 // in the card being built, each after the first under a hairline
	groupIdx := 0
	group := func(title string, body func()) {
		if title != "" {
			top := float32(18)
			if groupIdx == 0 {
				top = 4
			}
			ui.Text(c, tl(title)).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(top, 4, 8, 4)
		} else if groupIdx > 0 {
			ui.Box(c).Height(14)
		}
		groupIdx++
		ui.Column(c).Radius(bijouCardRadius).Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.045), ui.RGBA(0, 0, 0, 0.025))).Border(1, pal.hairline).Clip().Children(func() {
			rows = 0
			body()
		})
	}
	row := func(label, note string, control func()) {
		if rows > 0 {
			ui.Box(c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
		}
		rows++
		ui.Row(c).Gap(16).AlignItems(ui.Center).MinHeight(46).Padding(10, 16, 10, 16).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(label)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
				if note != "" {
					ui.Text(c, tl(note)).FontSize(12).TextColor(pal.muted)
				}
			})
			if control != nil {
				control()
			}
		})
	}
	seg := func(key, label, cur string, opts []string, onPick func(string)) {
		ui.Row(c.Key(key)).Padding(3).Gap(2).Radius(9).AlignItems(ui.Center).
			Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.28), ui.RGBA(17, 20, 30, 0.06))).
			Border(1, pal.hairline).Label(tl(label)).Children(func() {
			for _, opt := range opts {
				on := opt == cur
				b := ui.ButtonBase(c.Key(key + ":" + opt)).Height(26).PaddingX(10).Radius(6).Center().FocusRing(false).
					AccessSelected(on).Label(tl(opt))
				switch {
				case on:
					b.Background(onOff(pal.dark, ui.Hex("#2c2e38"), ui.Hex("#ffffff")))
				case b.Hovered() || b.FocusVisible():
					b.Background(pal.hover)
				}
				b.Children(func() {
					ui.Text(c, tl(opt)).FontSize(12).FontWeight(onOff(on, 600, 500)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				})
				if b.Clicked() && !on {
					onPick(opt)
				}
			}
		})
	}
	disclosure := func(key, title, note, pill string, pillOK bool, open *bool, body func()) {
		if rows > 0 {
			ui.Box(c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
		}
		rows++
		hdr := ui.ButtonBase(c.Key(key+"-toggle")).Row().Gap(12).AlignItems(ui.Center).
			MinHeight(50).Padding(10, 16, 10, 16).FocusRing(false).Label(tl(title))
		if hdr.Hovered() || hdr.FocusVisible() {
			hdr.Background(pal.hover)
		}
		hdr.Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
				if note != "" {
					ui.Text(c, tl(note)).FontSize(12).TextColor(pal.muted)
				}
			})
			if pill != "" {
				bg := onOff(pillOK, ui.Hex("#34c759").Alpha(0.14), pal.press)
				fg := onOff(pillOK, ui.Hex("#34c759"), pal.muted)
				ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(bg).Children(func() {
					ui.Text(c, tl(pill)).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
				})
			}
			ui.Icon(c, onOff(*open, iconChevronDown, iconNext)).Size(iconSM, iconSM).TextColor(pal.muted)
		})
		if hdr.Clicked() {
			*open = !*open
		}
		if *open {
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Column(c.Key(key + "-body")).Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.16), ui.RGBA(17, 20, 30, 0.025))).Children(func() {
				saved := rows
				rows = 0
				body()
				rows = saved
			})
		}
	}

	switch a.settingsPage {
	case settingsWatch:
		group("播放", func() {
			row("音量均衡", "自动平衡不同视频和直播间的响度差异", func() {
				on := a.loudnessNorm
				if ui.Switch(c.Key("loudnessNorm"), &on).Label(tl("音量均衡开关")).Changed() {
					a.setLoudnessNorm(on)
				}
			})
		})

		group("画面与交互", func() {
			row("互动面板位置", "评论区和直播互动展开的位置，下方支持拖动调高", func() {
				cur := onOff(a.commentsBelow, "下方", "右侧")
				seg("commentsBelow", "互动面板位置选择", cur, []string{"右侧", "下方"}, func(v string) {
					a.commentsBelow = v == "下方"
				})
			})
			row("调速步进", "按 [ / ] 快捷键增减倍速的幅度", func() {
				labels := make([]string, len(speedSteps))
				for i, step := range speedSteps {
					labels[i] = fmt.Sprintf("%gx", step)
				}
				cur := fmt.Sprintf("%gx", a.playSpeedStep())
				seg("speedStep", "调速步进选择", cur, labels, func(v string) {
					a.speedStep = speedSteps[slices.Index(labels, v)]
				})
			})
		})

		group("字幕与弹幕", func() {
			subOn := !a.subtitlesOff
			trOn := a.subTranslate
			row("显示外语字幕", "YouTube 自动加载多语言字幕", func() {
				if ui.Switch(c.Key("subtitles"), &subOn).Label(tl("显示字幕开关")).Changed() {
					a.subtitlesOff = !subOn
					if a.yt != nil && a.yt.player != nil {
						a.yt.player.subHidden = !subOn
					}
				}
			})
			row("外语字幕自动译为中文", "外语字幕自动翻译为中文显示", func() {
				if ui.Switch(c.Key("subTranslate"), &trOn).Label(tl("字幕自动译为中文开关")).Changed() {
					a.subTranslate = trOn
					if a.yt != nil && a.yt.player != nil {
						a.ytRefreshSubtitleTranslation(a.yt.player)
					}
				}
			})
			merge := !a.dmMergeOff
			row("合并重复弹幕", "刷屏内容折叠为单条，如「来了×12」", func() {
				if ui.Switch(c.Key("dmMerge"), &merge).Label(tl("合并重复弹幕开关")).Changed() {
					a.dmMergeOff = !merge
				}
			})
			row("弹幕屏蔽词", "含以下词的弹幕不显示，仅保存在本机", func() {
				ui.Row(c.Key("dmBlock-wrap")).Width(210).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
					Background(pal.searchTint).Border(1, onOff(c.Focused(a.dmBlockBox), pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key("dmBlock"), &a.dmBlockText).Bind(&a.dmBlockBox).Grow(1).Placeholder(tl("输入词，回车添加")).FontSize(12.5).Label(tl("添加屏蔽词"))
					if in.Submitted() && strings.TrimSpace(a.dmBlockText) != "" {
						a.setDanmakuBlock(append(slices.Clone(a.dmBlock), a.dmBlockText))
						a.dmBlockText = ""
					}
				})
			})
			if len(a.dmBlock) > 0 {
				ui.Row(c.Key("dmBlock-list")).Wrap().Gap(6).Padding(0, 16, 12, 16).Children(func() {
					for i, w := range a.dmBlock {
						b := ui.ButtonBase(c.Key("dmBlock:"+w)).Row().Height(24).PaddingX(10).Gap(5).Radius(12).AlignItems(ui.Center).
							FocusRing(false).Label(tl("移除屏蔽词 "+w)).Border(1, pal.hairline)
						b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg))
						b.Children(func() {
							ui.Text(c, tl(w)).FontSize(12).TextColor(pal.text).SingleLine()
							ui.Icon(c, iconClose).Size(iconXS, iconXS).TextColor(pal.muted)
						})
						if b.Clicked() {
							a.setDanmakuBlock(slices.Delete(slices.Clone(a.dmBlock), i, i+1))
						}
					}
				})
			}
			aiPill := onOff(a.aiSub.cfg.Ready(), "已配置", "未配置")
			disclosure("aisub", "AI 实时字幕接口", "自填 OpenAI 兼容语音识别与翻译接口", aiPill, a.aiSub.cfg.Ready(), &a.settingsAISubOpen, func() {
				a.aiSubRows(c, row)
			})
		})
		ui.Text(c, tl("倍速、清晰度、清屏与弹幕样式请在播放栏实时调整")).FontSize(12).TextColor(pal.muted).Margin(10, 4, 0, 4)

	case settingsLook:
		group("界面外观", func() {
			row("主题模式", "切换界面的明暗外观", func() {
				cur := "跟随系统"
				switch a.theme {
				case "dark":
					cur = "深色"
				case "light":
					cur = "浅色"
				}
				seg("appTheme", "主题模式选择", cur, []string{"跟随系统", "深色", "浅色"}, func(v string) {
					switch v {
					case "深色":
						a.theme = "dark"
					case "浅色":
						a.theme = "light"
					default:
						a.theme = ""
					}
					a.applyThemeSource()
				})
			})
			row("界面语言 · Language", "界面菜单与提示文字语言", func() {
				langSegmented(c)
			})
			row("界面缩放", "文字与按钮整体缩放，也可按 "+zoomKeyName, func() {
				labels := make([]string, len(uiScales))
				cur := ""
				for i, s := range uiScales {
					labels[i] = fmt.Sprintf("%d%%", int(math.Round(float64(s)*100)))
					if s == a.zoomScale() {
						cur = labels[i]
					}
				}
				seg("uiScale", "界面大小选择", cur, labels, func(v string) {
					a.uiScale = uiScales[slices.Index(labels, v)]
				})
			})
			row("侧栏显示文字", "左侧栏图标下方常驻名称，宽度不变", func() {
				ui.Switch(c.Key("dockLabels"), &a.dockLabels).Label(tl("侧栏显示文字开关"))
			})
			row("播放时隐藏侧栏", "播放视频时左侧栏收起，画面用满宽度；鼠标移到窗口左边缘时滑出", func() {
				ui.Switch(c.Key("dockAway"), &a.dockAwayWhilePlaying).Label(tl("播放时隐藏侧栏开关"))
			})
		})

		group("窗口行为", func() {
			row("切走窗口时", "切换到其他程序时的播放行为（小窗仅 B 站支持）", func() {
				labels, cur := make([]string, len(blurActions)), ""
				for i, b := range blurActions {
					labels[i] = b.label
					if b.value == a.blurAction {
						cur = b.label
					}
				}
				seg("blurAction", "切走窗口时选择", cur, labels, func(v string) {
					a.blurAction, a.blurResume, a.blurPip = blurActions[slices.Index(labels, v)].value, nil, false
				})
			})
			row("关闭窗口时缩到托盘", "暂停视频并保留托盘图标，右键托盘退出", func() {
				ui.Switch(c.Key("closeToTray"), &a.closeToTray).Label(tl("关闭窗口时缩到托盘"))
			})
			row("透明度", "窗口置顶和小窗时生效，也可按 "+seeThroughKeyName+" 或右键置顶按钮", func() {
				tenths := math.Round(a.seeThrough * 10) // whole steps: a step of 0.1 snaps 0.7 down to 0.6
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("seeThrough"), &tenths, 0, maxSeeThrough*10).Step(1).Width(150).Label(tl("窗口透明度")).Changed() {
						a.setSeeThrough(tenths / 10)
					}
					ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(a.seeThrough*100)))).FontSize(13).TextColor(pal.muted).Width(36)
				})
			})
		})

	case settingsChannels:
		group("平台账号", func() {
			a.allAccountsRows(c, row)
		})
		a.modeSettings(c, group, row, seg)
		group("各频道专属选项", func() {
			sponsorPill := onOff(a.sponsor.ready(), "已开启", "未开启")
			disclosure("sponsor", "B 站空降助手", "按社区标注跳过广告、片头片尾，兼容 SponsorBlock 协议", sponsorPill, a.sponsor.ready(), &a.settingsSponsorOpen, func() {
				a.sponsorRows(c, row, seg)
			})
			row("YouTube 默认画质", "每条视频从该档起播，无该档时取不超过它的最高画质", func() {
				labels := make([]string, len(ytQualities))
				label := ""
				for i, h := range ytQualities {
					labels[i] = yt.QualityLabel(h, 0)
					if h == a.ytQuality {
						label = labels[i]
					}
				}
				if trSelect(c.Key("ytQuality"), &label, labels).Width(116).Label(tl("YouTube 固定画质")).Changed() {
					a.ytSetQuality(ytQualities[slices.Index(labels, label)])
				}
			})
			row("YouTube 默认剧场模式", "打开视频自动铺满窗口并收起侧栏", func() {
				ui.Switch(c.Key("ytTheater"), &a.ytTheater).Label(tl("默认剧场模式开关"))
			})
		})

	case settingsKeys:
		ui.Row(c.Key("keys-search-wrap")).Height(panelBarH).PaddingX(12).Gap(8).Radius(9).Margin(0, 0, 12, 0).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(a.settingsKeyBox), pal.focusBorder, pal.searchBorder)).Children(func() {
			ui.TextInputBase(c.Key("keys-search"), &a.settingsKeyQuery).Bind(&a.settingsKeyBox).Grow(1).
				Placeholder(tl("搜索快捷键，如「老板键」「清屏」「点赞」")).FontSize(12.5).Label(tl("搜索快捷键"))
			if a.settingsKeyQuery != "" {
				if iconButton(c.Key("keys-search-clear"), iconClose, iconXS, pal.muted, "清空搜索").Clicked() {
					a.settingsKeyQuery = ""
				}
			}
		})
		pill := func(e ui.Element, name string, color ui.Color) {
			e.Height(26).PaddingX(10).Radius(6).AlignItems(ui.Center).Background(pal.raised).Border(1, color).Children(func() {
				ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
			})
		}
		q := strings.ToLower(strings.TrimSpace(a.settingsKeyQuery))
		matches := func(parts ...string) bool {
			if q == "" {
				return true
			}
			for _, p := range parts {
				if p == "" {
					continue
				}
				if strings.Contains(strings.ToLower(p), q) || strings.Contains(strings.ToLower(tl(p)), q) {
					return true
				}
			}
			return false
		}
		matchedAny := false
		for _, g := range keyGroups {
			var fixed []fixedKey
			for _, k := range g.fixed {
				if matches(g.title, k.what, k.name) {
					fixed = append(fixed, k)
				}
			}
			var acts []keyActionID
			for _, id := range g.acts {
				act := keyActions[id]
				desc := ""
				if id == actBoss {
					desc = onOff(a.bossErr != "", a.bossErr, "暂停并藏起窗口，再按一次回来；在别的程序里也能按")
				}
				if matches(g.title, act.what, desc, a.bound(id).name) {
					acts = append(acts, id)
				}
			}
			if len(fixed) == 0 && len(acts) == 0 {
				continue
			}
			matchedAny = true
			group(g.title, func() {
				for _, k := range fixed {
					row(k.what, "", func() { pill(ui.Row(c), k.name, pal.hairline) })
				}
				for _, id := range acts {
					act := keyActions[id]
					r := a.keyRec
					if r == nil || r.id != id {
						desc := ""
						if id == actBoss {
							desc = onOff(a.bossErr != "", a.bossErr, "暂停并藏起窗口，再按一次回来；在别的程序里也能按")
						}
						row(act.what, desc, func() {
							b := ui.ButtonBase(c.Key("key-" + act.id)).FocusRing(false).Label(tl("修改" + act.what + "的快捷键"))
							pill(b, a.bound(id).name, onOff(b.Hovered(), pal.accent, pal.hairline))
							if b.Clicked() {
								a.keyRec = &keyRecording{id: id, focus: true, other: actNone}
							}
						})
						continue
					}
					row(act.what, r.note, func() {
						// It holds the focus, so that Escape comes to it before 设置,
						// which would close.
						rec := ui.Row(c.Key("key-rec")).Gap(8).Focusable().FocusRing(false).Label(tl("录制" + act.what + "的快捷键")).HandleInput(func(ev ui.InputEvent) bool {
							if ev.Kind != ui.InputKeyDown {
								return false
							}
							a.recordKey(ev)
							return true
						})
						rec.OnShortcut(0, ui.KeyEscape, func() { a.keyRec = nil })
						if r.focus {
							rec.Focus()
							r.focus = false
						} else if rec.FocusLeft() {
							a.keyRec = nil
						}
						if r.other == actNone {
							pill(rec, "按下新的快捷键或鼠标侧键，Esc 取消，⌫ 清除", pal.accent)
							return
						}
						rec.Children(func() {
							if ui.Button(c.Key("key-swap"), tl("交换")).Clicked() {
								a.bindKey(id, r.combo)
								a.keyRec = nil
							}
							if ui.Button(c.Key("key-cancel"), tl("取消")).Clicked() {
								a.keyRec = nil
							}
						})
					})
				}
			})
		}
		if !matchedAny {
			ui.Text(c, tl("没有匹配的快捷键")).FontSize(13).TextColor(pal.muted).Padding(24, 0, 24, 0)
		}

	case settingsChat:
		group("AI 对话", func() { a.chatSettingsRows(c, row) })

	case settingsGeneral:
		group("网络与外部设备", func() {
			row("海外网络代理", "仅 YouTube 使用，留空自动检测系统代理，支持 http:// 与 socks5://", func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("proxyUrl"), &a.proxyDraft).Width(172).Height(28).
						Placeholder(tl("自动（系统代理）")).Label(tl("海外网络代理"))
					if ui.Button(c.Key("proxyApply"), tl("应用")).Clicked() {
						if err := a.applyProxySetting(a.proxyDraft); err != nil {
							a.toast = err.Error()
						} else if a.proxyURL == "" {
							a.toast = "海外代理改回自动检测系统代理"
						} else {
							a.toast = "海外代理已生效：" + a.proxyURL
						}
					}
				})
			})
			a.extPlayerRow(c, row)
			row("显示外部播放按钮", "在 B 站和 YouTube 的播放栏显示", func() {
				ui.Switch(c.Key("videoExtButton"), &a.ext.showInVideos).Label(tl("显示外部播放按钮开关"))
			})
			disclosure("ext-adv", "外部播放器高级选项（4K 超分 / 插帧）", "启动参数与 mpv 预设", "", false, &a.settingsExtAdvOpen, func() {
				a.extPlayerAdvRows(c, row)
			})
			compPill := onOff(a.comp.on, "运行中", "未开启")
			disclosure("companion", "客厅电视伴侣", "通过局域网同步设置、登录和观看记录到电视版", compPill, a.comp.on, &a.settingsCompOpen, func() {
				a.companionRows(c, row)
			})
		})

		group("本机 Agent", func() {
			row("允许本机 Agent 读取", "命令行工具 bijou 可以读取 Bijou 的状态和数据，Cookie 和密钥不会给出", func() {
				ui.Switch(c.Key("agentRead"), &a.agent.read).Label(tl("允许本机 Agent 读取开关"))
			})
			row("允许本机 Agent 控制播放", "bijou 可以打开视频、跳转、播放和暂停", func() {
				ui.Switch(c.Key("agentControl"), &a.agent.control).Label(tl("允许本机 Agent 控制播放开关"))
			})
			a.cliInstallRow(c, row)
		})

		group("备份与同步", func() {
			a.backupInlineRows(c, row, disclosure)
		})

		group("关于与更新", func() {
			a.updateRows(c, row)
		})
	}
}

// allAccountsRows lists platform accounts in one place under 频道与账号.
func (a *app) allAccountsRows(c *ui.Context, row func(string, string, func())) {
	// YouTube account
	ytWho := "没登录"
	ytSignedIn := false
	if a.yt != nil && a.yt.signedIn {
		ytSignedIn = true
		ytWho = ytFirstNonEmpty(a.yt.account.Name, a.yt.account.Handle, "已登录")
	}
	row("YouTube 账号", ytWho, func() {
		if !ytSignedIn {
			if ui.Button(c.Key("yt-settings-login"), tl("登录 YouTube")).Clicked() {
				a.ytOpenLogin()
			}
		} else if ui.Button(c.Key("yt-settings-logout"), tl("退出登录")).Clicked() {
			a.ytLogout()
		}
	})
}

// updateRows renders the version, auto-update toggle and diagnostics in 通用.
func (a *app) updateRows(c *ui.Context, row func(string, string, func())) {
	version := "开发版"
	if v := mygo.App.Version(); v != "" {
		version = "版本 " + v
	}
	diag := func() {
		row("诊断信息", "反馈问题时附上：版本、系统、显卡、最近的日志和闪退记录", func() {
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c.Key("diag-folder"), tl("打开文件夹")).Clicked() {
					if err := mygo.Shell.OpenPath(logDir()); err != nil {
						a.toast = "打不开日志文件夹：" + err.Error()
					}
				}
				if ui.Button(c.Key("diag-copy"), tl("复制")).Clicked() {
					a.copyDiagnostics()
				}
			})
		})
	}
	u := &a.upd
	if u.check == nil {
		row(version, "这个版本不是正式打包的，不能自动更新", nil)
		diag()
		return
	}
	status := ""
	switch {
	case u.checking:
		status = "正在检查…"
	case u.busy && u.progress < 1:
		status = "正在下载 " + percent(u.progress)
	case u.busy:
		status = "正在安装"
	case u.ready:
		status = "v" + u.found.Version + " 已下载好，重启后生效"
	case u.err != "":
		status = u.err
	case u.found != nil:
		status = "发现新版本 v" + u.found.Version
	case u.checkErr != "":
		status = u.checkErr
	case u.latest:
		status = "已是最新版本"
	}
	row(version, status, func() {
		if u.ready {
			if ui.Button(c.Key("relaunch"), tl("立即重启")).Clicked() {
				a.relaunchUpdated()
			}
			return
		}
		if u.found != nil && !u.busy {
			if ui.Button(c.Key("install"), tl("查看更新")).Clicked() {
				a.pushPage(pageUpdate)
			}
			return
		}
		b := ui.Button(c.Key("check"), tl("检查更新"))
		if u.checking || u.busy {
			b.Disabled(true)
		} else if b.Clicked() {
			a.checkUpdate(true)
		}
	})
	row("自动检查更新", "启动时及每 6 小时", func() {
		ui.Switch(c.Key("autoUpdate"), &u.auto).Label(tl("自动检查更新"))
	})
	diag()
}

// modeSpeeds is each mode's speed as the settings keep it: nil while every
// mode plays at 1x.
func (a *app) modeSpeeds() map[string]float64 {
	var out map[string]float64
	for i := range modeCount {
		if sp := a.speedOf(appMode(i)); sp != 1 {
			if out == nil {
				out = map[string]float64{}
			}
			out[appMode(i).String()] = sp
		}
	}
	return out
}
