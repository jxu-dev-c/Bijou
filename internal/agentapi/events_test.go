package agentapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// at is a snapshot after sec seconds with one player, as change leaves it.
func nowAt(sec, pos float64, change ...func(p *PlayerSnapshot)) NowPlaying {
	when := time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC).Add(seconds(sec))
	p := PlayerSnapshot{Slot: SlotMain, Source: hub.YouTube, Target: Target{Source: hub.YouTube, ID: "a"}, PositionSec: &pos, DurationSec: 600, Rate: 1, ObservedAt: when}
	for _, c := range change {
		c(&p)
	}
	slot := p.Slot
	return NowPlaying{Schema: NowSchema, ObservedAt: when, Focused: &slot, Players: []PlayerSnapshot{p}}
}

func TestDiffer(t *testing.T) {
	paused := func(p *PlayerSnapshot) { p.Paused = true }
	buffering := func(p *PlayerSnapshot) { p.Buffering = true }
	seeking := func(p *PlayerSnapshot) { p.Seeking = true }
	ended := func(p *PlayerSnapshot) { p.Paused, p.Ended = true, true }
	twice := func(p *PlayerSnapshot) { p.Rate = 2 }
	live := func(p *PlayerSnapshot) { p.IsLive, p.PositionSec = true, nil }
	loading := func(p *PlayerSnapshot) { p.Buffering, p.DurationSec = true, 0 }
	chapter := func(i int) func(p *PlayerSnapshot) {
		return func(p *PlayerSnapshot) { p.Chapter = &NowChapter{Index: i, Start: float64(i) * 100} }
	}
	part := func(id string, n int) func(p *PlayerSnapshot) {
		return func(p *PlayerSnapshot) { p.Target = Target{Source: hub.Bili, ID: id, Part: n} }
	}
	none := NowPlaying{ObservedAt: time.Date(2026, 12, 13, 20, 1, 0, 0, time.UTC)}
	both := nowAt(1, 1)
	side := both.Players[0]
	side.Slot, side.Target = SlotSide, Target{Source: hub.Bili, ID: "BV1"}
	both.Players = append(both.Players, side)
	sideFocused := both
	other := SlotSide
	sideFocused.Focused = &other

	for name, tc := range map[string]struct {
		in   []NowPlaying
		want string // after the first
	}{
		"playing on":               {[]NowPlaying{nowAt(0, 10), nowAt(.25, 10.25), nowAt(.5, 10.5), nowAt(4, 14)}, ""},
		"at twice the rate":        {[]NowPlaying{nowAt(0, 10, twice), nowAt(5, 20, twice), nowAt(10, 30, twice)}, ""},
		"no snapshot for a minute": {[]NowPlaying{nowAt(0, 10), nowAt(60, 70)}, ""},
		"a stall not yet told of":  {[]NowPlaying{nowAt(0, 10), nowAt(4, 10), nowAt(5, 10, buffering), nowAt(6, 11)}, "playback.state:buffering playback.state:playing"},
		"pausing":                  {[]NowPlaying{nowAt(0, 10), nowAt(1, 11, paused), nowAt(90, 11, paused), nowAt(91, 11)}, "playback.state:paused playback.state:playing"},
		"ending":                   {[]NowPlaying{nowAt(0, 599), nowAt(1, 600, ended)}, "playback.state:ended"},
		"a jump":                   {[]NowPlaying{nowAt(0, 10), nowAt(1, 100)}, "playback.seeked:10-100"},
		"a jump back":              {[]NowPlaying{nowAt(0, 100), nowAt(1, 90)}, "playback.seeked:100-90"},
		"a jump while paused":      {[]NowPlaying{nowAt(0, 100, paused), nowAt(1, 105, paused)}, "playback.seeked:100-105"},
		"a drag":                   {[]NowPlaying{nowAt(0, 100), nowAt(1, 200, seeking), nowAt(2, 300, seeking), nowAt(20, 110, buffering), nowAt(21, 110)}, "playback.state:buffering playback.seeked:100-110 playback.state:playing"},
		"a drag let go of":         {[]NowPlaying{nowAt(0, 100, paused), nowAt(1, 200, seeking), nowAt(2, 100.5, paused)}, ""},
		"resuming where it was":    {[]NowPlaying{nowAt(0, 0, loading), nowAt(1, 0, buffering), nowAt(2, 300), nowAt(3, 301)}, "playback.state:playing"},
		"chapters":                 {[]NowPlaying{nowAt(0, 100, chapter(1)), nowAt(1, 101, chapter(1)), nowAt(2, 102, chapter(2))}, "chapter.changed:2"},
		"chapters dragged over":    {[]NowPlaying{nowAt(0, 100, chapter(1)), nowAt(1, 200, chapter(2), seeking), nowAt(2, 300, chapter(3))}, "playback.seeked:100-300 chapter.changed:3"},
		"chapters come later":      {[]NowPlaying{nowAt(0, 100), nowAt(1, 101, chapter(1))}, "chapter.changed:1"},
		"another video":            {[]NowPlaying{nowAt(0, 100), nowAt(1, 0, part("BV1", 0)), nowAt(2, 1, part("BV1", 1))}, "video.opened:bili:BV1"},
		"another part":             {[]NowPlaying{nowAt(0, 100, part("BV1", 1)), nowAt(1, 0, part("BV1", 2))}, "video.opened:bili:BV1?p=2"},
		"another episode":          {[]NowPlaying{nowAt(0, 100, part("ep1", 0)), nowAt(1, 0, part("ep2", 0))}, "video.opened:bili:ep2"},
		"a live stream":            {[]NowPlaying{nowAt(0, 0, live), nowAt(90, 0, live)}, ""},
		"leaving":                  {[]NowPlaying{nowAt(0, 100), none, nowAt(90, 5)}, "video.closed: focus.changed:- video.opened:youtube:a focus.changed:main"},
		"the split screen":         {[]NowPlaying{nowAt(0, 0), both, sideFocused, nowAt(2, 2)}, "video.opened:bili:BV1 focus.changed:side video.closed: focus.changed:main"},
	} {
		var d Differ
		var got []string
		for i, n := range tc.in {
			events := d.Next(n)
			if i == 0 {
				if len(events) != 2 || events[0].Type != EventOpened || events[1].Type != EventFocus {
					t.Errorf("%s begins with %+v", name, events)
				}
				continue
			}
			for _, e := range events {
				s := e.Type + ":"
				switch p := e.Payload.(type) {
				case PlaybackState:
					s += p.State
				case PlaybackSeeked:
					s += fmt.Sprintf("%v-%v", p.FromSec, p.ToSec)
				case NowChapter:
					s += fmt.Sprint(p.Index)
				case PlayerSnapshot:
					s += p.Target.String()
				case FocusChanged:
					if p.Focused == nil {
						s += "-"
					} else {
						s += *p.Focused
					}
				}
				got = append(got, s)
			}
		}
		if g := strings.Join(got, " "); g != tc.want {
			t.Errorf("%s = %q, want %q", name, g, tc.want)
		}
	}
}

