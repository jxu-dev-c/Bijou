package app

import (
	"cmp"
	"log"
	"math"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/media"
)

func (a *app) installMediaControls() {
	var session mediaSession
	remote, err := media.NewRemote(func(action media.RemoteCommand, seconds float64) {
		a.post(func() {
			if a.syncMedia == nil {
				return
			}
			a.mediaCommand(action, seconds)
			session.checked = time.Time{}
			a.publishNow() // also while the window is covered
		})
	})
	if err != nil {
		log.Printf("macOS media controls: %v", err)
		return
	}
	a.syncMedia = func() { session.sync(a, remote.Update) }
	a.win.OnClosed(func() {
		a.syncMedia = nil
		remote.Close()
	})
}

type mediaSession struct {
	checked, published time.Time
	last               media.NowPlaying
}

// macOS advances the clock itself. Only republish on changes, seeks, or
// drift, not on every animation frame.
func (s *mediaSession) sync(a *app, update func(*media.NowPlaying)) {
	now := a.clockNow()
	active := !a.bossHidden && (a.longVideoPlaying() || a.biliLivePlaying())
	if !active && s.published.IsZero() || active && now.Sub(s.checked) < agentNowEvery {
		return
	}
	s.checked = now
	p, vp := a.playerSnapshot(now, false)
	if !active || vp == nil {
		if !s.published.IsZero() {
			*s = mediaSession{}
			update(nil)
		}
		return
	}
	// A covered window may never draw the first frame of a track
	// selected by the keyboard. Attach its layer as followVideo does.
	if sp, ok := vp.(*streamPlayer); ok && sp.playOnPicture {
		sp.enableNative()
	}
	item := a.mediaItem(p)
	if !s.published.IsZero() {
		last := s.last
		expected := last.Position + now.Sub(s.published).Seconds()*last.Rate
		last.Position = item.Position
		if last == item && (item.Live || math.Abs(item.Position-expected) < agentSeekSlack.Seconds()) {
			return
		}
	}
	s.last, s.published = item, now
	update(&item)
}

func (a *app) mediaItem(p agentapi.PlayerSnapshot) media.NowPlaying {
	item := media.NowPlaying{
		Title: cmp.Or(p.Title, p.Target.ID, "Bijou"), Artist: p.Author,
		Duration: p.DurationSec, Position: p.Pos(), Paused: p.Paused, Live: p.IsLive,
	}
	if !p.Paused && !p.Buffering && !p.Seeking {
		item.Rate = p.Rate
	}
	if p.IsLive {
		return item
	}
	if a.biliPlaying() {
		bp := a.bili.player
		if p.Page > 0 {
			item.Title = biliPipTitle(bp)
		}
		if prev, next, multi := bp.episodeNav(); multi {
			item.Previous, item.Next = prev, next
			return item
		}
		item.Next = len(bp.related) > 0
	} else {
		item.Next = len(a.yt.player.detail.Related) > 0
	}
	item.Previous = p.DurationSec > 0 // restart a standalone video
	return item
}

func (a *app) mediaCommand(action media.RemoteCommand, seconds float64) {
	p, vp := a.playerSnapshot(a.clockNow(), false)
	if vp == nil || a.bossHidden {
		return
	}
	a.agentInput(a.mode)
	a.blurResume = nil // explicit user input supersedes automatic resume
	switch action {
	case media.Play, media.Pause, media.Toggle:
		q := agentapi.Control{Action: agentapi.ControlPause}
		if action == media.Play || action == media.Toggle && p.Paused {
			q.Action = agentapi.ControlPlay
		}
		_ = a.control(q, p)
		return
	case media.Previous, media.Next:
		item := a.mediaItem(p)
		if action == media.Previous && !item.Previous || action == media.Next && !item.Next {
			return
		}
		if a.biliPlaying() {
			bp := a.bili.player
			if _, _, multi := bp.episodeNav(); multi {
				a.biliStepPart(onOff(action == media.Next, 1, -1))
				return
			}
			if action == media.Next {
				a.biliOpenVideo(bp.related[0])
				return
			}
		} else if action == media.Next {
			a.ytOpenVideo(a.yt.player.detail.Related[0])
			return
		}
		seconds = 0
	case media.Seek:
		if p.IsLive || p.DurationSec <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return
		}
	default:
		return
	}
	to := time.Duration(max(0, min(seconds, p.DurationSec)) * float64(time.Second))
	if a.biliPlaying() {
		a.bili.player.finished = false
		a.biliSeek(a.bili.player, to)
	} else {
		a.ytSeekTo(a.yt.player, to)
	}
}
