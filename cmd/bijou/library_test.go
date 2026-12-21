package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

type libraryApp struct {
	app
	asked agentapi.LibraryQuery
	hist  agentapi.ListQuery
}

func (a *libraryApp) Library(_ context.Context, q agentapi.LibraryQuery) (agentapi.Library, error) {
	a.asked = q
	if q.Kind == agentapi.LibraryLiked {
		return agentapi.Library{}, agentapi.NewError(agentapi.CodeNeedsLogin, "需要登录")
	}
	return agentapi.Library{Schema: agentapi.LibrarySchema, Kind: q.Kind}, nil
}

func (a *libraryApp) History(_ context.Context, q agentapi.ListQuery) (agentapi.History, error) {
	a.hist = q
	return agentapi.History{Schema: agentapi.HistorySchema, Items: []agentapi.Item{}}, nil
}

func TestLibraryCommands(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	p := &libraryApp{app: app{st: agentapi.Status{AgentRead: true}}}
	cursor := agentapi.Cursor{Source: hub.Bili, Kind: agentapi.LibraryFolder, Folder: 7, At: "2"}.String()
	for _, args := range []string{"accounts", "library folders", "library liked", "history --cloud"} {
		if code := run(strings.Fields(args), c); code != exitNotRunning {
			t.Errorf("%s with the app not running: exit %d", args, code)
		}
	}
	serveApp(t, c, p)
	do := func(want int, line string) {
		t.Helper()
		out.Reset()
		if code := run(strings.Fields(line), c); code != want {
			t.Fatalf("%s: exit %d, want %d; %s %s", line, code, want, out, errOut)
		}
	}
	do(exitOK, "library folders 7 --limit 3 --cursor "+cursor)
	if q := p.asked; q.Kind != agentapi.LibraryFolder || q.Folder != 7 || q.Limit != 3 || q.Cursor != cursor {
		t.Fatalf("asked %+v", q)
	}
	do(exitOK, "history --cloud --source bili --refresh")
	if q := p.asked; q.Kind != agentapi.LibraryHistory || !slices.Equal(q.Sources, []hub.Source{hub.Bili}) || !q.Refresh {
		t.Fatalf("asked %+v", q)
	}
	do(exitOK, "history")
	if p.hist.Local {
		t.Fatal("plain history is not the merged one")
	}
	do(exitOK, "history --local")
	if !p.hist.Local {
		t.Fatal("--local is lost")
	}
	do(exitNeedsLogin, "library liked")
	do(exitUnsupported, "library liked --source bili")
	do(exitUnsupported, "library folders --source youtube")
	do(exitUsage, "library folders abc")
	do(exitUsage, "library folders 8 --cursor "+cursor)
	do(exitUsage, "library subscriptions --cursor x")
	do(exitUsage, "history --cloud --local")
	do(exitUsage, "history --cursor "+cursor)
}
