package agentapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const EventSchema = "bijou.event/v1"

// Types of events (#28).
const (
	EventSnapshot   = "snapshot"            // what plays, first of all and after events.dropped: a NowPlaying
	EventFocus      = "focus.changed"       // FocusChanged
	EventOpened     = "video.opened"        // the PlayerSnapshot; also another part or episode
	EventClosed     = "video.closed"        // VideoClosed
	EventState      = "playback.state"      // PlaybackState
	EventSeeked     = "playback.seeked"     // PlaybackSeeked
	EventChapter    = "chapter.changed"     // the NowChapter entered
	EventNote       = "note.added"          // the note
	EventTranscript = "transcript.progress" // the TranscriptJob
	EventDropped    = "events.dropped"      // EventsDropped: this one read too slowly
	EventPing       = "ping"
	EventEnd        = "end" // the last: the *Error that ends the stream
)

// eventTypes are what --types may name; the others always come.
var eventTypes = []string{EventFocus, EventOpened, EventClosed, EventState, EventSeeked, EventChapter, EventNote, EventTranscript}

// Event is a line of the stream.
type Event struct {
	Schema  string    `json:"schema"`
	Type    string    `json:"type"`
	At      time.Time `json:"at"`
	Slot    string    `json:"slot,omitempty"`
	Payload any       `json:"payload,omitempty"`
}

type FocusChanged struct {
	Focused     *string      `json:"focused"`
	Reason      string       `json:"reason,omitempty"`
	Target      *Target      `json:"target,omitempty"`
	Title       string       `json:"title,omitempty"`
	LastFocused *LastFocused `json:"lastFocused,omitempty"`
}

type VideoClosed struct {
	Target      Target   `json:"target"`
	Title       string   `json:"title,omitempty"`
	PositionSec *float64 `json:"positionSec"`
}

// States of playback.
const (
	StatePlaying   = "playing"
	StatePaused    = "paused"
	StateBuffering = "buffering"
	StateEnded     = "ended"
)

type PlaybackState struct {
	State       string   `json:"state"`
	PositionSec *float64 `json:"positionSec"`
	Rate        float64  `json:"rate"`
}

type PlaybackSeeked struct {
	FromSec float64 `json:"fromSec"`
	ToSec   float64 `json:"toSec"`
}

type EventsDropped struct {
	Count int `json:"count"`
}

// State is what p does; while Seeking it is what it did.
func (p PlayerSnapshot) State() string {
	switch {
	case p.Ended:
		return StateEnded
	case p.Paused:
		return StatePaused
	case p.Buffering:
		return StateBuffering
	}
	return StatePlaying
}

// seekSlack is how far off from where it would have played to a position is
// no seek, in seconds.
const seekSlack = 1.5

// Differ tells what happened between one snapshot and the next. It belongs
// to one goroutine; it holds no clock but the snapshots' own.
type Differ struct {
	last NowPlaying
	seen map[string]seenPlayer // by slot
}

type seenPlayer struct {
	state   string
	chapter *NowChapter // that it was last in
	// from is where a seek under way left, at the last snapshot before it.
	from    PlayerSnapshot
	seeking bool
	settled bool // it has played or stood somewhere, so from holds
}

