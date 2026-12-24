package app

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

const ytTestID = "dQw4w9WgXcQ"

// agentYT is a YouTube with one video, its comments and an English track.
func agentYT() *stubYTService {
	return &stubYTService{
		watchDetailFn: func(context.Context, string, string, bool) (yt.VideoDetail, error) {
			return yt.VideoDetail{Video: yt.Video{ID: ytTestID, Title: "Rick", Author: "RickAstley", DurationSec: 212}, FullDescription: strings.Repeat("长", 900),
				Chapters: []yt.Chapter{{Title: "a"}, {Title: "b", StartSec: 60}}, CommentsToken: "c1"}, nil
		},
		commentsFn: func(_ context.Context, token string) (yt.CommentPage, error) {
			switch token {
			case "c1":
				return yt.CommentPage{TotalText: "1.2万", HasMore: true, Continuation: "c2", Items: []yt.Comment{
					{ID: "a", Author: "@jo", Text: "1:05 lol", Likes: "1.2万", TimeText: "1年前", Pinned: true, ReplyCount: 1, ReplyToken: "r1"}, {ID: "b", Text: "9:59"}}}, nil
			case "c2":
				return yt.CommentPage{Items: []yt.Comment{{ID: "c", Text: "last"}}}, nil
			case "r1":
				return yt.CommentPage{Items: []yt.Comment{{ID: "a1", Text: "yes"}}}, nil
			}
			return yt.CommentPage{}, errors.New("no " + token)
		},
	}
}

