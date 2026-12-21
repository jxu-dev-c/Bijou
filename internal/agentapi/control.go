package agentapi

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

const ControlSchema = "bijou.control/v1"

// Actions of a Control.
const (
	ControlOpen     = "open"
	ControlSeek     = "seek"
	ControlPlay     = "play"
	ControlPause    = "pause"
	ControlRate     = "rate"
	ControlSubtitle = "subtitle"
)

// Control asks the app to do something with a player (#27): with the one
// Target names, or for open, with the video it does.
type Control struct {
	Action string  `json:"action"`
	Target string  `json:"target,omitempty"`
	At     string  `json:"at,omitempty"`   // open: where to start; seek: where to, or chapter:3
	Rate   float64 `json:"rate,omitempty"` // rate
	Lang   string  `json:"lang,omitempty"` // subtitle: a language, or off
}

func (c Control) audit() string { return strings.TrimSpace(c.Action + " " + c.Target) }

// Controlled is how the player stands once it has done it; a video just
// opened may still be loading.
type Controlled struct {
	Schema string         `json:"schema"`
	Action string         `json:"action"`
	Player PlayerSnapshot `json:"player"`
	Note   string         `json:"note,omitempty"`
}

// Rates a player can have.
const MinRate, MaxRate = 0.25, 4.0

// Check is what c asks that cannot be.
func (c Control) Check() error {
	bad := func(format string, args ...any) error {
		return NewError(CodeBadRequest, fmt.Sprintf(format, args...))
	}
	t, err := ParseTarget(c.Target)
	if err != nil {
		return err
	}
	switch c.Action {
	case ControlOpen:
		if t.Slot != "" {
			return bad("open 要说打开哪个视频")
		}
		if c.At != "" {
			_, err = ParseTime(c.At)
		}
	case ControlSeek:
		if _, ok, cerr := ParseChapter(c.At); ok || cerr != nil {
			return cerr
		}
		_, err = ParseTime(c.At)
	case ControlPlay, ControlPause:
	case ControlRate:
		if math.IsNaN(c.Rate) || c.Rate < MinRate || c.Rate > MaxRate {
			return bad("倍速要在 %v 到 %v 之间", MinRate, MaxRate)
		}
	case ControlSubtitle:
		if c.Lang == "" {
			return bad("subtitle 要说哪种语言，或 off")
		}
	default:
		return bad("没有 %q 这个控制", c.Action)
	}
	return err
}

// ParseChapter reads chapter:3; false for what does not begin so.
func ParseChapter(s string) (int, bool, error) {
	rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(s)), "chapter:")
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 {
		return 0, true, NewError(CodeBadRequest, fmt.Sprintf("章节 %q 不是正整数", rest))
	}
	return n, true, nil
}

// ControlDisabled is what control answers while the user has not let the
// agent do it, by the switches that are off.
func ControlDisabled(st Status) *Error {
	what := "「允许本机 Agent 控制播放」"
	if !st.AgentRead {
		what = "「允许本机 Agent 读取」"
		if !st.AgentControl {
			what += "和「允许本机 Agent 控制播放」"
		}
	}
	return NewError(CodeAgentDisabled, "控制播放要先在设置 → 通用 → 本机 Agent 里打开"+what)
}

// AppLink opens the video t names in Bijou, sec into it: bijou://open?…; ""
// for a target that names none.
func (t Target) AppLink(sec float64) string {
	if !t.Concrete() || !t.Source.Supported() {
		return ""
	}
	link := "bijou://open?src=" + string(t.Source) + "&id=" + url.QueryEscape(t.ID)
	if t.Part > 1 {
		link += "&p=" + strconv.Itoa(t.Part)
	}
	if sec >= 1 {
		link += "&t=" + strconv.Itoa(int(sec))
	}
	return link
}

// ParseAppLink reads what AppLink writes, and nothing else: any page may
// hold such a link.
func ParseAppLink(raw string) (Target, float64, error) {
	bad := func(why string) (Target, float64, error) {
		return Target{}, 0, NewError(CodeBadRequest, "这个 bijou:// 链接打不开："+why)
	}
	if len(raw) > 500 {
		return bad("太长")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "bijou") || u.User != nil || u.Fragment != "" {
		return bad("读不出来")
	}
	if !strings.EqualFold(u.Host, "open") || strings.Trim(u.Path, "/") != "" {
		return bad("只支持 open")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return bad("读不出来")
	}
	for name, values := range q {
		switch name {
		case "src", "id", "p", "t":
			if len(values) == 1 {
				continue
			}
		}
		return bad("参数 " + strconv.Quote(name) + " 不对")
	}
	id := q.Get("id")
	if strings.ContainsAny(id, "?&/:") && !rePGC.MatchString(id) || id == "" {
		return bad("id 不对")
	}
	s := q.Get("src") + ":" + id
	if p := q.Get("p"); p != "" {
		s += "?p=" + p
	}
	t, err := ParseTarget(s)
	if err != nil || t.Slot != "" || t.ID == "" {
		return bad("不是 B站 或 YouTube 的视频")
	}
	sec := 0.0
	if v := q.Get("t"); v != "" {
		n, err := strconv.ParseUint(v, 10, 31)
		if err != nil {
			return bad("时间不对")
		}
		sec = float64(n)
	}
	return t, sec, nil
}
