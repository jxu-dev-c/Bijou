package transcript

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

type fakeBili struct {
	bili.Service
	info  bili.PlayerInfo
	calls int
}

func (f *fakeBili) PlayerInfo(_ context.Context, bvid string, cid int64) (bili.PlayerInfo, error) {
	f.calls++
	return f.info, nil
}

func (f *fakeBili) FetchSubtitle(_ context.Context, url string) ([]bili.SubtitleCue, error) {
	f.calls++
	if url == "empty" {
		return nil, nil
	}
	return []bili.SubtitleCue{{From: time.Second, To: 3 * time.Second, Text: url}}, nil
}

type fakeYT struct {
	yt.Service
	sess    yt.WatchSession
	partial bool
	calls   int
}

func (f *fakeYT) Watch(context.Context, string) (*yt.WatchSession, error) {
	f.calls++
	s := f.sess
	return &s, nil
}

func (f *fakeYT) FetchSubtitles(context.Context, yt.SubtitleTrack) ([]yt.SubtitleCue, error) {
	panic("FetchTrack is there")
}

func (f *fakeYT) FetchTrack(_ context.Context, t yt.SubtitleTrack) ([]yt.SubtitleCue, error) {
	f.calls++
	return []yt.SubtitleCue{{Start: time.Second, End: 2 * time.Second, Text: t.BaseURL}, {Start: 4 * time.Second, End: 5 * time.Second, Text: " "}}, nil
}

func (f *fakeYT) TranslateSubtitles(_ context.Context, cues []yt.SubtitleCue, lang string) ([]yt.SubtitleCue, error) {
	out := append([]yt.SubtitleCue(nil), cues...)
	if !f.partial {
		out[0].Translated = lang + ":" + out[0].Text
	}
	return out, nil
}

func source(t *testing.T, b *fakeBili, y *fakeYT) Source {
	return Source{
		Dir:  t.TempDir(),
		Bili: func(context.Context) (bili.Service, error) { return b, nil },
		YT:   func(context.Context) (yt.Service, error) { return y, nil },
		Ask:  func(ctx context.Context, _ hub.Source, fn func(context.Context) error) error { return fn(ctx) },
	}
}

var (
	ytVideo = Video{Target: agentapi.Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}
	bvVideo = Video{Target: agentapi.Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, BVID: "BV1xx411c7mD", CID: 22, Title: "标题", Duration: time.Minute}
)

func code(t *testing.T, name string, err error, want string) {
	t.Helper()
	if err == nil || agentapi.Code(err) != want {
		t.Errorf("%s: %v, want %s", name, err, want)
	}
}

func TestChoose(t *testing.T) {
	tr := func(lang, kind string, translated bool) track {
		return track{SubtitleTrack: agentapi.SubtitleTrack{Lang: lang, Kind: kind}, machineTranslated: translated}
	}
	m, a := agentapi.KindManual, agentapi.KindAuto
	yts := []track{tr("zh-Hans", m, false), tr("en", m, false), tr("en", a, false), tr("ja", m, false)}
	bilis := []track{tr("ai-en", a, true), tr("ai-zh", a, false)}
	for name, tc := range map[string]struct {
		list       []track
		lang, kind string
		want       string
	}{
		"spoken, by a person":        {yts, "", "", "en manual"},
		"the machine's":              {yts, "", a, "en auto"},
		"a language":                 {yts, "ja", "", "ja manual"},
		"its script":                 {yts, "zh-CN", "", "zh-Hans manual"},
		"not the other script":       {yts, "zh-TW", "", ""},
		"a language by machine":      {yts, "en-US", a, "en auto"},
		"none in it":                 {yts, "fr", "", ""},
		"the first person's":         {yts[:1], "", "", "zh-Hans manual"},
		"Bilibili's original":        {bilis, "", "", "ai-zh auto"},
		"Bilibili's own translation": {bilis, "en", "", "ai-en auto"},
		"nothing":                    {nil, "", "", ""},
	} {
		got, ok := choose(tc.list, tc.lang, tc.kind)
		name2 := ""
		if ok {
			name2 = got.Lang + " " + got.Kind
		}
		if name2 != tc.want {
			t.Errorf("%s = %q, want %q", name, name2, tc.want)
		}
	}
}

