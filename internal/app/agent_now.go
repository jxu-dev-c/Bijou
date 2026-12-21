package app

import (
	"cmp"
	"context"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// What plays, as the agent reads it (#22): publishNow puts an immutable
// snapshot where the agent server's goroutines find it, so reading it never
// waits for the UI thread.

const (
	// agentNowEvery is how often a position moving on is published; any
	// other change is at once.
	agentNowEvery = 250 * time.Millisecond
	// agentFollowEvery is how often the snapshot is published with no view
	// drawn, as with the window covered by another's.
	agentFollowEvery = 500 * time.Millisecond
	// agentSeekSlack is how far from where it would have played on to a
	// position is a seek's.
	agentSeekSlack = 700 * time.Millisecond
)

// agentWatch is what publishNow remembers of each mode's player between
// snapshots. It belongs to the UI thread.
type agentWatch struct {
	inputAt   [modeCount]time.Time // the user last touched it
	playingAt [modeCount]time.Time
	pos       [modeCount]time.Duration
	movedAt   [modeCount]time.Time // pos last changed, or could not
	last      agentapi.NowPlaying
	focused   agentapi.PlayerSnapshot // the last that was, at focusedAt
	left      *agentapi.LastFocused
	diff      agentapi.Differ
}

// agentInput notes that the user touched m's player: a key, a click on the
// picture or its bar, a drag along the progress.
func (a *app) agentInput(m appMode) {
	if int(m) < modeCount {
		a.agentSeen.inputAt[m] = a.clockNow()
	}
}

// agentObserve has input in e count as the user's to m's player.
func (a *app) agentObserve(e ui.Element, m func() appMode) ui.Element {
	return e.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputPointerUp, ui.InputKeyDown:
			a.agentInput(m())
		}
	})
}

// playerKey is c.OnShortcut for a key of the main pane's player.
func (a *app) playerKey(c *ui.Context, mods ui.Modifiers, key ui.Key, fn func()) {
	c.OnShortcut(mods, key, func() { a.agentInput(a.mode); fn() })
}

// agentMoved keeps the user's last input with what they went to: opening a
// video in another mode touches that one, unless the old mode plays on
// beside it.
func (a *app) agentMoved(from, to appMode) {
	in := &a.agentSeen.inputAt
	if int(from) < modeCount && int(to) < modeCount && !(a.split.on && a.split.side == from) && in[from].After(in[to]) {
		in[to] = in[from]
	}
}

// publishNow publishes what plays now, unless the agent may not read or
// nothing but time went on since the last. It runs on the UI thread, after
// each view, each tick of a minimized window, and follow's.
func (a *app) publishNow() {
	if a.agent.app == nil || !a.agent.read {
		return
	}
	now := a.clockNow()
	n := a.nowPlaying(now)
	w := &a.agentSeen
	if a.agent.now.Load() != nil && now.Sub(w.last.ObservedAt) < agentNowEvery && sameNow(w.last, n) {
		return
	}
	w.last = n
	a.agent.now.Store(&n)
	a.agent.events.Publish(w.diff.Next(n)...)
}

// nowPlaying is what plays at now, and which of it is in focus.
func (a *app) nowPlaying(now time.Time) agentapi.NowPlaying {
	n := agentapi.NowPlaying{
		Schema: agentapi.NowSchema, Running: true, ObservedAt: now,
		AppForeground: a.win != nil && mygo.App.IsActive(),
		Players:       []agentapi.PlayerSnapshot{},
	}
	if a.biliPlaying() || a.biliLivePlaying() || a.ytPlaying() {
		if p, ok := a.playerSnapshot(agentapi.SlotMain, a.mode, now); ok {
			n.Players = append(n.Players, p)
		}
	}
	if a.split.on && a.split.side != a.mode {
		if p, ok := a.playerSnapshot(agentapi.SlotSide, a.split.side, now); ok {
			n.Players = append(n.Players, p)
		}
	}
	w := &a.agentSeen
	if slot, reason := agentapi.Focus(n.Players); slot != "" {
		n.Focused, n.FocusReason = &slot, reason
		w.focused, _ = n.Player(slot)
		w.left = nil
		return n
	}
	if p := w.focused; p.Slot != "" {
		w.left = &agentapi.LastFocused{Source: p.Source, Target: p.Target, Title: p.Title, URL: p.URL, PositionSec: p.PositionSec, LeftAt: now}
		w.focused = agentapi.PlayerSnapshot{}
	}
	n.LastFocused = w.left
	return n
}

