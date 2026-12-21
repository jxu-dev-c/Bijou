package agentapi

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	TranscriptSchema = "bijou.transcript/v1"
	TracksSchema     = "bijou.tracks/v1"
	VideoSchema      = "bijou.video/v1"
)

// VideoTarget is the video an answer is about, and Bilibili's cid of the
// part or episode.
type VideoTarget struct {
	Target
	CID int64 `json:"cid,omitempty"`
}

// Transcript is what a video says (#24), or the stretch of it asked for.
type Transcript struct {
	Schema string      `json:"schema"`
	Target VideoTarget `json:"target"`
	Title  string      `json:"title,omitempty"`
	Lang   string      `json:"lang"`
	Label  string      `json:"label,omitempty"`
	Kind   string      `json:"kind"`
	// Complete tells that the track covers the whole video; else Coverage
	// tells what it does.
	Complete bool         `json:"complete"`
	Coverage [][2]float64 `json:"coverage"`
	// Window is the stretch asked for, 0 its end where it has none.
	Window    *[2]float64 `json:"window,omitempty"`
	Segments  []Segment   `json:"segments"`
	Truncated bool        `json:"truncated,omitempty"` // by --max-chars
	CachedAt  *time.Time  `json:"cachedAt,omitempty"`
	Note      string      `json:"note,omitempty"`
}

type Segment struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Text       string  `json:"text"`
	Translated string  `json:"translated,omitempty"` // AI subtitles' own
}

// Tracks are the transcripts a video has.
type Tracks struct {
	Schema string          `json:"schema"`
	Target VideoTarget     `json:"target"`
	Title  string          `json:"title,omitempty"`
	Tracks []SubtitleTrack `json:"tracks"`
}

// Cut leaves the segments that touch from to to, each whole; to 0 is the
// end.
func (t *Transcript) Cut(from, to float64) {
	t.Window = &[2]float64{from, to}
	out := []Segment{}
	for _, s := range t.Segments {
		if s.End > from && (to <= 0 || s.Start < to) || from == to && s.Start == to {
			out = append(out, s)
		}
	}
	t.Segments = out
}

// Line is s as txt has it.
func (s Segment) Line() string {
	text := strings.Join(strings.Fields(s.Text), " ")
	if tr := strings.Join(strings.Fields(s.Translated), " "); tr != "" && tr != text {
		text += " / " + tr
	}
	return "[" + Clock(s.Start) + "] " + text
}

// Trim drops segments from both ends, the farthest from center first, until
// their lines hold no more than chars characters; 0 is no limit. The one
// nearest is cut short rather than dropped.
func (t *Transcript) Trim(chars int, center float64) {
	if chars <= 0 {
		return
	}
	size := func(s Segment) int { return utf8.RuneCountInString(s.Line()) + 1 }
	total := 0
	for _, s := range t.Segments {
		total += size(s)
	}
	segs := t.Segments
	for total > chars && len(segs) > 1 {
		first, last := segs[0], segs[len(segs)-1]
		if center-first.End >= last.Start-center {
			total -= size(first)
			segs = segs[1:]
		} else {
			total -= size(last)
			segs = segs[:len(segs)-1]
		}
		t.Truncated = true
	}
	segs = slices.Clone(segs)
	if total > chars && len(segs) == 1 {
		s := &segs[0]
		s.Translated = ""
		head := utf8.RuneCountInString("[" + Clock(s.Start) + "] …\n")
		r := []rune(strings.Join(strings.Fields(s.Text), " "))
		if n := max(0, chars-head); n < len(r) {
			s.Text = string(r[:n]) + "…"
		}
		t.Truncated = true
	}
	t.Segments = segs
}

// TranscriptFormats are what --format takes for a transcript.
var TranscriptFormats = []string{"txt", "json", "srt", "vtt", "md"}

// Text is t in a format but json.
func (t Transcript) Text(format string) string {
	var b strings.Builder
	switch format {
	case "srt", "vtt":
		sep := ","
		if format == "vtt" {
			sep = "."
			b.WriteString("WEBVTT\n\n")
		}
		for i, s := range t.Segments {
			text := strings.TrimSpace(s.Text)
			if s.Translated != "" {
				text += "\n" + strings.TrimSpace(s.Translated)
			}
			if format == "vtt" {
				text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
			} else {
				fmt.Fprintf(&b, "%d\n", i+1)
			}
			// A blank line would end the cue.
			for strings.Contains(text, "\n\n") {
				text = strings.ReplaceAll(text, "\n\n", "\n")
			}
			fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(s.Start, sep), stamp(max(s.End, s.Start), sep), text)
		}
	case "md":
		link := func(sec float64) string { return t.Target.Link(sec) }
		title := t.Title
		if title == "" {
			title = t.Target.String()
		}
		fmt.Fprintf(&b, "## [%s](%s)\n", strings.NewReplacer("[", `\[`, "]", `\]`).Replace(title), link(0))
		for _, s := range t.Segments {
			line := s.Line()
			_, text, _ := strings.Cut(line, "] ")
			fmt.Fprintf(&b, "\n[%s](%s) %s\n", Clock(s.Start), link(s.Start), text)
		}
	default:
		for _, s := range t.Segments {
			b.WriteString(s.Line() + "\n")
		}
	}
	return b.String()
}

// stamp is sec as SRT and WebVTT write it.
func stamp(sec float64, sep string) string {
	ms := int64(max(0, sec)*1000 + 0.5)
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}

// TranscriptQuery asks for a transcript as the command line has it; the app
// resolves its times.
type TranscriptQuery struct {
	Target   string
	Lang     string
	Kind     string
	Around   string
	Window   time.Duration // the length of the stretch Around is the middle of
	From, To string
	Chapter  int
	MaxChars int
	Refresh  bool
}

