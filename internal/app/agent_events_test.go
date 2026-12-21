package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// What bijou watch tells of a video opened, paused, sought and left, and
// nothing while it plays at twice the rate.
func TestAgentEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	os.WriteFile(file, []byte(`{"agentRead":true}`), 0o600)
	a := testApp(&app{mode: modeYouTube})
	a.loadSettings(file)
	a.openHubLog()
	a.mode = modeYouTube
	a.startAgent()
	t.Cleanup(a.agent.close)
	advance := letAgent(a)
	a.publishNow()
	cl, err := agentapi.Dial(filepath.Join(dir, "agent.sock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	events, done := make(chan agentapi.RawEvent, 100), make(chan error, 1)
	go func() {
		done <- cl.Watch(t.Context(), agentapi.EventsQuery{}, func(e agentapi.RawEvent) error { events <- e; return nil })
	}()
	want := func(types ...string) {
		t.Helper()
		for _, typ := range types {
			select {
			case e := <-events:
				if e.Type != typ {
					t.Fatalf("got %s %s, want %s", e.Type, e.Payload, typ)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no %s", typ)
			}
		}
	}
	want(agentapi.EventSnapshot)
	yp, vp := playYT(a, "dQw4w9WgXcQ")
	vp.pos = 10 * time.Second
	a.publishNow()
	want(agentapi.EventOpened, agentapi.EventFocus)
	a.setSpeed(modeYouTube, 2)
	for range 20 {
		advance(500 * time.Millisecond)
		vp.pos += time.Second
		a.publishNow()
	}
	yp.paused = true
	a.publishNow()
	want(agentapi.EventState)
	advance(time.Second)
	vp.pos = 200 * time.Second
	a.publishNow()
	want(agentapi.EventSeeked, agentapi.EventChapter)
	yp.finished = true
	a.publishNow()
	want(agentapi.EventState)
	if _, err := a.agent.NoteAdd(t.Context(), agentapi.NoteAdd{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	want(agentapi.EventNote)
	a.agent.close()
	want()
	if err := <-done; agentapi.Code(err) != agentapi.CodeAppNotRunning {
		t.Fatalf("the app quit: %v", err)
	}
}
