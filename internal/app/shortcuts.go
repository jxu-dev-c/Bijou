package app

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// keyActions lists the configurable defaults shared across players.
// navigationKeys and platformKeys handle the keys specific to a playback surface.

// keyCombo is a key with the modifiers held with it.
type keyCombo struct {
	mods ui.Modifiers
	key  ui.Key
}

type keyScope uint8

const (
	scopePlayer keyScope = iota // every player
	scopeWindow                 // the window, whatever it shows: 循环切换模式
	scopeGlobal                 // system wide, the app focused or not: 老板键
)

type keyActionID int

const (
	actPlayPause keyActionID = iota
	actSeekBack
	actSeekForward
	actClear
	actFullscreen
	actTheater
	actVolumeUp
	actVolumeDown
	actSpeedUp
	actSpeedDown
	actSpeedReset
	actBoss
	actRotateVideo
	actResetRotation
	actCycleMode
	actSplit
	actCount
	actNone keyActionID = -1
)

// keyAction is what a key does, and the keys that do it by default. run is
// nil for the keys playerKeys and view handle themselves: play/pause, the
// seeks and 循环切换模式; and for 老板键, which the system takes (applyBossKey).
type keyAction struct {
	id    string // as settings.KeyBindings saves it
	scope keyScope
	what  string
	keys  []keyCombo
	run   func(a *app)
}

func key1(k ui.Key) []keyCombo { return []keyCombo{{0, k}} }

var keyActions = [actCount]keyAction{
	actPlayPause:   {"playPause", scopePlayer, "播放/暂停", key1(ui.KeySpace), nil},
	actSeekBack:    {"seekBack", scopePlayer, "后退 5 秒，按住连续后退", []keyCombo{{0, ui.KeyLeft}, {0, ui.KeyA}}, nil},
	actSeekForward: {"seekForward", scopePlayer, "前进 5 秒，按住 2 倍速播放", []keyCombo{{0, ui.KeyRight}, {0, ui.KeyD}}, nil},
	actClear:       {"clear", scopePlayer, "清屏", key1(ui.KeyJ), func(a *app) { a.setClear(!a.clear) }},
	actFullscreen:  {"fullscreen", scopePlayer, "全屏", key1(ui.KeyH), func(a *app) { a.toggleFullScreen() }},
	actTheater:     {"theater", scopePlayer, "网页全屏", key1(ui.KeyY), func(a *app) { a.toggleTheater() }},
	actVolumeUp:    {"volumeUp", scopePlayer, "增大音量", []keyCombo{{ui.Shift, ui.KeyEqual}}, func(a *app) { a.nudgeVolume(0.1) }},
	actVolumeDown:  {"volumeDown", scopePlayer, "减小音量", []keyCombo{{ui.Shift, ui.KeyMinus}}, func(a *app) { a.nudgeVolume(-0.1) }},
	actSpeedUp:     {"speedUp", scopePlayer, "加速", key1(ui.KeyBracketRight), func(a *app) { a.nudgeSpeed(1) }},
	actSpeedDown:   {"speedDown", scopePlayer, "减速", key1(ui.KeyBracketLeft), func(a *app) { a.nudgeSpeed(-1) }},
	actSpeedReset:  {"speedReset", scopePlayer, "恢复 1 倍速", key1(ui.KeyBackslash), func(a *app) { a.resetSpeed() }},

	actRotateVideo:   {"rotateVideo", scopePlayer, "顺时针旋转画面 90°", key1(ui.KeyR), func(a *app) { a.videoRotation.rotate(false) }},
	actResetRotation: {"resetRotation", scopePlayer, "画面回正", []keyCombo{{ui.Shift, ui.KeyR}}, func(a *app) { a.videoRotation.rotate(true) }},

	actCycleMode: {"cycleMode", scopeWindow, "循环切换模式", key1(ui.KeyM), nil},
	actSplit:     {"split", scopeWindow, "分屏：打开；主栏在播长视频时固定到分屏，否则退出分屏", key1(ui.KeyT), nil},

	// None by default: a key taken system wide is taken from every app.
	actBoss: {"boss", scopeGlobal, "老板键", nil, nil},
}

// fixedKey is an entry the shortcuts page shows without a recorder.
type fixedKey struct{ name, what string }

