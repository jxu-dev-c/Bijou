package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	if a.loudnessNorm || a.dmOff || a.volume != 1 || a.playSpeed() != 1 || !a.upd.auto {
		t.Fatalf("defaults: %+v", a.current())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.onPage(pageSettings) || !tt.HasText("互动面板位置") || !tt.HasText("音量均衡") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	// Each page shows alone, chosen at the side.
	if err := tt.Click("通用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("开发版") || !tt.HasText("这个版本不是正式打包的，不能自动更新") || tt.HasText("互动面板位置") {
		t.Fatalf("通用 page: %q", tt.Texts())
	}
	if err := tt.Click("观影"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("音量均衡开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.setSpeed(a.mode, 2)
	if a.playSpeed() != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("playback speed: %v", a.playSpeed())
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75})
	tt.Frame()
	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"loudnessNorm": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.loudnessNorm || next.volume != 0.4 || next.playSpeed() != 2 || next.dmOff {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

// ⌘⇧] makes the window see-through for watching over other work (#15),
// pinning it, up to 70%; ⌘⇧[ takes it back; the next launch has it again.
func TestSeeThroughKeys(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if !a.alwaysOnTop || !tt.HasText("透明度 10%") {
		t.Fatalf("after ⌘⇧]: pinned %v, texts %q", a.alwaysOnTop, tt.Texts())
	}
	for range 9 {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	tt.Frame()
	if !tt.HasText("透明度 60%") {
		t.Fatalf("past the most see-through and one back: texts %q, want 透明度 60%%", tt.Texts())
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != 0.6 {
		t.Fatalf("read back: %v, want 0.6", next.seeThrough)
	}
}

// The pin button's context menu picks a 透明度 and pins the window; 不透明
// takes it back. The settings' slider sets it without pinning.
func TestSeeThroughMenuAndSlider(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.RightClick("窗口置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fmt.Sprint(tt.Menu()); got != "[不透明 透明度 20% 透明度 40% 透明度 60%]" {
		t.Fatalf("pin menu: %s", got)
	}
	if err := tt.ChooseMenuItem("透明度 40%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.alwaysOnTop || a.seeThrough != 0.4 {
		t.Fatalf("after 透明度 40%%: pinned %v, see-through %v", a.alwaysOnTop, a.seeThrough)
	}
	if err := tt.RightClick("取消置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("不透明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.seeThrough != 0 {
		t.Fatalf("after 不透明: see-through %v", a.seeThrough)
	}

	a.alwaysOnTop = false
	a.openSettings(settingsLook)
	tt.Frame()
	if !tt.HasText("透明度") || !tt.HasText("0%") {
		t.Fatalf("settings 外观与窗口: %q", tt.Texts())
	}
	clickScrolled(t, a, tt, "窗口透明度")
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.seeThrough != maxSeeThrough || a.alwaysOnTop || !tt.HasText("70%") {
		t.Fatalf("slider at its end: see-through %v, pinned %v", a.seeThrough, a.alwaysOnTop)
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != maxSeeThrough {
		t.Fatalf("read back: %v", next.seeThrough)
	}
}

func flushTestSettings(t *testing.T, a *app) {
	t.Helper()
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
}

// Changing only the bar's playback speed must save it for the next launch,
// including returning to normal speed after choosing 2x.
func TestPlaybackSpeedSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(a.mode, speed)
		flushTestSettings(t, a)
		next := &app{}
		next.loadSettings(file)
		if next.playSpeed() != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.playSpeed())
		}
	}
}

// 调速步进 is chosen in 设置 → 播放 and kept for the next launch; a speed the
// keys set between the presets shows in 倍速 as it is.
func TestSpeedStepSetting(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	if a.playSpeedStep() != 0.25 {
		t.Fatalf("default step %g", a.playSpeedStep())
	}
	a.setSpeed(a.mode, 1.1)
	a.openSettings(settingsWatch)
	tt := newTester(a)
	tt.Frame()
	clickScrolled(t, a, tt, "0.5x")
	tt.Frame()
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.5 || next.playSpeed() != 1.1 {
		t.Fatalf("read back: step %g speed %g", next.playSpeedStep(), next.playSpeed())
	}
	if err := os.WriteFile(file, []byte(`{"speedStep":0.3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.25 {
		t.Fatalf("unknown step read as %g", next.playSpeedStep())
	}
}

// 快捷键 binds a key as it is pressed: a modifier alone waits, a key the app
// keeps is refused, one another action has asks to 交换, and Esc cancels
// without closing 设置. Only the changed keys are saved, read back on the next
// launch, until 恢复默认.
func TestKeyBindingSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"keyBindings":{"fullscreen":"Bogus+H","theater":"T","gone":"K"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := testApp(&app{})
	a.loadSettings(file)
	if got := a.bound(actTheater).combos; len(got) != 1 || got[0] != (keyCombo{0, ui.KeyT}) {
		t.Fatalf("theater read as %v", got)
	}
	if got := a.bound(actFullscreen).combos; got[0] != (keyCombo{0, ui.KeyH}) || a.keyOverrides["fullscreen"] != "" {
		t.Fatalf("an invalid binding: fullscreen %v, overrides %v", got, a.keyOverrides)
	}
	if len(a.bound(actSplit).combos) != 0 { // T was the user's before 分屏 had it (#288)
		t.Fatalf("分屏 took the user's T: overrides %v", a.keyOverrides)
	}

	a.openSettings(settingsKeys)
	tt := newTester(a)
	tt.Frame()
	clickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyUnknown)
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("↑ 留给了「调音量」") {
		t.Fatalf("Up while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !tt.HasText("J 已用于「清屏」") {
		t.Fatalf("J while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.onPage(pageSettings) || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("Esc at 交换: recording %v, 设置 open %v", a.keyRec, a.onPage(pageSettings))
	}
	clickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if err := tt.Click("交换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.keyRec != nil || a.bound(actSpeedUp).name != "J" || a.bound(actClear).name != "]" {
		t.Fatalf("after 交换: 加速 %q, 清屏 %q", a.bound(actSpeedUp).name, a.bound(actClear).name)
	}

	clickScrolled(t, a, tt, "修改减速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.onPage(pageSettings) || a.bound(actSpeedDown).name != "[" {
		t.Fatalf("Esc: recording %v, 设置 open %v", a.keyRec, a.onPage(pageSettings))
	}

	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.bound(actSpeedUp).name != "J" || next.bound(actClear).name != "]" || next.bound(actTheater).name != "T" {
		t.Fatalf("read back: %v", next.keyOverrides)
	}

	clickScrolled(t, a, tt, "恢复默认")
	tt.Frame()
	flushTestSettings(t, a)
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "keyBindings") || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("after 恢复默认: %s", b)
	}

	// Keys with ⌘ (Ctrl off macOS) can be bound, but for the window's and
	// the system's own (#48).
	tt.Scroll(550, 200, 0, -5000) // back to the top of 快捷键
	tt.Advance(time.Second)
	tt.Frame()
	clickScrolled(t, a, tt, "修改清屏的快捷键")
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if !tt.HasText("留给了「窗口快捷键」") {
		t.Fatalf("⌘1 while recording: %q", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	tt.Frame()
	if a.keyRec != nil || a.bound(actClear).combos[0] != (keyCombo{ui.Cmd | ui.Shift, ui.KeyJ}) {
		t.Fatalf("⌘⇧J while recording: 清屏 %q, %q", a.bound(actClear).name, tt.Texts())
	}

	// 老板键 has no key until one is bound, and only one another app's
	// typing cannot need: with Ctrl, Alt or ⌘, or an F key.
	if a.bound(actBoss).name != "未设置" {
		t.Fatalf("老板键 by default: %q", a.bound(actBoss).name)
	}
	clickScrolled(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyB)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("老板键在别的程序里也生效") {
		t.Fatalf("B for 老板键: %q", tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).combos[0].accelerator() != "Ctrl+Alt+B" {
		t.Fatalf("Ctrl+Alt+B for 老板键: %v", a.bound(actBoss).combos)
	}
	flushTestSettings(t, a)
	again := &app{}
	again.loadSettings(file)
	if again.bound(actBoss).name != a.bound(actBoss).name {
		t.Fatalf("老板键 read back as %q", again.bound(actBoss).name)
	}
	clickScrolled(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).name != "未设置" {
		t.Fatalf("⌫ for 老板键: %q", a.bound(actBoss).name)
	}
	clickScrolled(t, a, tt, "恢复默认")
	tt.Frame()
}

func TestLoadPlaybackSpeed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"legacy", `{}`, 1},
		{"zero", `{"playbackSpeed":0}`, 1},
		{"negative", `{"playbackSpeed":-2}`, 1},
		{"between presets", `{"playbackSpeed":3}`, 3},
		{"half", `{"playbackSpeed":0.5}`, 0.5},
		{"too fast", `{"playbackSpeed":9}`, maxSpeed},
		{"too slow", `{"playbackSpeed":0.1}`, minSpeed},
		{"hundredths", `{"playbackSpeed":1.234}`, 1.23},
		{"double", `{"playbackSpeed":2}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.playSpeed() != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want || a.current().PlaybackSpeed != tc.want {
				t.Fatalf("speed: got %v, want %v", a.playSpeed(), tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(a.mode, speed)
			if a.playSpeed() != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.playSpeed())
			}
		})
	}
}
