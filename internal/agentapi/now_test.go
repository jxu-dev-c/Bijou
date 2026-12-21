package agentapi

import (
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestFocus(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)
	at := func(sec int) *time.Time { u := t0.Add(time.Duration(sec) * time.Second); return &u }
	player := func(slot string, input *time.Time) PlayerSnapshot {
		return PlayerSnapshot{Slot: slot, LastInputAt: input}
	}
	for _, tc := range []struct {
		name         string
		players      []PlayerSnapshot
		slot, reason string
	}{
		{"nothing plays", nil, "", ""},
		{"only main", []PlayerSnapshot{player(SlotMain, nil)}, SlotMain, FocusOnlyPlayer},
		{"only the side, though never touched", []PlayerSnapshot{player(SlotSide, nil)}, SlotSide, FocusOnlyPlayer},
		{"the side touched last", []PlayerSnapshot{player(SlotMain, at(1)), player(SlotSide, at(2))}, SlotSide, FocusLastInput},
		{"main touched last", []PlayerSnapshot{player(SlotMain, at(3)), player(SlotSide, at(2))}, SlotMain, FocusLastInput},
		{"only the side touched", []PlayerSnapshot{player(SlotMain, nil), player(SlotSide, at(2))}, SlotSide, FocusLastInput},
		{"touched at once", []PlayerSnapshot{player(SlotSide, at(2)), player(SlotMain, at(2))}, SlotMain, FocusLastInput},
		{"neither touched", []PlayerSnapshot{player(SlotSide, nil), player(SlotMain, nil)}, SlotMain, FocusDefaultMain},
		{"a zero time is no touch", []PlayerSnapshot{player(SlotMain, nil), player(SlotSide, &time.Time{})}, SlotMain, FocusDefaultMain},
	} {
		if slot, reason := Focus(tc.players); slot != tc.slot || reason != tc.reason {
			t.Errorf("%s: %q, %q; want %q, %q", tc.name, slot, reason, tc.slot, tc.reason)
		}
	}
}

func TestResolveFocus(t *testing.T) {
	side := SlotSide
	n := NowPlaying{Focused: &side, Players: []PlayerSnapshot{
		{Slot: SlotMain, Source: hub.Bili, Target: Target{Source: hub.Bili, ID: "ep7"}, SeasonID: 3, WindowMode: WindowPIP},
		{Slot: SlotSide, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}},
	}}
	for in, want := range map[string]string{
		"": SlotSide, "main": SlotMain, "side": SlotSide, "pip": SlotMain,
		"youtube:dQw4w9WgXcQ": SlotSide, "bili:ep7": SlotMain, "bili:ss3": SlotMain, "bili:BV1xx411c7mD": "", "youtube:dqw4w9wgxcq": "",
	} {
		target, err := ParseTarget(in)
		if err != nil {
			t.Fatal(err)
		}
		p, err := n.ResolveFocus(target)
		if err != nil || (p == nil) != (want == "") || p != nil && p.Slot != want {
			t.Errorf("%q = %+v, %v; want %q", in, p, err, want)
		}
	}
	n.Players = n.Players[1:]
	n.Players[0].Target = Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}
	for part, plays := range map[int]bool{0: false, 1: false, 2: true} {
		if p, _ := n.ResolveFocus(Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: part}); (p != nil) != plays {
			t.Errorf("part %d plays: %v", part, p != nil)
		}
	}
	n = NowPlaying{LastFocused: &LastFocused{Title: "刚才的"}}
	for _, slot := range []string{SlotFocus, SlotMain, SlotSide, SlotPIP} {
		_, err := n.ResolveFocus(Target{Slot: slot})
		if e, ok := err.(*Error); !ok || e.Code != CodeNotFound || e.LastFocused != n.LastFocused {
			t.Errorf("%s with nothing playing: %+v", slot, err)
		}
	}
}

// Every id a list or a player gives reads back as the same target.
func TestTargetsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		item Item
		want string
		link string // at 754 s
	}{
		{Item{Source: hub.Bili, ID: "BV1xx411c7mD"}, "bili:BV1xx411c7mD", "https://www.bilibili.com/video/BV1xx411c7mD?t=754"},
		{Item{Source: hub.Bili, ID: "BV1xx411c7mD", Ref: 123}, "bili:BV1xx411c7mD", "https://www.bilibili.com/video/BV1xx411c7mD?t=754"},
		{Item{Source: hub.Bili, ID: "ss33", Ref: 777, Episode: 3}, "bili:ep777", "https://www.bilibili.com/bangumi/play/ep777?t=754"},
		{Item{Source: hub.Bili, ID: "ss33"}, "bili:ss33", "https://www.bilibili.com/bangumi/play/ss33?t=754"},
		{Item{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}, "youtube:dQw4w9WgXcQ", "https://youtu.be/dQw4w9WgXcQ?t=754"},
	} {
		target := ItemTarget(tc.item)
		if target.String() != tc.want || target.Link(754.2) != tc.link {
			t.Errorf("%+v = %s, %s; want %s, %s", tc.item, target, target.Link(754.2), tc.want, tc.link)
		}
		for _, in := range []string{target.String(), target.Link(754.2)} {
			if got, err := ParseTarget(in); err != nil || got != target {
				t.Errorf("ParseTarget(%q) = %+v, %v; want %+v", in, got, err, target)
			}
		}
	}
	for _, in := range []Target{{Slot: SlotSide}, {Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, {Source: hub.Bili, ID: "live:7"}, {Source: hub.Bili, URL: "https://b23.tv/abc"}} {
		if got, err := ParseTarget(in.String()); err != nil || got != in {
			t.Errorf("ParseTarget(%q) = %+v, %v; want %+v", in, got, err, in)
		}
	}
	if got := (Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}).Link(754); got != "https://www.bilibili.com/video/BV1xx411c7mD?p=2&t=754" {
		t.Errorf("a part's link is %s", got)
	}
}

// Where a player is since it was observed: playing on at its rate, to the
// video's end, unless it stands still.
func TestPlayerAt(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 20, 15, 0, 0, time.UTC)
	pos := 100.0
	p := PlayerSnapshot{PositionSec: &pos, DurationSec: 120, Rate: 1.5, ObservedAt: t0}
	if got := p.At(t0.Add(4 * time.Second)); got != 106 {
		t.Errorf("4 s on at 1.5x: %v", got)
	}
	if got := p.At(t0.Add(time.Minute)); got != 120 {
		t.Errorf("past the end: %v", got)
	}
	if got := p.At(t0.Add(-time.Minute)); got != 100 {
		t.Errorf("before it was observed: %v", got)
	}
	for name, still := range map[string]func(p *PlayerSnapshot){
		"paused":    func(p *PlayerSnapshot) { p.Paused = true },
		"buffering": func(p *PlayerSnapshot) { p.Buffering = true },
		"seeking":   func(p *PlayerSnapshot) { p.Seeking = true },
	} {
		q := p
		still(&q)
		if got := q.At(t0.Add(4 * time.Second)); got != 100 {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := (PlayerSnapshot{IsLive: true, Rate: 1, ObservedAt: t0}).At(t0.Add(time.Hour)); got != 0 {
		t.Errorf("live: %v", got)
	}
}