// windowKeys are the keys view registers on the window, with ⌘ (Ctrl off
// macOS): 切换模式, AI 对话, 置顶, 透明度 and 缩放.
var windowKeys = []keyCombo{
	{ui.Cmd, ui.Key1}, {ui.Cmd, ui.Key2}, {ui.Cmd, ui.KeyJ},
	{ui.Cmd | ui.Shift, ui.KeyT}, {ui.Cmd | ui.Shift, ui.KeyBracketLeft}, {ui.Cmd | ui.Shift, ui.KeyBracketRight},
	{ui.Cmd, ui.KeyEqual}, {ui.Cmd | ui.Shift, ui.KeyEqual}, {ui.Cmd, ui.KeyMinus}, {ui.Cmd, ui.Key0},
}

// systemKeys are the keys the system and text editing keep: quit, close,
// hide and minimize the window; select all, copy, cut, paste and undo.
var systemKeys = []keyCombo{
	{ui.Cmd, ui.KeyQ}, {ui.Cmd, ui.KeyW}, {ui.Cmd, ui.KeyH}, {ui.Cmd, ui.KeyM},
	{ui.Cmd, ui.KeyA}, {ui.Cmd, ui.KeyC}, {ui.Cmd, ui.KeyX}, {ui.Cmd, ui.KeyV}, {ui.Cmd, ui.KeyZ}, {ui.Cmd | ui.Shift, ui.KeyZ},
	{ui.Alt, ui.KeyF4},
}

// reservedKey names what keeps k, which no action can be bound to. Other
// keys with ⌘ or Ctrl can be bound (#48).
func reservedKey(k keyCombo) (string, bool) {
	switch {
	case slices.Contains(windowKeys, k):
		return "窗口快捷键", true
	case slices.Contains(systemKeys, k):
		return "系统快捷键", true
	case k.mods == 0 && (k.key == ui.KeyUp || k.key == ui.KeyDown):
		return "调音量", true
	case k.mods == ui.Shift && k.key == ui.KeySlash:
		return "快捷键列表", true
	}
	return "", false
}

// Modifiers and shortcut labels vary by OS.
var (
	chapterMod        = onOff(runtime.GOOS == "darwin", ui.Alt, ui.Ctrl)
	chatKeyName       = onOff(runtime.GOOS == "darwin", "⌘J", "Ctrl + J")
	pinKeyName        = onOff(runtime.GOOS == "darwin", "⌘⇧T", "Ctrl + Shift + T")
	seeThroughKeyName = onOff(runtime.GOOS == "darwin", "⌘⇧[ / ⌘⇧]", "Ctrl + Shift + [ / ]")
	zoomKeyName       = onOff(runtime.GOOS == "darwin", "⌘= / ⌘- / ⌘0", "Ctrl + = / - / 0")
)

// keyGroups lists each section's built-in shortcuts and configurable actions.
var keyGroups = []struct {
	title string
	fixed []fixedKey
	acts  []keyActionID
}{
	{"播放", []fixedKey{
		{"↑ / ↓", "调音量"},
		{"?", "快捷键列表"},
	}, []keyActionID{actPlayPause, actSeekBack, actSeekForward, actClear, actFullscreen, actTheater, actVolumeUp, actVolumeDown, actSpeedUp, actSpeedDown, actSpeedReset, actRotateVideo, actResetRotation}},
	{"B 站播放（自定义键优先）", []fixedKey{
		{"D", "开启/关闭弹幕"},
		{"M", "静音/取消静音"},
		{"F / W", "全屏 / 网页全屏"},
		{"[ / ]", "多集或多分 P 视频切换上一集 / 下一集"},
		{"- / =", "减速 / 加速"},
		{"Q / E / G", "点赞 / 收藏夹 / 关注 UP 主"},
	}, nil},
	{"YouTube 播放（自定义键优先）", []fixedKey{
		{"K", "播放/暂停"},
		{"M", "静音/取消静音"},
		{"F / T", "全屏 / 剧场模式"},
		{"C", "开启/关闭字幕"},
		{"J / L", "后退 / 前进 10 秒"},
		{"0–9", "跳到视频的 0%–90%"},
		{"Home / End", "跳到开头 / 结尾"},
		{onOff(runtime.GOOS == "darwin", "⌥ ← / →", "Ctrl + ← / →"), "上一章 / 下一章"},
		{"< / >", "减速 / 加速"},
		{"Shift + N", "播放下一个推荐视频"},
	}, nil},
	{"窗口", []fixedKey{

		{onOff(runtime.GOOS == "darwin", "⌘1 / ⌘2", "Ctrl + 1 / 2"), "切换哔哩哔哩 / YouTube"},
		{pinKeyName, "窗口置顶"},
		{chatKeyName, "打开 / 收起 AI 对话"},
		{seeThroughKeyName, "置顶窗口和小窗更不透明 / 更透明（会先置顶）"},
		{zoomKeyName, "放大 / 缩小 / 还原界面"},
	}, []keyActionID{actCycleMode, actSplit, actBoss}},
}

