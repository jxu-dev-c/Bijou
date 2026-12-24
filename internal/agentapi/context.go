package agentapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

const (
	ContextSchema = "bijou.context/v1"
	ResolveSchema = "bijou.resolve/v1"
	SearchSchema  = "bijou.search/v1"
)

// Context is what an agent needs to answer about what plays (#25), in one:
// the player, what the site says of the video, and what was just said. What
// could not be had is null, and beside it why; the rest is there.
type Context struct {
	Schema          string             `json:"schema"`
	Player          *PlayerSnapshot    `json:"player"` // null while nothing plays the video
	Video           VideoInfo          `json:"video"`  // without its parts and episodes
	Transcript      *ContextTranscript `json:"transcript"`
	TranscriptError *Error             `json:"transcriptError,omitempty"`
	Comments        *Comments          `json:"comments,omitempty"`
	CommentsError   *Error             `json:"commentsError,omitempty"`
	Danmaku         *Danmaku           `json:"danmaku,omitempty"`
	DanmakuError    *Error             `json:"danmakuError,omitempty"`
	Trimmed         []string           `json:"trimmed,omitempty"` // by --max-chars
	Note            string             `json:"note,omitempty"`
}

// ContextTranscript is what is said about where the video plays, a line a
// segment as txt has them.
type ContextTranscript struct {
	Lang      string     `json:"lang"`
	Kind      string     `json:"kind"`
	Complete  bool       `json:"complete"`
	Window    [2]float64 `json:"window"`
	Text      string     `json:"text"`
	Truncated bool       `json:"truncated,omitempty"`
}

const (
	WithComments = "comments"
	WithDanmaku  = "danmaku"

	DefaultContextWindow = 120 * time.Second
	contextDescription   = 500 // characters, without --max-chars
)

type ContextQuery struct {
	Target   string
	Window   time.Duration
	With     []string
	MaxChars int
}

func (q ContextQuery) Values() url.Values {
	v := url.Values{"target": {q.Target}, "with": {strings.Join(q.With, ",")}, "maxChars": {optional(q.MaxChars)}}
	if q.Window > 0 {
		v.Set("window", q.Window.String())
	}
	return v
}

func ParseContextQuery(v url.Values) (ContextQuery, error) {
	q := ContextQuery{Target: v.Get("target"), Window: DefaultContextWindow}
	var err error
	if s := v.Get("window"); s != "" {
		if q.Window, err = ParseWindow(s); err != nil {
			return q, err
		}
	}
	if q.MaxChars, err = ParseLimit(v.Get("maxChars")); err != nil {
		return q, err
	}
	for _, w := range strings.Split(v.Get("with"), ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		if w != WithComments && w != WithDanmaku {
			return q, NewError(CodeBadRequest, fmt.Sprintf("--with %q 不是 comments 或 danmaku", w))
		}
		if !slices.Contains(q.With, w) {
			q.With = append(q.With, w)
		}
	}
	return q, nil
}

// SetTranscript puts t into c.
func (c *Context) SetTranscript(t Transcript) {
	c.Transcript = &ContextTranscript{Lang: t.Lang, Kind: t.Kind, Complete: t.Complete, Text: t.Text("txt"), Truncated: t.Truncated}
	if t.Window != nil {
		c.Transcript.Window = *t.Window
	}
}

// size is how many characters c is as JSON.
func (c Context) size() int {
	b, _ := json.Marshal(c)
	return utf8.RuneCount(b)
}