// onAppUI has fn change a, which then tells the agent.
func onAppUI(t *testing.T, a *app, fn func()) {
	t.Helper()
	if _, err := onUI(t.Context(), a, func() (struct{}, error) {
		fn()
		a.agentSeen.last = agentapi.NowPlaying{}
		a.publishNow()
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentContext(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), agentYT())
	b, ctx := &a.agent, t.Context()
	_, err := b.Context(ctx, agentapi.ContextQuery{})
	wantCode(t, "nothing plays", err, agentapi.CodeNotFound)

	// What does not play has no place in it to tell of.
	c, err := b.Context(ctx, agentapi.ContextQuery{Target: "bili:BV17x411w7KC?p=2", Window: time.Minute})
	if err != nil || c.Player != nil || c.Transcript != nil || c.TranscriptError != nil || c.Note == "" ||
		c.Video.URL != "bijou://open?src=bili&id=BV17x411w7KC&p=2" ||
		c.Video.Title != "妖王" || c.Video.PartTitle != "二" || len(c.Video.Parts) != 0 || len(c.Video.Tags) != 1 || len(c.Video.Chapters) != 2 {
		t.Fatalf("not playing = %+v, %v", c, err)
	}

	onAppUI(t, a, func() {
		yp, vp := playYT(a, ytTestID)
		yp.detail.CommentsToken = "c1"
		vp.setPos(61 * time.Second)
		a.mode = modeYouTube
	})
	// Its transcript fails, and nothing else.
	c, err = b.Context(ctx, agentapi.ContextQuery{Window: time.Minute, With: []string{agentapi.WithComments, agentapi.WithDanmaku}})
	if err != nil || c.Player == nil || c.Player.Slot != agentapi.SlotMain || c.Transcript != nil || c.TranscriptError == nil {
		t.Fatalf("playing = %+v, %v", c, err)
	}
	if c.Video.URL != "bijou://open?src=youtube&id=dQw4w9WgXcQ" || c.Player.URL != "bijou://open?src=youtube&id=dQw4w9WgXcQ&t=61" {
		t.Errorf("video and player links = %q, %q", c.Video.URL, c.Player.URL)
	}
	if n := len([]rune(c.Video.Description)); n != 500 || len(c.Video.Chapters) != 2 {
		t.Errorf("video = %d characters, %+v", n, c.Video.Chapters)
	}
	if c.Comments == nil || len(c.Comments.Items) != 3 || c.DanmakuError == nil || c.DanmakuError.Code != agentapi.CodeUnsupported {
		t.Errorf("with = %+v, %+v", c.Comments, c.DanmakuError)
	}
	out, _ := json.Marshal(c)
	leaktest.Check(t, "context", out)
	if !strings.Contains(string(out), `"transcript":null`) {
		t.Errorf("transcript is not null: %s", out)
	}
	c, err = b.Context(ctx, agentapi.ContextQuery{MaxChars: 1500})
	if out, _ := json.Marshal(c); err != nil || len([]rune(string(out))) > 1500 || !slices.Contains(c.Trimmed, "description") {
		t.Errorf("%d characters of 1500, trimmed %v, %v", len([]rune(string(out))), c.Trimmed, err)
	}
}

// A Bilibili video that plays has its words about where it does, and what
// the site fails to say leaves the rest.
func TestAgentContextPlayingBili(t *testing.T) {
	t.Parallel()
	bsvc := agentBili()
	a := agentWith(t, bsvc, agentYT())
	b, ctx := &a.agent, t.Context()
	bsvc.danmakuFn = func(_ context.Context, cid int64, _ time.Duration) ([]bili.Danmaku, error) {
		return []bili.Danmaku{{At: 20 * time.Second, Text: "早"}, {At: 54 * time.Second, Text: "这里"}}, nil
	}
	detail, _ := bsvc.detailFn(ctx, "BV17x411w7KC")
	onAppUI(t, a, func() {
		vp := &fakeVideoPlayer{playing: true, dur: 5 * time.Minute}
		vp.setPos(55 * time.Second)
		bp := &biliPlayer{video: detail.Video, detail: detail, partIdx: 1}
		bp.pl.vp = vp
		ba := a.ensureBili()
		ba.player = bp
		ba.stack = append(ba.stack, &biliPage{kind: biliPagePlayer, video: detail.Video})
	})
	c, err := b.Context(ctx, agentapi.ContextQuery{Window: 40 * time.Second, With: []string{agentapi.WithDanmaku}})
	if err != nil || c.Player == nil || c.Transcript == nil || c.Transcript.Text != "[0:50] 跨章\n" || c.Transcript.Kind != agentapi.KindAuto {
		t.Fatalf("context = %+v, transcript %+v %v, %v", c, c.Transcript, c.TranscriptError, err)
	}
	if c.Video.Target.CID != 2 || c.Danmaku == nil || len(c.Danmaku.Items) != 1 || c.Danmaku.Items[0].Text != "这里" {
		t.Fatalf("video %+v, danmaku %+v", c.Video.Target, c.Danmaku)
	}
	a2 := agentWith(t, &stubBiliService{detailFn: func(context.Context, string) (bili.VideoDetail, error) {
		return bili.VideoDetail{}, errors.New("down")
	}}, agentYT())
	_, err = a2.agent.Context(ctx, agentapi.ContextQuery{Target: "bili:BV17x411w7KC"})
	wantCode(t, "no metadata of what does not play", err, agentapi.CodeInternal)
}

func TestAgentResolve(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), agentYT())
	b, ctx := &a.agent, t.Context()
	for in, want := range map[string][2]string{
		"av170001":                     {"bili:BV17x411w7KC", "妖王"},
		"看 https://b23.tv/abc":         {"bili:BV17x411w7KC?p=2", "妖王"},
		"https://youtu.be/" + ytTestID: {"youtube:" + ytTestID, "Rick"},
		"bili:ss33":                    {"bili:ep700", "番剧"},
		"https://www.bilibili.com/bangumi/play/ep701": {"bili:ep701", "番剧"},
	} {
		if r, err := b.Resolve(ctx, in); err != nil || !r.Live || r.Name != want[0] || r.Title != want[1] || r.URL != r.Target.AppLink(r.At) {
			t.Errorf("%s = %+v, %v", in, r, err)
		}
	}
	_, err := b.Resolve(ctx, "main")
	wantCode(t, "a slot", err, agentapi.CodeBadRequest)
	_, err = b.Resolve(ctx, "https://vimeo.com/1")
	wantCode(t, "another site", err, agentapi.CodeBadRequest)
}

