package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/media"
	"github.com/jxu-dev-c/Bijou/internal/transcript"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

// A whole video transcribed for the agent (#29), with the endpoint the user
// set for AI subtitles. The video need not play, and one that does is left
// alone: the job reads the sound for itself.

// agentJobsKept is how many jobs, ended ones too, can be asked about.
const agentJobsKept = 20

type agentJobs struct {
	mu   sync.Mutex
	list []*agentJob // the last begun last
	// transcribe is aisub.TranscribeAll where nil.
	transcribe func(ctx context.Context, cfg aisub.Config, b aisub.Batch) (aisub.BatchResult, error)
}

type agentJob struct {
	agentapi.TranscriptJob
	cancel context.CancelFunc
}

func (j *agentJobs) running() *agentJob {
	for _, x := range j.list {
		if x.State == agentapi.JobRunning {
			return x
		}
	}
	return nil
}

// stop ends the job that runs, if one does.
func (j *agentJobs) stop() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if x := j.running(); x != nil {
		x.cancel()
	}
}

func (j *agentJobs) find(id string) (*agentJob, error) {
	for _, x := range j.list {
		if x.ID == id {
			return x, nil
		}
	}
	return nil, agentapi.NewError(agentapi.CodeNotFound, fmt.Sprintf("没有 %q 这个转写任务", id))
}

func (b *agentBridge) TranscriptJob(_ context.Context, id string) (agentapi.TranscriptJob, error) {
	b.jobs.mu.Lock()
	defer b.jobs.mu.Unlock()
	x, err := b.jobs.find(id)
	if err != nil {
		return agentapi.TranscriptJob{}, err
	}
	return x.TranscriptJob, nil
}

// CancelTranscript stops a job; one that has ended stays as it did.
func (b *agentBridge) CancelTranscript(ctx context.Context, id string) (agentapi.TranscriptJob, error) {
	b.jobs.mu.Lock()
	x, err := b.jobs.find(id)
	if err == nil {
		x.cancel()
	}
	b.jobs.mu.Unlock()
	if err != nil {
		return agentapi.TranscriptJob{}, err
	}
	for { // until it has let go of the endpoint
		job, err := b.TranscriptJob(ctx, id)
		if err != nil || job.State != agentapi.JobRunning {
			return job, err
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			return job, ctx.Err()
		}
	}
}

// Transcribe begins a job, or gives the one that runs on the same video, or
// one done at once where the video has been transcribed before.
func (b *agentBridge) Transcribe(ctx context.Context, q agentapi.Transcribe) (agentapi.TranscriptJob, error) {
	none := agentapi.TranscriptJob{}
	if !q.AllowASR {
		return none, agentapi.NeedsASR()
	}
	v, err := b.speech(ctx, q.Target, true)
	if err != nil {
		return none, err
	}
	if v.Target.Source == hub.YouTube {
		b.ytDuration(ctx, &v)
	}
	if v.Live {
		return none, agentapi.NewError(agentapi.CodeUnsupported, "直播不能整片转写")
	}
	if why := v.restricted(); why != "" {
		return none, agentapi.NewError(agentapi.CodeRestricted, why)
	}
	cfg, err := onUI(ctx, b.app, func() (aisub.Config, error) { return b.app.aiSub.cfg.Normalized(), nil })
	if err != nil {
		return none, err
	}
	cfg.TranslateMode = aisub.TranslateOff
	if q.Lang != "" {
		if cfg.Language = aisub.LanguageCode(q.Lang); cfg.Language == "" {
			return none, agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("--lang %q 不是语言代码，如 en、ja", q.Lang))
		}
	}
	job := agentapi.TranscriptJob{
		Schema: agentapi.JobSchema, ID: newJobID(), State: agentapi.JobRunning, Target: v.wire(), Title: v.spoken().Title, Model: cfg.Model,
		DurationSec: agentSec(v.Duration), Requests: aisub.BatchChunks(v.Duration), StartedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	src, s := b.transcripts(), v.spoken()
	if !q.Refresh {
		if t, ok := src.ASR(s, q.Lang); ok {
			job.State, job.Lang, job.DoneSec, job.Requests, job.EndedAt = agentapi.JobDone, t.Lang, job.DurationSec, 0, &job.StartedAt
			b.jobs.mu.Lock()
			defer b.jobs.mu.Unlock()
			b.jobs.add(&agentJob{job, func() {}})
			return job, nil
		}
	}
	folder := src.Folder(s)
	switch {
	case !cfg.Ready():
		return none, agentapi.NewError(agentapi.CodeUnsupported, "还没有配置语音识别接口：在 Bijou 的设置里填写 AI 字幕的接口地址和模型")
	case q.MaxMinutes > 0 && v.Duration <= 0:
		return none, agentapi.NewError(agentapi.CodeInternal, "没有取得视频时长，不知道会不会超过 --max-minutes")
	case q.MaxMinutes > 0 && v.Duration > time.Duration(q.MaxMinutes)*time.Minute:
		return none, agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("视频长 %s，超过了 --max-minutes %d", agentapi.Clock(job.DurationSec), q.MaxMinutes))
	case folder == "":
		return none, agentapi.NewError(agentapi.CodeInternal, "没有放转写结果的地方")
	}

	b.jobs.mu.Lock()
	defer b.jobs.mu.Unlock()
	if x := b.jobs.running(); x != nil {
		if x.Target == job.Target {
			return x.TranscriptJob, nil
		}
		return none, agentapi.NewError(agentapi.CodeBusy, fmt.Sprintf("正在转写《%s》（%s），一次只能转写一个；可以等它完成，或用 bijou transcript cancel %s 停掉", x.Title, x.Target, x.ID))
	}
	file := filepath.Join(folder, "asr.part.jsonl")
	if q.Refresh {
		_ = os.Remove(file)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	x := &agentJob{job, cancel}
	b.jobs.add(x)
	go b.runJob(runCtx, x, v, cfg, file)
	return job, nil
}

