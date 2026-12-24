package app

import (
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/media"
)

func TestMediaControlsYouTube(t *testing.T) {
	t.Parallel()
	a := testApp(&app{mode: modeYouTube})
	yp, vp := playYT(a, "aaaaaaaaaaa")
	var session mediaSession
	var item *media.NowPlaying
	a.syncMedia = func() { session.sync(a, func(p *media.NowPlaying) { item = p }) }

	a.mediaCommand(media.Pause, 0)
	a.mediaCommand(media.Seek, 164)
	a.publishNow()
	if item == nil || item.Title != yp.video.Title || !item.Paused || item.Position != 164 || vp.Playing() {
		t.Fatalf("paused at 2:44: %+v", item)
	}
	a.mediaCommand(media.Toggle, 0)
	if !vp.Playing() {
		t.Fatal("media key did not resume playback")
	}
	a.yt.stack = nil
	a.publishNow()
	if item != nil || a.agent.now.Load() != nil {
		t.Fatal("expected cleared system controls and a disabled agent")
	}
}

func TestMediaControlsParts(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "first part", func() bool { return bp.pl.vp != nil })
	bp.detail.Pages = append(bp.detail.Pages, bili.Page{CID: 3002, Index: 2, Part: "下集", Duration: time.Minute})
	a.mediaCommand(media.Next, 0)
	waitUntil(t, a, tt, "next part", func() bool { return bp.pl.vp != nil })
	p, _ := a.playerSnapshot(a.clockNow(), false)
	if got := a.mediaItem(p); !got.Previous || got.Next || bp.partIdx != 1 {
		t.Fatalf("last part: %+v", got)
	}
	a.mediaCommand(media.Previous, 0)
	if bp.partIdx != 0 {
		t.Fatal("previous did not return to the first part")
	}
}