// globalKeyOK reports whether k can be taken system wide: with Ctrl, Alt
// (Option) or ⌘ (Win) held, or an F key, so that typing in other apps keeps
// its letters.
func globalKeyOK(k keyCombo) bool {
	return k.mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 || k.key >= ui.KeyF1 && k.key <= ui.KeyF12
}

// accelerator is k as mygo.GlobalShortcut takes it, as "Ctrl+Alt+B".
func (k keyCombo) accelerator() string {
	var b strings.Builder
	for _, m := range modNames {
		if k.mods&m.mod != 0 {
			b.WriteString(m.id + "+")
		}
	}
	n, _ := lookupKey(k.key)
	if len(n.label) == 1 { // a letter, a digit or a sign, as "="
		return b.String() + n.label
	}
	return b.String() + n.id // a named key, as "Space" or "F2"
}

// keyName is a key a shortcut can be bound to: id as settings save it,
// label as 快捷键 shows it.
type keyName struct {
	key       ui.Key
	id, label string
}

var keyNames = func() []keyName {
	ns := []keyName{
		{ui.KeySpace, "Space", "空格"}, {ui.KeyEnter, "Enter", "回车"},
		{ui.KeyLeft, "Left", "←"}, {ui.KeyRight, "Right", "→"}, {ui.KeyUp, "Up", "↑"}, {ui.KeyDown, "Down", "↓"},
		{ui.KeyHome, "Home", "Home"}, {ui.KeyEnd, "End", "End"}, {ui.KeyPageUp, "PageUp", "PageUp"}, {ui.KeyPageDown, "PageDown", "PageDown"},
		{ui.KeyDelete, "Delete", "Delete"}, {ui.KeyInsert, "Insert", "Insert"}, {ui.KeyBackspace, "Backspace", onOff(runtime.GOOS == "darwin", "⌫", "Backspace")},
		{ui.KeyMinus, "Minus", "-"}, {ui.KeyEqual, "Equal", "="}, {ui.KeyComma, "Comma", ","}, {ui.KeyPeriod, "Period", "."},
		{ui.KeySlash, "Slash", "/"}, {ui.KeySemicolon, "Semicolon", ";"}, {ui.KeyQuote, "Quote", "'"},
		{ui.KeyBracketLeft, "BracketLeft", "["}, {ui.KeyBracketRight, "BracketRight", "]"},
		{ui.KeyBackslash, "Backslash", "\\"}, {ui.KeyBackquote, "Backquote", "`"},
		// A mouse's side buttons, which mygo sends as Back and Forward (#331).
		{ui.KeyBack, "MouseBack", "鼠标侧键（后退）"}, {ui.KeyForward, "MouseForward", "鼠标侧键（前进）"},
	}
	for k := ui.KeyA; k <= ui.KeyZ; k++ {
		s := string(rune('A' + k - ui.KeyA))
		ns = append(ns, keyName{k, s, s})
	}
	for k := ui.Key0; k <= ui.Key9; k++ {
		s := string(rune('0' + k - ui.Key0))
		ns = append(ns, keyName{k, s, s})
	}
	for k := ui.KeyF1; k <= ui.KeyF12; k++ {
		s := fmt.Sprintf("F%d", k-ui.KeyF1+1)
		ns = append(ns, keyName{k, s, s})
	}
	return ns
}()

type modName struct {
	mod       ui.Modifiers
	id, label string
}

