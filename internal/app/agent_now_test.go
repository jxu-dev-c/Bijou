package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// letAgent has a answer an agent as it does with the read switch on, its
// clock the test's.
func letAgent(a *app) (advance func(time.Duration)) {
	now := time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.agentSeen = agentWatch{} // the clicks that opened the video
	a.agent.app, a.agent.read = a, true
	return func(d time.Duration) { now = now.Add(d) }
}

func agentNow(t *testing.T, a *app) agentapi.NowPlaying {
	t.Helper()
	n, err := a.agent.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// playYT has a YouTube video play in a, on a player the test moves.
func playYT(a *app, id string) (*ytPlayer, *fakeVideoPlayer) {
	y := a.ensureYT()
	fake := &fakeVideoPlayer{playing: true, dur: 20 * time.Minute}
	yp := &ytPlayer{
		video: yt.Video{ID: id, Title: "YouTube 标题", Author: "频道"}, activeSubIdx: -1, comments: newYTCommentFeed(),
		detail: yt.VideoDetail{Chapters: []yt.Chapter{{Title: "开头"}, {Title: "第二章", StartSec: 60}, {Title: "第三章", StartSec: 300}}},
	}
	yp.pl.vp = fake
	y.player = yp
	y.stack = append(y.stack, &ytPage{kind: ytPagePlayer, video: yp.video})
	return yp, fake
}

func TestAgentNowYouTube(t *testing.T) {
	t.Parallel()
	a := testApp(&app{mode: modeYouTube})
	advance := letAgent(a)
	if n := agentNow(t, a); n.Focused != nil || len(n.Players) != 0 {
		t.Fatalf("before anything plays: %+v", n)
	}
	yp, vp := playYT(a, "dQw4w9WgXcQ")
	yp.subtitles = []yt.SubtitleTrack{{Lang: "en", Name: "English", Auto: true}}
	yp.activeSubIdx, yp.subCues = 0, []yt.SubtitleCue{{Start: 100 * time.Second, End: 105 * time.Second, Text: "hello", Translated: "你好"}}
	vp.pos = 102 * time.Second
	a.setSpeed(modeYouTube, 1.5)
	a.publishNow()

	only := func() agentapi.PlayerSnapshot {
		t.Helper()
		n := agentNow(t, a)
		if len(n.Players) != 1 || n.Focused == nil || *n.Focused != agentapi.SlotMain || n.FocusReason != agentapi.FocusOnlyPlayer {
			t.Fatalf("now = %+v", n)
		}
		return n.Players[0]
	}
	p := only()
	if p.Target.String() != "youtube:dQw4w9WgXcQ" || p.Title != "YouTube 标题" || p.Pos() != 102 || p.DurationSec != 1200 || p.Rate != 1.5 ||
		p.Paused || p.Buffering || p.URL != "https://youtu.be/dQw4w9WgXcQ?t=102" || p.LastPlayingAt == nil || p.LastInputAt != nil {
		t.Fatalf("player = %+v", p)
	}
	if p.Chapter == nil || *p.Chapter != (agentapi.NowChapter{Index: 2, Title: "第二章", Start: 60, End: 300}) {
		t.Fatalf("chapter = %+v", p.Chapter)
	}
	if p.Cue == nil || p.Cue.Text != "hello" || p.Cue.Translated != "你好" || p.Cue.Track != "en (auto)" {
		t.Fatalf("cue = %+v", p.Cue)
	}

	// While it only plays on, a snapshot stands for agentNowEvery.
	advance(100 * time.Millisecond)
	vp.pos += 150 * time.Millisecond
	a.publishNow()
	if only().Pos() != 102 {
		t.Fatalf("published again after 100 ms: %v", only().Pos())
	}
	advance(200 * time.Millisecond)
	vp.pos += 300 * time.Millisecond
	a.publishNow()
	if only().Pos() != 102.45 {
		t.Fatalf("not published after 300 ms: %v", only().Pos())
	}

	// Anything else is at once.
	advance(time.Millisecond)
	a.ytTogglePlay()
	a.publishNow()
	if !only().Paused {
		t.Fatal("the pause waits")
	}
	yp.subHidden = true
	a.publishNow()
	if p := only(); p.Cue != nil || p.SubtitleTrack != nil {
		t.Fatalf("hidden subtitles are given: %+v", p)
	}
	a.ytTogglePlay()
	yp.dragging, yp.dragAt = true, 0.5
	a.publishNow()
	if p := only(); !p.Seeking || p.Pos() != 600 {
		t.Fatalf("dragging: %+v", p)
	}
	yp.dragging = false
	a.publishNow()

	// A picture that stands still is buffering, and is not moved on.
	advance(2 * time.Second)
	a.publishNow()
	if p := only(); !p.Buffering || p.At(a.clockNow().Add(time.Minute)) != p.Pos() {
		t.Fatalf("stalled: %+v", p)
	}

	// Another video is another identity with its own position.
	vp.pos = 900 * time.Second
	_, vp2 := playYT(a, "aaaaaaaaaaa")
	vp2.pos = time.Second
	a.publishNow()
	if p := only(); p.Target.ID != "aaaaaaaaaaa" || p.Pos() != 1 {
		t.Fatalf("after another opens: %+v", p)
	}

	// With none left, the last one is told of, and when it closed.
	a.yt.stack = nil
	left := a.clockNow()
	a.publishNow()
	advance(time.Minute)
	a.publishNow()
	n := agentNow(t, a)
	if n.Focused != nil || len(n.Players) != 0 || n.LastFocused == nil || n.LastFocused.Target.ID != "aaaaaaaaaaa" || !n.LastFocused.LeftAt.Equal(left) {
		t.Fatalf("after it closed: %+v", n)
	}
}

func TestAgentNowBili(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.livePlayURLFn = func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
		return bili.LivePlayback{RoomID: roomID, LiveStatus: 1, URLs: []string{"https://live.example/a.flv"}}, nil
	}
	a, tt := newBiliPlayingApp(t, svc)
	advance := letAgent(a)
	bp := a.bili.player
	waitUntil(t, a, tt, "a player", func() bool { return bp.pl.vp != nil })
	bp.detail.Pages = append(bp.detail.Pages, bili.Page{CID: 3002, Index: 2, Part: "下集", Duration: time.Minute})
	bp.chapters = []bili.Chapter{{To: 30 * time.Second, Title: "甲"}, {From: 30 * time.Second, To: time.Minute, Title: "乙"}}
	bp.subtitles, bp.activeSubIdx = []bili.SubtitleTrack{{Lang: "ai-zh", Label: "中文（自动）"}}, 0
	bp.subCues = []bili.SubtitleCue{{From: 0, To: time.Minute, Text: "大家好"}}
	tt.Frame()
	first := func() agentapi.PlayerSnapshot {
		t.Helper()
		advance(time.Second)
		a.publishNow()
		n := agentNow(t, a)
		if len(n.Players) == 0 {
			t.Fatalf("nothing plays: %+v", n)
		}
		return n.Players[0]
	}
	p := first()
	if p.Target.String() != "bili:BV1cm0000001" || p.CID != 3001 || p.Page != 1 || p.PartTitle != "正片" || p.Author != "讲师甲" ||
		p.Chapter == nil || p.Chapter.Title != "甲" || p.Cue == nil || p.Cue.Track != "ai-zh (auto)" || p.Cue.End != 60 {
		t.Fatalf("a part: %+v", p)
	}

	// The user's touch: a key, and a click on the picture.
	if p.LastInputAt != nil {
		t.Fatalf("touched at %v before any input", p.LastInputAt)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if p = first(); !p.Paused || p.LastInputAt == nil {
		t.Fatalf("after Space: %+v", p)
	}

	a.biliPlayPart(1)
	if p = first(); p.Target.String() != "bili:BV1cm0000001?p=2" || p.CID != 3002 || p.Pos() != 0 || p.Chapter != nil || p.Cue != nil {
		t.Fatalf("the next part keeps some of the last: %+v", p)
	}

	a.setPip(true)
	if p = first(); p.WindowMode != agentapi.WindowPIP {
		t.Fatalf("in 小窗: %+v", p)
	}
	if got, err := agentNow(t, a).ResolveFocus(agentapi.Target{Slot: agentapi.SlotPIP}); err != nil || got.Slot != agentapi.SlotMain {
		t.Fatalf("pip is %+v, %v", got, err)
	}
	a.setPip(false)

	bp.pgc = &bili.PGCSeason{SeasonID: 33, Title: "测试番剧", Episodes: []bili.PGCEpisode{{EPID: 776, CID: 1}, {EPID: 777, CID: 3003, Title: "2", LongTitle: "重逢"}}}
	bp.pgcEpIdx = 1
	if p = first(); p.Target.String() != "bili:ep777" || p.SeasonID != 33 || p.EpID != 777 || p.CID != 3003 || p.Title != "测试番剧" || p.Page != 2 {
		t.Fatalf("an episode: %+v", p)
	}

	a.biliOpenLive(bili.LiveRoom{RoomID: 7, Title: "深夜电台", UName: "主播"})
	if p = first(); !p.IsLive || p.Target.String() != "bili:live:7" || p.PositionSec != nil || p.URL != "https://live.bilibili.com/7" {
		t.Fatalf("live: %+v", p)
	}
}

// With 分屏, the player the user touched last is in focus, wherever it goes.
func TestAgentNowSplit(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	advance := letAgent(a)
	waitUntil(t, a, tt, "a player", func() bool { return a.bili.player.pl.vp != nil })
	a.splitOpen() // B 站 goes beside
	playYT(a, "dQw4w9WgXcQ")
	focus := func() (string, string, agentapi.NowPlaying) {
		t.Helper()
		advance(time.Second)
		a.publishNow()
		n := agentNow(t, a)
		if len(n.Players) != 2 || n.Focused == nil {
			t.Fatalf("分屏 plays %+v", n)
		}
		return *n.Focused, n.FocusReason, n
	}
	if slot, why, _ := focus(); slot != agentapi.SlotMain || why != agentapi.FocusDefaultMain {
		t.Fatalf("untouched: %s, %s", slot, why)
	}
	tt.Frame()
	if err := tt.Click("副栏暂停"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	slot, why, n := focus()
	if p, _ := n.Player(slot); slot != agentapi.SlotSide || why != agentapi.FocusLastInput || p.Source != "bili" || !p.Paused {
		t.Fatalf("after a click on the side's bar: %s, %s, %+v", slot, why, n)
	}
	tt.Key(0, ui.KeyL)
	tt.Frame()
	if slot, _, _ = focus(); slot != agentapi.SlotMain {
		t.Fatalf("after a key of the main pane's: %s", slot)
	}
	a.agentInput(modeBili)
	advance(time.Second)
	a.splitSwap()
	if slot, _, n = focus(); slot != agentapi.SlotMain || n.Players[0].Source != "bili" {
		t.Fatalf("the panes swapped, focus is on %s of %+v", slot, n)
	}
}

// Reading what plays never waits for the UI thread.
func TestAgentNowWhileTheUIIsStuck(t *testing.T) {
	t.Parallel()
	a := testApp(&app{mode: modeYouTube})
	a.loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	a.mode = modeYouTube
	letAgent(a)
	playYT(a, "dQw4w9WgXcQ")
	a.publishNow()
	stuck := make(chan struct{})
	defer close(stuck)
	go func() { <-stuck; a.publishNow() }() // the UI thread, held

	done := make(chan struct{})
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 200 {
				if n, err := a.agent.Now(t.Context()); err != nil || len(n.Players) != 1 {
					t.Errorf("now = %+v, %v", n, err)
					return
				}
			}
		}()
	}
	for range 8 {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("reading waits for the UI thread")
		}
	}
}
