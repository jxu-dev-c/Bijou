package agentapi

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func someTranscript() Transcript {
	return Transcript{Target: VideoTarget{Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}, Title: "标题", Segments: []Segment{
		{Start: 0, End: 10, Text: "零"}, {Start: 10, End: 20, Text: "一\n行"}, {Start: 20, End: 30, Text: "<二>", Translated: "two"},
		{Start: 30, End: 40, Text: "三"}, {Start: 3700.5, End: 3702, Text: "末"},
	}}
}

func texts(t Transcript) string {
	var out []string
	for _, s := range t.Segments {
		out = append(out, strings.Join(strings.Fields(s.Text), ""))
	}
	return strings.Join(out, " ")
}

// A stretch keeps the segments its ends fall in whole.
func TestTranscriptCut(t *testing.T) {
	for _, tc := range []struct {
		from, to float64
		want     string
	}{{15, 25, "一行 <二>"}, {20, 30, "<二>"}, {25, 0, "<二> 三 末"}, {0, 5, "零"}, {50, 60, ""}, {20, 20, "<二>"}} {
		tr := someTranscript()
		tr.Cut(tc.from, tc.to)
		if got := texts(tr); got != tc.want || tr.Segments == nil {
			t.Errorf("%v to %v = %q, want %q", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestTranscriptTrim(t *testing.T) {
	for _, tc := range []struct {
		chars  int
		center float64
		want   string
		cut    bool
	}{{0, 0, "零 一行 <二> 三 末", false}, {1000, 0, "零 一行 <二> 三 末", false}, {30, 15, "一行 <二>", true}, {40, 25, "一行 <二> 三", true}, {11, 35, "三", true}, {5, 0, "…", true}} {
		tr := someTranscript()
		tr.Trim(tc.chars, tc.center)
		if got := texts(tr); got != tc.want || tr.Truncated != tc.cut {
			t.Errorf("%d about %v = %q (%v), want %q", tc.chars, tc.center, got, tr.Truncated, tc.want)
		}
		if n := len([]rune(tr.Text("txt"))); tc.chars > 10 && n > tc.chars {
			t.Errorf("%d about %v holds %d", tc.chars, tc.center, n)
		}
	}
}

func TestTranscriptText(t *testing.T) {
	tr := someTranscript()
	tr.Segments = tr.Segments[2:]
	for format, want := range map[string]string{
		"txt": "[0:20] <二> / two\n[0:30] 三\n[1:01:40] 末\n",
		"srt": "1\n00:00:20,000 --> 00:00:30,000\n<二>\ntwo\n\n2\n00:00:30,000 --> 00:00:40,000\n三\n\n3\n01:01:40,500 --> 01:01:42,000\n末\n\n",
		"vtt": "WEBVTT\n\n00:00:20.000 --> 00:00:30.000\n&lt;二&gt;\ntwo\n\n00:00:30.000 --> 00:00:40.000\n三\n\n01:01:40.500 --> 01:01:42.000\n末\n\n",
		"md": "## [标题](bijou://open?src=youtube&id=dQw4w9WgXcQ)\n\n[0:20](bijou://open?src=youtube&id=dQw4w9WgXcQ&t=20) <二> / two\n" +
			"\n[0:30](bijou://open?src=youtube&id=dQw4w9WgXcQ&t=30) 三\n\n[1:01:40](bijou://open?src=youtube&id=dQw4w9WgXcQ&t=3700) 末\n",
	} {
		if got := tr.Text(format); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", format, got, want)
		}
	}
}

func TestTranscriptQuery(t *testing.T) {
	q := TranscriptQuery{Target: "main", Lang: "en", Kind: "auto", Around: "now", Window: 2 * time.Minute, MaxChars: 9, Refresh: true}
	if got, err := ParseTranscriptQuery(q.Values()); err != nil || !reflect.DeepEqual(got, q) {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, s := range []string{"kind=x", "kind=translated", "around=1:00&chapter=2", "window=5s", "around=x", "chapter=-1", "from=1&around=2", "around=1&window=0s"} {
		v, _ := url.ParseQuery(s)
		if _, err := ParseTranscriptQuery(v); Code(err) != CodeBadRequest || err == nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}