// One site failing leaves the other's results, and what the agent looks for
// is not what the user did.
func TestAgentSearch(t *testing.T) {
	t.Parallel()
	bsvc, ysvc := agentBili(), agentYT()
	bsvc.searchFn = func(_ context.Context, q string, _ int, _ bili.SearchOrder) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BV17x411w7KC", Title: q, Duration: time.Minute}, {BVID: "BV27x411w7KC", Title: "二", Duration: time.Minute}}, true, nil
	}
	ysvc.searchFn = func(context.Context, string, string) (yt.FeedPage, error) {
		return yt.FeedPage{}, errors.New(`Get "https://youtubei.googleapis.com/x?key=` + leaktest.Mark + `": EOF`)
	}
	a := agentWith(t, bsvc, ysvc)
	b, ctx := &a.agent, t.Context()
	s, err := b.Search(ctx, " 地球 ", agentapi.ListQuery{Limit: 1})
	if err != nil || s.Query != "地球" || len(s.Groups) != 2 || len(s.Groups[0].Items) != 1 || s.Groups[0].Items[0].Title != "地球" ||
		s.Groups[0].Items[0].URL != "bijou://open?src=bili&id=BV17x411w7KC" || s.Groups[1].Error == nil {
		t.Fatalf("search = %+v, %v", s, err)
	}
	out, _ := json.Marshal(s)
	leaktest.Check(t, "search", out)
	if l, err := b.Searches(ctx, agentapi.ListQuery{}); err != nil || len(l.Items) != 0 {
		t.Errorf("recent searches = %+v, %v", l, err)
	}
	if s, err := b.Search(ctx, "x", agentapi.ListQuery{Sources: []hub.Source{hub.Bili}}); err != nil || len(s.Groups) != 1 {
		t.Errorf("one source = %+v, %v", s, err)
	}
	_, err = b.Search(ctx, "x", agentapi.ListQuery{Sources: []hub.Source{hub.YouTube}})
	wantCode(t, "all failed", err, agentapi.CodeInternal)
	_, err = b.Search(ctx, " ", agentapi.ListQuery{})
	wantCode(t, "nothing", err, agentapi.CodeBadRequest)
}

func TestAgentComments(t *testing.T) {
	t.Parallel()
	bsvc := agentBili()
	var modes []int
	bsvc.commentsFn = func(_ context.Context, aid int64, offset string, mode int) (bili.CommentPage, error) {
		if aid != 170001 {
			t.Errorf("comments of %d", aid)
		}
		modes = append(modes, mode)
		if offset == "" {
			return bili.CommentPage{Total: 9, HasMore: true, NextOffset: "2", Items: []bili.Comment{
				{RPID: 1, Author: "阿三", Content: "3:21 这里笑死", Likes: 7, Created: time.Unix(1700000000, 0), Pinned: true, ReplyCount: 2, PreviewReplies: []bili.Comment{{RPID: 11, Content: "一"}}},
				{RPID: 2, Content: "二"}}}, nil
		}
		return bili.CommentPage{GuestLimited: true, HasMore: true, NextOffset: "3", Items: []bili.Comment{{RPID: 1}, {RPID: 3, Content: "三"}}}, nil
	}
	bsvc.repliesFn = func(context.Context, int64, int64, int) (bili.CommentPage, error) {
		return bili.CommentPage{Items: []bili.Comment{{RPID: 11, Content: "一"}, {RPID: 12, Content: "二", ReplyTo: "阿三"}}}, nil
	}
	a := agentWith(t, bsvc, agentYT())
	b, ctx := &a.agent, t.Context()
	c, err := b.Comments(ctx, agentapi.CommentsQuery{Target: "bili:BV17x411w7KC", Top: 5, Sort: agentapi.SortHot, Replies: true})
	if err != nil || len(c.Items) != 3 || c.Total != 9 || c.Note == "" {
		t.Fatalf("comments = %+v, %v", c, err)
	}
	if x := c.Items[0]; !x.Pinned || x.Likes != 7 || x.At == nil || !slices.Equal(x.Timestamps, []float64{201}) || len(x.Replies) != 2 || x.Replies[1].ReplyTo != "阿三" {
		t.Errorf("first = %+v", x)
	}
	if _, err := b.Comments(ctx, agentapi.CommentsQuery{Target: "bili:BV17x411w7KC", Top: 1, Sort: agentapi.SortNew}); err != nil || !slices.Equal(modes, []int{3, 3, 2}) {
		t.Errorf("modes %v, %v", modes, err)
	}
	c, err = b.Comments(ctx, agentapi.CommentsQuery{Target: "youtube:" + ytTestID, Top: 3, Sort: agentapi.SortHot, Replies: true})
	if err != nil || len(c.Items) != 3 || c.TotalText != "1.2万" || c.Items[0].LikesText != "1.2万" || c.Items[0].Published != "1年前" ||
		!slices.Equal(c.Items[0].Timestamps, []float64{65}) || len(c.Items[0].Replies) != 1 || c.Items[1].Timestamps != nil {
		t.Fatalf("youtube = %+v, %v", c, err)
	}
	_, err = b.Comments(ctx, agentapi.CommentsQuery{Target: "youtube:" + ytTestID, Top: 3, Sort: agentapi.SortNew})
	wantCode(t, "YouTube's newest", err, agentapi.CodeUnsupported)
	_, err = b.Comments(ctx, agentapi.CommentsQuery{Target: "bili:live:21", Top: 3})
	wantCode(t, "a live room's", err, agentapi.CodeUnsupported)
}

