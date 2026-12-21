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
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// agentVideo is the video a target names (#24): one of a site by an id of
// its own, never a slot, a short link, an av number or a season.
type agentVideo struct {
	Target         agentapi.Target
	Title, Author  string
	PartTitle      string
	Live           bool
	BVID           string // and AID and CID, what Bilibili plays for Target
	AID, CID       int64
	SeasonID, EpID int64
	Page           int
	Duration       time.Duration
	Player         *agentapi.PlayerSnapshot // that plays it, if one does
	Note           string                   // what the target left open, and how it was settled
	detail         bili.VideoDetail
	season         bili.PGCSeason
	yt             yt.VideoDetail
}

// find is the video t names, as far as that takes no request.
func (b *agentBridge) find(ctx context.Context, t agentapi.Target) (agentVideo, error) {
	if t.Slot == "" && t.ID == "" && t.URL != "" {
		var err error
		if t, err = b.followLink(ctx, t); err != nil {
			return agentVideo{}, err
		}
	}
	n, err := b.Now(ctx)
	if err != nil {
		return agentVideo{}, err
	}
	p, err := n.ResolveFocus(t)
	if err != nil {
		return agentVideo{}, err
	}
	if p == nil {
		return agentVideo{Target: t, Live: strings.HasPrefix(t.ID, "live:")}, nil
	}
	return agentVideo{
		Target: p.Target, Title: p.Title, Author: p.Author, PartTitle: p.PartTitle, Live: p.IsLive,
		CID: p.CID, SeasonID: p.SeasonID, EpID: p.EpID, Page: p.Page,
		Duration: time.Duration(p.DurationSec * float64(time.Second)), Player: p,
	}, nil
}

// followLink is the video a short link opens.
func (b *agentBridge) followLink(ctx context.Context, t agentapi.Target) (agentapi.Target, error) {
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return t, err
	}
	page, _, err := agentFetch(ctx, &b.biliSite, "link "+t.URL, false, func(ctx context.Context) (string, error) {
		return svc.ResolveShortLink(ctx, t.URL)
	})
	if err != nil {
		return t, err
	}
	out, err := agentapi.ParseTarget(page)
	if err != nil || out.ID == "" {
		return t, agentapi.NewError(agentapi.CodeBadRequest, "这个短链接打开的不是视频")
	}
	return out, nil
}

// video is the video t names with what its site says of it.
func (b *agentBridge) video(ctx context.Context, t agentapi.Target) (agentVideo, error) {
	v, err := b.find(ctx, t)
	if err != nil {
		return v, err
	}
	return v, b.load(ctx, &v)
}

// load adds what its site says to the video find found.
func (b *agentBridge) load(ctx context.Context, v *agentVideo) error {
	switch {
	case v.Live && v.Target.Source == hub.Bili:
		return nil
	case v.Target.Source == hub.YouTube:
		return b.ytVideo(ctx, v)
	case v.Target.Source != hub.Bili:
		return agentapi.NewError(agentapi.CodeUnsupported, "不支持的视频来源")
	case strings.HasPrefix(v.Target.ID, "ss"), strings.HasPrefix(v.Target.ID, "ep"):
		return b.biliEpisode(ctx, v)
	}
	return b.biliVideo(ctx, v)
}

// recorded is video for what is only noted down: of a video named outright
// it does without what its site would not say.
func (b *agentBridge) recorded(ctx context.Context, t agentapi.Target) (agentVideo, error) {
	v, err := b.find(ctx, t)
	if err != nil || v.Player != nil && v.Title != "" && !strings.HasPrefix(v.Target.ID, "ss") {
		return v, err
	}
	full, err := b.video(ctx, t)
	if err != nil && v.Target.Concrete() && !strings.HasPrefix(v.Target.ID, "ss") && agentapi.Code(err) != agentapi.CodeBadRequest {
		return v, nil
	}
	return full, err
}

func (b *agentBridge) ytVideo(ctx context.Context, v *agentVideo) error {
	svc, err := b.ytSvc(ctx)
	if err != nil {
		return err
	}
	id := v.Target.ID
	d, _, err := agentFetch(ctx, &b.ytSite, "detail "+id, false, func(ctx context.Context) (yt.VideoDetail, error) {
		return svc.WatchDetail(ctx, id, "", true)
	})
	if err != nil {
		return err
	}
	v.yt = d
	v.Title, v.Author = cmp.Or(d.Title, v.Title), cmp.Or(d.Author, v.Author)
	if d.DurationSec > 0 {
		v.Duration = time.Duration(d.DurationSec) * time.Second
	}
	return nil
}

// biliVideo settles which part of a video v names: the first, unless its
// target says another.
func (b *agentBridge) biliVideo(ctx context.Context, v *agentVideo) error {
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return err
	}
	id := v.Target.ID
	d, _, err := agentFetch(ctx, &b.biliSite, "detail "+id, false, func(ctx context.Context) (bili.VideoDetail, error) {
		return svc.VideoDetail(ctx, id)
	})
	if err != nil {
		return err
	}
	part := max(1, v.Target.Part)
	v.detail = d
	v.Title, v.Author = cmp.Or(d.Title, v.Title), cmp.Or(d.Owner.Name, v.Author)
	v.BVID, v.AID, v.CID, v.Duration = cmp.Or(d.BVID, id), d.AID, d.CID, d.Duration
	v.Target = agentapi.Target{Source: hub.Bili, ID: v.BVID}
	if len(d.Pages) > 1 {
		v.Target.Part = part
	}
	for _, pg := range d.Pages {
		if pg.Index == part {
			v.CID, v.Duration = pg.CID, cmp.Or(pg.Duration, v.Duration)
			if len(d.Pages) > 1 {
				v.Page, v.PartTitle = part, pg.Part
			}
			return nil
		}
	}
	if part > 1 {
		return agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("这个视频没有第 %d P，一共 %d P", part, max(1, len(d.Pages))))
	}
	return nil
}

// biliEpisode settles which episode of a season v names: the one playing,
// which find has found, else the first.
func (b *agentBridge) biliEpisode(ctx context.Context, v *agentVideo) error {
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return err
	}
	var season, ep int64
	if n := v.Target.Number(); strings.HasPrefix(v.Target.ID, "ep") {
		ep = n
	} else {
		season = n
	}
	s, _, err := agentFetch(ctx, &b.biliSite, "season "+v.Target.ID, false, func(ctx context.Context) (bili.PGCSeason, error) {
		return svc.PGCSeasonDetail(ctx, season, ep)
	})
	if err != nil {
		return err
	}
	for i, e := range s.Episodes {
		if ep != 0 && e.EPID != ep {
			continue
		}
		v.season = s
		v.Target = agentapi.Target{Source: hub.Bili, ID: biliEpisodeID(e.EPID)}
		v.Title, v.Author = cmp.Or(s.Title, v.Title), ""
		v.SeasonID, v.EpID, v.Page, v.PartTitle = s.SeasonID, e.EPID, i+1, pgcEpisodeLabel(e)
		v.BVID, v.AID, v.CID, v.Duration = e.BVID, e.AID, e.CID, cmp.Or(e.Duration, v.Duration)
		if ep == 0 {
			v.Note = fmt.Sprintf("这一季没有在播放，用的是第 1 集（ep%d）", e.EPID)
		}
		return nil
	}
	return agentapi.NewError(agentapi.CodeNotFound, "没有找到这一集")
}