// playerSnapshot is m's player in slot at now; false while it has none.
func (a *app) playerSnapshot(slot string, m appMode, now time.Time) (agentapi.PlayerSnapshot, bool) {
	p := agentapi.PlayerSnapshot{Slot: slot, Source: modeHubSource(m), Rate: a.rateOf(m), ObservedAt: now, WindowMode: a.agentWindowMode(slot)}
	var (
		vp      videoPlayer
		pos     time.Duration
		dur     time.Duration
		loading bool
	)
	switch {
	case m == modeBili && a.bili != nil && a.bili.live != nil && a.bili.top() != nil && a.bili.top().kind == biliPageLive:
		lp := a.bili.live
		vp, loading = lp.pl.vp, lp.loading
		p.IsLive, p.Paused, p.Rate = true, lp.paused, 1
		p.Target = agentapi.Target{Source: hub.Bili, ID: biliLiveID(lp.room.RoomID)}
		p.Title, p.Author, p.Quality = lp.room.Title, lp.room.UName, lp.pb.QualityLabel
	case m == modeBili && a.bili != nil && a.bili.player != nil:
		bp := a.bili.player
		pos, dur = bp.currentPos(), bp.duration()
		p.Seeking = bp.seeking && bp.isSeeking()
		if bp.dragging {
			pos, p.Seeking = time.Duration(float64(dur)*float64(bp.dragAt)), true
		}
		vp, loading = bp.pl.vp, bp.loading || bp.detailLoading
		p.Paused, p.Ended = bp.paused || bp.finished, bp.finished
		a.agentBiliIdentity(&p, bp)
		a.agentBiliContext(&p, bp, pos, dur)
	case m == modeYouTube && a.yt != nil && a.yt.player != nil:
		yp := a.yt.player
		pos, dur = yp.at(), yp.duration()
		p.Seeking = yp.seeking
		if yp.dragging {
			pos, p.Seeking = time.Duration(float64(dur)*float64(yp.dragAt)), true
		}
		vp, loading = yp.pl.vp, yp.loading
		p.Paused, p.Ended, p.IsLive = yp.paused || yp.finished, yp.finished, yp.isLive()
		p.Target = agentapi.Target{Source: hub.YouTube, ID: yp.video.ID}
		p.Title = cmp.Or(yp.detail.Title, yp.video.Title)
		p.Author = cmp.Or(yp.detail.Author, yp.video.Author)
		if yp.curHeight > 0 {
			p.Quality = yt.QualityLabel(yp.curHeight, yp.curFPS)
		}
		a.agentYTContext(&p, yp, pos, dur)
	default:
		return p, false
	}
	if slot == agentapi.SlotSide && a.split.seeking {
		pos, p.Seeking = time.Duration(float64(dur)*float64(a.split.seekAt)), true
	}

	w := &a.agentSeen
	moving := vp != nil && !p.Paused && !p.Seeking
	if !moving || pos != w.pos[m] {
		w.pos[m], w.movedAt[m] = pos, now
	}
	p.Buffering = !p.Paused && (vp == nil && loading || moving && !p.IsLive && now.Sub(w.movedAt[m]) > stallSpinnerAfter)
	if moving && !p.Buffering {
		w.playingAt[m] = now
	}
	if !p.IsLive {
		sec := agentSec(pos)
		p.PositionSec, p.DurationSec = &sec, agentSec(dur)
	} else {
		p.Seeking = false
	}
	p.URL = p.Target.Link(p.Pos())
	p.LastInputAt, p.LastPlayingAt = agentTime(w.inputAt[m]), agentTime(w.playingAt[m])
	return p, true
}

