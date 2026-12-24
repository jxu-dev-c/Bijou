package main

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

type contextApp struct {
	app
	context  agentapi.ContextQuery
	search   agentapi.ListQuery
	frame    agentapi.FrameQuery
	comments agentapi.CommentsQuery
	danmaku  agentapi.DanmakuQuery
}

func (a *contextApp) Context(_ context.Context, q agentapi.ContextQuery) (agentapi.Context, error) {
	a.context = q
	pos := 754.0
	c := agentapi.Context{Schema: agentapi.ContextSchema, Video: agentapi.VideoInfo{Title: "标题"},
		Player: &agentapi.PlayerSnapshot{Slot: agentapi.SlotMain, Title: "标题", PositionSec: &pos, Paused: true}}
	if q.Target == "pip" {
		err := agentapi.NewError(agentapi.CodeNotFound, "没有")
		err.LastFocused = &agentapi.LastFocused{Title: "上次的"}
		return c, err
	}
	c.SetTranscript(agentapi.Transcript{Lang: "zh", Kind: agentapi.KindManual, Segments: []agentapi.Segment{{Start: 754, Text: "一句"}}})
	c.Comments = &agentapi.Comments{Items: []agentapi.Comment{{Author: "阿三", Text: "好\n看"}}}
	c.DanmakuError = agentapi.NewError(agentapi.CodeUnsupported, "YouTube 没有弹幕")
	return c, nil
}

func (a *contextApp) Resolve(_ context.Context, s string) (agentapi.Resolved, error) {
	return agentapi.Resolved{Schema: agentapi.ResolveSchema, Live: true, Name: "bili:BV17x411w7KC", Title: s}, nil
}

func (a *contextApp) Search(_ context.Context, s string, q agentapi.ListQuery) (agentapi.SearchResults, error) {
	a.search = q
	return agentapi.SearchResults{Schema: agentapi.SearchSchema, Query: s, Groups: []agentapi.SearchGroup{
		{Source: hub.Bili, Items: []agentapi.Item{agentapi.ItemOf(hub.Item{Source: hub.Bili, ID: "BV17x411w7KC", Title: s})}},
		{Source: hub.YouTube, Error: agentapi.NewError(agentapi.CodeInternal, "请求超时")}}}, nil
}

func (a *contextApp) Frame(_ context.Context, q agentapi.FrameQuery) (agentapi.Frame, error) {
	a.frame = q
	return agentapi.Frame{Schema: agentapi.FrameSchema, Title: "标题", Width: 2, Height: 1, PNG: []byte("PNG")}, nil
}

func (a *contextApp) Comments(_ context.Context, q agentapi.CommentsQuery) (agentapi.Comments, error) {
	a.comments = q
	at := time.Date(2026, 12, 13, 20, 15, 0, 0, time.Local)
	return agentapi.Comments{Schema: agentapi.CommentsSchema, Note: "只有一部分", Items: []agentapi.Comment{{Author: "阿三", Text: "3:21 笑死", Likes: 9, At: &at, Pinned: true, Replies: []agentapi.Comment{{Text: "同意"}}}}}, nil
}

func (a *contextApp) Danmaku(_ context.Context, q agentapi.DanmakuQuery) (agentapi.Danmaku, error) {
	a.danmaku = q
	return agentapi.Danmaku{Schema: agentapi.DanmakuSchema, Peaks: []agentapi.DanmakuPeak{{Start: 60, End: 70, Count: 9, Samples: []string{"一", "二"}}}}, nil
}

func (a *contextApp) Segments(context.Context, string) (agentapi.Segments, error) {
	return agentapi.Segments{}, agentapi.NewError(agentapi.CodeUnsupported, "没有开启")
}

