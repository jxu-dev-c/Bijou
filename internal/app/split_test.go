package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("BIJOU_SPLIT_SHOT")
	if dir == "" {
		return
	}
	img := tt.Image()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestSplitYouTubeWebViewIdleTimeout(t *testing.T) {
	t.Parallel()
	a := &app{mode: modeBili}
	a.ytWeb.a = a
	a.split = splitState{on: true, side: modeYouTube}

	if got := a.ytWeb.idleTimeout(); got != ytWebIdleInYT {
		t.Fatalf("YouTube in split side idleTimeout = %v, want %v", got, ytWebIdleInYT)
	}

	genBefore := a.ytWeb.idleGen
	a.splitClose()
	if a.ytWeb.idleGen == genBefore {
		t.Fatal("splitClose did not reschedule ytWeb idle timer")
	}
	if got := a.ytWeb.idleTimeout(); got != ytWebIdleAway {
		t.Fatalf("after splitClose idleTimeout = %v, want %v", got, ytWebIdleAway)
	}
}

func TestSplitTakesTheMainPanesBiliVideo(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.splitOpen()
	if !a.split.on || a.split.side != modeBili || a.mode != modeYouTube || a.bili.player == nil {
		t.Fatal("opening split should pin the playing Bilibili video and leave YouTube in the main pane")
	}
	a.splitSwap()
	tt.Frame()
	if !a.split.on || a.split.side != modeYouTube || a.mode != modeBili || !a.biliPlaying() {
		t.Fatalf("setup: on %v, side %v, main %v, B 站 playing %v", a.split.on, a.split.side, a.mode, a.biliPlaying())
	}
	shot(t, tt, "split-bili-main.png")
	if !tt.HasText("分屏快捷键：T") {
		t.Fatalf("the empty side names no key: %q", tt.Texts())
	}
	if err := tt.Click("把主栏的 哔哩哔哩 放到副栏"); err != nil {
		t.Fatalf("no way to move the B 站 video beside: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if a.split.side != modeBili || a.mode == modeBili {
		t.Fatalf("after the button: side %v, main %v", a.split.side, a.mode)
	}

	a.splitClose()
	a.switchMode(modeBili)
	tt.Frame()
	tt.Key(0, ui.KeyT)
	tt.Frame()
	if !a.split.on || a.split.side != modeBili || a.mode == modeBili {
		t.Fatalf("T with B 站 playing: on %v, side %v, main %v", a.split.on, a.split.side, a.mode)
	}
	tt.Key(0, ui.KeyT)
	tt.Frame()
	if a.split.on {
		t.Fatalf("T with nothing to move should close 分屏: side %v, main %v", a.split.side, a.mode)
	}
}
