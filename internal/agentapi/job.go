package agentapi

import (
	"strings"
	"time"
)

const JobSchema = "bijou.job/v1"

// States of a TranscriptJob.
const (
	JobRunning  = "running"
	JobDone     = "done"
	JobFailed   = "failed"
	JobCanceled = "canceled"
)

// TranscriptJob is a whole video being transcribed with the user's own
// speech endpoint (#29), one at a time. It runs in the app, whoever asked
// for it gone or not; done, transcript has the text.
type TranscriptJob struct {
	Schema string      `json:"schema"`
	ID     string      `json:"id"`
	State  string      `json:"state"`
	Target VideoTarget `json:"target"`
	Title  string      `json:"title,omitempty"`
	Model  string      `json:"model,omitempty"`
	Lang   string      `json:"lang,omitempty"` // of the transcript, once done
	// DurationSec is the sound's length and Requests about how many of the
	// endpoint's requests it takes in all, 0 if unknown.
	DurationSec float64    `json:"durationSec,omitempty"`
	Requests    int        `json:"requests,omitempty"`
	DoneSec     float64    `json:"doneSec"`
	ResumedSec  float64    `json:"resumedSec,omitempty"` // of DoneSec, transcribed by an earlier job
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt,omitempty"`
	Error       *Error     `json:"error,omitempty"`
}

// Transcribe asks for a job. AllowASR says the user knows that it uses, and
// may be charged by, their endpoint.
type Transcribe struct {
	Target     string `json:"target,omitempty"`
	Lang       string `json:"lang,omitempty"` // spoken, for the endpoint; "" as the settings have it
	AllowASR   bool   `json:"allowAsr"`
	MaxMinutes int    `json:"maxMinutes,omitempty"` // refuse a longer one
	Refresh    bool   `json:"refresh,omitempty"`    // again, from the start
}

func (q Transcribe) audit() string { return strings.TrimSpace("asr " + q.Target) }

// JobID names a job.
type JobID struct {
	ID string `json:"id"`
}

func (q JobID) audit() string { return q.ID }

// NeedsASR is the error of a video without a transcript that one could be
// made of.
func NeedsASR() *Error {
	return NewError(CodeNoTranscript, "这个视频还没有整片转写过。加上 --allow-asr 就开始转写：用的是你在 Bijou 里配置的语音识别接口，可能会收费")
}
