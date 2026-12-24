package app

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/transcript"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// transcripts are what internal/transcript gives through the app's clients.
func (b *agentBridge) transcripts() transcript.Source {
	dir := ""
	if b.app.cacheDir != "" {
		dir = filepath.Join(b.app.cacheDir, "transcripts")
	}
	return transcript.Source{
		Dir: dir, Bili: b.biliSvc, YT: b.ytSvc, Live: b.aiSubtitles,
		Ask: func(ctx context.Context, src hub.Source, fn func(ctx context.Context) error) error {
			s := &b.biliSite
			if src == hub.YouTube {
				s = &b.ytSite
			}
			done, err := s.wait(ctx)
			if err != nil {
				return err
			}
			defer done()
			if err := fn(ctx); err != nil {
				return agentSiteError(err)
			}
			return nil
		},
	}
}

// aiSubtitles are what the app's AI subtitles have heard of v, if v is what
// their one session is on.
func (b *agentBridge) aiSubtitles(ctx context.Context, v transcript.Video) (agentapi.Transcript, bool) {
	type live struct {
		session aisub.Session
		cfg     aisub.Config
	}
	s, err := onUI(ctx, b.app, func() (live, error) {
		ai := &b.app.aiSub
		on := ai.session != nil
		if v.Target.Source == hub.YouTube {
			on = on && ai.activeKey == "yt:"+v.Target.ID
		} else {
			on = on && v.CID > 0 && strings.HasPrefix(ai.activeKey, "bili:") && strings.HasSuffix(ai.activeKey, fmt.Sprintf(":%d", v.CID))
		}
		if !on {
			return live{}, nil
		}
		return live{ai.session, ai.activeCfg}, nil
	})
	if err != nil || s.session == nil {
		return agentapi.Transcript{}, false
	}
	st, _, _ := s.session.Snapshot(0)
	t := agentapi.Transcript{Lang: cmp.Or(s.cfg.Language, aisub.LanguageCode(st.DetectedLang)), Label: "AI 字幕", Coverage: [][2]float64{}}
	for _, c := range s.session.Cues() {
		t.Segments = append(t.Segments, agentapi.Segment{Start: agentSec(c.Start), End: agentSec(c.End), Text: c.Text, Translated: c.Translated})
		if n := len(t.Coverage); n > 0 && agentSec(c.Start)-t.Coverage[n-1][1] < 3 {
			t.Coverage[n-1][1] = max(t.Coverage[n-1][1], agentSec(c.End))
		} else {
			t.Coverage = append(t.Coverage, [2]float64{agentSec(c.Start), agentSec(c.End)})
		}
	}
	if c, ok := s.session.(interface{ Coverage() []aisub.Range }); ok {
		t.Coverage = t.Coverage[:0]
		for _, r := range c.Coverage() {
			t.Coverage = append(t.Coverage, [2]float64{agentSec(r.Start), agentSec(r.End)})
		}
	}
	return t, true
}

func (v agentVideo) wire() agentapi.VideoTarget {
	return agentapi.VideoTarget{Target: v.Target, CID: v.CID}
}

func (v agentVideo) spoken() transcript.Video {
	out := transcript.Video{Target: v.Target, Title: v.Title, BVID: v.BVID, CID: v.CID, Duration: v.Duration, Restricted: v.restricted()}
	if v.PartTitle != "" {
		out.Title += " · " + v.PartTitle
	}
	return out
}

// restricted is why the account may not play all of v.
func (v agentVideo) restricted() string {
	if v.detail.UpowerPreview && !v.detail.UpowerPlay {
		return "这是充电专属视频，当前账号只能看试看部分"
	}
	return ""
}

// speech is the video s names, as its transcript is asked for: with what its
// site says of it where detail needs that, or Bilibili its cid.
func (b *agentBridge) speech(ctx context.Context, s string, detail bool) (agentVideo, error) {
	t, err := agentapi.ParseTarget(s)
	if err != nil {
		return agentVideo{}, err
	}
	v, err := b.find(ctx, t)
	if err != nil {
		return v, err
	}
	if v.Live {
		return v, agentapi.NewError(agentapi.CodeUnsupported, "直播没有完整的字幕")
	}
	if v.Target.Source == hub.Bili || detail {
		err = b.load(ctx, &v)
	}
	return v, err
}

func (b *agentBridge) Transcript(ctx context.Context, q agentapi.TranscriptQuery) (agentapi.Transcript, error) {
	none := agentapi.Transcript{}
	asked := time.Now()
	v, err := b.speech(ctx, q.Target, q.Chapter > 0)
	if err != nil {
		return none, err
	}
	from, to, center, err := b.window(ctx, v, q, asked)
	if err != nil {
		return none, err
	}
	t, err := b.transcripts().Get(ctx, v.spoken(), transcript.Options{Lang: q.Lang, Kind: q.Kind, Refresh: q.Refresh})
	if err != nil {
		return none, err
	}
	t.Note = v.Note
	if from > 0 || to > 0 {
		t.Cut(from, to)
		if len(t.Segments) == 0 {
			t.Note = strings.TrimSpace(t.Note + " 这一段没有字幕")
		}
	}
	if center < 0 && len(t.Segments) > 0 {
		center = (t.Segments[0].Start + t.Segments[len(t.Segments)-1].End) / 2
	}
	t.Trim(q.MaxChars, center)
	return t, nil
}