func newJobID() string {
	var id [4]byte
	rand.Read(id[:])
	return "j_" + hex.EncodeToString(id[:])
}

// add keeps x, and forgets the oldest that has ended. The caller holds mu.
func (j *agentJobs) add(x *agentJob) {
	j.list = append(j.list, x)
	if len(j.list) > agentJobsKept {
		for i, old := range j.list {
			if old.State != agentapi.JobRunning {
				j.list = append(j.list[:i:i], j.list[i+1:]...)
				break
			}
		}
	}
}

// change has fn change x, and tells those who watch.
func (b *agentBridge) change(x *agentJob, fn func()) {
	b.jobs.mu.Lock()
	fn()
	job := x.TranscriptJob
	b.jobs.mu.Unlock()
	b.events.Publish(agentapi.Event{Schema: agentapi.EventSchema, Type: agentapi.EventTranscript, At: time.Now(), Payload: job})
}

func (b *agentBridge) runJob(ctx context.Context, x *agentJob, v agentVideo, cfg aisub.Config, file string) {
	defer x.cancel()
	run := b.jobs.transcribe
	if run == nil {
		run = aisub.TranscribeAll
	}
	start := time.Now()
	lang := ""
	out, err := run(ctx, cfg, aisub.Batch{
		Key: fmt.Sprintf("%s:%d", v.Target, v.CID), Duration: v.Duration, File: file,
		Open: func(ctx context.Context) (string, media.StreamOptions, error) { return b.sound(ctx, v) },
		Progress: func(p aisub.BatchProgress) {
			b.change(x, func() { x.DoneSec, x.ResumedSec = agentSec(p.Done), agentSec(p.Resumed) })
		},
	})
	if err == nil && len(out.Cues) == 0 {
		err = transcript.NoTranscript("没有听到说话的声音")
	}
	if err == nil {
		lang = cmp.Or(out.Lang, "und")
		t := agentapi.Transcript{Lang: lang, Label: strings.TrimSpace("语音识别 " + cfg.Model), Complete: true, Coverage: [][2]float64{{0, agentSec(out.End)}}}
		for _, c := range out.Cues {
			t.Segments = append(t.Segments, agentapi.Segment{Start: agentSec(c.Start), End: agentSec(c.End), Text: c.Text})
		}
		if err = b.transcripts().SaveASR(v.spoken(), t); err == nil {
			_ = os.Remove(file)
		}
	}
	b.change(x, func() {
		now := time.Now().UTC().Truncate(time.Millisecond)
		x.EndedAt = &now
		switch {
		case err == nil:
			x.State, x.Lang, x.DoneSec = agentapi.JobDone, lang, agentSec(out.End)
		case errors.Is(err, context.Canceled):
			x.State = agentapi.JobCanceled
		default:
			x.State, x.Error = agentapi.JobFailed, agentapi.AsError(err)
		}
	})
	log.Printf("agent: transcribe %s %s in %v: %s", x.ID, v.Target, time.Since(start).Round(time.Second), x.State)
}

