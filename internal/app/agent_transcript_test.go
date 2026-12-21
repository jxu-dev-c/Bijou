package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// agentBili is a Bilibili with BV17x411w7KC, av170001, of two parts, and
// season 33 of two episodes.
func agentBili() *stubBiliService {
	s := &stubBiliService{}
	s.detailFn = func(_ context.Context, id string) (bili.VideoDetail, error) {
		if id != "av170001" && id != "BV17x411w7KC" {
			return bili.VideoDetail{}, errors.New("no " + id)
		}
		return bili.VideoDetail{
			Video: bili.Video{BVID: "BV17x411w7KC", AID: 170001, CID: 1, Title: "妖王", Owner: bili.Author{MID: 5, Name: "冰封"}, Desc: "简介",
				Duration: 10 * time.Minute, PubDate: time.Unix(1700000000, 0), Stat: bili.Stat{View: 100}},
			Pages: []bili.Page{{CID: 1, Index: 1, Part: "一", Duration: 5 * time.Minute}, {CID: 2, Index: 2, Part: "二", Duration: 5 * time.Minute}},
			Tags:  []string{"音乐"},
		}, nil
	}
	s.pgcDetailFn = func(_ context.Context, season, ep int64) (bili.PGCSeason, error) {
		return bili.PGCSeason{SeasonID: 33, Title: "番剧", Evaluate: "讲的是", Episodes: []bili.PGCEpisode{
			{EPID: 700, CID: 70, AID: 7, BVID: "BVep700", Title: "1", LongTitle: "开始", Duration: 20 * time.Minute},
			{EPID: 701, CID: 71, AID: 8, BVID: "BVep701", Title: "2", Duration: 20 * time.Minute},
		}}, nil
	}
	s.resolveFn = func(context.Context, string) (string, error) {
		return "https://www.bilibili.com/video/av170001?p=2&share=1", nil
	}
	s.playerInfoFn = func(_ context.Context, bvid string, cid int64) (bili.PlayerInfo, error) {
		return bili.PlayerInfo{
			Subtitles: []bili.SubtitleTrack{{Lang: "ai-zh", URL: bvid}},
			Chapters:  []bili.Chapter{{From: 0, To: time.Minute, Title: "头"}, {From: time.Minute, To: 5 * time.Minute, Title: "尾"}},
		}, nil
	}
	s.fetchSubtitleFn = func(_ context.Context, url string) ([]bili.SubtitleCue, error) {
		return []bili.SubtitleCue{
			{From: 10 * time.Second, To: 20 * time.Second, Text: url}, {From: 50 * time.Second, To: 62 * time.Second, Text: "跨章"},
			{From: 100 * time.Second, To: 110 * time.Second, Text: "后面"},
		}, nil
	}
	return s
}

func segTexts(t agentapi.Transcript) string {
	var out []string
	for _, s := range t.Segments {
		out = append(out, s.Text)
	}
	return strings.Join(out, " ")
}

// Every way to name a Bilibili video comes to the part or episode it plays.
func TestAgentTargets(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), &stubYTService{})
	b, ctx := &a.agent, t.Context()
	for in, want := range map[string]struct {
		target string
		cid    int64
	}{
		"bili:av170001":             {"bili:BV17x411w7KC", 1},
		"bili:av170001?p=2":         {"bili:BV17x411w7KC?p=2", 2},
		"bili:BV17x411w7KC?p=2":     {"bili:BV17x411w7KC?p=2", 2},
		"看看 https://b23.tv/abc 这个":  {"bili:BV17x411w7KC?p=2", 2},
		"bili:ep701":                {"bili:ep701", 71},
		"bili:ss33":                 {"bili:ep700", 70},
		"https://b23.tv/another?x=": {"bili:BV17x411w7KC?p=2", 2},
	} {
		tr, err := b.Transcript(ctx, agentapi.TranscriptQuery{Target: in})
		if err != nil || tr.Target.String() != want.target || tr.Target.CID != want.cid || tr.Kind != agentapi.KindAuto {
			t.Errorf("%s = %+v, %v", in, tr.Target, err)
		}
		if in == "bili:ss33" && !strings.Contains(tr.Note, "ep700") {
			t.Errorf("which episode is not told: %q", tr.Note)
		}
	}
	_, err := b.Transcript(ctx, agentapi.TranscriptQuery{Target: "bili:ep999"})
	wantCode(t, "no such episode", err, agentapi.CodeNotFound)
	_, err = b.Transcript(ctx, agentapi.TranscriptQuery{Target: "bili:live:21"})
	wantCode(t, "a live room", err, agentapi.CodeUnsupported)
}

