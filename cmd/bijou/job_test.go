package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// jobApp has no transcript until a job, which takes two questions, is done.
type jobApp struct {
	app
	asked  []agentapi.TranscriptQuery
	begun  agentapi.Transcribe
	polls  atomic.Int32
	state  string // how the job ends
	partly bool
	poll   func()
}

func (a *jobApp) Transcript(_ context.Context, q agentapi.TranscriptQuery) (agentapi.Transcript, error) {
	a.asked = append(a.asked, q)
	t := agentapi.Transcript{Schema: agentapi.TranscriptSchema, Kind: agentapi.KindASR, Complete: true, Segments: []agentapi.Segment{{Start: 1, Text: "一句"}}}
	if a.partly {
		a.partly, t.Kind = false, agentapi.KindAISub
		return t, nil
	}
	if a.polls.Load() < 2 {
		return agentapi.Transcript{}, agentapi.NeedsASR()
	}
	return t, nil
}

func (a *jobApp) job(state string) agentapi.TranscriptJob {
	j := agentapi.TranscriptJob{Schema: agentapi.JobSchema, ID: "j_1", State: state, Title: "标题", DurationSec: 600, Requests: 20,
		Target: agentapi.VideoTarget{Target: agentapi.Target{Source: hub.Bili, ID: "BV17x411w7KC"}, CID: 1}}
	switch state {
	case agentapi.JobFailed:
		j.Error = agentapi.NewError(agentapi.CodeUnsupported, "语音识别接口返回 HTTP 401")
	case agentapi.JobDone:
		j.Lang = "zh"
	}
	return j
}

func (a *jobApp) Transcribe(_ context.Context, q agentapi.Transcribe) (agentapi.TranscriptJob, error) {
	a.begun = q
	if q.MaxMinutes == 5 {
		return agentapi.TranscriptJob{}, agentapi.NewError(agentapi.CodeBadRequest, "超过了")
	}
	return a.job(agentapi.JobRunning), nil
}

func (a *jobApp) TranscriptJob(_ context.Context, id string) (agentapi.TranscriptJob, error) {
	if id != "j_1" {
		return agentapi.TranscriptJob{}, agentapi.NewError(agentapi.CodeNotFound, "没有")
	}
	if a.poll != nil {
		a.poll()
	}
	if a.polls.Add(1) < 2 {
		return a.job(agentapi.JobRunning), nil
	}
	return a.job(a.state), nil
}

func (a *jobApp) CancelTranscript(context.Context, string) (agentapi.TranscriptJob, error) {
	return a.job(agentapi.JobCanceled), nil
}

func TestTranscribeCommand(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T, state string) (*jobApp, func(want int, line string) (string, string)) {
		c, out, errOut := testCLI(t)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		c.ctx = ctx
		p := &jobApp{app: app{st: agentapi.Status{AgentRead: true}}, state: state}
		if state == "" {
			p.poll = cancel
		}
		serveApp(t, c, p)
		return p, func(want int, line string) (string, string) {
			t.Helper()
			out.Reset()
			errOut.Reset()
			if code := run(strings.Fields(line), c); code != want {
				t.Fatalf("%s: exit %d, want %d; %s %s", line, code, want, out, errOut)
			}
			return out.String(), errOut.String()
		}
	}
	t.Run("done", func(t *testing.T) {
		t.Parallel()
		p, do := start(t, agentapi.JobDone)
		if s, _ := do(exitError, "transcript --kind asr"); !strings.Contains(s, "no_transcript") || !strings.Contains(s, "--allow-asr") || p.begun.AllowASR {
			t.Fatalf("not allowed: %s", s)
		}
		s, told := do(exitOK, "transcript --allow-asr --max-minutes 30 --lang zh --around 0:05 --format txt")
		if s != "[0:01] 一句\n" || !strings.Contains(told, "10:00") || !strings.Contains(told, "20 次") {
			t.Fatalf("waited: %q, told %q", s, told)
		}
		if q := p.begun; !q.AllowASR || q.MaxMinutes != 30 || q.Lang != "zh" {
			t.Fatalf("began %+v", q)
		}
		if q := p.asked[len(p.asked)-1]; q.Kind != agentapi.KindASR || q.Target != "bili:BV17x411w7KC" || q.Around != "0:05" || q.Lang != "zh" {
			t.Fatalf("then asked %+v", q)
		}
		p.begun = agentapi.Transcribe{}
		if do(exitOK, "transcript --allow-asr"); p.begun.AllowASR {
			t.Fatal("transcribed what has a transcript")
		}
		p.partly = true
		if do(exitOK, "transcript --allow-asr"); !p.begun.AllowASR {
			t.Fatal("took what AI subtitles heard for the whole")
		}
		if do(exitOK, "transcript --allow-asr --kind asr --refresh"); !p.begun.Refresh {
			t.Fatal("--refresh is lost")
		}
		if s, _ := do(exitOK, "transcript --kind asr --allow-asr --async"); !strings.Contains(s, `"id":"j_1"`) || !strings.Contains(s, `"state":"running"`) {
			t.Fatalf("async: %s", s)
		}
		do(exitOK, "transcript job j_1")
		do(exitError, "transcript job j_2")
		if s, _ := do(exitOK, "transcript cancel j_1 --format text"); !strings.HasPrefix(s, "j_1\tcanceled\t0:00/10:00") {
			t.Fatalf("cancel: %q", s)
		}
		do(exitUsage, "transcript --kind asr --allow-asr --refresh --max-minutes 5")
		do(exitUsage, "transcript --allow-asr --kind manual")
		do(exitUsage, "transcript --async --kind asr")
		do(exitUsage, "transcript --async --allow-asr")
		do(exitUsage, "transcript --max-minutes 5")
		do(exitUsage, "transcript job")
		do(exitUsage, "transcript cancel")
	})
	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		_, do := start(t, agentapi.JobFailed)
		if s, _ := do(exitUnsupported, "transcript --kind asr --allow-asr"); !strings.Contains(s, "401") {
			t.Fatalf("failed: %s", s)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		_, do := start(t, agentapi.JobCanceled)
		do(exitError, "transcript --kind asr --allow-asr")
	})
	t.Run("interrupted", func(t *testing.T) {
		t.Parallel()
		_, do := start(t, "")
		if s, told := do(exitError, "transcript --kind asr --allow-asr"); s != "" || !strings.Contains(told, "transcript cancel j_1") {
			t.Fatalf("interrupted: %q %q", s, told)
		}
	})
}