func TestBili(t *testing.T) {
	t.Parallel()
	b := &fakeBili{info: bili.PlayerInfo{Subtitles: []bili.SubtitleTrack{{Lang: "ai-zh", URL: "机器"}, {Lang: "zh-CN", URL: "人工"}}}}
	s, ctx := source(t, b, nil), t.Context()
	got, err := s.Get(ctx, bvVideo, Options{})
	if err != nil || got.Kind != agentapi.KindManual || got.Segments[0] != (agentapi.Segment{Start: 1, End: 3, Text: "人工"}) ||
		!got.Complete || got.Coverage[0] != [2]float64{0, 60} || got.Target.CID != 22 || got.Target.Part != 2 || got.Schema != agentapi.TranscriptSchema {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	// Again it is on disk, for a week and for this cid only.
	calls := b.calls
	if again, err := s.Get(ctx, bvVideo, Options{}); err != nil || b.calls != calls || again.CachedAt == nil || again.Segments[0].Text != "人工" {
		t.Fatalf("again = %+v, %v, %d requests", again, err, b.calls-calls)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "bili", "BV1xx411c7mD", "2", "zh-CN.manual.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, bvVideo, Options{Refresh: true}); err != nil || b.calls == calls {
		t.Fatal("--refresh reads the disk")
	}
	calls = b.calls
	other := bvVideo
	other.CID = 23
	if _, err := s.Get(ctx, other, Options{}); err != nil || b.calls == calls {
		t.Fatal("another cid reads this one's")
	}
	if tr, err := s.Tracks(ctx, bvVideo); err != nil || len(tr) != 2 || tr[0].Kind != agentapi.KindAuto {
		t.Fatalf("Tracks = %+v, %v", tr, err)
	}
	_, err = s.Get(ctx, bvVideo, Options{Lang: "zh", Kind: agentapi.KindTranslated})
	code(t, "translating what is that language", err, agentapi.CodeBadRequest)
	_, err = s.Get(ctx, bvVideo, Options{Lang: "en", Kind: agentapi.KindTranslated})
	code(t, "translating Bilibili's", err, agentapi.CodeUnsupported)
	_, err = s.Get(ctx, bvVideo, Options{Lang: "en"})
	code(t, "a language it lacks", err, agentapi.CodeNoTranscript)
}

// Why there is none is told apart, and none comes empty.
func TestNone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	b := &fakeBili{}
	s := source(t, b, &fakeYT{sess: yt.WatchSession{PlayabilityErr: "私享视频"}})
	_, err := s.Get(ctx, bvVideo, Options{})
	code(t, "no track", err, agentapi.CodeNoTranscript)
	b.info.NeedLoginSubtitle = true
	_, err = s.Get(ctx, bvVideo, Options{})
	code(t, "signed out", err, agentapi.CodeNeedsLogin)
	b.info.Subtitles = []bili.SubtitleTrack{{Lang: "zh", URL: "empty"}}
	_, err = s.Get(ctx, bvVideo, Options{})
	code(t, "an empty file", err, agentapi.CodeNoTranscript)
	paid := bvVideo
	paid.Restricted = "充电专属"
	_, err = s.Get(ctx, paid, Options{})
	code(t, "a preview", err, agentapi.CodeRestricted)
	_, err = s.Get(ctx, Video{Target: bvVideo.Target, BVID: "BV1"}, Options{})
	code(t, "no cid", err, agentapi.CodeInternal)
	_, err = s.Get(ctx, ytVideo, Options{})
	code(t, "a private video", err, agentapi.CodeRestricted)
	_, err = s.Get(ctx, ytVideo, Options{Kind: agentapi.KindASR})
	code(t, "no ASR", err, agentapi.CodeNoTranscript)
	_, err = s.Get(ctx, ytVideo, Options{Kind: agentapi.KindAISub})
	code(t, "no AI subtitles", err, agentapi.CodeNoTranscript)

	// The app's own stand in, a whole ASR before AI subtitles' part.
	s.Live = func(context.Context, Video) (agentapi.Transcript, bool) {
		return agentapi.Transcript{Lang: "en", Complete: true, Coverage: [][2]float64{{0, 9}}, Segments: []agentapi.Segment{{End: 9, Text: "heard"}}}, true
	}
	got, err := s.Get(ctx, paid, Options{})
	if err != nil || got.Kind != agentapi.KindAISub || got.Complete || got.Title != "标题" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if err := s.SaveASR(paid, agentapi.Transcript{Lang: "zh", Complete: true, Segments: []agentapi.Segment{{End: 9, Text: "转写"}}}); err != nil {
		t.Fatal(err)
	}
	for _, o := range []Options{{}, {Kind: agentapi.KindASR}, {Lang: "zh-CN"}} {
		if got, err := s.Get(ctx, paid, o); err != nil || got.Kind != agentapi.KindASR || got.Segments[0].Text != "转写" {
			t.Fatalf("Get %+v = %+v, %v", o, got, err)
		}
	}
	if tr, err := s.Tracks(ctx, paid); err != nil || len(tr) != 3 {
		t.Fatalf("Tracks = %+v, %v", tr, err)
	}
}

func TestYouTube(t *testing.T) {
	t.Parallel()
	y := &fakeYT{sess: yt.WatchSession{Detail: yt.VideoDetail{Video: yt.Video{Title: "Rick", DurationSec: 212}},
		Subtitles: []yt.SubtitleTrack{{Lang: "en", Auto: true, BaseURL: "auto"}, {Lang: "en", BaseURL: "manual"}}}}
	s, ctx := source(t, nil, y), t.Context()
	got, err := s.Get(ctx, ytVideo, Options{})
	if err != nil || got.Title != "Rick" || got.Coverage[0][1] != 212 || len(got.Segments) != 1 || got.Segments[0].Text != "manual" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	got, err = s.Get(ctx, ytVideo, Options{Lang: "zh-CN", Kind: agentapi.KindTranslated})
	if err != nil || got.Kind != agentapi.KindTranslated || got.Lang != "zh-CN" || got.Segments[0].Text != "zh-CN:manual" {
		t.Fatalf("translated = %+v, %v", got, err)
	}
	calls := y.calls
	if _, err = s.Get(ctx, ytVideo, Options{Lang: "zh-CN", Kind: agentapi.KindTranslated}); err != nil || y.calls != calls {
		t.Fatalf("translated again: %v, %d requests", err, y.calls-calls)
	}
	y.partial = true
	if _, err = s.Get(ctx, ytVideo, Options{Lang: "fr", Kind: agentapi.KindTranslated}); err == nil {
		t.Fatal("a translation with lines missing")
	}
	y.sess.IsLive = true
	_, err = s.Get(ctx, ytVideo, Options{Refresh: true})
	code(t, "a live stream", err, agentapi.CodeUnsupported)
}
