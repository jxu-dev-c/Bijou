package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

// fakeCDN serves a few bytes of "video" at /ok/*, with Range, and 404s the
// rest: what the loopback proxy passes through for a progressive stream.
func fakeCDN(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/ok/") {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "v.mp4", time.Time{}, strings.NewReader("FAKE-VIDEO:"+r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// swap sets *p to v for the test.
func swap[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// playAndFetch plays req and reads the stream the session names.
func playAndFetch(t *testing.T, c *Core, req PlayRequest) (PlaySession, string) {
	t.Helper()
	var s PlaySession
	if code := call(t, c, "POST", "/api/v1/play", req, &s); code != http.StatusOK {
		t.Fatalf("play %s: HTTP %d", req.Source, code)
	}
	if !strings.HasPrefix(s.StreamURL, "http://127.0.0.1:") {
		t.Fatalf("streamUrl %q is not loopback", s.StreamURL)
	}
	return s, httpGet(t, s.StreamURL)
}

func httpGet(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s %s", u, resp.Status, b)
	}
	return string(b)
}

type danmakuPage struct {
	Items []DanmakuItem `json:"items"`
}

type searchPage struct {
	Sections []SearchSection `json:"sections"`
}

// --- MyBili ---

type fakeBili struct {
	bili.Service // what the test does not reach panics
	cdn          string
}

var fakeBV = "BV1xx411c7mD"

func (f *fakeBili) LoggedIn() bool               { return false }
func (f *fakeBili) CurrentAccount() bili.Account { return bili.Account{} }
func (f *fakeBili) MediaClient() *http.Client    { return nil }
func (f *fakeBili) Recommend(context.Context, int) ([]bili.Video, error) {
	return []bili.Video{{AID: 7, BVID: fakeBV, Title: "首页视频", Owner: bili.Author{MID: 9, Name: "UP"}, Duration: 700 * time.Second}}, nil
}
func (f *fakeBili) VideoDetail(_ context.Context, bvid string) (bili.VideoDetail, error) {
	return bili.VideoDetail{
		Video: bili.Video{AID: 7, BVID: bvid, Title: "首页视频", Owner: bili.Author{MID: 9, Name: "UP"}},
		Pages: []bili.Page{
			{CID: 11, Index: 1, Part: "上", Duration: 300 * time.Second, Width: 1920, Height: 1080},
			{CID: 12, Index: 2, Part: "下", Duration: 400 * time.Second, Width: 1920, Height: 1080},
		},
	}, nil
}
func (f *fakeBili) Related(context.Context, string) ([]bili.Video, error) { return nil, nil }
func (f *fakeBili) PlayerInfo(_ context.Context, _ string, cid int64) (bili.PlayerInfo, error) {
	return bili.PlayerInfo{LastPlayTime: 30 * time.Second, Subtitles: []bili.SubtitleTrack{
		{ID: 1, Lang: "ai-zh", Label: "中文（自动生成）", URL: "https://sub/zh"},
		{ID: 2, Lang: "ai-en", Label: "English", URL: "https://sub/en"},
	}}, nil
}
func (f *fakeBili) FetchSubtitle(_ context.Context, u string) ([]bili.SubtitleCue, error) {
	text := map[string]string{"https://sub/zh": "你好", "https://sub/en": "Hello"}[u]
	return []bili.SubtitleCue{{From: time.Second, To: 3 * time.Second, Text: text}}, nil
}
func (f *fakeBili) PlayURL(_ context.Context, _ string, cid int64, _ int) (bili.Playback, error) {
	return bili.Playback{
		CID: cid, Quality: 80, URL: fmt.Sprintf("%s/ok/bili-%d.mp4", f.cdn, cid), Duration: 400 * time.Second,
		AcceptQualities: []bili.QualityOption{{QN: 80, Label: "1080P 高清"}, {QN: 64, Label: "720P"}},
	}, nil
}
func (f *fakeBili) DanmakuSegment(_ context.Context, _ int64, segment int) ([]bili.Danmaku, error) {
	switch segment {
	case 1:
		return []bili.Danmaku{{At: 10 * time.Second, Mode: 1, Color: 0xFF0000, Text: "第一段"}}, nil
	case 2:
		return []bili.Danmaku{{At: 370 * time.Second, Mode: 5, Color: 0xFFFFFF, Text: "第二段"}}, nil
	default:
		return nil, nil
	}
}
func (f *fakeBili) Search(_ context.Context, _ string, page int, order bili.SearchOrder) ([]bili.Video, bool, error) {
	return []bili.Video{{BVID: fakeBV, Title: fmt.Sprintf("搜到的%s-%d", order, page)}}, page == 1, nil
}
func (f *fakeBili) SearchPGC(context.Context, string, int) ([]bili.PGCSeason, bool, error) {
	return []bili.PGCSeason{{SeasonID: 33, Title: "番剧"}}, false, nil
}

func TestBiliFeedDetailPlayDanmakuSearch(t *testing.T) {
	cdn := fakeCDN(t)
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return &fakeBili{cdn: cdn.URL} })
	c := startCore(t, Config{})

	var feed FeedPage
	call(t, c, "GET", "/api/v1/modes/bili/feed?channel=home", nil, &feed)
	if len(feed.Items) != 1 || feed.Items[0].ID != fakeBV || feed.Items[0].Aspect != Aspect16x9 {
		t.Fatalf("feed = %+v", feed.Items)
	}
	var env struct{ Error Error }
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel=dynamic", nil, &env); code != http.StatusUnauthorized || env.Error.Action != ActionLogin {
		t.Fatalf("dynamic signed out: %d %+v", code, env)
	}

	var d Detail
	call(t, c, "GET", "/api/v1/modes/bili/detail?id="+fakeBV, nil, &d)
	if len(d.Routes) != 1 || len(d.Routes[0].Episodes) != 2 || d.Routes[0].Episodes[1].Ref != 12 {
		t.Fatalf("detail routes = %+v", d.Routes)
	}

	s, body := playAndFetch(t, c, PlayRequest{Source: ModeBili, ID: fakeBV, EpisodeIndex: 1})
	if body != "FAKE-VIDEO:/ok/bili-12.mp4" {
		t.Fatalf("stream body = %q", body)
	}
	if s.StreamType != "progressive" || s.ResumePositionSec != 30 || s.CurrentEpisodeIndex != 1 || len(s.Qualities) != 2 || !s.Qualities[0].Active {
		t.Fatalf("session = %+v", s)
	}
	if !s.Danmaku.Supported || s.Danmaku.Mode != "vod" || len(s.Subtitles) != 3 || !s.Subtitles[0].Bilingual {
		t.Fatalf("danmaku/subtitles = %+v %+v", s.Danmaku, s.Subtitles)
	}
	if vtt := httpGet(t, s.Subtitles[0].URL); !strings.Contains(vtt, "你好\nHello") {
		t.Fatalf("bilingual vtt = %q", vtt)
	}

	var dm danmakuPage
	call(t, c, "GET", s.Danmaku.Endpoint+"&seg=1", nil, &dm)
	if len(dm.Items) != 1 || dm.Items[0].Text != "第二段" || dm.Items[0].Mode != 5 {
		t.Fatalf("danmaku seg 1 = %+v", dm.Items)
	}

	var sr searchPage
	call(t, c, "GET", "/api/v1/search?mode=bili&q="+url.QueryEscape("测试"), nil, &sr)
	if len(sr.Sections) != 1 || len(sr.Sections[0].Items) != 2 || sr.Sections[0].Items[0].ID != "ss33" {
		t.Fatalf("search = %+v", sr.Sections)
	}
	for _, order := range []string{"click", "pubdate", "dm"} {
		for page := 1; page <= 2; page++ {
			call(t, c, "GET", fmt.Sprintf("/api/v1/search?mode=bili&q=Go&order=%s&cursor=%d", order, page), nil, &sr)
			if len(sr.Sections) != 1 || len(sr.Sections[0].Items) != 1 || sr.Sections[0].Items[0].Title != fmt.Sprintf("搜到的%s-%d", order, page) {
				t.Fatalf("order %s page %d = %+v", order, page, sr.Sections)
			}
		}
	}
}