// segBili gives danmaku a segment at a time, as the client does.
type segBili struct {
	*stubBiliService
	asked []int
	cid   int64
}

func (s *segBili) DanmakuSegment(_ context.Context, cid int64, index int) ([]bili.Danmaku, error) {
	s.asked, s.cid = append(s.asked, index), cid
	start := time.Duration(index-1) * 6 * time.Minute
	return []bili.Danmaku{{At: start + time.Second, Text: "头"}, {At: start + 5*time.Minute, Text: "尾"}, {At: start + 5*time.Minute, Text: "尾"}, {At: start + 5*time.Minute, Text: "尾"}}, nil
}

func TestAgentDanmaku(t *testing.T) {
	t.Parallel()
	bsvc := &segBili{stubBiliService: agentBili()}
	a := agentWith(t, bsvc.stubBiliService, agentYT())
	a.newBiliService = func(bili.Config) bili.Service { return bsvc }
	b, ctx := &a.agent, t.Context()
	d, err := b.Danmaku(ctx, agentapi.DanmakuQuery{Target: "bili:ep701", From: "6:30", To: "11:30", Limit: 100})
	if err != nil || !slices.Equal(bsvc.asked, []int{2}) || bsvc.cid != 71 || d.Count != 3 || len(d.Items) != 3 || d.Items[0].At != 660 {
		t.Fatalf("danmaku = %+v of segments %v of %d, %v", d, bsvc.asked, bsvc.cid, err)
	}
	d, err = b.Danmaku(ctx, agentapi.DanmakuQuery{Target: "bili:ep701", Peaks: true})
	// The 4th segment's last three are past the end of its 20 minutes.
	if err != nil || len(bsvc.asked) != 4 || d.Count != 13 || d.To != 1200 || d.Items != nil || len(d.Peaks) != 3 || d.Peaks[0].Samples[0] != "尾" {
		t.Fatalf("peaks = %+v of %v, %v", d, bsvc.asked, err)
	}
	if d, err := b.Danmaku(ctx, agentapi.DanmakuQuery{Target: "bili:BV17x411w7KC?p=2", Limit: 2}); err != nil || bsvc.cid != 2 || len(d.Items) != 2 || d.Count != 4 || d.Note == "" {
		t.Fatalf("part 2 = %+v, %v", d, err)
	}
	_, err = b.Danmaku(ctx, agentapi.DanmakuQuery{Target: "youtube:" + ytTestID})
	wantCode(t, "YouTube's", err, agentapi.CodeUnsupported)
	_, err = b.Danmaku(ctx, agentapi.DanmakuQuery{Target: "bili:ep701", From: "2:00", To: "1:00"})
	wantCode(t, "backwards", err, agentapi.CodeBadRequest)
}

