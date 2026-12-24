package agentapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// --max-chars takes from the whole package: the description first, then the
// chapters, what --with added, and the transcript last, about where the
// video plays.
func TestContextFit(t *testing.T) {
	full := func() (Context, Transcript) {
		c := Context{Schema: ContextSchema, Video: VideoInfo{Title: "标题", Description: strings.Repeat("简", 3000)}, Danmaku: &Danmaku{}, Comments: &Comments{}}
		tr := Transcript{Lang: "zh", Kind: KindManual}
		for i := range 40 {
			at := float64(i * 10)
			c.Video.Chapters = append(c.Video.Chapters, NowChapter{Index: i + 1, Title: fmt.Sprintf("第%d章", i+1), Start: at, End: at + 10})
			c.Danmaku.Items = append(c.Danmaku.Items, DanmakuItem{At: at, Text: "弹幕"})
			c.Comments.Items = append(c.Comments.Items, Comment{ID: fmt.Sprint(i), Text: "一条评论"})
			tr.Segments = append(tr.Segments, Segment{Start: at, End: at + 10, Text: fmt.Sprintf("第%d句话\"引号\"", i)})
		}
		c.SetTranscript(tr)
		return c, tr
	}
	c, tr := full()
	c.Fit(0, &tr, 200)
	if n := len([]rune(c.Video.Description)); n != contextDescription || len(c.Trimmed) != 0 || len(c.Video.Chapters) != 40 {
		t.Fatalf("without a budget: %d characters of description, %v", n, c.Trimmed)
	}
	all := c.size()
	order := []string{"description", "chapters", "danmaku", "comments", "transcript"}
	last := 0
	for budget := all - 10; budget > 700; budget -= 97 {
		c, tr := full()
		c.Fit(budget, &tr, 200)
		if n := c.size(); n > budget {
			t.Fatalf("%d characters of %d; %v", n, budget, c.Trimmed)
		}
		if !slices.Equal(c.Trimmed, order[:len(c.Trimmed)]) || len(c.Trimmed) < last {
			t.Fatalf("budget %d trimmed %v", budget, c.Trimmed)
		}
		last = len(c.Trimmed)
		if len(c.Trimmed) > 1 && c.Video.Description != "" || len(c.Trimmed) > 2 && len(c.Video.Chapters) > 0 {
			t.Fatalf("budget %d: %v before what goes first is gone", budget, c.Trimmed)
		}
		if n := len(c.Video.Chapters); n > 0 && (c.Video.Chapters[0].Start > 200 || c.Video.Chapters[n-1].End < 200) {
			t.Fatalf("budget %d keeps the wrong chapters: %+v", budget, c.Video.Chapters)
		}
		if !strings.Contains(c.Transcript.Text, "第20句") && !strings.Contains(c.Transcript.Text, "第19句") {
			t.Fatalf("budget %d lost what is said now: %q", budget, c.Transcript.Text)
		}
	}
	if last != len(order) {
		t.Fatalf("never trimmed all: %d", last)
	}
	c, tr = full()
	c.Fit(10, &tr, 200) // cannot be, and does not loop
	if c.Video.Title == "" {
		t.Fatal("lost the title")
	}
}

func TestParseContextQuery(t *testing.T) {
	q, err := ParseContextQuery(ContextQuery{Target: "main", Window: DefaultContextWindow, With: []string{WithDanmaku, WithComments}, MaxChars: 9}.Values())
	if err != nil || q.Target != "main" || q.Window != DefaultContextWindow || len(q.With) != 2 || q.MaxChars != 9 {
		t.Fatalf("%+v, %v", q, err)
	}
	if q, err := ParseContextQuery(nil); err != nil || q.Window != DefaultContextWindow {
		t.Fatalf("%+v, %v", q, err)
	}
	if _, err := ParseContextQuery(map[string][]string{"with": {"likes"}}); Code(err) != CodeBadRequest {
		t.Fatalf("--with likes: %v", err)
	}
}

// What a text names without asking anyone, and what only the app can tell.
func TestResolveText(t *testing.T) {
	const yt = "dQw4w9WgXcQ"
	for in, want := range map[string]struct {
		name string
		at   float64
	}{
		"https://www.youtube.com/watch?v=" + yt + "&t=754s":     {"youtube:" + yt, 754},
		"https://youtu.be/" + yt + "?t=1h2m3s":                  {"youtube:" + yt, 3723},
		"https://www.youtube.com/shorts/" + yt:                  {"youtube:" + yt, 0},
		"https://www.youtube.com/live/" + yt + "?feature=share": {"youtube:" + yt, 0},
		"youtube:" + yt:         {"youtube:" + yt, 0},
		"BV17x411w7KC":          {"bili:BV17x411w7KC", 0},
		"bili:BV17x411w7KC?p=2": {"bili:BV17x411w7KC?p=2", 0},
		"https://www.bilibili.com/video/BV17x411w7KC/?p=3&t=12.5":      {"bili:BV17x411w7KC?p=3", 12.5},
		"https://www.bilibili.com/bangumi/play/ep700":                  {"bili:ep700", 0},
		"https://www.bilibili.com/bangumi/play/ss33?from=x":            {"bili:ss33", 0},
		"https://live.bilibili.com/21?t=-5":                            {"bili:live:21", 0},
		"【标题】 https://www.bilibili.com/video/BV17x411w7KC?t=nope，复制打开": {"bili:BV17x411w7KC", 0},
	} {
		r, err := ResolveText(in)
		if err != nil || r.Name != want.name || r.At != want.at || r.Live || r.URL != r.Target.AppLink(want.at) {
			t.Errorf("%s = %+v, %v", in, r, err)
		}
	}
	for in, code := range map[string]string{
		"av170001": CodeAppNotRunning,
		"https://www.bilibili.com/video/av170001":    CodeAppNotRunning,
		"看看 https://b23.tv/abc 这个":                   CodeAppNotRunning,
		"bijou://open?src=bili&id=BV17x411w7KC&t=-1": CodeBadRequest,
		"https://vimeo.com/1":                        CodeBadRequest,
		"https://www.douyin.com/video/7":             CodeBadRequest,
		"随便一句话":                                      CodeBadRequest,
		"focus":                                      CodeBadRequest,
		"":                                           CodeBadRequest,
	} {
		if _, err := ResolveText(in); Code(err) != code || err == nil {
			t.Errorf("%q: %v, want %s", in, err, code)
		}
	}
	if (Target{Source: hub.YouTube, ID: yt}).Concrete() != true {
		t.Error("concrete")
	}
}