// Next is what happened since the last n it was given.
func (d *Differ) Next(n NowPlaying) []Event {
	var out []Event
	add := func(typ, slot string, payload any) {
		out = append(out, Event{Schema: EventSchema, Type: typ, At: n.ObservedAt, Slot: slot, Payload: payload})
	}
	if d.seen == nil {
		d.seen = map[string]seenPlayer{}
	}
	for _, p := range d.last.Players {
		if _, ok := n.Player(p.Slot); !ok {
			delete(d.seen, p.Slot)
			add(EventClosed, p.Slot, VideoClosed{Target: p.Target, Title: p.Title, PositionSec: p.PositionSec})
		}
	}
	for _, p := range n.Players {
		old, had := d.last.Player(p.Slot)
		s := d.seen[p.Slot]
		if !had || !old.Target.Plays(p.Target) {
			s = seenPlayer{state: p.State()}
			add(EventOpened, p.Slot, p)
		} else {
			if !p.Seeking && s.state != p.State() {
				s.state = p.State()
				add(EventState, p.Slot, PlaybackState{State: s.state, PositionSec: p.PositionSec, Rate: p.Rate})
			}
			if !p.IsLive && !p.Seeking && s.settled {
				if from, ok := seeked(s, p); ok {
					add(EventSeeked, p.Slot, PlaybackSeeked{FromSec: from, ToSec: p.Pos()})
				}
			}
			if !p.Seeking && p.Chapter != nil && !sameChapter(s.chapter, p.Chapter) {
				add(EventChapter, p.Slot, *p.Chapter)
			}
		}
		if p.Seeking {
			s.seeking = true
		} else {
			// Until its length is known and it has shown a picture, a video
			// is on its way to where it was left, which is no seek.
			s.settled = s.settled || p.DurationSec > 0 && !p.Buffering
			s.from, s.seeking, s.chapter = p, false, p.Chapter
		}
		d.seen[p.Slot] = s
	}
	if (n.Focused == nil) != (d.last.Focused == nil) || n.Focused != nil && *n.Focused != *d.last.Focused {
		f := FocusChanged{Focused: n.Focused, Reason: n.FocusReason, LastFocused: n.LastFocused}
		slot := ""
		if n.Focused != nil {
			slot = *n.Focused
			if p, ok := n.Player(slot); ok {
				f.Target, f.Title = &p.Target, p.Title
			}
		}
		add(EventFocus, slot, f)
	}
	d.last = n
	return out
}

func sameChapter(a, b *NowChapter) bool {
	return a != nil && b != nil && a.Index == b.Index && a.Start == b.Start && a.Title == b.Title
}

// seeked reports whether p is somewhere playing on from s would not have
// come to, and where it was. It may have come less far than its rate has
// it: a picture that stood still is told of only a while later.
func seeked(s seenPlayer, p PlayerSnapshot) (float64, bool) {
	from, to := s.from.Pos(), p.Pos()
	ahead := 0.0
	if !s.seeking {
		ahead = max(0, p.ObservedAt.Sub(s.from.ObservedAt).Seconds()) * max(s.from.Rate, p.Rate)
	}
	return from, to < from-seekSlack || to > from+ahead+seekSlack
}

// Broker hands events to whoever watches. Publishing never waits: one who
// does not read has the events past its queue dropped, and is told how many.
type Broker struct {
	mu   sync.Mutex
	subs map[*subscriber]bool
}

const eventQueue = 256

type subscriber struct {
	types   []string // nil for all
	slot    string   // "" for all
	queue   []Event
	dropped int
	end     *Error
	wake    chan struct{}
}

func (s *subscriber) wants(e Event) bool {
	if !slices.Contains(eventTypes, e.Type) {
		return true
	}
	return (s.types == nil || slices.Contains(s.types, e.Type)) && (s.slot == "" || e.Slot == "" || e.Slot == s.slot)
}

func (s *subscriber) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (b *Broker) Publish(events ...Event) {
	if len(events) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		for _, e := range events {
			if !s.wants(e) {
				continue
			}
			if len(s.queue) >= eventQueue || s.dropped > 0 {
				s.dropped++ // and all after, so what comes is in order
			} else {
				s.queue = append(s.queue, e)
			}
		}
		s.signal()
	}
}

// End ends every stream with why.
func (b *Broker) End(why *Error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs {
		s.end = why
		s.signal()
	}
}

// Watching is how many do.
func (b *Broker) Watching() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

func (b *Broker) subscribe(q EventsQuery) *subscriber {
	s := &subscriber{types: q.Types, slot: q.Slot, wake: make(chan struct{}, 1)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[*subscriber]bool{}
	}
	b.subs[s] = true
	return s
}

func (b *Broker) unsubscribe(s *subscriber) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.subs, s)
}

func (b *Broker) take(s *subscriber) (events []Event, dropped int, end *Error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	events, dropped, end = s.queue, s.dropped, s.end
	s.queue, s.dropped = nil, 0
	return events, dropped, end
}

