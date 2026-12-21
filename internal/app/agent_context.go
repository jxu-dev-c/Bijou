package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/transcript"
)

// Context puts together what an agent needs to answer about a video (#25).
func (b *agentBridge) Context(ctx context.Context, q agentapi.ContextQuery) (agentapi.Context, error) {
	out := agentapi.Context{Schema: agentapi.ContextSchema}
	t, err := agentapi.ParseTarget(q.Target)
	if err != nil {
		return out, err
	}
	asked := time.Now()
	v, err := b.find(ctx, t)
	if err != nil {
		return out, err
	}
	pos := 0.0
	if out.Player = v.Player; v.Player != nil {
		pos = v.Player.At(asked)
	}
	info, err := b.info(ctx, &v)
	switch {
	case err == nil:
		info.Parts = nil
		if s := info.Season; s != nil {
			info.Season = &agentapi.Season{ID: s.ID, Title: s.Title}
		}
	case v.Player == nil:
		return out, err
	default: // what the player knows
		p := v.Player
		info = agentapi.VideoInfo{
			Schema: agentapi.VideoSchema, Target: v.wire(), URL: v.Target.Link(0), Title: p.Title, Author: p.Author, IsLive: p.IsLive,
			Page: p.Page, PartTitle: p.PartTitle, SeasonID: p.SeasonID, EpID: p.EpID, DurationSec: p.DurationSec,
			Note: "没有取得详细信息：" + agentapi.AsError(err).Message,
		}
	}
	out.Video = info

	var words *agentapi.Transcript
	switch {
	case v.Live || info.IsLive:
		out.TranscriptError = agentapi.NewError(agentapi.CodeUnsupported, "直播没有完整的字幕")
	case v.Player == nil:
		out.Note = "这个视频没有在播放，不知道看到哪里，所以没有字幕；可以用 bijou transcript 取"
	default:
		w, err := b.transcripts().Get(ctx, v.spoken(), transcript.Options{})
		if err != nil {
			out.TranscriptError = agentapi.AsError(err)
			break
		}
		half := q.Window.Seconds() / 2
		w.Cut(max(0, pos-half), pos+half)
		out.SetTranscript(w)
		if words = &w; len(w.Segments) == 0 {
			out.Note = "这一段没有字幕"
		}
	}
	b.contextExtras(ctx, &out, v, q, pos, err)
	out.Fit(q.MaxChars, words, pos)
	return out, nil
}

// contextExtras adds what --with asks for, which needs what failed says the
// site did not tell of v.
func (b *agentBridge) contextExtras(ctx context.Context, out *agentapi.Context, v agentVideo, q agentapi.ContextQuery, pos float64, failed error) {
	for _, with := range q.With {
		switch with {
		case agentapi.WithComments:
			var c agentapi.Comments
			err := failed
			if err == nil {
				c, err = b.commentsOf(ctx, v, agentapi.CommentsQuery{Top: 10, Sort: agentapi.SortHot})
			}
			if err != nil {
				out.CommentsError = agentapi.AsError(err)
			} else {
				out.Comments = &c
			}
		case agentapi.WithDanmaku:
			var from, to float64 // of a video that does not play, its peaks
			if v.Player != nil {
				half := q.Window.Seconds() / 2
				from, to = max(0, pos-half), pos+half
			}
			d, err := b.danmakuOf(ctx, v, from, to, v.Player == nil, 100)
			if err != nil {
				out.DanmakuError = agentapi.AsError(err)
			} else {
				out.Danmaku = &d
			}
		}
	}
}

// Resolve is the video s names, and what it is called.
func (b *agentBridge) Resolve(ctx context.Context, s string) (agentapi.Resolved, error) {
	t, at, err := agentapi.ParseLink(s)
	if err != nil {
		return agentapi.Resolved{}, err
	}
	v, err := b.recorded(ctx, t)
	if err != nil {
		return agentapi.Resolved{}, err
	}
	return agentapi.Resolved{
		Schema: agentapi.ResolveSchema, Live: true, Target: v.wire(), Name: v.Target.String(), URL: v.Target.Link(at),
		Title: v.Title, PartTitle: v.PartTitle, Author: v.Author, At: at, Note: v.Note,
	}, nil
}

// agentProvider searches a source when it is its turn, and keeps why it
// failed, of which hub.Section has only the words.
type agentProvider struct {
	hub.Provider
	site   *agentSite
	failed error
}

func (p *agentProvider) Search(ctx context.Context, q string) ([]hub.Item, error) {
	done, err := p.site.wait(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	items, err := p.Provider.Search(ctx, q)
	if err != nil {
		p.failed = agentSiteError(err)
	}
	return items, err
}

// Search asks the sites as 全部来源搜索 does, and leaves the user's recent
// searches as they are.
func (b *agentBridge) Search(ctx context.Context, query string, q agentapi.ListQuery) (agentapi.SearchResults, error) {
	out := agentapi.SearchResults{Schema: agentapi.SearchSchema, Query: strings.TrimSpace(query), Groups: []agentapi.SearchGroup{}}
	if out.Query == "" {
		return out, agentapi.NewError(agentapi.CodeBadRequest, "要搜什么")
	}
	ps, err := onUI(ctx, b.app, func() ([]hub.Provider, error) {
		var ps []hub.Provider
		for _, m := range agentapi.Modes {
			if !q.Has(m.Source) {
				continue
			}
			site := &b.biliSite
			if m.Source == hub.YouTube {
				site = &b.ytSite
			}
			if p := b.app.hubProvider(m.Source); p != nil {
				ps = append(ps, &agentProvider{Provider: p, site: site})
				out.Groups = append(out.Groups, agentapi.SearchGroup{Source: m.Source, Items: []agentapi.Item{}})
			}
		}
		return ps, nil
	})
	if err != nil {
		return out, err
	}
	var mu sync.Mutex
	limit := q.Limit
	if limit == 0 {
		limit = agentapi.DefaultSearch
	}
	hub.SearchAll(ctx, ps, out.Query, limit, func(s hub.Section) {
		mu.Lock()
		defer mu.Unlock()
		for i := range out.Groups {
			if g := &out.Groups[i]; g.Source == s.Source {
				for _, it := range s.Items {
					g.Items = append(g.Items, agentapi.ItemOf(it))
				}
				if s.Err != "" {
					g.Error = agentapi.NewError(agentapi.CodeInternal, agentapi.PublicText(s.Err))
					if err := ps[i].(*agentProvider).failed; err != nil {
						g.Error = agentapi.AsError(err)
					}
				}
			}
		}
	})
	for _, g := range out.Groups {
		if g.Error == nil {
			return out, nil
		}
	}
	if len(out.Groups) > 0 {
		return out, out.Groups[0].Error
	}
	return out, nil
}
