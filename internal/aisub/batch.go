package aisub

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

// batchChunk is the longest stretch TranscribeAll sends at once: what
// Whisper takes in whole. An endpoint that answers without times gets
// vodChunk, or its lines would be as long.
const batchChunk = 30 * time.Second

// Batch is a whole video to transcribe (#29), played or not.
type Batch struct {
	Key      string        // names the sound, for File to be of it
	Duration time.Duration // 0 if unknown
	// Open tells where the sound is. It is asked again when reading fails,
	// as once its address has expired.
	Open func(ctx context.Context) (source string, opts media.StreamOptions, err error)
	// File keeps each stretch once done, for a later TranscribeAll with the
	// same Key, model and language to go on from; "" for none. It is the
	// caller's to remove.
	File     string
	Progress func(BatchProgress)

	open  func(ctx context.Context) (subtitleAudio, error) // for tests, in Open's place
	retry time.Duration                                    // the first wait, 2 s where 0
}

type BatchProgress struct {
	Done    time.Duration
	Chunks  int
	Resumed time.Duration // of Done, by an earlier run
}

// BatchResult is what is said up to End, where the sound ends.
type BatchResult struct {
	Cues []Cue
	Lang string // what the user set or the endpoint heard, "" if neither
	End  time.Duration
}

// BatchChunks is about how many requests a sound of length d takes.
func BatchChunks(d time.Duration) int { return int((max(0, d) + batchChunk - 1) / batchChunk) }

type batchHead struct {
	Version  int    `json:"v"`
	Key      string `json:"key"`
	Model    string `json:"model"`
	Language string `json:"language"`
}

type batchPart struct {
	Start time.Duration `json:"start"`
	End   time.Duration `json:"end"`
	Lang  string        `json:"lang,omitempty"`
	Cues  []Cue         `json:"cues,omitempty"`
}

// TranscribeAll transcribes b with cfg's speech endpoint, a stretch cut at
// a pause after another, and translates nothing.
func TranscribeAll(ctx context.Context, cfg Config, b Batch) (BatchResult, error) {
	cfg = cfg.Normalized()
	cfg.TranslateMode = TranslateOff
	if err := cfg.Validate(); err != nil {
		return BatchResult{}, err
	}
	file, parts, err := openBatch(b.File, batchHead{1, b.Key, cfg.Model, cfg.Language})
	if err != nil {
		return BatchResult{}, errors.New("无法保存转写进度")
	}
	if file != nil {
		defer file.Close()
	}
	var at time.Duration
	if n := len(parts); n > 0 {
		at = parts[n-1].End
	}
	resumed := at
	report := func() {
		if b.Progress != nil {
			b.Progress(BatchProgress{Done: at, Chunks: len(parts), Resumed: resumed})
		}
	}
	report()

	src := batchAudio{batch: b, endedAt: -1}
	defer src.close()
	client := configuredClient(nil)
	length := batchChunk
	for {
		chunk, ended, err := src.read(ctx, at, length)
		if err != nil {
			return BatchResult{}, err
		}
		var reply transcription
		if hasSpeechEnergy(chunk.Samples) {
			if !ended {
				cutAtPause(&chunk)
			}
			if reply, err = b.transcribe(ctx, client, cfg, chunk.Samples); err != nil {
				return BatchResult{}, err
			}
			if length > vodChunk && len(reply.Segments) == 0 && reply.Text != "" {
				length = vodChunk
				if n := int(vodChunk / time.Second * media.SubtitleSampleRate); len(chunk.Samples) > n {
					chunk.Samples, chunk.End, ended = chunk.Samples[:n], chunk.Start+vodChunk, false
					cutAtPause(&chunk)
					if reply, err = b.transcribe(ctx, client, cfg, chunk.Samples); err != nil {
						return BatchResult{}, err
					}
				}
			}
		}
		if chunk.End > at {
			p := batchPart{Start: at, End: chunk.End, Lang: reply.Language, Cues: reply.cues(chunk)}
			if file != nil {
				line, _ := json.Marshal(p)
				if _, err := file.Write(append(line, '\n')); err != nil {
					return BatchResult{}, errors.New("无法保存转写进度")
				}
			}
			parts, at = append(parts, p), chunk.End
			report()
		}
		if ended {
			return batchResult(cfg, parts), nil
		}
	}
}