// agentBiliIdentity names what bp plays: a part of a video, or a season's
// episode.
func (a *app) agentBiliIdentity(p *agentapi.PlayerSnapshot, bp *biliPlayer) {
	p.Title = cmp.Or(bp.detail.Title, bp.video.Title)
	p.Author = cmp.Or(bp.detail.Owner.Name, bp.video.Owner.Name)
	p.CID = bp.currentCID()
	if bp.pl.vp != nil {
		p.Quality = bp.qualityLabel()
	}
	if bp.pgc != nil || bp.pgcSeasonID > 0 || bp.pgcWantEPID > 0 {
		p.Title, p.SeasonID, p.EpID = bp.video.Title, bp.pgcSeasonID, bp.pgcWantEPID
		if bp.pgc != nil {
			p.Title, p.SeasonID = cmp.Or(bp.pgc.Title, p.Title), cmp.Or(bp.pgc.SeasonID, p.SeasonID)
		}
		if ep, ok := bp.currentPGCEpisode(); ok {
			p.EpID, p.Page, p.PartTitle = ep.EPID, bp.pgcEpIdx+1, pgcEpisodeLabel(ep)
		}
		p.Target = agentapi.Target{Source: hub.Bili, ID: biliSeasonID(p.SeasonID)}
		if p.EpID > 0 {
			p.Target.ID = biliEpisodeID(p.EpID)
		}
		return
	}
	p.Target = agentapi.Target{Source: hub.Bili, ID: bp.video.BVID}
	if pg, ok := bp.currentPart(); ok && len(bp.detail.Pages) > 1 {
		p.Page, p.PartTitle, p.Target.Part = pg.Index, pg.Part, pg.Index
	}
}

// agentBiliContext adds the chapter and the subtitle line at pos.
func (a *app) agentBiliContext(p *agentapi.PlayerSnapshot, bp *biliPlayer, pos, dur time.Duration) {
	if ch, ok := bili.ActiveChapter(bp.chapters, pos); ok {
		for i, c := range bp.chapters {
			if c.From == ch.From {
				p.Chapter = &agentapi.NowChapter{Index: i + 1, Title: ch.Title, Start: agentSec(ch.From), End: agentSec(ch.To)}
			}
		}
	}
	if i := bp.activeSubIdx; i >= 0 && i < len(bp.subtitles) {
		t := biliTrack(bp.subtitles[i])
		p.SubtitleTrack = &t
		if cue, ok := bili.ActiveCue(bp.subCues, pos); ok {
			p.Cue = &agentapi.NowCue{Start: agentSec(cue.From), End: agentSec(cue.To), Text: cue.Text, Track: trackName(t)}
			return
		}
	}
	a.agentAICue(p, bp.aiSubKey(), pos)
}

func (a *app) agentYTContext(p *agentapi.PlayerSnapshot, yp *ytPlayer, pos, dur time.Duration) {
	chapters := yp.detail.Chapters
	for i, ch := range chapters {
		start := time.Duration(ch.StartSec) * time.Second
		if start > pos {
			break
		}
		end := dur
		if i+1 < len(chapters) {
			end = time.Duration(chapters[i+1].StartSec) * time.Second
		}
		p.Chapter = &agentapi.NowChapter{Index: i + 1, Title: ch.Title, Start: agentSec(start), End: agentSec(end)}
	}
	if i := yp.activeSubIdx; i >= 0 && i < len(yp.subtitles) && !yp.subHidden {
		t := ytTrack(yp.subtitles[i])
		p.SubtitleTrack = &t
		if cue, ok := ytActiveCue(yp.subCues, pos); ok {
			p.Cue = &agentapi.NowCue{Start: agentSec(cue.Start), End: agentSec(cue.End), Text: cue.Text, Translated: cue.Translated, Track: trackName(t)}
			return
		}
	}
	a.agentAICue(p, yp.aiSubKey(), pos)
}

