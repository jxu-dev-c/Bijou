package agentapi

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

const NowSchema = "bijou.now/v1"

// NowPlaying is what plays now (#22): every player, one per slot, and the
// one the user attends to. The app publishes each as it is; it never
// changes one after.
type NowPlaying struct {
	Schema        string           `json:"schema"`
	Running       bool             `json:"running"`
	AppForeground bool             `json:"appForeground"`
	ObservedAt    time.Time        `json:"observedAt"`
	Focused       *string          `json:"focused"` // a slot, null while nothing plays
	FocusReason   string           `json:"focusReason,omitempty"`
	Players       []PlayerSnapshot `json:"players"`
	LastFocused   *LastFocused     `json:"lastFocused"` // while nothing plays
}

// PlayerSnapshot is one player at ObservedAt. While it is not Paused,
// Buffering, Seeking or live, At tells where it is since.
type PlayerSnapshot struct {
	Slot   string     `json:"slot"`
	Source hub.Source `json:"source"`
	Target Target     `json:"target"`
	Title  string     `json:"title,omitempty"`
	Author string     `json:"author,omitempty"`
	URL    string     `json:"url,omitempty"` // with t= where it plays

	CID       int64  `json:"cid,omitempty"`
	Page      int    `json:"page,omitempty"`
	PartTitle string `json:"partTitle,omitempty"` // of a video of several, or a season's episode
	SeasonID  int64  `json:"seasonId,omitempty"`
	EpID      int64  `json:"epId,omitempty"`

	IsLive      bool     `json:"isLive"`
	PositionSec *float64 `json:"positionSec"` // null for a live stream
	DurationSec float64  `json:"durationSec,omitempty"`
	Paused      bool     `json:"paused"`
	Ended       bool     `json:"ended,omitempty"` // played to its end; Paused then too
	Rate        float64  `json:"rate"`
	Buffering   bool     `json:"buffering"`
	Seeking     bool     `json:"seeking"` // PositionSec is where to

	Chapter       *NowChapter    `json:"chapter,omitempty"`
	Cue           *NowCue        `json:"cue,omitempty"`
	SubtitleTrack *SubtitleTrack `json:"subtitleTrack,omitempty"`
	Quality       string         `json:"quality,omitempty"`
	WindowMode    string         `json:"windowMode"`

	ObservedAt    time.Time  `json:"observedAt"`
	LastInputAt   *time.Time `json:"lastInputAt,omitempty"`
	LastPlayingAt *time.Time `json:"lastPlayingAt,omitempty"`
}

// Window modes: how the player shows.
const (
	WindowNormal     = "normal"
	WindowFullScreen = "fullscreen"
	WindowTheater    = "theater"
	WindowPIP        = "pip"
)

// NowChapter is the chapter playing, Index counted from 1; End is 0 for a
// last one whose video's length is unknown.
type NowChapter struct {
	Index int     `json:"index"`
	Title string  `json:"title"`
	Start float64 `json:"start"`
	End   float64 `json:"end,omitempty"`
}

// NowCue is the subtitle line showing.
type NowCue struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Text       string  `json:"text"`
	Translated string  `json:"translated,omitempty"`
	Track      string  `json:"track"`
}

// Kinds of subtitles, the surest first: the site's own, by a person or by
// a machine, or translated; what the app's AI subtitles heard while the
// video played; and what bijou transcript --kind asr transcribed.
const (
	KindManual     = "manual"
	KindAuto       = "auto"
	KindTranslated = "translated"
	KindAISub      = "aisub"
	KindASR        = "asr"
)

// SubtitleTrack is one track of a video's subtitles.
type SubtitleTrack struct {
	Lang  string `json:"lang"`
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
}

// LastFocused is what was attended to last, and when it closed.
type LastFocused struct {
	Source      hub.Source `json:"source"`
	Target      Target     `json:"target"`
	Title       string     `json:"title,omitempty"`
	URL         string     `json:"url,omitempty"`
	PositionSec *float64   `json:"positionSec"`
	LeftAt      time.Time  `json:"leftAt"`
}

// Reasons Focus gives for its choice.
const (
	FocusOnlyPlayer  = "only_player"
	FocusLastInput   = "last_input"
	FocusDefaultMain = "default_main"
)

// Focus is the slot the user attends to, and why: the only player; of two,
// the one the user last touched; with neither touched, main. It is "" with
// no player.
func Focus(players []PlayerSnapshot) (slot, reason string) {
	switch len(players) {
	case 0:
		return "", ""
	case 1:
		return players[0].Slot, FocusOnlyPlayer
	}
	best := -1
	for i, p := range players {
		if p.LastInputAt == nil || p.LastInputAt.IsZero() {
			continue
		}
		if best < 0 || p.LastInputAt.After(*players[best].LastInputAt) ||
			p.LastInputAt.Equal(*players[best].LastInputAt) && p.Slot == SlotMain {
			best = i
		}
	}
	if best >= 0 {
		return players[best].Slot, FocusLastInput
	}
	for _, p := range players {
		if p.Slot == SlotMain {
			return p.Slot, FocusDefaultMain
		}
	}
	return players[0].Slot, FocusDefaultMain
}

