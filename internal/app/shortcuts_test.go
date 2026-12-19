package app

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestReboundSeekBili(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.bindKey(actSeekForward, keyCombo{0, ui.KeyPeriod})
	tt.KeyDown(ui.KeyPeriod)
	tt.Frame()
	tt.KeyRepeat(0, ui.KeyPeriod)
	tt.Frame()
	if a.rate() != 2 {
		t.Fatalf(". held in 哔哩哔哩: %gx", a.rate())
	}
	tt.KeyUp(ui.KeyPeriod)
	tt.Frame()
	if a.rate() != 1 {
		t.Fatalf(". let go of: %gx", a.rate())
	}
}

func TestNewDefaultsYieldToCustomKeys(t *testing.T) {
	t.Parallel()
	b := resolveKeys(map[string]string{"clear": "N", "theater": "M"})
	if b[actClear].name != "N" || b[actTheater].name != "M" || len(b[actCycleMode].combos) != 0 {
		t.Fatalf("clear %q theater %q 循环切换模式 %q", b[actClear].name, b[actTheater].name, b[actCycleMode].name)
	}
	if d := resolveKeys(nil); d[actCycleMode].name != "M" || d[actSplit].name != "T" {
		t.Fatalf("defaults: 循环切换模式 %q 分屏 %q", d[actCycleMode].name, d[actSplit].name)
	}
	if b := resolveKeys(map[string]string{"clear": "T"}); b[actClear].name != "T" || len(b[actSplit].combos) != 0 { // #288
		t.Fatalf("T bound to 清屏 before 分屏 had it: 清屏 %q 分屏 %q", b[actClear].name, b[actSplit].name)
	}
}

