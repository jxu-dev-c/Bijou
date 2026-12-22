package main

import (
	"context"
	"strings"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

type controlApp struct {
	app
	asked agentapi.Control
}

func (a *controlApp) Control(_ context.Context, q agentapi.Control) (agentapi.Controlled, error) {
	a.asked = q
	return agentapi.Controlled{Schema: agentapi.ControlSchema, Action: q.Action, Player: agentapi.PlayerSnapshot{Slot: "main", Title: "标题"}}, nil
}

func TestControlCommands(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	p := &controlApp{app: app{st: agentapi.Status{AgentRead: true, AgentControl: true}}}
	if code := run([]string{"control", "play"}, c); code != exitNotRunning {
		t.Fatalf("not running: exit %d", code)
	}
	serveApp(t, c, p)
	for line, want := range map[string]agentapi.Control{
		"control open youtube:dQw4w9WgXcQ --at 12:34": {Action: "open", Target: "youtube:dQw4w9WgXcQ", At: "12:34"},
		"control seek -10s --target main":             {Action: "seek", Target: "main", At: "-10s"},
		"control seek --target main +30s":             {Action: "seek", Target: "main", At: "+30s"},
		"control seek chapter:3":                      {Action: "seek", At: "chapter:3"},
		"control play":                                {Action: "play"},
		"control pause":                               {Action: "pause"},
		"control rate 1.5x":                           {Action: "rate", Rate: 1.5},
		"control subtitle off":                        {Action: "subtitle", Lang: "off"},
	} {
		out.Reset()
		if code := run(strings.Fields(line), c); code != exitOK || p.asked != want || !strings.Contains(out.String(), agentapi.ControlSchema) {
			t.Errorf("%s: exit %d, asked %+v; %s %s", line, code, p.asked, out, errOut)
		}
	}
	for _, line := range []string{"control open", "control open main", "control seek", "control seek x", "control rate 9", "control rate fast", "control subtitle", "control play now"} {
		if code := run(strings.Fields(line), c); code != exitUsage {
			t.Errorf("%s: exit %d", line, code)
		}
	}
	off, out, _ := testCLI(t)
	serveApp(t, off, &controlApp{app: app{st: agentapi.Status{AgentRead: true}}})
	if code := run([]string{"control", "play"}, off); code != exitDisabled || !strings.Contains(out.String(), "控制播放") {
		t.Errorf("with the switch off: exit %d; %s", code, out)
	}
}
