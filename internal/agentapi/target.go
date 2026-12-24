package agentapi

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/sharelink"
)

// Slots a target may name instead of a video: the one in focus, the main
// stage and the floating window.
const (
	SlotFocus = "focus"
	SlotMain  = "main"
	SlotPIP   = "pip"
)

// Target is what a command acts on: a slot, or a video by source and id
// (with its part, for a Bilibili video of several), or a link the app
// resolves (a short link).
type Target struct {
	Slot   string     `json:"slot,omitempty"`
	Source hub.Source `json:"source,omitempty"`
	ID     string     `json:"id,omitempty"`
	Part   int        `json:"part,omitempty"`
	URL    string     `json:"url,omitempty"`
}

var (
	reBV   = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)
	reAV   = regexp.MustCompile(`^(?i:av)\d+$`)
	rePGC  = regexp.MustCompile(`^(ss|ep|live:)[1-9]\d*$`)
	reLink = regexp.MustCompile(`(?:https?|bijou)://[^\s<>"'，。]+`)
	reYTID = regexp.MustCompile(`^[0-9A-Za-z_-]{11}$`)
	// reClock is seconds, m:ss or h:mm:ss, the last part with a fraction.
	reClock = regexp.MustCompile(`^(\d+:){0,2}\d+(\.\d+)?$`)
)

// ParseTarget reads --target: "" or focus, main, pip; bili:BV…
// (or bili:av…) with an optional ?p=2; bili:ss<season>, bili:ep<episode> or
// bili:live:<room>; youtube:<videoId>; a bijou:// link; or a platform link or
// share text, a Bilibili link's p= its part.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", SlotFocus:
		return Target{Slot: SlotFocus}, nil
	case SlotMain, SlotPIP:
		return Target{Slot: strings.ToLower(s)}, nil
	}
	if src, rest, ok := strings.Cut(s, ":"); ok && !strings.HasPrefix(rest, "//") {
		return parseVideoID(src, rest)
	}
	raw := reLink.FindString(s)
	if strings.HasPrefix(raw, "bijou://") {
		t, _, err := ParseAppLink(raw)
		return t, err
	}
	l, ok := sharelink.Parse(s)
	if !ok {
		return Target{}, NewError(CodeBadRequest, fmt.Sprintf("看不出 %q 指的是哪个视频", s))
	}
	t := Target{Source: l.Source, ID: l.ID, URL: l.URL}
	if u, err := url.Parse(raw); err == nil && l.Source == hub.Bili && u.Host != "" {
		if t.ID == "" {
			if t.ID = biliPageID(u); t.ID != "" {
				t.URL = ""
			}
		}
		if reBV.MatchString(t.ID) || reAV.MatchString(t.ID) || t.ID == "" {
			if t.Part, err = parsePart(u.Query().Get("p")); err != nil {
				return Target{}, err
			}
		}
		if t.ID == "" && !shortHosts[strings.ToLower(u.Hostname())] {
			return Target{}, NewError(CodeBadRequest, fmt.Sprintf("看不出 %q 指的是哪个视频", s))
		}
	}
	return t, nil
}

// parseVideoID reads the source and the id with its optional part.
func parseVideoID(src, rest string) (Target, error) {
	id, query, _ := strings.Cut(rest, "?")
	switch hub.Source(strings.ToLower(src)) {
	case hub.Bili:
		if rePGC.MatchString(id) {
			if query != "" {
				return Target{}, NewError(CodeBadRequest, fmt.Sprintf("%q 没有分 P", id))
			}
			return Target{Source: hub.Bili, ID: id}, nil
		}
		if !reBV.MatchString(id) && !reAV.MatchString(id) {
			return Target{}, NewError(CodeBadRequest, fmt.Sprintf("%q 不是 BV 号、av 号、ss/ep 号或 live:<房间号>", id))
		}
		t := Target{Source: hub.Bili, ID: id}
		q, err := url.ParseQuery(query)
		if err != nil {
			return Target{}, NewError(CodeBadRequest, fmt.Sprintf("目标 %q 的参数读不出来", src+":"+rest))
		}
		if t.Part, err = parsePart(q.Get("p")); err != nil {
			return Target{}, err
		}
		return t, nil
	case hub.YouTube:
		if !reYTID.MatchString(id) || query != "" {
			return Target{}, NewError(CodeBadRequest, fmt.Sprintf("%q 不是 YouTube 视频 ID", rest))
		}
		return Target{Source: hub.YouTube, ID: id}, nil
	default:
		return Target{}, NewError(CodeBadRequest, "不支持的视频来源")
	}
}

// shortHosts redirect to a video's page, which only the app follows.
var shortHosts = map[string]bool{"b23.tv": true, "bili2233.cn": true}

// biliPageID is what a bilibili.com page plays that is no BV video: an av
// number, a 番剧 season or episode, or a live room; "" for any other page.
func biliPageID(u *url.URL) string {
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "m.")
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	last := segs[len(segs)-1]
	switch {
	case host == "bilibili.com" && segs[0] == "video" && len(segs) == 2 && reAV.MatchString(last):
		return strings.ToLower(last)
	case host == "bilibili.com" && segs[0] == "bangumi" && len(segs) == 3 && rePGC.MatchString(last) && !strings.HasPrefix(last, "live:"):
		return last
	case host == "live.bilibili.com" && rePGC.MatchString("live:"+last):
		return "live:" + last
	}
	return ""
}