// modNames are the modifiers in the order a combo names them.
var modNames = []modName{
	{ui.Ctrl, "Ctrl", "Ctrl"},
	{ui.Alt, "Alt", onOff(runtime.GOOS == "darwin", "Option", "Alt")},
	{ui.Shift, "Shift", "Shift"},
	{ui.Super, "Super", onOff(runtime.GOOS == "darwin", "⌘", "Win")},
}

func lookupKey(k ui.Key) (keyName, bool) {
	i := slices.IndexFunc(keyNames, func(n keyName) bool { return n.key == k })
	if i < 0 {
		return keyName{}, false
	}
	return keyNames[i], true
}

// String is k as settings save it, as "Shift+Equal".
func (k keyCombo) String() string {
	var b strings.Builder
	for _, m := range modNames {
		if k.mods&m.mod != 0 {
			b.WriteString(m.id + "+")
		}
	}
	n, _ := lookupKey(k.key)
	return b.String() + n.id
}

// label is k as 快捷键 shows it, as "Shift + =".
func (k keyCombo) label() string {
	var parts []string
	for _, m := range modNames {
		if k.mods&m.mod != 0 {
			parts = append(parts, m.label)
		}
	}
	n, _ := lookupKey(k.key)
	return strings.Join(append(parts, n.label), " + ")
}

// parseCombos reads keys as formatCombos writes them; "" is no key.
func parseCombos(s string) ([]keyCombo, bool) {
	combos := []keyCombo{}
	if s == "" {
		return combos, true
	}
	for one := range strings.SplitSeq(s, ",") {
		var k keyCombo
		parts := strings.Split(one, "+")
		for _, p := range parts[:len(parts)-1] {
			i := slices.IndexFunc(modNames, func(m modName) bool { return m.id == p })
			if i < 0 {
				return nil, false
			}
			k.mods |= modNames[i].mod
		}
		i := slices.IndexFunc(keyNames, func(n keyName) bool { return n.id == parts[len(parts)-1] })
		if i < 0 {
			return nil, false
		}
		k.key = keyNames[i].key
		combos = append(combos, k)
	}
	return combos, true
}

func formatCombos(combos []keyCombo) string {
	ids := make([]string, len(combos))
	for i, k := range combos {
		ids[i] = k.String()
	}
	return strings.Join(ids, ",")
}

// boundKeys are an action's keys as bound, and their name as 快捷键 shows it.
type boundKeys struct {
	combos []keyCombo // nil until resolved
	name   string
}

// keyBindings are every action's keys, resolved as the settings load and
// as a key is bound, so that frames only read them.
type keyBindings [actCount]boundKeys

func bind(combos []keyCombo) boundKeys {
	names := make([]string, len(combos))
	for i, k := range combos {
		names[i] = k.label()
	}
	return boundKeys{combos: combos, name: onOff(len(combos) == 0, "未设置", strings.Join(names, "  或  "))}
}

// resolveKeys binds each action to its keys in overrides, or to its default
// ones where overrides has none or none that parse.
func resolveKeys(overrides map[string]string) (b keyBindings) {
	for id, act := range keyActions {
		combos := act.keys
		if s, ok := overrides[act.id]; ok {
			if cs, ok := parseCombos(s); ok {
				combos = cs
			}
		}
		b[id] = bind(combos)
	}
	// Existing custom bindings take precedence over defaults added later.
	for _, id := range []keyActionID{actRotateVideo, actResetRotation, actCycleMode, actSplit} {
		act := keyActions[id]
		if _, configured := overrides[act.id]; !configured && len(keyOwners(&b, id, actNone, act.keys[0])) > 0 {
			b[id] = bind([]keyCombo{})
		}
	}
	return b
}

var defaultBindings = resolveKeys(nil)

// bound is the keys of action id, the defaults before any settings load.
func (a *app) bound(id keyActionID) *boundKeys {
	if a.keys[id].combos == nil {
		return &defaultBindings[id]
	}
	return &a.keys[id]
}