// Player is the player in slot.
func (n NowPlaying) Player(slot string) (PlayerSnapshot, bool) {
	for _, p := range n.Players {
		if p.Slot == slot {
			return p, true
		}
	}
	return PlayerSnapshot{}, false
}

// ResolveFocus is the player t names: by its slot, or by the video it
// plays. A slot with none is not_found, which lastFocused goes with; a
// video no player plays is nil, and t itself still names it.
func (n NowPlaying) ResolveFocus(t Target) (*PlayerSnapshot, error) {
	missing := func(message string) error {
		e := NewError(CodeNotFound, message)
		e.LastFocused = n.LastFocused
		return e
	}
	slot := t.Slot
	switch slot {
	case "":
		for _, p := range n.Players {
			if p.Target.Plays(t) || p.SeasonID > 0 && t.Source == hub.Bili && t.ID == "ss"+strconv.FormatInt(p.SeasonID, 10) {
				return &p, nil
			}
		}
		return nil, nil
	case SlotFocus:
		if n.Focused == nil {
			return nil, missing("现在没有在播放的视频")
		}
		slot = *n.Focused
	case SlotPIP:
		if p, ok := n.Player(SlotMain); ok && p.WindowMode == WindowPIP {
			return &p, nil
		}
		return nil, missing("小窗没有打开")
	}
	if p, ok := n.Player(slot); ok {
		return &p, nil
	}
	return nil, missing(fmt.Sprintf("%s 没有在播放的视频", slot))
}

// Plays reports whether t and u name one video; no part is the first.
func (t Target) Plays(u Target) bool {
	return t.Source != "" && t.Source == u.Source && t.ID != "" && strings.EqualFold(t.ID, u.ID) &&
		(t.Source == hub.Bili || t.ID == u.ID) && max(1, t.Part) == max(1, u.Part)
}

// Pos is PositionSec, 0 for a live stream.
func (p PlayerSnapshot) Pos() float64 {
	if p.PositionSec == nil {
		return 0
	}
	return *p.PositionSec
}

// Running reports whether p's position moves on by itself.
func (p PlayerSnapshot) Running() bool {
	return !p.IsLive && !p.Paused && !p.Buffering && !p.Seeking
}

// At is where p plays at now, as it has played on since ObservedAt.
func (p PlayerSnapshot) At(now time.Time) float64 {
	pos := p.Pos()
	if !p.Running() {
		return pos
	}
	if d := now.Sub(p.ObservedAt).Seconds(); d > 0 {
		pos += d * p.Rate
	}
	if p.DurationSec > 0 {
		pos = min(pos, p.DurationSec)
	}
	return pos
}

// String is t as --target takes it.
func (t Target) String() string {
	switch {
	case t.Slot != "":
		return t.Slot
	case t.ID == "":
		return t.URL
	case t.Part > 1:
		return fmt.Sprintf("%s:%s?p=%d", t.Source, t.ID, t.Part)
	}
	return string(t.Source) + ":" + t.ID
}

// ItemTarget is the video an item of any list names, for --target: of a
// season, the episode last played where the item tells it. A Bilibili
// video's Ref is the part's cid in favorites, which names no part number.
func ItemTarget(it Item) Target {
	t := Target{Source: it.Source, ID: it.ID}
	if it.Source == hub.Bili && strings.HasPrefix(it.ID, "ss") && it.Ref > 0 {
		t.ID = "ep" + strconv.FormatInt(it.Ref, 10)
	}
	return t
}

// Link is the web page of the video t names, at sec into it where that is
// past its start; "" for one with none.
func (t Target) Link(sec float64) string {
	q := url.Values{}
	if t.Part > 1 {
		q.Set("p", strconv.Itoa(t.Part))
	}
	if sec >= 1 {
		q.Set("t", strconv.Itoa(int(sec)))
	}
	page := ""
	switch room, live := strings.CutPrefix(t.ID, "live:"); {
	case t.ID == "":
		return t.URL
	case t.Source == hub.YouTube:
		page = "https://youtu.be/" + t.ID
	case t.Source != hub.Bili:
		return ""
	case live:
		return "https://live.bilibili.com/" + room
	case strings.HasPrefix(t.ID, "ep"), strings.HasPrefix(t.ID, "ss"):
		page = "https://www.bilibili.com/bangumi/play/" + t.ID
	default:
		page = "https://www.bilibili.com/video/" + t.ID
	}
	if len(q) > 0 {
		page += "?" + q.Encode()
	}
	return page
}
