package agentapi

import (
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

func TestFocus(t *testing.T) {
	if slot, reason := Focus(nil); slot != "" || reason != "" {
		t.Errorf("nothing plays: %q, %q", slot, reason)
	}
	if slot, reason := Focus([]PlayerSnapshot{{Slot: SlotMain}}); slot != SlotMain || reason != FocusOnlyPlayer {
		t.Errorf("only main: %q, %q", slot, reason)
	}
}

func TestResolveFocus(t *testing.T) {
	main := SlotMain
	n := NowPlaying{Focused: &main, Players: []PlayerSnapshot{
		{Slot: SlotMain, Source: hub.Bili, Target: Target{Source: hub.Bili, ID: "ep7"}, SeasonID: 3, WindowMode: WindowPIP},
	}}
	for in, want := range map[string]string{
		"": SlotMain, "main": SlotMain, "pip": SlotMain,
		"bili:ep7": SlotMain, "bili:ss3": SlotMain, "bili:BV1xx411c7mD": "", "youtube:dQw4w9WgXcQ": "",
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
	// A YouTube id is told apart by its case.
	n.Players[0] = PlayerSnapshot{Slot: SlotMain, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}}
	for id, plays := range map[string]bool{"dQw4w9WgXcQ": true, "dqw4w9wgxcq": false} {
		if p, _ := n.ResolveFocus(Target{Source: hub.YouTube, ID: id}); (p != nil) != plays {
			t.Errorf("%s plays: %v", id, p != nil)
		}
	}
	n.Players[0].Target = Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}
	for part, plays := range map[int]bool{0: false, 1: false, 2: true} {
		if p, _ := n.ResolveFocus(Target{Source: hub.Bili, ID: "BV1xx411c7mD", Part: part}); (p != nil) != plays {
			t.Errorf("part %d plays: %v", part, p != nil)
		}
	}
	n = NowPlaying{LastFocused: &LastFocused{Title: "刚才的"}}
	for _, slot := range []string{SlotFocus, SlotMain, SlotPIP} {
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
	for _, in := range []Target{{Slot: SlotMain}, {Source: hub.Bili, ID: "BV1xx411c7mD", Part: 2}, {Source: hub.Bili, ID: "live:7"}, {Source: hub.Bili, URL: "https://b23.tv/abc"}} {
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