func TestAgentTranscriptWindow(t *testing.T) {
	t.Parallel()
	a := agentWith(t, agentBili(), &stubYTService{})
	b, ctx := &a.agent, t.Context()
	for name, tc := range map[string]struct {
		q    agentapi.TranscriptQuery
		want string
	}{
		"all":           {agentapi.TranscriptQuery{}, "BV17x411w7KC 跨章 后面"},
		"around":        {agentapi.TranscriptQuery{Around: "1:30", Window: 40 * time.Second}, "后面"},
		"around at 90s": {agentapi.TranscriptQuery{Around: "0:55"}, "BV17x411w7KC 跨章"},
		"chapter":       {agentapi.TranscriptQuery{Chapter: 2}, "跨章 后面"},
		"from":          {agentapi.TranscriptQuery{From: "1:02"}, "后面"},
		"to":            {agentapi.TranscriptQuery{To: "55"}, "BV17x411w7KC 跨章"},
	} {
		tc.q.Target = "bili:BV17x411w7KC"
		if tr, err := b.Transcript(ctx, tc.q); err != nil || segTexts(tr) != tc.want {
			t.Errorf("%s = %q, %v, want %q", name, segTexts(tr), err, tc.want)
		}
	}
	for name, q := range map[string]agentapi.TranscriptQuery{
		"now of what does not play": {Around: "now"},
		"no such chapter":           {Chapter: 3},
		"backwards":                 {From: "2:00", To: "1:00"},
		"past the end":              {From: "9:00"},
	} {
		q.Target = "bili:BV17x411w7KC"
		_, err := b.Transcript(ctx, q)
		wantCode(t, name, err, agentapi.CodeBadRequest)
	}
	n, err := b.NoteAdd(ctx, agentapi.NoteAdd{Text: "x", Target: "bili:BV17x411w7KC", At: "0:55", Quote: "20s"})
	if err != nil || n.Note.Quote != "跨章" {
		t.Fatalf("note = %+v, %v", n.Note, err)
	}
}

func TestAgentVideoInfo(t *testing.T) {
	t.Parallel()
	ysvc := &stubYTService{
		watchDetailFn: func(context.Context, string, string, bool) (yt.VideoDetail, error) {
			return yt.VideoDetail{Video: yt.Video{ID: "dQw4w9WgXcQ", Title: "Rick", Author: "RickAstley", ViewText: "17亿次观看"}, FullDescription: "全文",
				LikesText: "1800万", Chapters: []yt.Chapter{{Title: "a"}, {Title: "b", StartSec: 60}}}, nil
		},
		watchFn: func(context.Context, string) (*yt.WatchSession, error) {
			return &yt.WatchSession{Detail: yt.VideoDetail{Video: yt.Video{DurationSec: 212}}}, nil
		},
	}
	a := agentWith(t, agentBili(), ysvc)
	b, ctx := &a.agent, t.Context()
	v, err := b.VideoInfo(ctx, "youtube:dQw4w9WgXcQ")
	if err != nil || v.Title != "Rick" || v.Description != "全文" || v.Stats.ViewsText != "17亿次观看" || v.DurationSec != 212 ||
		len(v.Chapters) != 2 || v.Chapters[0].End != 60 || v.Chapters[1].End != 212 {
		t.Fatalf("youtube = %+v, %v", v, err)
	}
	v, err = b.VideoInfo(ctx, "bili:BV17x411w7KC?p=2")
	if err != nil || v.PartTitle != "二" || len(v.Parts) != 2 || v.Parts[1].Target != "bili:BV17x411w7KC?p=2" || v.Stats.Views != 100 || v.Tags[0] != "音乐" || v.AuthorID != "5" || len(v.Chapters) != 2 {
		t.Fatalf("bili = %+v, %v", v, err)
	}
	v, err = b.VideoInfo(ctx, "bili:ep701")
	if err != nil || v.Season == nil || len(v.Season.Episodes) != 2 || v.EpID != 701 || v.Page != 2 || v.Description != "讲的是" || v.Stats != nil {
		t.Fatalf("episode = %+v, %v", v, err)
	}
	if out, _ := json.Marshal(v); !strings.Contains(string(out), `"target":"bili:ep700"`) {
		t.Fatalf("%s", out)
	}
}

// What the AI subtitles heard of the video playing stands in where its site
// has none, and says it is a part.
func TestAgentAISubTranscript(t *testing.T) {
	t.Parallel()
	ysvc := &stubYTService{watchFn: func(context.Context, string) (*yt.WatchSession, error) { return &yt.WatchSession{}, nil }}
	a := agentWith(t, agentBili(), ysvc)
	a.aiSub.session = heardSession{}
	a.aiSub.activeKey = "yt:dQw4w9WgXcQ"
	b, ctx := &a.agent, t.Context()
	tr, err := b.Transcript(ctx, agentapi.TranscriptQuery{Target: "youtube:dQw4w9WgXcQ"})
	if err != nil || tr.Kind != agentapi.KindAISub || tr.Complete || tr.Lang != "en" || len(tr.Coverage) != 1 || tr.Coverage[0] != [2]float64{0, 30} || tr.Segments[0].Translated != "你好" {
		t.Fatalf("Transcript = %+v, %v", tr, err)
	}
	_, err = b.Transcript(ctx, agentapi.TranscriptQuery{Target: "youtube:aaaaaaaaaaa"})
	wantCode(t, "another video", err, agentapi.CodeNoTranscript)
	list, err := b.TranscriptTracks(ctx, "youtube:dQw4w9WgXcQ")
	if err != nil || len(list.Tracks) != 1 || list.Target.Source != hub.YouTube {
		t.Fatalf("Tracks = %+v, %v", list, err)
	}
}

type heardSession struct{ aisub.Session }

func (heardSession) Cues() []aisub.Cue {
	return []aisub.Cue{{Start: time.Second, End: 2 * time.Second, Text: "hello", Translated: "你好"}}
}
func (heardSession) Snapshot(time.Duration) (aisub.Status, aisub.Cue, bool) {
	return aisub.Status{DetectedLang: "english"}, aisub.Cue{}, false
}
func (heardSession) Coverage() []aisub.Range { return []aisub.Range{{End: 30 * time.Second}} }
