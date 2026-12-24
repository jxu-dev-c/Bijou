package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	scaledraw "golang.org/x/image/draw"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// The rest there is of a video (#30): its picture, comments, danmaku and
// segments.

// agentFrameWait is how long a picture may take to decode.
const agentFrameWait = 10 * time.Second

// liveOf is the player p is of, nil for one without its own picture yet, as
// an external one's.
func (a *app) liveOf(p agentapi.PlayerSnapshot) *media.Live {
	switch {
	case p.Source == hub.YouTube && a.yt != nil && a.yt.player != nil:
		return a.yt.player.pl.live
	case p.IsLive && a.bili != nil && a.bili.live != nil:
		return a.bili.live.pl.live
	case p.Source == hub.Bili && !p.IsLive && a.bili != nil && a.bili.player != nil:
		return a.bili.player.pl.live
	}
	return nil
}

func (b *agentBridge) Frame(ctx context.Context, q agentapi.FrameQuery) (agentapi.Frame, error) {
	out := agentapi.Frame{Schema: agentapi.FrameSchema, UI: q.UI}
	t, err := agentapi.ParseTarget(q.Target)
	if err != nil {
		return out, err
	}
	if runtime.GOOS != "darwin" && !q.UI { // see media.Live.Snapshot
		return out, agentapi.NewError(agentapi.CodeUnsupported, "这个系统上还不能只截视频画面，可以用 --ui 截窗口")
	}
	a := b.app
	type shot struct {
		p    agentapi.PlayerSnapshot
		live *media.Live
		win  *mygo.Window
	}
	s, err := onUI(ctx, a, func() (shot, error) {
		p, err := a.nowPlaying(a.clockNow()).ResolveFocus(t)
		if err != nil {
			return shot{}, err
		}
		if p == nil {
			return shot{}, agentapi.NewError(agentapi.CodeNotFound, "这个视频没有在播放，没有画面")
		}
		win := a.win
		if t.Slot == agentapi.SlotPIP && a.pip != nil {
			win = a.pip
		}
		return shot{*p, a.liveOf(*p), win}, nil
	})
	if err != nil {
		return out, err
	}
	noPicture := agentapi.NewError(agentapi.CodeNotFound, "视频还没有画面，稍后再试")
	if s.live == nil && !q.UI || s.win == nil && q.UI {
		return out, noPicture
	}
	out.Slot, out.Title, out.Target = s.p.Slot, s.p.Title, agentapi.VideoTarget{Target: s.p.Target, CID: s.p.CID}
	ctx, cancel := context.WithTimeout(ctx, agentFrameWait)
	defer cancel()
	type taken struct {
		img image.Image
		at  time.Time
		err error
	}
	got := make(chan taken, 1) // a decoder that never answers holds no one
	go func() {
		if !q.UI {
			img, err := s.live.Snapshot()
			if err == nil && (img == nil || img.Bounds().Empty()) {
				err = errors.New("no picture")
			}
			got <- taken{img, time.Now(), err}
			return
		}
		raw, err := a.capture(s.win)
		at := time.Now()
		if err != nil {
			got <- taken{nil, at, err}
			return
		}
		img, err := png.Decode(bytes.NewReader(raw))
		got <- taken{img, at, err}
	}()
	select {
	case r := <-got:
		if r.err != nil {
			return out, noPicture
		}
		if !s.p.IsLive {
			pos := agentSec(time.Duration(s.p.At(r.at) * float64(time.Second)))
			out.PositionSec = &pos
		}
		out.URL = s.p.Target.AppLink(s.p.At(r.at))
		out.PNG, out.Width, out.Height, err = agentPNG(r.img, q.MaxWidth)
		return out, err
	case <-ctx.Done():
		return out, noPicture
	}
}

// agentPNG is img as a PNG at most width wide.
func agentPNG(img image.Image, width int) ([]byte, int, int, error) {
	size := img.Bounds()
	if width > 0 && size.Dx() > width {
		small := image.NewRGBA(image.Rect(0, 0, width, max(1, size.Dy()*width/size.Dx())))
		scaledraw.CatmullRom.Scale(small, small.Bounds(), img, size, draw.Src, nil)
		img, size = small, small.Bounds()
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), size.Dx(), size.Dy(), err
}

func (b *agentBridge) Comments(ctx context.Context, q agentapi.CommentsQuery) (agentapi.Comments, error) {
	v, err := b.loaded(ctx, q.Target)
	if err != nil {
		return agentapi.Comments{}, err
	}
	return b.commentsOf(ctx, v, q)
}

// loaded is the video s names, no live stream, with what its site says.
func (b *agentBridge) loaded(ctx context.Context, s string) (agentVideo, error) {
	t, err := agentapi.ParseTarget(s)
	if err != nil {
		return agentVideo{}, err
	}
	v, err := b.video(ctx, t)
	if err == nil && v.Live {
		err = agentapi.NewError(agentapi.CodeUnsupported, "直播没有这个")
	}
	return v, err
}