// sound is where to read v's sound, and nothing of its picture.
func (b *agentBridge) sound(ctx context.Context, v agentVideo) (string, media.StreamOptions, error) {
	if v.Target.Source == hub.YouTube {
		return b.ytSound(ctx, v)
	}
	none := media.StreamOptions{}
	svc, err := b.biliSvc(ctx)
	if err != nil {
		return "", none, err
	}
	done, err := b.biliSite.wait(ctx)
	if err != nil {
		return "", none, err
	}
	defer done()
	// -1 has a guest's sound come in a track of its own, too.
	var pb bili.Playback
	if v.EpID > 0 {
		pb, err = svc.PGCPlayURL(ctx, v.EpID, v.CID, -1)
	} else {
		pb, err = svc.PlayURL(ctx, v.BVID, v.CID, -1)
	}
	if err != nil {
		return "", none, agentSiteError(err)
	}
	if pb.Duration > 0 && pb.Duration < v.Duration-10*time.Second {
		return "", none, agentapi.NewError(agentapi.CodeRestricted, "当前账号只能看这个视频的试看部分")
	}
	opts := media.StreamOptions{Headers: pb.MediaHeaders, Client: svc.MediaClient()}
	if src := toMediaDASH(pb.DASH); src != nil && src.Audio != nil {
		src.Duration = pb.Duration
		opts.DASH = src
		return src.Audio.URLs[0], opts, nil
	}
	if pb.DurlURL != "" { // one file of both
		return pb.DurlURL, opts, nil
	}
	if pb.DASH == nil && pb.URL != "" {
		return pb.URL, opts, nil
	}
	return "", none, transcript.NoTranscript("这个视频没有声音")
}

func (b *agentBridge) ytSound(ctx context.Context, v agentVideo) (string, media.StreamOptions, error) {
	none := media.StreamOptions{}
	svc, err := b.ytSvc(ctx)
	if err != nil {
		return "", none, err
	}
	done, err := b.ytSite.wait(ctx)
	if err != nil {
		return "", none, err
	}
	defer done()
	ws, err := svc.Watch(ctx, v.Target.ID)
	switch {
	case err != nil:
		return "", none, agentSiteError(err)
	case ws.NeedSignIn:
		return "", none, needsLogin(hub.YouTube)
	case ws.PlayabilityErr != "":
		return "", none, agentapi.NewError(agentapi.CodeRestricted, ws.PlayabilityErr)
	case ws.IsLive:
		return "", none, agentapi.NewError(agentapi.CodeUnsupported, "直播不能整片转写")
	case ws.ServerABRURL == "" || len(ws.UstreamerConfig) == 0:
		return "", none, agentapi.NewError(agentapi.CodeRestricted, "没有取得播放流，视频可能受 DRM 保护")
	}
	// YouTube wants a picture's format named, though none of it is sent.
	video, audio := yt.PickFormats(ws.Formats, 144, true, false, "")
	if video == nil || audio == nil {
		return "", none, transcript.NoTranscript("这个视频没有能解码的声音")
	}
	prep, err := onUI(ctx, b.app, func() (func(context.Context, yt.Service, *yt.WatchSession) (string, []byte, error), error) {
		if b.app.prepareYTSABR != nil {
			return b.app.prepareYTSABR, nil
		}
		b.app.ytWeb.a = b.app
		return b.app.ytWeb.PrepareSABR, nil
	})
	if err != nil {
		return "", none, err
	}
	url, token, err := prep(ctx, svc, ws)
	if err != nil {
		return "", none, err
	}
	src := b.app.ytSABRSource(svc, ws, video, audio, url, token, prep, nil)
	src.AudioOnly = true
	return v.Target.Link(0), media.StreamOptions{Headers: svc.MediaHeaders(), Client: svc.MediaClient(), SABR: src}, nil
}