// agentAICue adds the AI subtitles' line, the site's own having none. The
// app has one session of them, of the player key names.
func (a *app) agentAICue(p *agentapi.PlayerSnapshot, key string, pos time.Duration) {
	if a.aiSub.session == nil || key == "" || a.aiSub.activeKey != key {
		return
	}
	t := agentapi.SubtitleTrack{Lang: a.aiSub.activeCfg.Language, Label: "AI 字幕", Kind: agentapi.KindAISub}
	if p.SubtitleTrack == nil {
		p.SubtitleTrack = &t
	}
	if _, cue, ok := a.aiSub.session.Snapshot(pos); ok {
		p.Cue = &agentapi.NowCue{Start: agentSec(cue.Start), End: agentSec(cue.End), Text: cue.Text, Translated: cue.Translated, Track: trackName(t)}
	}
}

func (a *app) agentWindowMode(slot string) string {
	switch {
	case slot == agentapi.SlotMain && a.pipOn && a.mode == modeBili:
		return agentapi.WindowPIP
	case a.fullScreen():
		return agentapi.WindowFullScreen
	case slot == agentapi.SlotMain && a.theater, slot == agentapi.SlotSide && a.split.zoomed:
		return agentapi.WindowTheater
	}
	return agentapi.WindowNormal
}

// biliTrack and ytTrack are a site's subtitle track as bijou names it.
func biliTrack(t bili.SubtitleTrack) agentapi.SubtitleTrack {
	kind := agentapi.KindManual
	if strings.HasPrefix(t.Lang, "ai-") {
		kind = agentapi.KindAuto
	}
	return agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Label, Kind: kind}
}

func ytTrack(t yt.SubtitleTrack) agentapi.SubtitleTrack {
	kind := agentapi.KindManual
	if t.Auto {
		kind = agentapi.KindAuto
	}
	return agentapi.SubtitleTrack{Lang: t.Lang, Label: t.Name, Kind: kind}
}

func trackName(t agentapi.SubtitleTrack) string {
	if t.Kind == agentapi.KindManual {
		return t.Lang
	}
	return strings.TrimSpace(t.Lang + " (" + t.Kind + ")")
}

// agentSec is d in seconds, to the millisecond.
func agentSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*1000) / 1000
}

func agentTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// sameNow reports whether b is a gone on for a while, nothing else changed.
func sameNow(a, b agentapi.NowPlaying) bool {
	if a.AppForeground != b.AppForeground || a.FocusReason != b.FocusReason || len(a.Players) != len(b.Players) ||
		(a.Focused == nil) != (b.Focused == nil) || a.Focused != nil && *a.Focused != *b.Focused || a.LastFocused != b.LastFocused {
		return false
	}
	eq := func(a, b *time.Time) bool { return a == b || a != nil && b != nil && a.Equal(*b) }
	for i := range a.Players {
		p, q := a.Players[i], b.Players[i]
		if math.Abs(p.At(q.ObservedAt)-q.Pos()) > agentSeekSlack.Seconds() || !eq(p.LastInputAt, q.LastInputAt) ||
			!samePtr(p.Chapter, q.Chapter) || !samePtr(p.Cue, q.Cue) || !samePtr(p.SubtitleTrack, q.SubtitleTrack) {
			return false
		}
		for _, x := range []*agentapi.PlayerSnapshot{&p, &q} {
			x.PositionSec, x.URL, x.ObservedAt, x.LastInputAt, x.LastPlayingAt = nil, "", time.Time{}, nil, nil
			x.Chapter, x.Cue, x.SubtitleTrack = nil, nil, nil
		}
		if p != q {
			return false
		}
	}
	return true
}

func samePtr[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// follow publishes what plays while no view is drawn, until done closes: a
// window covered by another draws none.
func (b *agentBridge) follow(done <-chan struct{}) {
	t := time.NewTicker(agentFollowEvery)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if b.Status().AgentRead {
				mygo.RunOnMain(b.app.publishNow) // RunOnMain: without the redraw post makes
			}
		}
	}
}

// Now is what was published last; it does not wait for the UI thread.
func (b *agentBridge) Now(context.Context) (agentapi.NowPlaying, error) {
	if n := b.now.Load(); n != nil {
		return *n, nil
	}
	return agentapi.NowPlaying{Schema: agentapi.NowSchema, Running: true, ObservedAt: time.Now(), Players: []agentapi.PlayerSnapshot{}}, nil
}