// eventsApp has events and a read switch a test turns.
type eventsApp struct {
	fakeProvider
	events Broker
}

func (p *eventsApp) Events() *Broker { return &p.events }
func (p *eventsApp) Now(context.Context) (NowPlaying, error) {
	return NowPlaying{Schema: NowSchema, Players: []PlayerSnapshot{}}, nil
}

func seekedEvent(slot string) Event {
	return Event{Schema: EventSchema, Type: EventSeeked, Slot: slot, Payload: PlaybackSeeked{ToSec: 1}}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("never: " + what)
}

func TestWatch(t *testing.T) {
	t.Parallel()
	path := sockPath(t)
	p := &eventsApp{fakeProvider: fakeProvider{st: Status{AgentRead: true}}}
	srv, err := Listen(path, p)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	watch := func(ctx context.Context, q EventsQuery) (<-chan RawEvent, <-chan error) {
		cl, err := Dial(path, 200*time.Millisecond) // which the stream outlives
		if err != nil {
			t.Fatal(err)
		}
		events, done := make(chan RawEvent, 1000), make(chan error, 1)
		go func() { done <- cl.Watch(ctx, q, func(e RawEvent) error { events <- e; return nil }) }()
		if e := <-events; e.Type != EventSnapshot || !strings.Contains(string(e.Payload), NowSchema) {
			t.Fatalf("first event = %+v", e)
		}
		return events, done
	}
	next := func(events <-chan RawEvent) RawEvent {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
			return RawEvent{}
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	all, allDone := watch(ctx, EventsQuery{})
	some, someDone := watch(t.Context(), EventsQuery{Types: []string{EventSeeked, EventNote}, Slot: SlotMain})
	time.Sleep(300 * time.Millisecond)
	p.events.Publish(seekedEvent(SlotSide), Event{Type: EventState, Slot: SlotMain}, seekedEvent(SlotMain), Event{Type: EventNote})
	for _, want := range []string{EventSeeked, EventState, EventSeeked, EventNote} {
		if e := next(all); e.Type != want {
			t.Fatalf("got %s, want %s", e.Type, want)
		}
	}
	for _, want := range []string{EventSeeked, EventNote} {
		if e := next(some); e.Type != want || e.Slot == SlotSide {
			t.Fatalf("filtered: got %+v, want %s", e, want)
		}
	}
	// Ctrl-C is no failure.
	cancel()
	if err := <-allDone; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the one gone is forgotten", func() bool { return p.events.Watching() == 1 })

	// The switch off ends it at once, and says why.
	p.mu.Lock()
	p.st.AgentRead = false
	p.mu.Unlock()
	p.events.End(ReadDisabled())
	if err := <-someDone; Code(err) != CodeAgentDisabled {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.st.AgentRead = true
	p.mu.Unlock()
	_, done := watch(t.Context(), EventsQuery{})
	srv.Close()
	if err := <-done; Code(err) != CodeAppNotRunning {
		t.Fatalf("the app quit: %v", err)
	}
	if _, err := ParseEventsQuery(map[string][]string{"types": {"ping,nope"}}); Code(err) != CodeBadRequest {
		t.Fatal(err)
	}
}

// Who never reads costs no more than its queue, keeps nobody waiting, and
// is told what it lost.
func TestWatchNotReading(t *testing.T) {
	t.Parallel()
	path := sockPath(t)
	p := &eventsApp{fakeProvider: fakeProvider{st: Status{AgentRead: true}}}
	srv, err := Listen(path, p)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(conn, "GET "+RouteEvents+" HTTP/1.1\r\nHost: x\r\n\r\n")
	waitFor(t, "it watches", func() bool { return p.events.Watching() == 1 })
	big := Event{Schema: EventSchema, Type: EventNote, Payload: strings.Repeat("x", 4096)}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	const n = 100000
	for range n {
		p.events.Publish(big)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("publishing %d took %v", n, d)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if grew := int64(after.HeapAlloc) - int64(before.HeapAlloc); grew > 16<<20 {
		t.Errorf("the heap grew by %d MB", grew>>20)
	}
	p.events.mu.Lock()
	for s := range p.events.subs {
		if len(s.queue) > eventQueue || s.dropped == 0 {
			t.Errorf("queue %d, dropped %d", len(s.queue), s.dropped)
		}
	}
	p.events.mu.Unlock()

	// Reading again, it hears of the loss, then how things stand.
	var types []string
	dec := json.NewDecoder(&chunked{conn: conn})
	for !slices.Contains(types, EventDropped) || types[len(types)-1] != EventSnapshot {
		var e RawEvent
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		if err := dec.Decode(&e); err != nil {
			t.Fatalf("%v after %d events", err, len(types))
		}
		types = append(types, e.Type)
	}
	conn.Close()
	waitFor(t, "the one gone is forgotten", func() bool { p.events.Publish(big); return p.events.Watching() == 0 })
}

// chunked is an HTTP answer's body, read off conn by hand.
type chunked struct {
	conn net.Conn
	body io.Reader
}

func (c *chunked) Read(p []byte) (int, error) {
	if c.body == nil {
		resp, err := readResponse(c.conn)
		if err != nil {
			return 0, errors.Join(errors.New("no answer"), err)
		}
		c.body = resp
	}
	return c.body.Read(p)
}

func readResponse(conn net.Conn) (io.Reader, error) {
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
