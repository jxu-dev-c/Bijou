package app

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/transcript"
)

// Control does what q asks on the UI thread (#27), or, where that does not
// come to it in time, not at all.
func (b *agentBridge) Control(ctx context.Context, q agentapi.Control) (agentapi.Controlled, error) {
	out := agentapi.Controlled{Schema: agentapi.ControlSchema, Action: q.Action}
	if err := q.Check(); err != nil {
		return out, err
	}
	t, err := agentapi.ParseTarget(q.Target)
	if err != nil {
		return out, err
	}
	a := b.app
	if q.Action == agentapi.ControlOpen {
		asked := time.Now()
		v, err := b.recorded(ctx, t)
		if err != nil {
			return out, err
		}
		if v.Target.Part > 1 && v.CID == 0 {
			return out, agentapi.NewError(agentapi.CodeInternal, "没有取得第 "+fmt.Sprint(v.Target.Part)+" P，稍后再试")
		}
		at := agentapi.LinkTime(q.Target) // where the link starts
		if q.At != "" {
			if v.Live {
				return out, noLive()
			}
			if at, err = v.seconds(q.At, asked); err != nil {
				return out, err
			}
		}
		out.Note = v.Note
		out.Player, err = onUI(ctx, a, func() (agentapi.PlayerSnapshot, error) {
			if !a.agent.control {
				return agentapi.PlayerSnapshot{}, agentapi.ControlDisabled(b.Status())
			}
			a.openAgentVideo(v, time.Duration(at*float64(time.Second)))
			return a.controlled(func(n agentapi.NowPlaying) (*agentapi.PlayerSnapshot, error) {
				return n.ResolveFocus(agentapi.Target{Slot: agentapi.SlotMain})
			})
		})
		return out, err
	}
	out.Player, err = onUI(ctx, a, func() (agentapi.PlayerSnapshot, error) {
		if !a.agent.control { // turned off while this waited
			return agentapi.PlayerSnapshot{}, agentapi.ControlDisabled(b.Status())
		}
		find := func(n agentapi.NowPlaying) (*agentapi.PlayerSnapshot, error) {
			p, err := n.ResolveFocus(t)
			if err == nil && p == nil {
				err = agentapi.NewError(agentapi.CodeNotFound, "这个视频没有在播放；可以用 bijou control open 打开")
			}
			return p, err
		}
		p, err := find(a.nowPlaying(a.clockNow()))
		if err != nil {
			return agentapi.PlayerSnapshot{}, err
		}
		if err := a.control(q, *p); err != nil {
			return *p, err
		}
		slot := agentapi.Target{Slot: p.Slot}
		return a.controlled(func(n agentapi.NowPlaying) (*agentapi.PlayerSnapshot, error) { return n.ResolveFocus(slot) })
	})
	return out, err
}

// controlled is the player pick finds as it now stands, which it publishes.
func (a *app) controlled(pick func(agentapi.NowPlaying) (*agentapi.PlayerSnapshot, error)) (agentapi.PlayerSnapshot, error) {
	a.agentSeen.last.ObservedAt = time.Time{} // whatever the last was, publish
	a.publishNow()
	p, err := pick(a.nowPlaying(a.clockNow()))
	if err != nil {
		return agentapi.PlayerSnapshot{}, err
	}
	return *p, nil
}

func noLive() error {
	return agentapi.NewError(agentapi.CodeUnsupported, "直播不能跳转或调倍速")
}

// openAgentVideo opens v as a search result opens, at from its start; back
// goes where the user was.
func (a *app) openAgentVideo(v agentVideo, at time.Duration) {
	id := v.Target.ID
	switch {
	case v.Target.Source == hub.YouTube:
		a.hubOpenItem(hub.Item{Source: hub.YouTube, ID: id, Title: v.Title, Author: v.Author, Progress: at})
	case strings.HasPrefix(id, "live:"):
		a.openVideoDestination(modeBili, func() {
			a.biliOpenLive(bili.LiveRoom{RoomID: v.Target.Number(), Title: v.Title, UName: v.Author})
		})
	case strings.HasPrefix(id, "ep"):
		a.openVideoDestination(modeBili, func() { a.biliOpenPGCAt(v.SeasonID, v.Target.Number(), v.Title, v.season.Cover, at) })
	case strings.HasPrefix(id, "ss"):
		a.openVideoDestination(modeBili, func() { a.biliOpenPGCAt(v.Target.Number(), 0, v.Title, "", at) })
	default:
		a.hubOpenItem(hub.Item{Source: hub.Bili, ID: id, Ref: v.CID, Title: v.Title, Author: v.Author, Cover: v.detail.Cover, Progress: at})
	}
}