func TestContextCommands(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	p := &contextApp{app: app{st: agentapi.Status{AgentRead: true}}}
	do := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		errOut.Reset()
		if code := run(args, c); code != want {
			t.Fatalf("%q: exit %d, want %d; %s %s", args, code, want, out, errOut)
		}
		return out.String()
	}
	do(exitDisabled, "resolve", "BV17x411w7KC") // the read switch holds with the app not running, too
	if err := os.WriteFile(c.paths.Settings, []byte(`{"agentRead":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"context"}, {"search", "x"}, {"frame"}, {"comments"}, {"danmaku"}, {"segments"}, {"resolve", "https://b23.tv/x"}, {"resolve", "av170001"}} {
		do(exitNotRunning, args...)
	}
	do(exitOK, "resolve", "看 https://www.bilibili.com/video/BV17x411w7KC?p=2&t=9 这个")
	if r := decode[agentapi.Resolved](t, out); r.Live || r.Name != "bili:BV17x411w7KC?p=2" || r.At != 9 || r.URL != "bijou://open?src=bili&id=BV17x411w7KC&p=2&t=9" {
		t.Fatalf("offline = %+v", r)
	}
	do(exitUsage, "resolve", "https://vimeo.com/1")
	do(exitUsage, "resolve")

	serveApp(t, c, p)
	if s := do(exitOK, "context", "--window", "60s", "--with", "comments,danmaku", "--max-chars", "4000", "--format", "text"); !strings.Contains(s, "[12:34] 一句") ||
		!strings.Contains(s, "好 看") || !strings.Contains(s, "没有弹幕") {
		t.Fatalf("context as text: %s", s)
	}
	if q := p.context; q.Window != time.Minute || q.MaxChars != 4000 || !slices.Equal(q.With, []string{"comments", "danmaku"}) {
		t.Fatalf("asked %+v", q)
	}
	if s := do(exitError, "context", "--target", "pip"); !strings.Contains(s, "上次的") {
		t.Fatalf("lastFocused is lost: %s", s)
	}
	do(exitUsage, "context", "--with", "likes")
	do(exitUsage, "context", "--target", "nope")
	if s := do(exitOK, "resolve", "https://b23.tv/x"); !strings.Contains(s, `"live":true`) {
		t.Fatalf("resolve = %s", s)
	}
	if s := do(exitOK, "search", "流浪 地球", "--source", "bili", "--limit", "3", "--format", "text"); !strings.Contains(s, "流浪 地球") ||
		!strings.Contains(s, "bijou://open?src=bili&id=BV17x411w7KC") || !strings.Contains(errOut.String(), "请求超时") {
		t.Fatalf("search = %s %s", s, errOut)
	}
	if p.search.Limit != 3 || !slices.Equal(p.search.Sources, []hub.Source{hub.Bili}) {
		t.Fatalf("asked %+v", p.search)
	}
	do(exitUsage, "search")

	do(exitOK, "frame")
	if f := decode[agentapi.Frame](t, out); string(f.PNG) != "PNG" || p.frame.MaxWidth != agentapi.DefaultFrameWidth || !strings.Contains(out.String(), base64.StdEncoding.EncodeToString([]byte("PNG"))) {
		t.Fatalf("frame = %+v, asked %+v", f, p.frame)
	}
	file := filepath.Join(t.TempDir(), "a.png")
	do(exitOK, "frame", "--ui", "--max-width", "640", "--out", file)
	if f := decode[agentapi.Frame](t, out); f.PNG != nil || f.Path != file || !p.frame.UI || p.frame.MaxWidth != 640 {
		t.Fatalf("frame = %+v, asked %+v", f, p.frame)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "PNG" {
		t.Fatalf("file = %q, %v", b, err)
	}
	if s := do(exitOK, "frame", "--out", "-"); s != "PNG" {
		t.Fatalf("to stdout = %q", s)
	}

	if s := do(exitOK, "comments", "--top", "5", "--sort", "new", "--replies", "--format", "text"); s != "阿三  2026-12-13 20:15  赞 9  置顶\n  3:21 笑死\n      同意\n" || !strings.Contains(errOut.String(), "只有一部分") {
		t.Fatalf("comments = %q", s)
	}
	if q := p.comments; q.Top != 5 || q.Sort != agentapi.SortNew || !q.Replies {
		t.Fatalf("asked %+v", q)
	}
	do(exitUsage, "comments", "--sort", "old")
	if s := do(exitOK, "danmaku", "--from", "-30s", "--peaks", "--format", "text"); s != "1:00–1:10\t9 条\t一 / 二\n" {
		t.Fatalf("danmaku = %q", s)
	}
	if q := p.danmaku; q.From != "-30s" || !q.Peaks || q.Limit != agentapi.DefaultDanmaku {
		t.Fatalf("asked %+v", q)
	}
	do(exitUsage, "danmaku", "--to", "soon")
	do(exitUnsupported, "segments")
}