// transcribe sends pcm again while what fails may pass: a server that is
// busy, or a network that is down for a moment.
func (b Batch) transcribe(ctx context.Context, client *http.Client, cfg Config, pcm []int16) (transcription, error) {
	wait := b.retry
	if wait == 0 {
		wait = 2 * time.Second
	}
	for try := 1; ; try++ {
		// Nobody waits for the line, and a user's own machine may be slow.
		one, cancel := context.WithTimeout(ctx, 2*time.Minute)
		reply, err := transcribe(one, client, cfg, pcm)
		cancel()
		if err == nil || ctx.Err() != nil {
			return reply, errors.Join(ctx.Err(), err)
		}
		tries := 4
		var status endpointStatus
		if errors.As(err, &status) {
			switch {
			case status == http.StatusTooManyRequests:
				tries = 8 // a minute's quota comes back
			case status != http.StatusRequestTimeout && status < 500:
				return reply, err
			}
		}
		if try == tries {
			return reply, err
		}
		if err := sleep(ctx, min(wait<<(try-1), time.Minute)); err != nil {
			return reply, err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// batchAudio reads b's sound, opened anew when that fails.
type batchAudio struct {
	batch   Batch
	audio   subtitleAudio
	endedAt time.Duration // where it ended too early the last time, to believe it the next; -1 for nowhere
}

func (s *batchAudio) close() {
	if s.audio != nil {
		s.audio.Close()
		s.audio = nil
	}
}

func (s *batchAudio) read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, bool, error) {
	for try := 0; ; try++ {
		chunk, err := s.readOnce(ctx, at, length)
		switch {
		case ctx.Err() != nil:
			return chunk, false, ctx.Err()
		case err == nil && chunk.End > at:
			return chunk, false, nil
		case errors.Is(err, io.EOF):
			// A stream cut off ends as one that is over does.
			end := max(at, chunk.End)
			if short := s.batch.Duration - end; short < max(5*time.Second, s.batch.Duration/50) || s.endedAt == end {
				return chunk, true, nil
			}
			s.endedAt = end
		case err == nil:
			err = errors.New("音频解码器未返回可用的媒体时间")
		case errors.Is(err, context.DeadlineExceeded):
			err = errors.New("读取音频超时，请检查网络")
		}
		s.close()
		if try == 3 {
			return chunk, false, err
		}
		wait := s.batch.retry
		if wait == 0 {
			wait = 2 * time.Second
		}
		if err := sleep(ctx, wait<<try); err != nil {
			return chunk, false, err
		}
	}
}

func (s *batchAudio) readOnce(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	if s.audio == nil {
		open := s.batch.open
		if open == nil {
			open = func(ctx context.Context) (subtitleAudio, error) {
				source, opts, err := s.batch.Open(ctx)
				if err != nil {
					return nil, err
				}
				return media.OpenSubtitleAudio(ctx, nil, source, opts, false)
			}
		}
		audio, err := open(ctx)
		if err != nil {
			return media.SubtitlePCM{}, err
		}
		s.audio = audio
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return s.audio.Read(ctx, at, length)
}

func batchResult(cfg Config, parts []batchPart) BatchResult {
	out := BatchResult{Lang: cfg.Language}
	heard, most := map[string]int{}, 0
	for _, p := range parts {
		out.Cues, out.End = append(out.Cues, p.Cues...), p.End
		if lang := languageCode(p.Lang); lang != "" && cfg.Language == "" {
			if heard[lang] += len(p.Cues); heard[lang] > most {
				out.Lang, most = lang, heard[lang]
			}
		}
	}
	return out
}

// openBatch opens the file at path to go on writing, with the parts it
// holds when head is its own: up to the first that is not whole, as the last
// may be when the app was killed.
func openBatch(path string, head batchHead) (*os.File, []batchPart, error) {
	if path == "" {
		return nil, nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	first, _ := json.Marshal(head)
	first = append(first, '\n')
	var parts []batchPart
	var size int64
	in := bufio.NewReader(f)
	if line, err := in.ReadBytes('\n'); err == nil && bytes.Equal(line, first) {
		size = int64(len(line))
		for at := time.Duration(0); ; {
			line, err := in.ReadBytes('\n')
			var p batchPart
			if err != nil || json.Unmarshal(line, &p) != nil || p.Start != at || p.End <= at {
				break
			}
			parts, at, size = append(parts, p), p.End, size+int64(len(line))
		}
	}
	err = f.Truncate(size)
	if err == nil {
		_, err = f.Seek(size, io.SeekStart)
	}
	if err == nil && size == 0 {
		_, err = f.Write(first)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, parts, nil
}