// control does q's action to the player p is of; one it has nothing to do
// for is done.
func (a *app) control(q agentapi.Control, p agentapi.PlayerSnapshot) error {
	loading := agentapi.NewError(agentapi.CodeInternal, "视频还在加载，稍后再试")
	var (
		yp *ytPlayer
		bp *biliPlayer
		vp videoPlayer
	)
	m := hubSourceMode(p.Source)
	live := p.IsLive && p.Source == hub.Bili
	switch {
	case p.Source == hub.YouTube:
		yp = a.yt.player
		vp = yp.pl.vp
	case live:
		vp = a.bili.live.pl.vp
	default:
		bp = a.bili.player
		vp = bp.pl.vp
	}
	switch q.Action {
	case agentapi.ControlPlay, agentapi.ControlPause:
		if vp == nil {
			return loading
		}
		play := q.Action == agentapi.ControlPlay
		if play != p.Paused { // it does already
			return nil
		}
		switch {
		case yp != nil:
			yp.paused = play // as finished leaves it either way
			a.ytTogglePlay()
		case live:
			a.biliToggleLivePlay()
		default:
			a.biliTogglePlay()
		}
	case agentapi.ControlRate:
		if p.IsLive {
			return noLive()
		}
		a.setSpeed(m, q.Rate)
	case agentapi.ControlSeek:
		if p.IsLive {
			return noLive()
		}
		if vp == nil {
			return loading
		}
		sec, err := a.seekTo(q.At, p, yp, bp)
		if err != nil {
			return err
		}
		to := time.Duration(sec * float64(time.Second))
		if yp != nil {
			a.ytSeekTo(yp, to)
		} else {
			bp.finished = false
			a.biliSeek(bp, to)
		}
	case agentapi.ControlSubtitle:
		if live {
			return agentapi.NewError(agentapi.CodeUnsupported, "直播没有字幕")
		}
		return a.controlSubtitle(q.Lang, yp, bp)
	}
	return nil
}

// seekTo is where in its video a player seeks for s.
func (a *app) seekTo(s string, p agentapi.PlayerSnapshot, yp *ytPlayer, bp *biliPlayer) (float64, error) {
	if n, ok, err := agentapi.ParseChapter(s); err != nil {
		return 0, err
	} else if ok {
		var starts []float64
		if yp != nil {
			for _, ch := range yp.detail.Chapters {
				starts = append(starts, float64(ch.StartSec))
			}
		} else {
			for _, ch := range bp.chapters {
				starts = append(starts, agentSec(ch.From))
			}
		}
		if n > len(starts) {
			return 0, agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("没有第 %d 章，这个视频有 %d 章", n, len(starts)))
		}
		return starts[n-1], nil
	}
	v := agentVideo{Player: &p, Duration: time.Duration(p.DurationSec * float64(time.Second))}
	return v.seconds(s, p.ObservedAt)
}

func (a *app) controlSubtitle(lang string, yp *ytPlayer, bp *biliPlayer) error {
	var tracks []agentapi.SubtitleTrack
	active := -1
	if yp != nil {
		for _, t := range yp.subtitles {
			tracks = append(tracks, ytTrack(t))
		}
		if active = yp.activeSubIdx; yp.subHidden {
			active = -1
		}
	} else {
		for _, t := range bp.subtitles {
			tracks = append(tracks, biliTrack(t))
		}
		active = bp.activeSubIdx
	}
	pick := -1
	if !strings.EqualFold(lang, "off") {
		var ok bool
		if pick, ok = transcript.Pick(tracks, lang); !ok {
			var have []string
			for _, t := range tracks {
				have = append(have, t.Lang)
			}
			return agentapi.NewError(agentapi.CodeNotFound, "没有 "+lang+" 字幕，这个视频有："+cmp.Or(strings.Join(have, "、"), "没有字幕"))
		}
	}
	if pick == active {
		return nil
	}
	if yp != nil {
		a.ytSelectSubtitle(yp, pick)
	} else {
		a.biliSelectSubtitle(bp, pick)
	}
	return nil
}