func (b *agentBridge) commentsOf(ctx context.Context, v agentVideo, q agentapi.CommentsQuery) (agentapi.Comments, error) {
	out := agentapi.Comments{Schema: agentapi.CommentsSchema, Target: v.wire(), Sort: q.Sort, Items: []agentapi.Comment{}}
	if v.Live {
		return out, agentapi.NewError(agentapi.CodeUnsupported, "直播没有评论区")
	}
	if v.Target.Source == hub.YouTube {
		return b.ytComments(ctx, v, q, out)
	}
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return out, err
	}
	dur := v.Duration.Seconds()
	mode := 3
	if q.Sort == agentapi.SortNew {
		mode = 2
	}
	wire := func(c bili.Comment) agentapi.Comment {
		return agentapi.Comment{
			ID: strconv.FormatInt(c.RPID, 10), Author: c.Author, Text: c.Content, Likes: c.Likes, At: agentTime(c.Created), Pinned: c.Pinned,
			ReplyTo: c.ReplyTo, ReplyCount: c.ReplyCount, Timestamps: agentapi.Timestamps(c.Content, dur),
		}
	}
	seen := map[int64]bool{} // a pinned one comes in its place too
	offset := ""
	for len(out.Items) < q.Top {
		page, _, err := agentFetch(ctx, &b.biliSite, fmt.Sprintf("comments %d %d %s", v.AID, mode, offset), false, func(ctx context.Context) (bili.CommentPage, error) {
			return svc.Comments(ctx, v.AID, offset, mode)
		})
		if err != nil {
			if len(out.Items) > 0 {
				out.Note = "后面的评论没有取得：" + agentapi.AsError(err).Message
				break
			}
			return out, err
		}
		out.Total = max(out.Total, page.Total)
		if page.GuestLimited {
			out.Note = "没有登录 B站，只能看到一部分评论"
		}
		for _, c := range page.Items {
			if seen[c.RPID] || len(out.Items) == q.Top {
				continue
			}
			seen[c.RPID] = true
			w := wire(c)
			if q.Replies && c.ReplyCount > 0 {
				replies := c.PreviewReplies
				if int64(len(replies)) < c.ReplyCount {
					r, _, err := agentFetch(ctx, &b.biliSite, fmt.Sprintf("replies %d %d", v.AID, c.RPID), false, func(ctx context.Context) (bili.CommentPage, error) {
						return svc.Replies(ctx, v.AID, c.RPID, 1)
					})
					if err == nil {
						replies = r.Items
					} else {
						out.Note = "有的回复没有取得：" + agentapi.AsError(err).Message
					}
				}
				for _, r := range replies {
					w.Replies = append(w.Replies, wire(r))
				}
			}
			out.Items = append(out.Items, w)
		}
		if !page.HasMore || page.NextOffset == "" || page.NextOffset == offset || page.GuestLimited {
			break
		}
		offset = page.NextOffset
	}
	return out, nil
}

func (b *agentBridge) ytComments(ctx context.Context, v agentVideo, q agentapi.CommentsQuery, out agentapi.Comments) (agentapi.Comments, error) {
	if q.Sort == agentapi.SortNew {
		return out, agentapi.NewError(agentapi.CodeUnsupported, "YouTube 只支持默认排序")
	}
	svc, err := b.ytSvc(ctx)
	if err != nil {
		return out, err
	}
	token := v.yt.CommentsToken
	if token == "" {
		out.Note = "这个视频没有评论，或关闭了评论"
		return out, nil
	}
	fetch := func(token string) (yt.CommentPage, error) {
		p, _, err := agentFetch(ctx, &b.ytSite, "comments "+token, false, func(ctx context.Context) (yt.CommentPage, error) { return svc.Comments(ctx, token) })
		return p, err
	}
	dur := v.Duration.Seconds()
	wire := func(c yt.Comment) agentapi.Comment {
		return agentapi.Comment{
			ID: c.ID, Author: c.Author, Text: c.Text, LikesText: c.Likes, Published: c.TimeText, Pinned: c.Pinned,
			ReplyCount: int64(c.ReplyCount), Timestamps: agentapi.Timestamps(c.Text, dur),
		}
	}
	for len(out.Items) < q.Top && token != "" {
		page, err := fetch(token)
		if err != nil {
			if len(out.Items) > 0 {
				out.Note = "后面的评论没有取得：" + agentapi.AsError(err).Message
				break
			}
			return out, err
		}
		out.TotalText = cmp.Or(out.TotalText, page.TotalText)
		for _, c := range page.Items {
			if len(out.Items) == q.Top {
				break
			}
			w := wire(c)
			if q.Replies && c.ReplyToken != "" {
				r, err := fetch(c.ReplyToken)
				if err != nil {
					out.Note = "有的回复没有取得：" + agentapi.AsError(err).Message
				}
				for _, x := range r.Items {
					w.Replies = append(w.Replies, wire(x))
				}
			}
			out.Items = append(out.Items, w)
		}
		if !page.HasMore || page.Continuation == token {
			break
		}
		token = page.Continuation
	}
	return out, nil
}