// EventsQuery asks for events of Types, all when nil, and of Slot.
type EventsQuery struct {
	Types []string
	Slot  string
}

func (q EventsQuery) Values() url.Values {
	v := url.Values{}
	if len(q.Types) > 0 {
		v.Set("types", strings.Join(q.Types, ","))
	}
	if q.Slot != "" {
		v.Set("slot", q.Slot)
	}
	return v
}

func ParseEventsQuery(v url.Values) (EventsQuery, error) {
	q := EventsQuery{Slot: v.Get("slot")}
	if q.Slot != "" && q.Slot != SlotMain && q.Slot != SlotSide {
		return q, NewError(CodeBadRequest, fmt.Sprintf("--slot %q 不是 main 或 side", q.Slot))
	}
	for _, t := range strings.Split(v.Get("types"), ",") {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		if !slices.Contains(eventTypes, t) {
			return q, NewError(CodeBadRequest, fmt.Sprintf("没有 %q 这种事件：可以用 %s", t, strings.Join(eventTypes, "、")))
		}
		q.Types = append(q.Types, t)
	}
	return q, nil
}

const (
	// pingEvery is the heartbeat; a client that hears none for silentFor
	// takes the app for gone.
	pingEvery = 15 * time.Second
	silentFor = 3 * pingEvery
	// writeWithin is how long a subscriber that does not read is kept.
	writeWithin = 30 * time.Second
)

// serveEvents streams events until the client goes, the app ends them or
// the client stops reading.
func serveEvents(w http.ResponseWriter, r *http.Request, p Provider) {
	q, err := ParseEventsQuery(r.URL.Query())
	if err != nil {
		writeError(w, AsError(err))
		return
	}
	b := p.Events()
	s := b.subscribe(q)
	defer b.unsubscribe(s)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	send := func(typ string, payload any) error {
		return enc.Encode(Event{Schema: EventSchema, Type: typ, At: time.Now().UTC(), Payload: payload})
	}
	snapshot := func() error {
		n, err := p.Now(r.Context())
		if err != nil {
			return err
		}
		return send(EventSnapshot, n)
	}
	if aw, ok := w.(*auditWriter); ok {
		aw.log()
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	begun := false
	for {
		_ = rc.SetWriteDeadline(time.Now().Add(writeWithin))
		if !begun {
			begun = true
			if snapshot() != nil {
				return
			}
		}
		events, dropped, end := b.take(s)
		for _, e := range events {
			if enc.Encode(e) != nil {
				return
			}
		}
		if dropped > 0 && (send(EventDropped, EventsDropped{Count: dropped}) != nil || snapshot() != nil) {
			return
		}
		if end == nil && !p.Status().AgentRead { // turned off as this one came
			end = ReadDisabled()
		}
		if end != nil {
			_ = send(EventEnd, map[string]*Error{"error": end})
			_ = rc.Flush()
			return
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.wake:
		case <-ping.C:
			if send(EventPing, nil) != nil {
				return
			}
		}
	}
}

// RawEvent is an event as a client reads it: Line as it came.
type RawEvent struct {
	Type    string          `json:"type"`
	At      time.Time       `json:"at"`
	Slot    string          `json:"slot"`
	Payload json.RawMessage `json:"payload"`
	Line    []byte          `json:"-"`
}

// Watch reads events to each until ctx ends, each fails, or the stream does:
// then the error tells why, app_not_running where the app quit.
func (c *Client) Watch(ctx context.Context, q EventsQuery, each func(e RawEvent) error) error {
	return c.stream(ctx, RouteEvents, q.Values(), func(line []byte) error {
		e := RawEvent{Line: line}
		if err := json.Unmarshal(line, &e); err != nil {
			return noAnswer(err)
		}
		if e.Type == EventEnd {
			var end struct {
				Error *Error `json:"error"`
			}
			if json.Unmarshal(e.Payload, &end) == nil && end.Error != nil {
				return end.Error
			}
			return notRunning()
		}
		return each(e)
	})
}
