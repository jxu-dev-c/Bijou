package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

type transcriptApp struct {
	app
	asked agentapi.TranscriptQuery
}

func (a *transcriptApp) Transcript(_ context.Context, q agentapi.TranscriptQuery) (agentapi.Transcript, error) {
	if a.asked = q; q.Lang == "fr" {
		return agentapi.Transcript{}, agentapi.NewError(agentapi.CodeNoTranscript, "没有")
	}
	return agentapi.Transcript{Schema: agentapi.TranscriptSchema, Target: agentapi.VideoTarget{Target: agentapi.Target{Source: hub.YouTube, ID: "dQw4w9WgXcQ"}},
		Segments: []agentapi.Segment{{Start: 754, End: 756, Text: "一句"}}}, nil
}

func TestTranscriptCommand(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	if code := run([]string{"transcript"}, c); code != exitNotRunning {
		t.Fatalf("not running: exit %d", code)
	}
	p := &transcriptApp{app: app{st: agentapi.Status{AgentRead: true}}}
	serveApp(t, c, p)
	do := func(want int, line string) string {
		t.Helper()
		out.Reset()
		if code := run(strings.Fields(line), c); code != want {
			t.Fatalf("%s: exit %d, want %d; %s %s", line, code, want, out, errOut)
		}
		return out.String()
	}
	if s := do(exitOK, "transcript --around now --window 60 --max-chars 500 --format txt"); s != "[12:34] 一句\n" {
		t.Fatalf("txt = %q", s)
	}
	if p.asked.Around != "now" || p.asked.Window != time.Minute || p.asked.MaxChars != 500 {
		t.Fatalf("asked %+v", p.asked)
	}
	if s := do(exitOK, "transcript"); !strings.HasPrefix(s, `{"schema":"bijou.transcript/v1"`) {
		t.Fatalf("off a terminal: %s", s)
	}
	do(exitOK, "transcript --format srt")
	do(exitError, "transcript --lang fr")
	do(exitUsage, "transcript --format text")
	do(exitUsage, "transcript --chapter 2 --around now")
	do(exitUsage, "transcript --window 5s")
	do(exitUsage, "transcript --kind nope")
}
