package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func allModesApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := testApp(&app{
		posted:         make(chan func(), 256),
		newBiliService: func(bili.Config) bili.Service { return &stubBiliService{} },
		newYTService:   func(yt.Config) yt.Service { return &stubYTService{} },
	})
	tt := newTester(a)
	tt.Frame()
	return a, tt
}

func TestCycleModeKey(t *testing.T) {
	a, tt := allModesApp(t)
	var got []appMode
	for range a.modes.shown() {
		tt.Key(0, ui.KeyM)
		tt.Frame()
		got = append(got, a.mode)
	}
	if want := []appMode{modeYouTube, modeBili}; !slices.Equal(got, want) {
		t.Fatalf("M went %v, want %v", got, want)
	}

	a.split.on, a.split.side = true, modeYouTube
	a.cycleMode()
	if a.mode != modeBili {
		t.Fatalf("with YouTube beside: got %v, want Bilibili", a.mode)
	}
}

func TestOlderProfileKeepsOneVisibleChannelAndOnlySupportedSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	data := `{
        "mode":"retired",
        "modeOrder":["retired","youtube","bilibili","youtube"],
        "hiddenModes":["retired","bilibili","youtube"],
        "modeSpeeds":{"retired":0.75,"youtube":1.5,"bilibili":2},
        "keyBindings":{"retired":"D"},
        "retiredPage":1
    }`
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	a := testApp(&app{})
	a.loadSettings(file)
	if a.mode != modeYouTube || !slices.Equal(a.modes.shown(), []appMode{modeYouTube}) || a.playSpeed() != 1.5 || a.speedOf(modeBili) != 2 {
		t.Fatalf("stale settings left no usable source: %+v", a.current())
	}
	a.publishAgent(a.current())
	offline := agentapi.OfflineStatus(agentapi.Paths{Settings: file})
	if !slices.Equal(offline.Modes, a.agent.Status().Modes) || !offline.Modes[1].Enabled || offline.Modes[0].Enabled {
		t.Fatalf("CLI disagrees with the desktop: %+v", offline.Modes)
	}
	a.modes.hide(modeBili, false)
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(got), "retired") {
		t.Fatalf("unexpected settings: %s, %v", got, err)
	}
	a.loadSettings(file)
	if !slices.Equal(a.modes.shown(), []appMode{modeYouTube, modeBili}) || a.mode != modeYouTube {
		t.Fatalf("order lost: %+v", a.current())
	}
}
