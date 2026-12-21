package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestAgentControl(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), &stubYTService{})
	a.mode = modeYouTube
	b, ctx := &a.agent, t.Context()
	do := func(q agentapi.Control) (agentapi.PlayerSnapshot, error) {
		c, err := b.Control(ctx, q)
		return c.Player, err
	}
	must := func(q agentapi.Control) agentapi.PlayerSnapshot {
		t.Helper()
		p, err := do(q)
		if err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
		return p
	}
	yp, vp := playYT(a, "dQw4w9WgXcQ")
	yp.subtitles = []yt.SubtitleTrack{{Lang: "en", Auto: true}, {Lang: "zh-Hans"}}
	vp.pos = 100 * time.Second
	_, err := do(agentapi.Control{Action: agentapi.ControlPause})
	wantCode(t, "with the switch off", err, agentapi.CodeAgentDisabled)
	if yp.paused {
		t.Fatal("it paused")
	}
	a.agent.control = true

	// Twice is as once.
	for range 2 {
		if p := must(agentapi.Control{Action: agentapi.ControlPause}); !p.Paused || !yp.paused {
			t.Fatalf("pause: %+v", p)
		}
	}
	for range 2 {
		if p := must(agentapi.Control{Action: agentapi.ControlPlay}); p.Paused || yp.paused {
			t.Fatalf("play: %+v", p)
		}
	}
	for at, want := range map[string]time.Duration{"3:20": 200 * time.Second, "chapter:3": 300 * time.Second, "0": 0} {
		must(agentapi.Control{Action: agentapi.ControlSeek, At: at})
		if got := yp.at(); got != want {
			t.Errorf("seek %s = %v, want %v", at, got, want)
		}
	}
	yp.seeking, vp.pos = false, 100*time.Second
	if p := must(agentapi.Control{Action: agentapi.ControlSeek, At: "+30s"}); p.Pos() < 129 || p.Pos() > 131 {
		t.Errorf("seek +30s = %v", p.Pos())
	}
	if p := must(agentapi.Control{Action: agentapi.ControlRate, Rate: 1.5}); p.Rate != 1.5 || a.speedOf(modeBili) == 1.5 {
		t.Errorf("rate = %v", p.Rate)
	}
	if p := must(agentapi.Control{Action: agentapi.ControlSubtitle, Lang: "zh-CN"}); p.SubtitleTrack == nil || p.SubtitleTrack.Lang != "zh-Hans" {
		t.Errorf("subtitle = %+v", p.SubtitleTrack)
	}
	if p := must(agentapi.Control{Action: agentapi.ControlSubtitle, Lang: "off"}); p.SubtitleTrack != nil {
		t.Errorf("subtitle off = %+v", p.SubtitleTrack)
	}
	for name, tc := range map[string]struct {
		q    agentapi.Control
		code string
	}{
		"no such chapter":    {agentapi.Control{Action: agentapi.ControlSeek, At: "chapter:9"}, agentapi.CodeBadRequest},
		"past the end":       {agentapi.Control{Action: agentapi.ControlSeek, At: "2:00:00"}, agentapi.CodeBadRequest},
		"no such subtitles":  {agentapi.Control{Action: agentapi.ControlSubtitle, Lang: "fr"}, agentapi.CodeNotFound},
		"an empty slot":      {agentapi.Control{Action: agentapi.ControlPlay, Target: "side"}, agentapi.CodeNotFound},
		"what does not play": {agentapi.Control{Action: agentapi.ControlPlay, Target: "youtube:aaaaaaaaaaa"}, agentapi.CodeNotFound},
		"no such part":       {agentapi.Control{Action: agentapi.ControlOpen, Target: "bili:av170001?p=9"}, agentapi.CodeBadRequest},
	} {
		_, err := do(tc.q)
		wantCode(t, name, err, tc.code)
	}

	// A part, an episode and a live room open where they were asked to.
	p := must(agentapi.Control{Action: agentapi.ControlOpen, Target: "bili:av170001?p=2", At: "1:15"})
	if p.Source != "bili" || p.CID != 2 || a.mode != modeBili || a.bili.player.resume != 75*time.Second {
		t.Fatalf("open = %+v", p)
	}
	must(agentapi.Control{Action: agentapi.ControlOpen, Target: "https://www.bilibili.com/video/av170001?p=1&t=42"})
	if at := a.bili.player.resume; at != 42*time.Second {
		t.Fatalf("a link's own time opened at %v", at)
	}
	p = must(agentapi.Control{Action: agentapi.ControlOpen, Target: "https://www.bilibili.com/bangumi/play/ep701"})
	if p.Target.ID != "ep701" || p.SeasonID != 33 {
		t.Fatalf("open an episode = %+v", p)
	}
	p = must(agentapi.Control{Action: agentapi.ControlOpen, Target: "bili:live:21"})
	if !p.IsLive || p.Target.ID != "live:21" {
		t.Fatalf("open a room = %+v", p)
	}
	_, err = do(agentapi.Control{Action: agentapi.ControlSeek, At: "1:00"})
	wantCode(t, "seeking a live stream", err, agentapi.CodeUnsupported)
	_, err = do(agentapi.Control{Action: agentapi.ControlRate, Rate: 2})
	wantCode(t, "the rate of a live stream", err, agentapi.CodeUnsupported)
}

