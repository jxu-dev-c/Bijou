package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func jobEnds(t *testing.T, b *agentBridge, id string) agentapi.TranscriptJob {
	t.Helper()
	for range 500 {
		if j, err := b.TranscriptJob(t.Context(), id); err != nil || j.State != agentapi.JobRunning {
			if err != nil {
				t.Fatal(err)
			}
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the job does not end")
	return agentapi.TranscriptJob{}
}

func TestAgentTranscribe(t *testing.T) {
	t.Parallel()
	bsvc := agentBili()
	bsvc.playerInfoFn = nil // no subtitles
	a := agentWith(t, bsvc, agentYT())
	a.cacheDir = t.TempDir()
	b, ctx := &a.agent, t.Context()
	const target = "bili:BV17x411w7KC?p=2"

	go_, began := make(chan error), make(chan aisub.Config, 1)
	b.jobs.transcribe = func(ctx context.Context, cfg aisub.Config, batch aisub.Batch) (aisub.BatchResult, error) {
		if batch.Key != "bili:BV17x411w7KC?p=2:2" || batch.Duration != 5*time.Minute {
			t.Errorf("batch %q of %v", batch.Key, batch.Duration)
		}
		if err := os.MkdirAll(filepath.Dir(batch.File), 0o700); err != nil {
			t.Error(err)
		}
		os.WriteFile(batch.File, []byte("part"), 0o600)
		batch.Progress(aisub.BatchProgress{Done: time.Minute, Resumed: 30 * time.Second})
		began <- cfg
		select {
		case err := <-go_:
			return aisub.BatchResult{Lang: "zh", End: batch.Duration, Cues: []aisub.Cue{{Start: time.Second, End: 2 * time.Second, Text: "一句"}}}, err
		case <-ctx.Done():
			return aisub.BatchResult{}, ctx.Err()
		}
	}
	ask := agentapi.Transcribe{Target: target, AllowASR: true}
	_, err := b.Transcribe(ctx, agentapi.Transcribe{Target: target})
	wantCode(t, "not allowed", err, agentapi.CodeNoTranscript)
	_, err = b.Transcript(ctx, agentapi.TranscriptQuery{Target: target, Kind: agentapi.KindASR})
	if wantCode(t, "none yet", err, agentapi.CodeNoTranscript); !strings.Contains(err.Error(), "--allow-asr") {
		t.Errorf("no hint: %v", err)
	}
	_, err = b.Transcribe(ctx, ask)
	wantCode(t, "no endpoint", err, agentapi.CodeUnsupported)
	onAppUI(t, a, func() {
		a.aiSub.cfg = aisub.Config{BaseURL: "https://asr.example.com/v1", APIKey: leaktest.Mark, Model: "whisper-1", TranslateMode: aisub.TranslateLLM}
	})
	long := ask
	long.MaxMinutes = 4
	_, err = b.Transcribe(ctx, long)
	wantCode(t, "too long", err, agentapi.CodeBadRequest)
	_, err = b.Transcribe(ctx, agentapi.Transcribe{Target: "bili:live:21", AllowASR: true})
	wantCode(t, "a live room", err, agentapi.CodeUnsupported)
	select {
	case <-began:
		t.Fatal("it began all the same")
	default:
	}

	// One at a time, and the same one once.
	j, err := b.Transcribe(ctx, ask)
	if err != nil || j.State != agentapi.JobRunning || j.DurationSec != 300 || j.Requests != 10 || j.Model != "whisper-1" || j.Title != "妖王 · 二" {
		t.Fatalf("job = %+v, %v", j, err)
	}
	if cfg := <-began; cfg.TranslateMode != aisub.TranslateOff || cfg.APIKey != leaktest.Mark {
		t.Errorf("config %+v", cfg.TranslateMode)
	}
	if same, err := b.Transcribe(ctx, ask); err != nil || same.ID != j.ID {
		t.Errorf("the same again = %+v, %v", same, err)
	}
	_, err = b.Transcribe(ctx, agentapi.Transcribe{Target: "bili:ep701", AllowASR: true})
	wantCode(t, "another beside it", err, agentapi.CodeBusy)
	if now, err := b.TranscriptJob(ctx, j.ID); err != nil || now.DoneSec != 60 || now.ResumedSec != 30 {
		t.Errorf("part way = %+v, %v", now, err)
	}
	if c, err := b.CancelTranscript(ctx, j.ID); err != nil || c.State != agentapi.JobCanceled || c.EndedAt == nil || c.Error != nil {
		t.Fatalf("canceled = %+v, %v", c, err)
	}
	part := filepath.Join(b.transcripts().Folder(mustVideo(t, b, target).spoken()), "asr.part.jsonl")
	if _, err := os.Stat(part); err != nil {
		t.Errorf("what was done is gone: %v", err)
	}

	// It fails without telling the key, then is done, for good.
	j, _ = b.Transcribe(ctx, ask)
	<-began
	go_ <- errors.New(`Post "https://u:` + leaktest.Mark + `@asr.example.com/v1?key=` + leaktest.Mark + `": EOF`)
	j = jobEnds(t, b, j.ID)
	if j.State != agentapi.JobFailed || j.Error == nil {
		t.Fatalf("failed = %+v", j)
	}
	out, _ := json.Marshal(j)
	leaktest.Check(t, "a failed job", out)
	j, _ = b.Transcribe(ctx, ask)
	<-began
	go_ <- nil
	if j = jobEnds(t, b, j.ID); j.State != agentapi.JobDone || j.Lang != "zh" || j.DoneSec != 300 {
		t.Fatalf("done = %+v", j)
	}
	if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the parts are left: %v", err)
	}
	for _, kind := range []string{agentapi.KindASR, ""} {
		if tr, err := b.Transcript(ctx, agentapi.TranscriptQuery{Target: target, Kind: kind}); err != nil || !tr.Complete || tr.Kind != agentapi.KindASR || segTexts(tr) != "一句" || tr.Target.CID != 2 {
			t.Errorf("transcript of kind %q = %+v, %v", kind, tr, err)
		}
	}
	if again, err := b.Transcribe(ctx, ask); err != nil || again.State != agentapi.JobDone || again.Requests != 0 {
		t.Errorf("what is done = %+v, %v", again, err)
	}
	ask.Refresh = true
	if j, err = b.Transcribe(ctx, ask); err != nil || j.State != agentapi.JobRunning {
		t.Fatalf("anew = %+v, %v", j, err)
	}
	<-began

	// The switch turned off stops it.
	onAppUI(t, a, func() { a.publishAgent(settings{}) })
	if j = jobEnds(t, b, j.ID); j.State != agentapi.JobCanceled {
		t.Errorf("with reading off = %+v", j)
	}
	_, err = b.TranscriptJob(ctx, "j_nope")
	wantCode(t, "no such job", err, agentapi.CodeNotFound)
}

func mustVideo(t *testing.T, b *agentBridge, target string) agentVideo {
	t.Helper()
	v, err := b.speech(t.Context(), target, true)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The sound comes by itself: Bilibili's in a track of its own, for the part
// or episode asked for, YouTube's with no picture sent.
func TestAgentSound(t *testing.T) {
	t.Parallel()
	bsvc, ysvc := agentBili(), agentYT()
	play := bili.Playback{URL: "https://cdn/v.m4s", MediaHeaders: map[string]string{"Referer": "x"}, Duration: 5 * time.Minute,
		DASH: &bili.DASHStream{Video: bili.DASHMedia{URLs: []string{"https://cdn/v.m4s"}}, Audio: &bili.DASHMedia{URLs: []string{"https://cdn/a.m4s"}}}}
	bsvc.playURLFn = func(_ context.Context, bvid string, cid int64, qn int) (bili.Playback, error) {
		if bvid != "BV17x411w7KC" || cid != 2 || qn != -1 {
			t.Errorf("asked for %s %d %d", bvid, cid, qn)
		}
		return play, nil
	}
	ysvc.watchFn = func(context.Context, string) (*yt.WatchSession, error) {
		return &yt.WatchSession{VideoID: ytTestID, ServerABRURL: "https://r1.googlevideo.com/videoplayback", UstreamerConfig: []byte("c"), Formats: []yt.Format{
			{Itag: 137, MimeType: `video/mp4; codecs="avc1.640028"`, Codecs: "avc1.640028", Width: 1920, Height: 1080, IsVideo: true},
			{Itag: 160, MimeType: `video/mp4; codecs="avc1.4d400c"`, Codecs: "avc1.4d400c", Width: 256, Height: 144, IsVideo: true},
			{Itag: 140, MimeType: `audio/mp4; codecs="mp4a.40.2"`, Codecs: "mp4a.40.2", AudioChannels: 2, IsAudio: true}}}, nil
	}
	a := agentWith(t, bsvc, ysvc)
	a.prepareYTSABR = func(context.Context, yt.Service, *yt.WatchSession) (string, []byte, error) {
		return "https://solved", []byte("po"), nil
	}
	b, ctx := &a.agent, t.Context()
	v := mustVideo(t, b, "bili:BV17x411w7KC?p=2")
	src, opts, err := b.sound(ctx, v)
	if err != nil || src != "https://cdn/a.m4s" || opts.DASH == nil || opts.DASH.Audio == nil || opts.Headers["Referer"] != "x" {
		t.Fatalf("bili = %q %+v, %v", src, opts, err)
	}
	play.DASH = nil
	if src, opts, err := b.sound(ctx, v); err != nil || src != "https://cdn/v.m4s" || opts.DASH != nil {
		t.Errorf("one file = %q %+v, %v", src, opts, err)
	}
	play.Duration = time.Minute
	_, _, err = b.sound(ctx, v)
	wantCode(t, "a preview", err, agentapi.CodeRestricted)

	_, opts, err = b.sound(ctx, mustVideo(t, b, "youtube:"+ytTestID))
	if s := opts.SABR; err != nil || s == nil || !s.AudioOnly || s.Audio == nil || s.Audio.Itag != 140 || s.Video.Itag != 160 || s.StreamingURL != "https://solved" {
		t.Fatalf("youtube = %+v, %v", opts, err)
	}
}