func TestAgentSegments(t *testing.T) {
	t.Parallel()
	const bvid = "BV17x411w7KC"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"videoID":"` + bvid + `","segments":[
			{"UUID":"a","cid":"1","category":"sponsor","actionType":"skip","segment":[60,90]},
			{"UUID":"b","cid":"2","category":"intro","actionType":"skip","segment":[0,8.5]}]}]`))
	}))
	defer srv.Close()
	a := agentWith(t, agentBili(), agentYT())
	b, ctx := &a.agent, t.Context()
	_, err := b.Segments(ctx, "bili:"+bvid)
	wantCode(t, "turned off", err, agentapi.CodeUnsupported)
	onAppUI(t, a, func() { a.sponsor = sponsorSettings{on: true, server: srv.URL} })
	s, err := b.Segments(ctx, "bili:"+bvid+"?p=2")
	if err != nil || len(s.Segments) != 1 || s.Segments[0].Category != "intro" || s.Segments[0].Name == "" || s.Segments[0].End != 8.5 {
		t.Fatalf("segments = %+v, %v", s, err)
	}
	_, err = b.Segments(ctx, "youtube:"+ytTestID)
	wantCode(t, "YouTube's", err, agentapi.CodeUnsupported)
}

func TestAgentFrame(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), agentYT())
	b, ctx := &a.agent, t.Context()
	onAppUI(t, a, func() { playYT(a, ytTestID); a.mode = modeYouTube })
	_, err := b.Frame(ctx, agentapi.FrameQuery{Target: "main", MaxWidth: 100})
	if runtime.GOOS == "darwin" {
		wantCode(t, "no picture yet", err, agentapi.CodeNotFound)
	} else {
		wantCode(t, "not on this system", err, agentapi.CodeUnsupported)
	}
	_, err = b.Frame(ctx, agentapi.FrameQuery{Target: "bili:BV17x411w7KC", UI: true})
	wantCode(t, "what does not play", err, agentapi.CodeNotFound)

	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for _, tc := range []struct{ max, w, h int }{{100, 100, 50}, {1280, 200, 100}, {0, 200, 100}} {
		raw, w, h, err := agentPNG(img, tc.max)
		if err != nil || w != tc.w || h != tc.h || !strings.HasPrefix(string(raw), "\x89PNG") {
			t.Errorf("at most %d wide: %d×%d, %v", tc.max, w, h, err)
		}
	}
}

// Pictures come where the window has them, in their own shape, black about
// them.
func TestDrawVideo(t *testing.T) {
	fill := func(w, h int, c color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := range w * h {
			img.SetRGBA(i%w, i/w, c)
		}
		return img
	}
	red, blue, black := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 0, 255}
	canvas := image.NewRGBA(image.Rect(0, 0, 400, 200)) // a 200×100 window at twice the pixels
	root := ui.Rect{W: 200, H: 100}
	left, right := ui.Rect{W: 100, H: 100}, ui.Rect{X: 100, W: 100, H: 100}
	drawVideo(canvas, fill(20, 10, red), left, left, root, false)
	drawVideo(canvas, fill(20, 10, blue), right, right, root, true)
	for _, p := range []struct {
		x, y int
		want color.RGBA
	}{{100, 100, red}, {100, 20, black}, {100, 180, black}, {198, 100, red}, {202, 100, blue}, {300, 5, blue}, {395, 195, blue}} {
		if got := canvas.RGBAAt(p.x, p.y); got != p.want {
			t.Errorf("(%d,%d) = %v, want %v", p.x, p.y, got, p.want)
		}
	}
}
