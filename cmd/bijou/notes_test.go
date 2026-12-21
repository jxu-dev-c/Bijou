package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/notes"
)

// notesApp keeps what it was asked.
type notesApp struct {
	app
	add  agentapi.NoteAdd
	edit agentapi.NoteEdit
	rm   string
}

var aNote = agentapi.OneNote{Schema: agentapi.NoteSchema, Note: notes.Note{ID: "n_1", Text: "x", Target: notes.Video{Source: hub.Bili, ID: "BV1"}}}

func (a *notesApp) NoteAdd(_ context.Context, q agentapi.NoteAdd) (agentapi.OneNote, error) {
	a.add = q
	return aNote, nil
}

func (a *notesApp) NoteEdit(_ context.Context, q agentapi.NoteEdit) (agentapi.OneNote, error) {
	a.edit = q
	return aNote, nil
}

func (a *notesApp) NoteRemove(_ context.Context, id string) (agentapi.OneNote, error) {
	a.rm = id
	return aNote, nil
}

func TestNotesCommands(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	p := &notesApp{app: app{st: agentapi.Status{AgentRead: true}}}
	serveApp(t, c, p)
	do := func(want int, args ...string) {
		t.Helper()
		out.Reset()
		if code := run(args, c); code != want {
			t.Fatalf("%q: exit %d, want %d; %s %s", args, code, want, out, errOut)
		}
	}
	do(exitOK, "notes", "add", "一条 <b>", "--at", "-10s", "--tag", "a,b", "--tag", "c", "--by", "agent", "--quote=30s")
	if p.add.Text != "一条 <b>" || p.add.At != "-10s" || strings.Join(p.add.Tags, " ") != "a b c" || p.add.By != "agent" || p.add.Quote != "30s" {
		t.Fatalf("add = %+v", p.add)
	}
	do(exitOK, "notes", "edit", "n_1", "新的", "--tag", "")
	if p.edit.ID != "n_1" || *p.edit.Text != "新的" || p.edit.At != nil || p.edit.Tags == nil || len(*p.edit.Tags) != 0 {
		t.Fatalf("edit = %+v", p.edit)
	}
	do(exitOK, "notes", "rm", "n_1")
	if p.rm != "n_1" {
		t.Fatal(p.rm)
	}
	do(exitUsage, "notes", "add")
	do(exitUsage, "notes", "edit", "n_1")
	do(exitUsage, "notes", "rm")
	do(exitUsage, "notes", "add", strings.Repeat("长", 1<<19))
}

// With the app not running its notes are read, and none is written.
func TestNotesOffline(t *testing.T) {
	t.Parallel()
	c, out, _ := testCLI(t)
	leaktest.Write(t, c.paths.Data)
	do := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		if code := run(args, c); code != want {
			t.Fatalf("%q: exit %d, want %d; %s", args, code, want, out)
		}
		return out.String()
	}
	do(exitNotRunning, "notes", "add", "x")
	do(exitNotRunning, "notes", "edit", "n_1", "x")
	do(exitNotRunning, "notes", "rm", "n_1")
	do(exitNotRunning, "notes", "list", "--target", "focus")
	do(exitError, "notes", "show", "n_3")
	if s := do(exitOK, "notes", "list", "--target", "youtube:dQw4w9WgXcQ"); !strings.Contains(s, "n_2") || strings.Contains(s, "n_1") {
		t.Fatal(s)
	}
	// Markdown even off a terminal, its times links to the site.
	if s := do(exitOK, "notes", "export"); !strings.Contains(s, "## [B站视频 · P2](https://www.bilibili.com/video/BV1xx411c7mD?p=2)") ||
		!strings.Contains(s, "- [12:34](https://www.bilibili.com/video/BV1xx411c7mD?p=2&t=754) 一条笔记 #概念\n\n  > 原话") {
		t.Fatal(s)
	}
	if s := do(exitOK, "notes", "export", "--links", "bijou"); !strings.Contains(s, "[12:34](bijou://open?src=bili&id=BV1xx411c7mD&p=2&t=754)") {
		t.Fatal(s)
	}
	do(exitUsage, "notes", "export", "--links", "x")
	file := filepath.Join(t.TempDir(), "notes.md")
	do(exitOK, "notes", "export", "--tag", "概念", "--out", file)
	if b, err := os.ReadFile(file); err != nil || strings.Contains(string(b), "整个视频") || !strings.Contains(string(b), "一条笔记") {
		t.Fatalf("%s, %v", b, err)
	}
}