// Fit brings c down to chars characters, 0 being any number: it shortens
// the description, then drops the chapters farthest from the one playing,
// then what --with added, and last trims t, the transcript in c, from both
// ends toward center. What is left even so is what cannot go.
func (c *Context) Fit(chars int, t *Transcript, center float64) {
	limit := contextDescription
	if chars > 0 {
		limit = max(0, utf8.RuneCountInString(c.Video.Description)-max(0, c.size()-chars))
		limit = min(limit, max(contextDescription, chars/4))
	}
	if d := []rune(c.Video.Description); len(d) > limit {
		if c.Video.Description = ""; limit > 1 {
			c.Video.Description = string(d[:limit-1]) + "…"
		}
		if chars > 0 {
			c.trimmed("description")
		}
	}
	over := func() bool { return chars > 0 && c.size() > chars }
	if !over() {
		return
	}
	for over() && c.Video.Description != "" { // escapes and the ellipsis count too
		d := []rune(c.Video.Description)
		c.Video.Description = string(d[:len(d)*3/4])
		c.trimmed("description")
	}
	c.Video.Chapters = slices.Clone(c.Video.Chapters)
	for over() && len(c.Video.Chapters) > 0 {
		list := c.Video.Chapters
		if first, last := list[0], list[len(list)-1]; center-first.Start > last.Start-center {
			c.Video.Chapters = list[1:]
		} else {
			c.Video.Chapters = list[:len(list)-1]
		}
		c.trimmed("chapters")
	}
	for over() && c.Danmaku != nil && len(c.Danmaku.Items) > 0 {
		d := *c.Danmaku
		d.Items = d.Items[:len(d.Items)*3/4]
		c.Danmaku = &d
		c.trimmed("danmaku")
	}
	for over() && c.Comments != nil && len(c.Comments.Items) > 0 {
		m := *c.Comments
		m.Items = m.Items[:len(m.Items)-1]
		c.Comments = &m
		c.trimmed("comments")
	}
	for t != nil && c.Transcript != nil && over() {
		have := utf8.RuneCountInString(c.Transcript.Text)
		want := have - (c.size() - chars)
		if want < 20 {
			break // nothing worth reading would be left
		}
		t.Trim(want, center)
		c.SetTranscript(*t)
		c.trimmed("transcript")
		if utf8.RuneCountInString(c.Transcript.Text) >= have {
			break
		}
	}
}

func (c *Context) trimmed(what string) {
	if !slices.Contains(c.Trimmed, what) {
		c.Trimmed = append(c.Trimmed, what)
	}
}

// Resolved is the video a link, an id or a share text names. Read without
// the app, Live false, it has no more than the text tells.
type Resolved struct {
	Schema    string      `json:"schema"`
	Live      bool        `json:"live"`
	Target    VideoTarget `json:"target"`
	Name      string      `json:"name"` // as --target takes it
	URL       string      `json:"url"`
	Title     string      `json:"title,omitempty"`
	PartTitle string      `json:"partTitle,omitempty"`
	Author    string      `json:"author,omitempty"`
	At        float64     `json:"at,omitempty"` // seconds in, where the link says
	Note      string      `json:"note,omitempty"`
}

// ParseLink is the target of a text that must name a video, and the time
// the link in it starts at.
func ParseLink(s string) (Target, float64, error) {
	t, err := ParseTarget(s)
	if err == nil && t.Slot != "" {
		err = NewError(CodeBadRequest, "要一条链接、BV 号、av 号或分享文本")
	}
	return t, LinkTime(s), err
}

// ResolveText is what s names by itself.
func ResolveText(s string) (Resolved, error) {
	t, at, err := ParseLink(s)
	if err != nil {
		return Resolved{}, err
	}
	if !t.Concrete() {
		return Resolved{}, NewError(CodeAppNotRunning, "Bijou 没有运行，短链接和 av 号要它来查")
	}
	return Resolved{Schema: ResolveSchema, Target: VideoTarget{Target: t}, Name: t.String(), URL: t.AppLink(at), At: at}, nil
}

// LinkTime is where the link in s starts its video, in seconds: its t or
// start, as 754, 754s or 12m34s.
func LinkTime(s string) float64 {
	raw := reLink.FindString(s)
	if strings.HasPrefix(raw, "bijou://") {
		_, at, _ := ParseAppLink(raw)
		return at
	}
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	v := u.Query().Get("t")
	if v == "" {
		v = u.Query().Get("start")
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 && n < 1e7 {
		return n
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d.Seconds()
	}
	return 0
}

// SearchResults are what each site has for Query, one failing beside the
// other.
type SearchResults struct {
	Schema string        `json:"schema"`
	Query  string        `json:"query"`
	Groups []SearchGroup `json:"groups"`
}

type SearchGroup struct {
	Source hub.Source `json:"source"`
	Items  []Item     `json:"items"`
	Error  *Error     `json:"error,omitempty"`
}

// DefaultSearch is how many of each site's a search gives.
const DefaultSearch = 10