func (b *agentBridge) Danmaku(ctx context.Context, q agentapi.DanmakuQuery) (agentapi.Danmaku, error) {
	asked := time.Now()
	v, err := b.loaded(ctx, q.Target)
	if err != nil {
		return agentapi.Danmaku{}, err
	}
	var from, to float64
	if q.From != "" {
		if from, err = v.seconds(q.From, asked); err != nil {
			return agentapi.Danmaku{}, err
		}
	}
	if q.To != "" {
		if to, err = v.seconds(q.To, asked); err != nil {
			return agentapi.Danmaku{}, err
		}
		if to <= from {
			return agentapi.Danmaku{}, agentapi.NewError(agentapi.CodeBadRequest, "--to 要在 --from 之后")
		}
	}
	return b.danmakuOf(ctx, v, from, to, q.Peaks, q.Limit)
}

// danmakuPart is how much of a video a request for its danmaku covers.
const danmakuPart = 360 // seconds

// danmakuOf are v's from from to to, 0 its end, limit of them at most, or
// their peaks.
func (b *agentBridge) danmakuOf(ctx context.Context, v agentVideo, from, to float64, peaks bool, limit int) (agentapi.Danmaku, error) {
	out := agentapi.Danmaku{Schema: agentapi.DanmakuSchema, Target: v.wire(), From: from, To: to}
	switch {
	case v.Target.Source != hub.Bili:
		return out, agentapi.NewError(agentapi.CodeUnsupported, "YouTube 没有弹幕")
	case v.Live:
		return out, agentapi.NewError(agentapi.CodeUnsupported, "直播弹幕还不支持")
	case v.CID <= 0:
		return out, agentapi.NewError(agentapi.CodeInternal, "没有取得这个视频的 cid")
	}
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return out, err
	}
	dur := v.Duration.Seconds()
	if to <= 0 || dur > 0 && to > dur {
		to = dur
	}
	out.To = to
	seg, ok := svc.(interface {
		DanmakuSegment(ctx context.Context, cid int64, index int) ([]bili.Danmaku, error)
	})
	var all []bili.Danmaku
	if ok {
		last := max(1, int((to+danmakuPart-1)/danmakuPart))
		for i := int(from)/danmakuPart + 1; i <= last; i++ {
			part, _, err := agentFetch(ctx, &b.biliSite, fmt.Sprintf("danmaku %d %d", v.CID, i), false, func(ctx context.Context) ([]bili.Danmaku, error) {
				return seg.DanmakuSegment(ctx, v.CID, i)
			})
			if err != nil {
				return out, err
			}
			all = append(all, part...)
		}
	} else {
		all, _, err = agentFetch(ctx, &b.biliSite, fmt.Sprintf("danmaku %d", v.CID), false, func(ctx context.Context) ([]bili.Danmaku, error) {
			return svc.Danmaku(ctx, v.CID, v.Duration)
		})
		if err != nil {
			return out, err
		}
	}
	items := []agentapi.DanmakuItem{}
	for _, d := range all {
		if at := agentSec(d.At); at >= from && (to <= 0 || at <= to) {
			items = append(items, agentapi.DanmakuItem{At: at, Text: d.Text})
		}
	}
	out.Count = len(items)
	if peaks {
		out.Peaks = agentapi.Peaks(items)
		return out, nil
	}
	if limit > 0 && len(items) > limit { // some of all the stretch, not all of its beginning
		some := make([]agentapi.DanmakuItem, limit)
		for i := range some {
			some[i] = items[i*len(items)/limit]
		}
		items = some
		out.Note = fmt.Sprintf("一共 %d 条，均匀取了 %d 条；可以用 --from、--to 或 --limit", out.Count, limit)
	}
	out.Items = items
	return out, nil
}

func (b *agentBridge) Segments(ctx context.Context, target string) (agentapi.Segments, error) {
	out := agentapi.Segments{Schema: agentapi.SegmentsSchema, Segments: []agentapi.SkipSegment{}}
	v, err := b.loaded(ctx, target)
	if err != nil {
		return out, err
	}
	out.Target = v.wire()
	if v.Target.Source != hub.Bili {
		return out, agentapi.NewError(agentapi.CodeUnsupported, "空降片段只支持 B站")
	}
	type sponsor struct {
		client *bili.SponsorClient
		server string
	}
	s, err := onUI(ctx, b.app, func() (sponsor, error) {
		if !b.app.sponsor.ready() {
			return sponsor{}, agentapi.NewError(agentapi.CodeUnsupported, "空降助手没有开启：在 Bijou 的设置里打开「B 站空降助手」并填写服务器地址")
		}
		return sponsor{b.app.ensureBili().sponsorClient(), b.app.sponsor.server}, nil
	})
	if err != nil {
		return out, err
	}
	segs, err := s.client.Segments(ctx, s.server, v.BVID)
	if err != nil {
		return out, agentapi.AsError(err)
	}
	for _, x := range segs {
		if x.CID == v.CID || x.CID == 0 && len(v.detail.Pages) <= 1 {
			out.Segments = append(out.Segments, agentapi.SkipSegment{Category: x.Category, Name: sponsorName(x.Category), Action: x.Action, Start: agentSec(x.Start), End: agentSec(x.End)})
		}
	}
	return out, nil
}