// setKeyBindings puts b in place, and keeps the keys that are not the
// defaults for the settings to save.
func (a *app) setKeyBindings(b keyBindings) {
	overrides := map[string]string{}
	a.customKeys = make(map[keyCombo]bool)
	for id, act := range keyActions {
		if slices.Equal(b[id].combos, act.keys) {
			continue
		}
		overrides[act.id] = formatCombos(b[id].combos)
		if act.scope == scopePlayer || act.scope == scopeWindow || act.scope == scopeGlobal {
			for _, k := range b[id].combos {
				a.customKeys[k] = true
			}
		}
	}
	if len(overrides) == 0 {
		overrides = nil
	}
	a.keys, a.keyOverrides = b, overrides
	a.applyBossKey()
}

// keyOwners returns every action other than id (and skip) that k triggers
// where id's keys work.
func keyOwners(b *keyBindings, id, skip keyActionID, k keyCombo) []keyActionID {
	var out []keyActionID
	for other := range actCount {
		if other != id && other != skip && slices.Contains(b[other].combos, k) {
			out = append(out, other)
		}
	}
	return out
}

func (a *app) snapshotBindings() (b keyBindings) {
	for i := range actCount {
		b[i] = *a.bound(i)
	}
	return b
}

// bindKey binds action id to k alone. Every overlapping action k triggered
// yields k and takes id's old keys that do not clash in its scope: 交换.
func (a *app) bindKey(id keyActionID, k keyCombo) {
	b := a.snapshotBindings()
	oldKeys := b[id].combos
	b[id] = bind([]keyCombo{k})
	for _, other := range keyOwners(&b, id, actNone, k) {
		rest := slices.DeleteFunc(slices.Clone(b[other].combos), func(c keyCombo) bool { return c == k })
		for _, old := range oldKeys {
			if other == actBoss && !globalKeyOK(old) {
				continue
			}
			if len(keyOwners(&b, other, id, old)) == 0 && !slices.Contains(rest, old) {
				rest = append(rest, old)
			}
		}
		b[other] = bind(rest)
	}
	a.setKeyBindings(b)
	a.toast = "「" + keyActions[id].what + "」改用 " + k.label()
}

// keyRecording is 快捷键 waiting for the key of action id, or, once a key
// another action has came, for 交换 or 取消.
type keyRecording struct {
	id    keyActionID
	focus bool // the recorder takes the keyboard focus as it shows
	combo keyCombo
	other keyActionID // first conflicting action, actNone before one came
	note  string
}

// recordKey takes the key pressed while 快捷键 records: a key no other action
// has binds; one another has asks to 交换; Backspace leaves the action
// without a key. A modifier alone, Escape and the keys the app keeps do not.
func (a *app) recordKey(ev ui.InputEvent) {
	r := a.keyRec
	if r == nil || ev.Kind != ui.InputKeyDown || ev.Repeat || r.other != actNone {
		return
	}
	k := keyCombo{ev.Mods, ev.Key}
	if k == (keyCombo{0, ui.KeyBackspace}) {
		b := a.snapshotBindings()
		b[r.id] = bind([]keyCombo{})
		a.setKeyBindings(b)
		a.toast = "「" + keyActions[r.id].what + "」不再有快捷键"
		a.keyRec = nil
		return
	}
	if _, ok := lookupKey(k.key); !ok {
		return
	}
	if what, ok := reservedKey(k); ok {
		r.note = k.label() + " 留给了「" + what + "」，换一个键"
		return
	}
	if r.id == actBoss && !globalKeyOK(k) {
		r.note = "老板键在别的程序里也生效，要带 " + modNames[0].label + "、" + modNames[1].label + " 或 " + modNames[3].label + "，或者用 F1～F12"
		return
	}
	b := a.snapshotBindings()
	if owners := keyOwners(&b, r.id, actNone, k); len(owners) > 0 {
		r.combo, r.other = k, owners[0]
		if len(owners) == 1 {
			r.note = k.label() + " 已用于「" + keyActions[owners[0]].what + "」，交换后它改用 " + a.bound(r.id).name
		} else {
			r.note = fmt.Sprintf("%s 已用于「%s」等 %d 项，交换后它们改用 %s", k.label(), keyActions[owners[0]].what, len(owners), a.bound(r.id).name)
		}
		return
	}
	a.bindKey(r.id, k)
	a.keyRec = nil
}

// resetKeys binds every action to its default keys again.
func (a *app) resetKeys() {
	a.setKeyBindings(defaultBindings)
	a.keyRec = nil
	a.toast = "已恢复默认快捷键"
}

