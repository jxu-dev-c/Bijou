package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/notes"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// runUI runs what is posted to a's UI thread until the test ends.
func runUI(t *testing.T, a *app) {
	t.Helper()
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case fn := <-a.posted:
				fn()
			case <-stop:
				return
			}
		}
	}()
}

func wantCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	if err == nil || agentapi.Code(err) != code {
		t.Errorf("%s: %v, want %s", what, err, code)
	}
}

func TestAgentNotes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	svc := &stubBiliService{
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			if id != "av170001" && id != "BV17x411w7KC" {
				t.Errorf("asked for %q", id)
			}
			return bili.VideoDetail{Video: bili.Video{BVID: "BV17x411w7KC", AID: 170001, Title: "保加利亚妖王", Owner: bili.Author{Name: "冰封"}},
				Pages: []bili.Page{{CID: 1, Index: 1, Part: "一"}, {CID: 2, Index: 2, Part: "二", Duration: 5 * time.Minute}}}, nil
		},
	}
	a := testApp(&app{mode: modeYouTube})
	a.settingsFile = filepath.Join(dir, "settings.json")
	a.newBiliService = func(bili.Config) bili.Service { return svc }
	a.newYTService = func(yt.Config) yt.Service { return &stubYTService{} }
	a.openHubLog()
	letAgent(a)
	b, ctx := &a.agent, t.Context()
	_, vp := playYT(a, "dQw4w9WgXcQ")
	vp.pos = 754200 * time.Millisecond
	a.now = nil
	a.publishNow()
	runUI(t, a)

	n, err := b.NoteAdd(ctx, agentapi.NoteAdd{Text: "这里", At: "now", To: "+10s", Tags: []string{"#概念", "概念", " "}, By: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	if n.Note.Target != (notes.Video{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}) || *n.Note.At < 754.2 || *n.Note.At > 756 || *n.Note.AtEnd-*n.Note.At < 9.9 ||
		n.Note.VideoTitle != "YouTube 标题" || n.Note.VideoAuthor != "频道" || len(n.Note.Tags) != 1 || n.Note.Author != "agent" {
		t.Fatalf("note = %+v", n.Note)
	}
	// An av number is kept as the BV it is, with the part it names.
	m, err := b.NoteAdd(ctx, agentapi.NoteAdd{Text: "分 P", Target: "bili:av170001?p=2", At: "1:00"})
	if err != nil || m.Note.Target != (notes.Video{Source: hub.Bili, ID: "BV17x411w7KC", Part: 2}) || m.Note.VideoTitle != "保加利亚妖王 · 二" {
		t.Fatalf("note = %+v, %v", m.Note, err)
	}
	for name, q := range map[string]agentapi.NoteAdd{
		"no text":         {Text: " "},
		"now of another":  {Text: "x", Target: "bili:BV17x411w7KC", At: "now"},
		"no such part":    {Text: "x", Target: "bili:BV17x411w7KC?p=3"},
		"past the end":    {Text: "x", Target: "bili:BV17x411w7KC?p=2", At: "10:00"},
		"before its time": {Text: "x", At: "2:00", To: "1:00"},
		"by whom":         {Text: "x", By: "me"},
	} {
		_, err := b.NoteAdd(ctx, q)
		wantCode(t, name, err, agentapi.CodeBadRequest)
	}
	_, err = b.NoteAdd(ctx, agentapi.NoteAdd{Text: "x", Target: "side"})
	wantCode(t, "an empty slot", err, agentapi.CodeNotFound)

	for target, want := range map[string]string{"": m.Note.ID, "focus": n.Note.ID, "bili:av170001?p=2": m.Note.ID, "youtube:dQw4w9WgXcQ": n.Note.ID} {
		list, err := b.Notes(ctx, agentapi.NotesQuery{Target: target})
		if err != nil || len(list.Items) == 0 || list.Items[0].ID != want || (target != "" && len(list.Items) != 1) {
			t.Errorf("notes of %q = %+v, %v", target, list.Items, err)
		}
	}
	text, at, none := "改了", "2:00", "none"
	if e, err := b.NoteEdit(ctx, agentapi.NoteEdit{ID: n.Note.ID, Text: &text, At: &at}); err != nil || e.Note.Text != text || *e.Note.At != 120 || *e.Note.AtEnd < 760 {
		t.Fatalf("edit = %+v, %v", e.Note, err)
	}
	if e, err := b.NoteEdit(ctx, agentapi.NoteEdit{ID: n.Note.ID, At: &none}); err != nil || e.Note.At != nil || e.Note.AtEnd != nil {
		t.Fatalf("edit = %+v, %v", e.Note, err)
	}
	_, err = b.NoteEdit(ctx, agentapi.NoteEdit{ID: "n_x", Text: &text})
	wantCode(t, "editing none", err, agentapi.CodeNotFound)

	a.hub.Clear("")
	if list, _ := b.Notes(ctx, agentapi.NotesQuery{}); len(list.Items) != 2 {
		t.Fatalf("clearing the history left %d notes", len(list.Items))
	}
	if _, err := b.NoteRemove(ctx, m.Note.ID); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, notes.File)); err != nil {
		t.Fatal(err)
	} else {
		leaktest.Check(t, "notes.json", raw)
	}
}

// What the site answered is kept a minute for the account that asked, and
// its requests start apart.
func TestAgentFetch(t *testing.T) {
	t.Parallel()
	s := &agentSite{every: 30 * time.Millisecond}
	s.own("a")
	ctx, calls := t.Context(), 0
	ask := func(key string, refresh bool) {
		t.Helper()
		if _, at, err := agentFetch(ctx, s, key, refresh, func(context.Context) (int, error) { calls++; return calls, nil }); err != nil || at.IsZero() {
			t.Fatal(err)
		}
	}
	ask("k", false)
	ask("k", false)
	if calls != 1 {
		t.Fatalf("the same key asked %d times", calls)
	}
	start := time.Now()
	ask("k", true)
	ask("j", false)
	if d := time.Since(start); calls != 3 || d < 30*time.Millisecond {
		t.Fatalf("%d calls in %v", calls, d)
	}
	s.own("a")
	ask("k", false)
	s.own("b")
	ask("k", false)
	if calls != 4 {
		t.Fatalf("another account's: %d calls", calls)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	s.turns() <- struct{}{}
	s.turns() <- struct{}{}
	if _, _, err := agentFetch(gone, s, "x", false, func(context.Context) (int, error) { t.Error("asked"); return 0, nil }); err == nil {
		t.Fatal("no turn, no error")
	}
}