// Split, --target side is the side's alone.
func TestAgentControlSide(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "a player", func() bool { return bp.pl.vp != nil })
	bvp := &fakeVideoPlayer{playing: true, dur: time.Minute, pos: 20 * time.Second}
	bp.pl.vp = bvp
	a.newYTService = func(yt.Config) yt.Service { return &stubYTService{} }
	yp, yvp := playYT(a, "dQw4w9WgXcQ")
	yvp.pos = 50 * time.Second
	a.split.on, a.split.side = true, modeYouTube
	letAgent(a)
	a.agent.control = true
	runUI(t, a)
	main := bvp.pos
	c, err := a.agent.Control(t.Context(), agentapi.Control{Action: agentapi.ControlSeek, Target: "side", At: "1:40"})
	if err != nil || c.Player.Slot != agentapi.SlotSide || yp.at() != 100*time.Second || bp.currentPos() != main {
		t.Fatalf("side %v, main %v, %+v, %v", yp.at(), bp.currentPos(), c, err)
	}
	if _, err := a.agent.Control(t.Context(), agentapi.Control{Action: agentapi.ControlPause, Target: "side"}); err != nil || !yp.paused || bp.paused {
		t.Fatalf("side paused %v, main %v, %v", yp.paused, bp.paused, err)
	}
}

// What an agent was told failed does not happen once the UI comes to it.
func TestAgentControlTimesOut(t *testing.T) {
	t.Parallel()
	a := testApp(&app{mode: modeYouTube})
	letAgent(a)
	a.agent.control = true
	yp, _ := playYT(a, "dQw4w9WgXcQ")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := a.agent.Control(ctx, agentapi.Control{Action: agentapi.ControlPause}); err == nil {
		t.Fatal("no error with the UI stuck")
	}
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("nothing was posted")
	}
	if yp.paused {
		t.Fatal("it paused after all")
	}
}

// A link clicked before the window is there opens once it is; one that is
// none opens nothing.
func TestAppLinkOpens(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), &stubYTService{})
	a.agent.read = false // no switch of the agent's is asked
	do := func(fn func()) { a.call(fn) }
	opened := func() (at time.Duration, id string) {
		do(func() {
			if a.bili != nil && a.bili.player != nil {
				at, id = a.bili.player.resume, a.bili.player.video.BVID
			}
		})
		return at, id
	}
	do(func() { a.clickedLink("bijou://open?src=bili&id=BV17x411w7KC&p=2&t=75") })
	time.Sleep(20 * time.Millisecond)
	if _, id := opened(); id != "" {
		t.Fatalf("opened %s before the window", id)
	}
	do(a.linksReady)
	var at time.Duration
	var id string
	for range 200 {
		if at, id = opened(); id != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if id != "BV17x411w7KC" || at != 75*time.Second {
		t.Fatalf("opened %q at %v", id, at)
	}
	do(func() { a.toast = ""; a.openAppLink("bijou://quit") })
	do(func() {
		if a.toast == "" {
			t.Error("a bad link says nothing")
		}
	})
}

func TestLinkCLI(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("PATH there")
	}
	dir := t.TempDir()
	put := func(name string) string {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cli := put("New.app/Contents/Helpers/bijou")
	old := put("Old.app/Contents/Helpers/bijou")
	link := filepath.Join(dir, "bin", "bijou")
	for _, target := range []string{old, cli, cli} { // none, another copy's, its own
		if err := linkCLI(link, target); err != nil || !linkedTo(link, target) {
			t.Fatalf("link to %s: %v", target, err)
		}
	}
	os.Remove(old)
	os.Remove(link)
	put("bin/bijou")
	if err := linkCLI(link, cli); err != errNotOurs {
		t.Fatalf("over a program: %v", err)
	}
	if runtime.GOOS == "darwin" {
		put("New.app/Contents/MacOS/Bijou")
		if got := bundledCLI(filepath.Join(dir, "New.app/Contents/MacOS/Bijou")); got != cli {
			t.Fatalf("bundledCLI = %q", got)
		}
	}
	if got := bundledCLI(filepath.Join(dir, "x", "y")); got != "" {
		t.Fatalf("bundledCLI = %q", got)
	}
}