// navigationKeys keeps vertical navigation on the YouTube Shorts feed.
// Long videos use the same volume path as the wheel, including on live streams.
func (a *app) navigationKeys(c *ui.Context) {
	if a.longVideoPlaying() || a.biliLivePlaying() {
		a.playerKey(c, 0, ui.KeyUp, func() { a.nudgeVolume(0.05) })
		a.playerKey(c, 0, ui.KeyDown, func() { a.nudgeVolume(-0.05) })
	}
}

// platformKeys gives the site's shortcuts priority over shared defaults.
// A custom player or window binding still wins, even if it predates these keys.
func (a *app) platformKeys(c *ui.Context) {
	if !a.biliPlaying() && !a.biliLivePlaying() && !a.ytPlaying() {
		return
	}
	on := func(mods ui.Modifiers, key ui.Key, run func()) {
		if a.customKeys[keyCombo{mods, key}] {
			return
		}
		a.playerKey(c, mods, key, func() {
			if !c.ShortcutRepeated() {
				run()
			}
		})
	}
	on(0, ui.KeyM, func() {
		a.toggleMute()
		a.indicate(onOff(a.muted, "静音", "取消静音"), "")
	})
	on(0, ui.KeyF, a.toggleFullScreen)
	if a.mode == modeBili {
		on(0, ui.KeyW, a.toggleTheater)
		if a.biliLivePlaying() {
			on(0, ui.KeyD, func() {
				a.dmOff = !a.dmOff
				a.indicate(onOff(a.dmOff, "已关闭弹幕", "已开启弹幕"), "")
			})
			return
		}
		bp := a.bili.player
		if bp == nil {
			return
		}
		on(0, ui.KeyD, func() {
			a.biliToggleDanmaku(bp)
			a.indicate(onOff(a.biliBullets, "已开启弹幕", "已关闭弹幕"), "")
		})
		if _, _, multi := bp.episodeNav(); multi {
			on(0, ui.KeyBracketLeft, func() { a.biliStepPart(-1) })
			on(0, ui.KeyBracketRight, func() { a.biliStepPart(1) })
		}
		on(0, ui.KeyMinus, func() { a.nudgeSpeed(-1) })
		on(0, ui.KeyEqual, func() { a.nudgeSpeed(1) })
		if bp.video.BVID != "" && bp.video.AID > 0 {
			on(0, ui.KeyQ, func() { a.biliToggleLike(bp) })
			on(0, ui.KeyE, func() { a.biliOpenFavDialog(bp) })
		}
		if bp.pgc == nil && bp.video.Owner.MID > 0 {
			on(0, ui.KeyG, func() { a.biliToggleFollow(bp) })
		}
		return
	}

	yp := a.yt.player
	if yp == nil {
		return
	}
	on(0, ui.KeyK, a.ytTogglePlay)
	on(0, ui.KeyT, a.toggleTheater)
	on(0, ui.KeyC, func() { a.ytToggleCaptions(yp) })
	if len(yp.detail.Related) > 0 {
		on(ui.Shift, ui.KeyN, func() { a.ytOpenVideo(yp.detail.Related[0]) })
	}
	on(0, ui.KeyJ, func() { a.ytSeekRelative(-10 * time.Second) })
	on(0, ui.KeyL, func() { a.ytSeekRelative(10 * time.Second) })
	if yp.isLive() {
		return
	}
	on(ui.Shift, ui.KeyComma, func() { a.nudgeSpeed(-1) })
	on(ui.Shift, ui.KeyPeriod, func() { a.nudgeSpeed(1) })
	jump := func(tenth int) {
		if d := yp.duration(); tenth == 0 || d > 0 {
			a.ytSeekTo(yp, d*time.Duration(tenth)/10)
		}
	}
	for n := range 10 {
		on(0, ui.Key0+ui.Key(n), func() { jump(n) })
	}
	on(0, ui.KeyHome, func() { jump(0) })
	on(0, ui.KeyEnd, func() { jump(10) })
	if len(yp.detail.Chapters) > 0 {
		on(chapterMod, ui.KeyLeft, func() { a.ytStepChapter(yp, -1) })
		on(chapterMod, ui.KeyRight, func() { a.ytStepChapter(yp, 1) })
	}
}

// boostRate is what a held → plays at.
const boostRate = 2