func checkVolumeArrows(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	a.setVolume(0.5, false)
	tt.Frame()
	check := func(want float64) {
		t.Helper()
		tt.Frame()
		if got := a.loudness(); math.Abs(got-want) > 1e-8 {
			t.Fatalf("%v: volume %g, want %g", a.mode, got, want)
		}
	}
	tt.KeyDown(ui.KeyDown)
	check(0.45)
	tt.KeyRepeat(0, ui.KeyDown)
	check(0.40)
	tt.KeyUp(ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	check(0.45)
	tt.Key(0, ui.KeyUp)
	check(0.5)
}

func TestBiliPlayerKeys(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "playing", func() bool { return bp.pl.vp != nil && !bp.loading })
	a.dmOff, bp.paused = true, true
	tt.Frame()
	tt.KeyDown(ui.KeyD)
	tt.Frame()
	tt.KeyRepeat(0, ui.KeyD)
	tt.Frame()
	if !a.biliBullets || !a.dmOff || a.rate() != 1 {
		t.Fatalf("D held: Bilibili danmaku %v, global off %v, rate %g", a.biliBullets, a.dmOff, a.rate())
	}
	tt.KeyUp(ui.KeyD)
	tt.Frame()
	tt.Key(0, ui.KeyD)
	tt.Frame()
	tt.Frame()
	if a.biliBullets || bp.at() != 0 {
		t.Fatalf("D again: danmaku %v, position %v", a.biliBullets, bp.at())
	}
	tt.KeyDown(ui.KeyRight)
	tt.Frame()
	tt.KeyRepeat(0, ui.KeyRight)
	tt.Frame()
	tt.KeyDown(ui.KeyD)
	tt.Frame()
	tt.KeyUp(ui.KeyRight)
	tt.Frame()
	if a.rate() != 1 || !a.biliBullets {
		t.Fatal("D kept the right arrow's speed boost active")
	}
	tt.KeyUp(ui.KeyD)
	tt.Frame()
	tt.Key(0, ui.KeyW)
	tt.Frame()
	if !a.theater {
		t.Fatal("W did not enter page fullscreen")
	}
	if err := tt.Click("弹幕输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	before := a.loudness()
	for _, k := range []ui.Key{ui.KeyD, ui.KeyM, ui.KeyDown} {
		tt.Key(0, k)
		tt.Frame()
	}
	if !a.biliBullets || a.mode != modeBili || a.loudness() != before {
		t.Fatal("typing in the danmaku field triggered a player shortcut")
	}
}

func TestYouTubePlayerKeys(t *testing.T) {
	t.Parallel()
	a, tt, players := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	yp := ytOpenAndWait(t, a, tt, "keyboard")
	press := func(mods ui.Modifiers, k ui.Key) {
		tt.Key(mods, k)
		tt.Frame()
	}
	a.setVolume(0.6, false)
	press(0, ui.KeyM)
	tt.KeyRepeat(0, ui.KeyM)
	tt.Frame()
	if a.mode != modeYouTube || !a.muted || a.loudness() != 0 {
		t.Fatalf("M: mode %v, muted %v, volume %g", a.mode, a.muted, a.loudness())
	}
	press(0, ui.KeyM)
	if a.loudness() != 0.6 {
		t.Fatalf("unmute: volume %g, want 0.6", a.loudness())
	}
	checkVolumeArrows(t, a, tt)
	press(0, ui.KeyK)
	if !yp.paused {
		t.Fatal("K did not pause")
	}
	press(0, ui.KeyT)
	if !a.theater || a.split.on || a.splitKeyName() != "" {
		t.Fatal("T did not switch to theater in the same pane")
	}
	fp := players.at(0)
	for _, tc := range []struct {
		key  ui.Key
		want time.Duration
	}{
		{ui.Key5, 5 * time.Minute},
		{ui.KeyJ, 4*time.Minute + 50*time.Second},
		{ui.KeyL, 5 * time.Minute},
		{ui.Key0, 0},
		{ui.Key9, 9 * time.Minute},
		{ui.KeyHome, 0},
		{ui.KeyEnd, 10 * time.Minute},
	} {
		press(0, tc.key)
		if got := fp.Position(); got != tc.want || a.clear {
			t.Fatalf("%v: position %v, want %v, clear %v", tc.key, got, tc.want, a.clear)
		}
	}
	press(ui.Shift, ui.KeyPeriod)
	if a.playSpeed() != 1.25 {
		t.Fatalf(">: rate %g, want 1.25", a.playSpeed())
	}
	press(ui.Shift, ui.KeyComma)
	if a.playSpeed() != 1 {
		t.Fatalf("<: rate %g, want 1", a.playSpeed())
	}

	yp.video.IsLive = true
	tt.Frame()
	press(0, ui.KeyJ)
	press(0, ui.Key0)
	if a.clear || fp.Position() != 10*time.Minute {
		t.Fatal("live stream accepted a seek or fell through to clear screen")
	}
	yp.detail.Related = []yt.Video{{ID: "next", Title: "Next"}}
	tt.Frame()
	press(ui.Shift, ui.KeyN)
	waitYTPost(t, a, tt, func() bool { return a.yt.player.video.ID == "next" && a.yt.player.pl.vp != nil })
}

func TestPlatformKeysYieldToBindingsAndDialogs(t *testing.T) {
	t.Parallel()
	a, tt, _ := ytPlayerHarness(t, filepath.Join(t.TempDir(), "settings.json"), nil, nil)
	yp := ytOpenAndWait(t, a, tt, "custom")
	a.bindKey(actPlayPause, keyCombo{0, ui.KeyM})
	a.bindKey(actSpeedUp, keyCombo{0, ui.KeyJ})
	tt.Frame()
	tt.Key(0, ui.KeyM)
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !yp.paused || a.muted || a.playSpeed() != 1.25 {
		t.Fatal("platform defaults took the user's M or J")
	}
	a.openBijouHome()
	tt.Frame()
	tt.Key(0, ui.KeyL)
	tt.Frame()
	if yp.at() != 0 {
		t.Fatal("L sought in a video hidden behind the home page")
	}
	a.bijouHomeOpen = false
	a.openSettings(settingsKeys)
	tt.Frame()
	before := a.loudness()
	for _, k := range []ui.Key{ui.KeyL, ui.KeyDown, ui.KeyT} {
		tt.Key(0, k)
		tt.Frame()
	}
	if yp.at() != 0 || a.loudness() != before || a.theater || a.split.on {
		t.Fatal("player shortcut ran under settings")
	}
}