// window is the stretch of v that q asks for, 0 and 0 for all of it, and
// what is trimmed last, -1 for its middle.
func (b *agentBridge) window(ctx context.Context, v agentVideo, q agentapi.TranscriptQuery, asked time.Time) (from, to, center float64, err error) {
	switch {
	case q.Around != "":
		if center, err = v.seconds(q.Around, asked); err != nil {
			return
		}
		half := cmp.Or(q.Window, agentapi.DefaultWindow).Seconds() / 2
		return max(0, center-half), center + half, center, nil
	case q.Chapter > 0:
		var list []agentapi.NowChapter
		if list, err = b.chapters(ctx, v); err != nil {
			return
		}
		if q.Chapter > len(list) {
			return 0, 0, 0, agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("没有第 %d 章，这个视频有 %d 章", q.Chapter, len(list)))
		}
		return list[q.Chapter-1].Start, list[q.Chapter-1].End, -1, nil
	}
	if q.From != "" {
		if from, err = v.seconds(q.From, asked); err != nil {
			return
		}
	}
	if q.To != "" {
		if to, err = v.seconds(q.To, asked); err != nil {
			return
		}
		if to <= from {
			return 0, 0, 0, agentapi.NewError(agentapi.CodeBadRequest, "--to 要在 --from 之后")
		}
	}
	return from, to, -1, nil
}

func (b *agentBridge) TranscriptTracks(ctx context.Context, target string) (agentapi.Tracks, error) {
	v, err := b.speech(ctx, target, false)
	if err != nil {
		return agentapi.Tracks{}, err
	}
	s := v.spoken()
	list, err := b.transcripts().Tracks(ctx, s)
	return agentapi.Tracks{Schema: agentapi.TracksSchema, Target: v.wire(), Title: s.Title, Tracks: list}, err
}

// quote is what is said about at, to end where that is, for around in all.
func (b *agentBridge) quote(ctx context.Context, v agentVideo, at float64, end *float64, around time.Duration) (string, error) {
	if v.Live {
		return "", agentapi.NewError(agentapi.CodeUnsupported, "直播没有完整的字幕")
	}
	if v.Target.Source == hub.Bili {
		if err := b.load(ctx, &v); err != nil {
			return "", err
		}
	}
	t, err := b.transcripts().Get(ctx, v.spoken(), transcript.Options{})
	if err != nil {
		return "", err
	}
	half, to := around.Seconds()/2, at
	if end != nil {
		to = *end
	}
	t.Cut(max(0, at-half), to+half)
	lines := make([]string, len(t.Segments))
	for i, s := range t.Segments {
		lines[i] = strings.Join(strings.Fields(s.Text), " ")
	}
	return strings.Join(lines, "\n"), nil
}

// chapters are v's, none for a video without any.
func (b *agentBridge) chapters(ctx context.Context, v agentVideo) ([]agentapi.NowChapter, error) {
	var out []agentapi.NowChapter
	if v.Target.Source == hub.YouTube {
		list := v.yt.Chapters
		for i, ch := range list {
			end := v.Duration.Seconds()
			if i+1 < len(list) {
				end = float64(list[i+1].StartSec)
			}
			out = append(out, agentapi.NowChapter{Index: i + 1, Title: ch.Title, Start: float64(ch.StartSec), End: end})
		}
		return out, nil
	}
	if v.BVID == "" || v.CID <= 0 {
		return nil, nil
	}
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return nil, err
	}
	info, _, err := agentFetch(ctx, &b.biliSite, fmt.Sprintf("player %s %d", v.BVID, v.CID), false, func(ctx context.Context) (bili.PlayerInfo, error) {
		return svc.PlayerInfo(ctx, v.BVID, v.CID)
	})
	for i, ch := range info.Chapters {
		out = append(out, agentapi.NowChapter{Index: i + 1, Title: ch.Title, Start: agentSec(ch.From), End: agentSec(ch.To)})
	}
	return out, err
}

// VideoInfo is what the site says of the video target names.
func (b *agentBridge) VideoInfo(ctx context.Context, target string) (agentapi.VideoInfo, error) {
	t, err := agentapi.ParseTarget(target)
	if err != nil {
		return agentapi.VideoInfo{}, err
	}
	v, err := b.find(ctx, t)
	if err != nil {
		return agentapi.VideoInfo{}, err
	}
	return b.info(ctx, &v)
}

