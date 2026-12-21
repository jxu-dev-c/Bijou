package agentapi

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What there is of a video beside its words (#30): its picture, comments,
// danmaku and the segments its viewers marked.
const (
	FrameSchema    = "bijou.frame/v1"
	CommentsSchema = "bijou.comments/v1"
	DanmakuSchema  = "bijou.danmaku/v1"
	SegmentsSchema = "bijou.segments/v1"
)

// Frame is the picture a player shows, or with UI the whole window.
type Frame struct {
	Schema      string      `json:"schema"`
	Slot        string      `json:"slot"`
	Target      VideoTarget `json:"target"`
	Title       string      `json:"title,omitempty"`
	URL         string      `json:"url,omitempty"`
	PositionSec *float64    `json:"positionSec"`
	UI          bool        `json:"ui,omitempty"`
	Width       int         `json:"width"`
	Height      int         `json:"height"`
	PNG         []byte      `json:"png,omitempty"`  // base64
	Path        string      `json:"path,omitempty"` // where bijou wrote it instead
}

// DefaultFrameWidth is --max-width's.
const DefaultFrameWidth = 1280

type FrameQuery struct {
	Target   string
	MaxWidth int
	UI       bool
}

func (q FrameQuery) Values() url.Values {
	v := url.Values{"target": {q.Target}, "maxWidth": {optional(q.MaxWidth)}}
	if q.UI {
		v.Set("ui", "1")
	}
	return v
}

func ParseFrameQuery(v url.Values) (FrameQuery, error) {
	n, err := ParseLimit(v.Get("maxWidth"))
	return FrameQuery{Target: v.Get("target"), MaxWidth: cmp.Or(n, DefaultFrameWidth), UI: v.Get("ui") == "1"}, err
}

// optional is n in a request, nothing for 0.
func optional(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

type Comments struct {
	Schema    string      `json:"schema"`
	Target    VideoTarget `json:"target"`
	Sort      string      `json:"sort"`
	Total     int64       `json:"total,omitempty"`
	TotalText string      `json:"totalText,omitempty"` // YouTube's
	Items     []Comment   `json:"items"`
	Note      string      `json:"note,omitempty"`
}

// Comment has Bilibili's numbers and times, or YouTube's words for them.
type Comment struct {
	ID         string     `json:"id"`
	Author     string     `json:"author,omitempty"`
	Text       string     `json:"text"`
	Likes      int64      `json:"likes,omitempty"`
	LikesText  string     `json:"likesText,omitempty"`
	At         *time.Time `json:"at,omitempty"`
	Published  string     `json:"published,omitempty"`
	Pinned     bool       `json:"pinned,omitempty"`
	ReplyTo    string     `json:"replyTo,omitempty"`
	ReplyCount int64      `json:"replyCount,omitempty"`
	Timestamps []float64  `json:"timestamps,omitempty"` // times of the video its text names, in seconds
	Replies    []Comment  `json:"replies,omitempty"`
}

const (
	SortHot = "hot"
	SortNew = "new"

	DefaultComments = 20
	MaxComments     = 200
)

type CommentsQuery struct {
	Target  string
	Top     int
	Sort    string
	Replies bool
}

func (q CommentsQuery) Values() url.Values {
	v := url.Values{"target": {q.Target}, "top": {optional(q.Top)}, "sort": {q.Sort}}
	if q.Replies {
		v.Set("replies", "1")
	}
	return v
}

func ParseCommentsQuery(v url.Values) (CommentsQuery, error) {
	n, err := ParseLimit(v.Get("top"))
	q := CommentsQuery{Target: v.Get("target"), Top: cmp.Or(n, DefaultComments), Sort: cmp.Or(v.Get("sort"), SortHot), Replies: v.Get("replies") == "1"}
	switch {
	case err != nil:
		return q, err
	case q.Sort != SortHot && q.Sort != SortNew:
		return q, NewError(CodeBadRequest, fmt.Sprintf("--sort %q 不是 hot 或 new", q.Sort))
	case q.Top > MaxComments:
		return q, NewError(CodeBadRequest, fmt.Sprintf("--top 最多 %d", MaxComments))
	}
	return q, nil
}

var reStamp = regexp.MustCompile(`\d+(?:[:：]\d+)+`)

// Timestamps are the times of a video of length dur that text names, as
// 3:21 or 1:02:03, in seconds, each once; dur 0 is unknown.
func Timestamps(text string, dur float64) []float64 {
	var out []float64
	for _, m := range reStamp.FindAllString(text, -1) {
		m = strings.ReplaceAll(m, "：", ":")
		parts := strings.Split(m, ":")
		if len(parts[0]) > 3 || slices.ContainsFunc(parts[1:], func(p string) bool { return len(p) != 2 }) {
			continue // 16:9, 2026:12:21
		}
		if sec, ok := clock(m); ok && (dur <= 0 || sec <= dur) && !slices.Contains(out, sec) {
			out = append(out, sec)
		}
	}
	return out
}

// Danmaku is what viewers wrote over the video, or where they wrote most.
type Danmaku struct {
	Schema string        `json:"schema"`
	Target VideoTarget   `json:"target"`
	From   float64       `json:"from"`
	To     float64       `json:"to,omitempty"`
	Count  int           `json:"count"` // from From to To, those left out of Items too
	Items  []DanmakuItem `json:"items,omitzero"`
	Peaks  []DanmakuPeak `json:"peaks,omitzero"`
	Note   string        `json:"note,omitempty"`
}

type DanmakuItem struct {
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

// DanmakuPeak is a stretch with many, and what they say, the most said
// first.
type DanmakuPeak struct {
	Start   float64  `json:"start"`
	End     float64  `json:"end"`
	Count   int      `json:"count"`
	Samples []string `json:"samples"`
}

const (
	DefaultDanmaku = 500
	danmakuBucket  = 10 // seconds
	danmakuPeaks   = 8
	danmakuSamples = 5
)

type DanmakuQuery struct {
	Target   string
	From, To string
	Peaks    bool
	Limit    int
}

func (q DanmakuQuery) Values() url.Values {
	v := url.Values{"target": {q.Target}, "from": {q.From}, "to": {q.To}, "limit": {optional(q.Limit)}}
	if q.Peaks {
		v.Set("peaks", "1")
	}
	return v
}

func ParseDanmakuQuery(v url.Values) (DanmakuQuery, error) {
	n, err := ParseLimit(v.Get("limit"))
	q := DanmakuQuery{Target: v.Get("target"), From: v.Get("from"), To: v.Get("to"), Peaks: v.Get("peaks") == "1", Limit: cmp.Or(n, DefaultDanmaku)}
	for _, s := range []string{q.From, q.To} {
		if s != "" && err == nil {
			_, err = ParseTime(s)
		}
	}
	return q, err
}

// Peaks are the stretches of items, sorted by time, with the most, in the
// order of the video. Those hardly above the rest are left out.
func Peaks(items []DanmakuItem) []DanmakuPeak {
	buckets := map[int][]DanmakuItem{}
	for _, it := range items {
		b := int(it.At) / danmakuBucket
		buckets[b] = append(buckets[b], it)
	}
	out := []DanmakuPeak{}
	if len(buckets) == 0 {
		return out
	}
	last := int(items[len(items)-1].At) / danmakuBucket
	average := float64(len(items)) / float64(last+1)
	for b, in := range buckets {
		if n := len(in); n >= 3 && float64(n) >= 1.5*average {
			out = append(out, DanmakuPeak{Start: float64(b * danmakuBucket), End: float64((b + 1) * danmakuBucket), Count: n, Samples: mostSaid(in)})
		}
	}
	slices.SortFunc(out, func(a, b DanmakuPeak) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Start, b.Start)) })
	out = out[:min(len(out), danmakuPeaks)]
	slices.SortFunc(out, func(a, b DanmakuPeak) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

// mostSaid are the texts of items said most, then first; 哈哈哈 and 哈哈哈哈
// are one.
func mostSaid(items []DanmakuItem) []string {
	type said struct {
		text     string
		n, first int
	}
	seen := map[string]*said{}
	var list []*said
	for i, it := range items {
		text := strings.TrimSpace(it.Text)
		key := squeeze(strings.ToLower(text))
		if key == "" {
			continue
		}
		if s := seen[key]; s != nil {
			s.n++
			continue
		}
		s := &said{text, 1, i}
		seen[key] = s
		list = append(list, s)
	}
	slices.SortFunc(list, func(a, b *said) int { return cmp.Or(b.n-a.n, a.first-b.first) })
	out := []string{}
	for _, s := range list[:min(len(list), danmakuSamples)] {
		out = append(out, s.text)
	}
	return out
}

// squeeze is s with a letter said over and over said twice.
func squeeze(s string) string {
	var out []rune
	for _, r := range s {
		if n := len(out); n >= 2 && out[n-1] == r && out[n-2] == r {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// Segments are what viewers marked of the part or episode on the 空降助手
// server the user set.
type Segments struct {
	Schema   string        `json:"schema"`
	Target   VideoTarget   `json:"target"`
	Segments []SkipSegment `json:"segments"`
}

type SkipSegment struct {
	Category string  `json:"category"`
	Name     string  `json:"name"`
	Action   string  `json:"action"` // skip, mute, poi for a moment, or full for the whole video
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
}
