package main

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// Whole videos transcribed by the user's own endpoint (#29). The app does
// it; bijou asks how far it is.

// jobPoll is how often a job waited for is asked about, jobTold how often a
// person is told.
const (
	jobPoll = 500 * time.Millisecond
	jobTold = 5 * time.Second
)

func transcriptJob(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		id, err := r.one("transcript job 少了任务 id")
		if err != nil {
			return err
		}
		j, err := r.job(id)
		if err != nil {
			return err
		}
		return r.showJob(j)
	}
}

func transcriptCancel(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		id, err := r.one("transcript cancel 少了任务 id")
		if err != nil {
			return err
		}
		var j agentapi.TranscriptJob
		if err := r.send(agentapi.RouteJobCancel, agentapi.JobID{ID: id}, &j); err != nil {
			return err
		}
		return r.showJob(j)
	}
}

func (r *request) job(id string) (agentapi.TranscriptJob, error) {
	var j agentapi.TranscriptJob
	err := r.get(agentapi.RouteJob, url.Values{"id": {id}}, &j)
	return j, err
}

func (r *request) showJob(j agentapi.TranscriptJob) error {
	return r.show(j, func(w io.Writer) {
		row(w, j.ID, j.State, jobAt(j), j.Target.String(), j.Title)
		if j.Error != nil {
			fmt.Fprintf(w, "%s（%s）\n", j.Error.Message, j.Error.Code)
		}
	})
}

func jobAt(j agentapi.TranscriptJob) string {
	if j.DurationSec <= 0 {
		return agentapi.Clock(j.DoneSec)
	}
	return agentapi.Clock(j.DoneSec) + "/" + agentapi.Clock(j.DurationSec)
}

// transcribe has the app transcribe what ask names, and waits until it has,
// telling on stderr how far it is. Interrupted, it leaves the app to it.
func (r *request) transcribe(ask agentapi.Transcribe) (agentapi.TranscriptJob, error) {
	var j agentapi.TranscriptJob
	if err := r.send(agentapi.RouteTranscribe, ask, &j); err != nil {
		return j, err
	}
	if j.State == agentapi.JobRunning {
		about := ""
		if j.Requests > 0 {
			about = fmt.Sprintf("，约 %d 次请求", j.Requests)
		}
		fmt.Fprintf(r.stderr, "bijou: 开始转写《%s》，长 %s%s；bijou transcript cancel %s 可以停掉\n", j.Title, agentapi.Clock(j.DurationSec), about, j.ID)
	}
	id, told := j.ID, time.Now()
	for j.State == agentapi.JobRunning {
		select {
		case <-time.After(jobPoll):
		case <-r.ctx.Done():
			fmt.Fprintf(r.stderr, "bijou: 不等了，转写还在继续；bijou transcript job %s 查看，bijou transcript cancel %s 停掉\n", id, id)
			return j, exitErr(exitError)
		}
		next, err := r.job(id)
		if r.ctx.Err() != nil {
			continue
		}
		if err != nil {
			return j, err
		}
		if j = next; j.State == agentapi.JobRunning && time.Since(told) >= jobTold {
			told = time.Now()
			fmt.Fprintf(r.stderr, "bijou: 已转写 %s\n", jobAt(j))
		}
	}
	switch j.State {
	case agentapi.JobDone:
		return j, nil
	case agentapi.JobCanceled:
		return j, agentapi.NewError(agentapi.CodeInternal, "转写被停掉了；下次会从停下的地方继续")
	}
	if j.Error != nil {
		return j, j.Error
	}
	return j, agentapi.NewError(agentapi.CodeInternal, "转写失败")
}
