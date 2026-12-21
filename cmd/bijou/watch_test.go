package main

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

type watchApp struct {
	app
	events agentapi.Broker
}

func (a *watchApp) Events() *agentapi.Broker { return &a.events }
func (a *watchApp) Now(context.Context) (agentapi.NowPlaying, error) {
	return agentapi.NowPlaying{Schema: agentapi.NowSchema, Players: []agentapi.PlayerSnapshot{}}, nil
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestWatchCommand(t *testing.T) {
	t.Parallel()
	c, _, _ := testCLI(t)
	var out lockedBuffer
	c.stdout = &out
	ctx, cancel := context.WithCancel(t.Context())
	c.ctx = ctx
	if code := run([]string{"watch"}, c); code != exitNotRunning {
		t.Fatalf("not running: exit %d", code)
	}
	if code := run([]string{"watch", "--types", "nope"}, c); code != exitUsage {
		t.Fatalf("a type there is not: exit %d", code)
	}
	p := &watchApp{app: app{st: agentapi.Status{AgentRead: true}}}
	serveApp(t, c, p)
	start := func(until string) <-chan int {
		t.Helper()
		done := make(chan int, 1)
		go func() { done <- run([]string{"watch", "--types", "playback.seeked"}, c) }()
		for range 400 {
			if p.events.Watching() == 1 && strings.Contains(out.String(), until) {
				return done
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("no %s in %s", until, out.String())
		return nil
	}
	done := start(`"type":"snapshot"`)
	p.events.Publish(agentapi.Event{Schema: agentapi.EventSchema, Type: agentapi.EventState}, agentapi.Event{Schema: agentapi.EventSchema, Type: agentapi.EventSeeked, Slot: "main"})
	for range 400 {
		if strings.Contains(out.String(), `"playback.seeked","at"`) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s := out.String(); !strings.Contains(s, `"type":"playback.seeked"`) || strings.Contains(s, `"type":"playback.state"`) {
		t.Fatalf("out = %s", s)
	}
	p.events.End(agentapi.ReadDisabled())
	if code := <-done; code != exitDisabled {
		t.Fatalf("reading turned off: exit %d", code)
	}
	done = start("snapshot")
	cancel()
	if code := <-done; code != exitOK {
		t.Fatalf("Ctrl-C: exit %d", code)
	}
}