func (q TranscriptQuery) Values() url.Values {
	v := url.Values{}
	for name, s := range map[string]string{"target": q.Target, "lang": q.Lang, "kind": q.Kind, "around": q.Around, "from": q.From, "to": q.To} {
		if s != "" {
			v.Set(name, s)
		}
	}
	if q.Window > 0 {
		v.Set("window", q.Window.String())
	}
	for name, n := range map[string]int{"chapter": q.Chapter, "maxChars": q.MaxChars} {
		if n > 0 {
			v.Set(name, strconv.Itoa(n))
		}
	}
	if q.Refresh {
		v.Set("refresh", "1")
	}
	return v
}

func ParseTranscriptQuery(v url.Values) (TranscriptQuery, error) {
	q := TranscriptQuery{
		Target: v.Get("target"), Lang: v.Get("lang"), Kind: v.Get("kind"), Around: v.Get("around"),
		From: v.Get("from"), To: v.Get("to"), Refresh: v.Get("refresh") == "1",
	}
	var err error
	if s := v.Get("window"); s != "" {
		if q.Window, err = ParseWindow(s); err != nil {
			return q, err
		}
	}
	for name, into := range map[string]*int{"chapter": &q.Chapter, "maxChars": &q.MaxChars} {
		if *into, err = ParseLimit(v.Get(name)); err != nil {
			return q, err
		}
	}
	return q, q.Check()
}

// DefaultWindow is the stretch --around asks for without --window.
const DefaultWindow = 90 * time.Second

// kinds are what --kind takes.
var kinds = []string{KindManual, KindAuto, KindTranslated, KindAISub, KindASR}

// Check is what q asks that cannot be.
func (q TranscriptQuery) Check() error {
	bad := func(format string, args ...any) error {
		return NewError(CodeBadRequest, fmt.Sprintf(format, args...))
	}
	ways := 0
	for _, given := range []bool{q.Around != "", q.From != "" || q.To != "", q.Chapter > 0} {
		if given {
			ways++
		}
	}
	switch {
	case q.Kind != "" && !slices.Contains(kinds, q.Kind):
		return bad("没有 %q 这种字幕：可以用 %s", q.Kind, strings.Join(kinds, "、"))
	case q.Kind == KindTranslated && q.Lang == "":
		return bad("--kind translated 要用 --lang 说明翻译成哪种语言")
	case ways > 1:
		return bad("--around、--from/--to 和 --chapter 只能用一种")
	case q.Window > 0 && q.Around == "":
		return bad("--window 要和 --around 一起用")
	}
	for _, s := range []string{q.Around, q.From, q.To} {
		if s != "" {
			if _, err := ParseTime(s); err != nil {
				return err
			}
		}
	}
	return nil
}

// ParseWindow reads a length of time: 90s, 2m or seconds.
func ParseWindow(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if err != nil {
		var sec float64
		if sec, err = strconv.ParseFloat(s, 64); err == nil {
			d = seconds(sec)
		}
	}
	if err != nil || d <= 0 || d > 24*time.Hour {
		return 0, NewError(CodeBadRequest, fmt.Sprintf("时长 %q 读不出来：可以写 90s 或 2m", s))
	}
	return d, nil
}

// VideoInfo is what a video's site says of it.
type VideoInfo struct {
	Schema      string       `json:"schema"`
	Target      VideoTarget  `json:"target"`
	URL         string       `json:"url,omitempty"`
	Title       string       `json:"title,omitempty"`
	Author      string       `json:"author,omitempty"`
	AuthorID    string       `json:"authorId,omitempty"`
	IsLive      bool         `json:"isLive,omitempty"`
	Page        int          `json:"page,omitempty"` // of the part or episode, from 1
	PartTitle   string       `json:"partTitle,omitempty"`
	SeasonID    int64        `json:"seasonId,omitempty"`
	EpID        int64        `json:"epId,omitempty"`
	DurationSec float64      `json:"durationSec,omitempty"`
	PublishedAt *time.Time   `json:"publishedAt,omitempty"`
	Published   string       `json:"published,omitempty"` // as the site words it
	Description string       `json:"description,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Stats       *Stats       `json:"stats,omitempty"`
	Chapters    []NowChapter `json:"chapters,omitempty"`
	Parts       []VideoPart  `json:"parts,omitempty"`  // of a video of several
	Season      *Season      `json:"season,omitempty"` // the 合集 or 番剧 it is in
	Restricted  string       `json:"restricted,omitempty"`
	Note        string       `json:"note,omitempty"`
}

// Stats are Bilibili's counts, or YouTube's as it words them.
type Stats struct {
	Views       int64  `json:"views,omitempty"`
	Likes       int64  `json:"likes,omitempty"`
	Comments    int64  `json:"comments,omitempty"`
	Danmaku     int64  `json:"danmaku,omitempty"`
	Coins       int64  `json:"coins,omitempty"`
	Favorites   int64  `json:"favorites,omitempty"`
	Shares      int64  `json:"shares,omitempty"`
	ViewsText   string `json:"viewsText,omitempty"`
	LikesText   string `json:"likesText,omitempty"`
	Subscribers string `json:"subscribersText,omitempty"`
}

// VideoPart is a part of a video or an episode of a season, Target as
// --target takes it.
type VideoPart struct {
	Index       int     `json:"index"`
	Target      string  `json:"target"`
	Title       string  `json:"title,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

type Season struct {
	ID       int64       `json:"id,omitempty"`
	Title    string      `json:"title,omitempty"`
	Episodes []VideoPart `json:"episodes,omitempty"`
}