// info is v's, which it loads.
func (b *agentBridge) info(ctx context.Context, v *agentVideo) (agentapi.VideoInfo, error) {
	if v.Live && v.Target.Source == hub.Bili {
		return b.liveInfo(ctx, *v)
	}
	if err := b.load(ctx, v); err != nil {
		return agentapi.VideoInfo{}, err
	}
	out := agentapi.VideoInfo{
		Schema: agentapi.VideoSchema, Target: v.wire(), URL: v.Target.AppLink(0), Title: v.Title, Author: v.Author, IsLive: v.Live,
		Page: v.Page, PartTitle: v.PartTitle, SeasonID: v.SeasonID, EpID: v.EpID, Restricted: v.restricted(), Note: v.Note,
	}
	var err error
	if v.Target.Source == hub.YouTube {
		b.ytDuration(ctx, v)
		d := v.yt
		out.AuthorID, out.Description, out.Published, out.IsLive = d.ChannelID, cmp.Or(d.FullDescription, d.Description), d.PublishText, v.Live || d.IsLive
		out.Stats = &agentapi.Stats{ViewsText: d.ViewText, LikesText: d.LikesText, Subscribers: d.SubCountText}
	} else {
		d := v.detail
		out.Description, out.Tags, out.PublishedAt = d.Desc, d.Tags, agentTime(d.PubDate)
		if d.Owner.MID > 0 {
			out.AuthorID = strconv.FormatInt(d.Owner.MID, 10)
		}
		if d.BVID != "" {
			st := d.Stat
			out.Stats = &agentapi.Stats{Views: st.View, Likes: st.Like, Comments: st.Reply, Danmaku: st.Danmaku, Coins: st.Coin, Favorites: st.Favorite, Shares: st.Share}
		}
		if len(d.Pages) > 1 {
			for _, pg := range d.Pages {
				part := agentapi.Target{Source: hub.Bili, ID: v.BVID, Part: pg.Index}
				out.Parts = append(out.Parts, agentapi.VideoPart{Index: pg.Index, Target: part.String(), Title: pg.Part, DurationSec: agentSec(pg.Duration)})
			}
		}
		if s := d.Season; s != nil {
			out.Season = &agentapi.Season{ID: s.ID, Title: s.Title}
			for i, e := range s.Episodes {
				out.Season.Episodes = append(out.Season.Episodes, agentapi.VideoPart{Index: i + 1, Target: "bili:" + e.BVID, Title: e.Title, DurationSec: agentSec(e.Duration)})
			}
		}
		if s := v.season; s.SeasonID > 0 {
			out.Description = s.Evaluate
			out.Season = &agentapi.Season{ID: s.SeasonID, Title: s.Title}
			for i, e := range s.Episodes {
				out.Season.Episodes = append(out.Season.Episodes, agentapi.VideoPart{Index: i + 1, Target: "bili:" + biliEpisodeID(e.EPID), Title: pgcEpisodeLabel(e), DurationSec: agentSec(e.Duration)})
			}
		}
	}
	out.DurationSec = agentSec(v.Duration)
	if out.Chapters, err = b.chapters(ctx, *v); err != nil {
		out.Note = strings.TrimSpace(out.Note + " 没有取得章节：" + agentapi.AsError(err).Message)
	}
	return out, nil
}

// ytDuration asks for v's length, which the page's detail leaves out.
func (b *agentBridge) ytDuration(ctx context.Context, v *agentVideo) {
	if v.Duration > 0 {
		return
	}
	svc, err := b.ytSvc(ctx)
	if err != nil {
		return
	}
	d, _, err := agentFetch(ctx, &b.ytSite, "watch "+v.Target.ID, false, func(ctx context.Context) (yt.Video, error) {
		sess, err := svc.Watch(ctx, v.Target.ID)
		if err != nil {
			return yt.Video{}, err
		}
		d := sess.Detail.Video
		d.IsLive = d.IsLive || sess.IsLive
		return d, nil
	})
	if err == nil {
		v.Duration, v.Live = time.Duration(d.DurationSec)*time.Second, d.IsLive
		v.Title, v.Author = cmp.Or(v.Title, d.Title), cmp.Or(v.Author, d.Author)
	}
}

func (b *agentBridge) liveInfo(ctx context.Context, v agentVideo) (agentapi.VideoInfo, error) {
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return agentapi.VideoInfo{}, err
	}
	room, _, err := agentFetch(ctx, &b.biliSite, "room "+v.Target.ID, false, func(ctx context.Context) (bili.LiveRoom, error) {
		return svc.LiveRoomInfo(ctx, v.Target.Number())
	})
	if err != nil {
		return agentapi.VideoInfo{}, err
	}
	out := agentapi.VideoInfo{
		Schema: agentapi.VideoSchema, Target: v.wire(), URL: v.Target.AppLink(0), IsLive: true,
		Title: cmp.Or(room.Title, v.Title), Author: cmp.Or(room.UName, v.Author),
	}
	if room.UID > 0 {
		out.AuthorID = strconv.FormatInt(room.UID, 10)
	}
	for _, tag := range []string{room.ParentAreaName, room.AreaName} {
		if tag != "" {
			out.Tags = append(out.Tags, tag)
		}
	}
	if room.LiveStatus != 1 {
		out.Note = "现在没有开播"
	}
	return out, nil
}