func parsePart(p string) (int, error) {
	if p == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 {
		return 0, NewError(CodeBadRequest, fmt.Sprintf("分 P %q 不是正整数", p))
	}
	return n, nil
}

// Concrete reports whether t names a video by itself: no slot, no short
// link, and no av number, whose BV id only the site knows.
func (t Target) Concrete() bool {
	return t.Slot == "" && t.ID != "" && !(t.Source == hub.Bili && reAV.MatchString(t.ID))
}

// Number is that of a season, episode, live room or av id, 0 for any other.
func (t Target) Number() int64 {
	id := t.ID
	for _, prefix := range []string{"live:", "ss", "ep", "av"} {
		if rest, ok := strings.CutPrefix(strings.ToLower(id), prefix); ok && t.Source == hub.Bili {
			n, _ := strconv.ParseInt(rest, 10, 64)
			return n
		}
	}
	return 0
}

// Time is a time argument: seconds into the video, or from where it plays
// now (Now), which Resolve turns into seconds into it.
type Time struct {
	Now bool    `json:"now,omitempty"`
	Sec float64 `json:"sec"`
}

// Resolve is t's seconds into a video that plays at pos.
func (t Time) Resolve(pos float64) float64 {
	if t.Now {
		return pos + t.Sec
	}
	return t.Sec
}

// ParseTime reads a time argument: 754, 754.5, 12:34, 1:02:03, now, and
// from now +30s, -10s, +1m30s, +90 or +1:30.
func ParseTime(s string) (Time, error) {
	s = strings.TrimSpace(s)
	bad := NewError(CodeBadRequest, fmt.Sprintf("时间 %q 读不出来：可以写 754、12:34、1:02:03、now、+30s 或 -10s", s))
	if strings.EqualFold(s, "now") {
		return Time{Now: true}, nil
	}
	if s != "" && (s[0] == '+' || s[0] == '-') {
		sign := float64(1)
		if s[0] == '-' {
			sign = -1
		}
		rest := s[1:]
		if d, err := time.ParseDuration(rest); err == nil && d >= 0 {
			return Time{Now: true, Sec: sign * d.Seconds()}, nil
		}
		sec, ok := clock(rest)
		if !ok {
			return Time{}, bad
		}
		return Time{Now: true, Sec: sign * sec}, nil
	}
	sec, ok := clock(s)
	if !ok {
		return Time{}, bad
	}
	return Time{Sec: sec}, nil
}

// Clock is sec as a time argument may be written: 12:34, or 1:02:03.
func Clock(sec float64) string {
	n := int(max(0, sec))
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// clock reads seconds, m:ss or h:mm:ss, the last part with a fraction;
// each part after the first is under 60.
func clock(s string) (float64, bool) {
	if !reClock.MatchString(s) {
		return 0, false
	}
	var sec float64
	for i, p := range strings.Split(s, ":") {
		v, _ := strconv.ParseFloat(p, 64)
		if i > 0 && v >= 60 {
			return 0, false
		}
		sec = sec*60 + v
	}
	return sec, true
}

// Item is one video in any list bijou gives (history, library, search),
// as hub.Item keeps it, its times in seconds.
type Item struct {
	Source  hub.Source `json:"src"`
	ID      string     `json:"id"`
	URL     string     `json:"url,omitempty"`
	Episode int        `json:"ep,omitempty"`
	Ref     int64      `json:"ref,omitempty"`
	Title   string     `json:"title,omitempty"`
	Author  string     `json:"author,omitempty"`
	Live    bool       `json:"live,omitempty"` // a live stream, which has no length or position
	Dur     float64    `json:"dur,omitempty"`  // seconds
	Pos     float64    `json:"pos,omitempty"`  // seconds; where playback stopped
	At      *time.Time `json:"at,omitempty"`   // when it was watched
}

// Unfinished reports whether it stopped part way, as the app's 继续观看 has it.
func (it Item) Unfinished() bool {
	return hub.Item{Live: it.Live, Duration: seconds(it.Dur), Progress: seconds(it.Pos)}.Unfinished()
}

func seconds(sec float64) time.Duration { return time.Duration(sec * float64(time.Second)) }

// ItemOf is it as bijou gives it.
func ItemOf(it hub.Item) Item {
	out := Item{
		Source: it.Source, ID: it.ID, Episode: it.Episode, Ref: it.Ref,
		Title: it.Title, Author: it.Author, Live: it.Live,
		Dur: it.Duration.Seconds(), Pos: it.Progress.Seconds(),
	}
	var start float64
	if it.Unfinished() {
		start = out.Pos
	}
	out.URL = ItemTarget(out).AppLink(start)
	if !it.WatchedAt.IsZero() {
		at := it.WatchedAt
		out.At = &at
	}
	return out
}