// forward is a key of 前进 (→ or D by default) held: let go of before the
// keyboard repeats it, the video goes on 5 s; held on, it plays at boostRate
// until released.
type forward struct {
	key     ui.Key // only the key that started the seek can keep the boost active
	boosted bool
	backAt  time.Time // ← held repeats a step back at most every backEvery
}

const backEvery = 200 * time.Millisecond

// rate is what the mode showing plays at.
func (a *app) rate() float64 {
	return a.rateOf(a.mode)
}

// rateOf is what m's videos play at: its speed, or boostRate while → is held
// over the mode showing, which the keys go to.
func (a *app) rateOf(m appMode) float64 {
	if a.fwd.boosted && m == a.mode {
		return boostRate
	}
	return a.speedOf(m)
}

// seekBy moves the video showing d on; nil without one that seeks.
func (a *app) seekBy() func(d time.Duration) {
	switch a.mode {
	case modeBili:
		if a.biliPlaying() {
			return a.biliSeekRelative
		}
	case modeYouTube:
		if a.ytPlaying() && a.yt.player != nil && !a.yt.player.isLive() {
			return func(d time.Duration) { a.ytSeekRelative(d) }
		}
	}
	return nil
}

// playerKeys registers the keys of the player showing unless blocked, as by
// a dialog or a text field, and ends a held → once it is let go of.
func (a *app) playerKeys(c *ui.Context, blocked bool) {
	seek := a.seekBy()
	if a.fwd.key != ui.KeyUnknown && !c.KeyDown(a.fwd.key) {
		switch {
		case a.fwd.boosted:
			a.fwd.boosted = false
			a.applyRate()
		case !blocked && seek != nil:
			seek(5 * time.Second)
			a.indicate("快进", "+5秒")
		}
		a.fwd.key = ui.KeyUnknown
	}
	if blocked {
		return
	}
	a.navigationKeys(c)
	a.platformKeys(c)
	if !a.showsPlayer() {
		return
	}
	c.OnShortcut(ui.Shift, ui.KeySlash, func() { a.openSettings(settingsKeys) })
	for id := range actCount {
		run, in := keyActions[id].run, keyActions[id].scope
		active := in == scopePlayer
		switch id {
		case actRotateVideo, actResetRotation:
			active = a.videoRotation.player != nil
		}
		if run == nil || !active {
			continue
		}
		for _, k := range a.bound(id).combos {
			a.playerKey(c, k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					run(a)
				}
			})
		}
	}
	if seek == nil {
		return
	}
	back := func() {
		if now := time.Now(); !c.ShortcutRepeated() || now.Sub(a.fwd.backAt) >= backEvery {
			a.fwd.backAt = now
			seek(-5 * time.Second)
			a.indicate("快退", "-5秒")
		}
	}
	for _, k := range a.bound(actSeekBack).combos {
		a.playerKey(c, k.mods, k.key, back)
	}
	for _, k := range a.bound(actSeekForward).combos {
		a.playerKey(c, k.mods, k.key, func() {
			switch {
			case !c.ShortcutRepeated():
				a.fwd.key = k.key
			case a.fwd.key == k.key && !a.fwd.boosted:
				a.fwd.boosted = true
				a.applyRate()
			}
		})
	}
}

// playPause is what the 播放/暂停 keys do in the player showing, nil without
// one that takes them now.
func (a *app) playPause(blocked bool) func() {
	switch {
	case blocked:
		return nil
	case a.biliPlaying():
		return a.biliTogglePlay
	case a.biliLivePlaying():
		return a.biliToggleLivePlay
	case a.ytPlaying():
		return a.ytTogglePlay
	}
	return nil
}

// speedSteps are the choices of 调速步进; the first launch's is 0.25.
var speedSteps = []float64{0.1, 0.25, 0.5}

// playSpeedStep is how much the speed keys change the speed.
func (a *app) playSpeedStep() float64 {
	if slices.Contains(speedSteps, a.speedStep) {
		return a.speedStep
	}
	return 0.25
}

// liveShowing reports whether the player showing plays a live stream, which
// keeps to 1x whatever the speed.
func (a *app) liveShowing() bool {
	return a.biliLivePlaying() || a.ytPlaying() && a.yt.player.isLive()
}

// noSpeed says why the speed keys do nothing here, if they do nothing.
func (a *app) noSpeed() bool {
	switch {
	case a.liveShowing():
		a.indicate("直播不能调倍速", "")
	default:
		return false
	}
	return true
}

// nudgeSpeed plays a 调速步进 faster (sign 1) or slower (-1).
func (a *app) nudgeSpeed(sign int) {
	if a.noSpeed() {
		return
	}
	a.keySpeed(max(minSpeed, a.playSpeed()+float64(sign)*a.playSpeedStep()))
	a.indicate("倍速", fmt.Sprintf("%gx", a.playSpeed()))
}

// resetSpeed plays at 1x again.
func (a *app) resetSpeed() {
	if a.noSpeed() {
		return
	}
	a.keySpeed(1)
	a.indicate("倍速", "1x")
}

// nudgeVolume turns the sound up or down by d, unmuted.
func (a *app) nudgeVolume(d float64) {
	a.setVolume(a.loudness()+d, false)
	a.indicate("音量", fmt.Sprintf("%d%%", int(math.Round(a.loudness()*100))))
}

// indicatorFade is how long the stage's indicator takes to fade out.
const indicatorFade = time.Second

// indicator is a value a key just set, shown at the stage's top left as
// Global Speed shows a page's video speed, fading out as it grows a little
// (#26). Pressing again shows the new value from the start.
type indicator struct {
	label, value string    // as "倍速" "1.25x"; a message has no value
	at           time.Time // when a stage first drew it; zero before
	fresh        bool      // set since the last frame
	drawn        bool      // a stage drew it this frame
}

func (a *app) indicate(label, value string) {
	a.indicator = indicator{label: label, value: value, fresh: true}
}

// stageIndicator draws the indicator at the top left of the stage it is
// called in, below the stage's top bar and the window's buttons, where it
// keeps off the subject of the picture.
func (a *app) stageIndicator(c *ui.Context) {
	in := &a.indicator
	if in.label == "" {
		return
	}
	in.drawn = true
	if in.at.IsZero() {
		in.at = c.Now()
	}
	p := float32(c.Now().Sub(in.at)) / float32(indicatorFade)
	if p >= 1 {
		*in = indicator{}
		return
	}
	c.AnimationFrame()
	p *= p // ease in: slow to start fading, as Global Speed's
	ui.Row(c.Key("stage-indicator")).Absolute().Top(56).Left(20).PassThrough().ZIndex(20).Children(func() {
		// About the size of boostBadge's pill, so it says the value without
		// taking the eye from the video.
		ui.Row(c).AlignItems(ui.Baseline).Gap(6).PaddingY(6).PaddingX(14).Radius(100).
			Background(ui.RGBA(0, 0, 0, 0.65)).Border(1, white.Alpha(0.2)). // over a white picture, 4.8:1 for the label
			Opacity(1-p).Scale(0.97+0.06*p, 0.97+0.06*p).TransformOrigin(0, 0.5).Children(func() {
			if in.value == "" {
				ui.Text(c, tl(in.label)).FontSize(13).FontWeight(600).TextColor(white)
				return
			}
			ui.Text(c, tl(in.label)).FontSize(12).TextColor(white.Alpha(0.75))
			ui.Text(c, tl(in.value)).FontSize(16).FontWeight(600).FontFeatures("tnum").TextColor(white)
		})
	})
}

// indicatorElsewhere says a value a key set this frame in a toast where no
// stage shows it, as over the covers of a grid. Run after the stages.
func (a *app) indicatorElsewhere(c *ui.Context) {
	in := &a.indicator
	if in.fresh && !in.drawn {
		c.AddToast(ui.Toast{ID: "indicator", Title: tl(strings.TrimSpace(in.label + " " + in.value))})
		*in = indicator{}
	}
	in.fresh, in.drawn = false, false
}

// toggleTheater fills the window with the video (网页全屏), or not; out of
// full screen either way. MyYouTube opens its next video as this left it
// (#130); Escape only leaves it.
func (a *app) toggleTheater() {
	if a.fullScreen() {
		a.win.SetFullScreen(false)
	}
	a.theater = !a.theater || a.fullScreen()
	if a.ytPlaying() {
		a.ytTheater = a.theater
	}
}
