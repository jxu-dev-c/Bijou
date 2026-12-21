package aisub

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

// speech is a sound of whole seconds, 1 for speech and 0 for silence, whose
// speech is as loud as it is far in: a request tells where it is from.
type speech struct {
	seconds string
	cutAt   time.Duration // where reading fails, once, 0 for nowhere
	opened  *atomic.Int32
	from    time.Duration // the earliest read
}

func (s *speech) level(sec int) float64 { return 1000 + 100*float64(sec) }

func (s *speech) Read(_ context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	s.from = min(s.from, at)
	out := media.SubtitlePCM{Start: at, End: at}
	end := time.Duration(len(s.seconds)) * time.Second
	for out.End < at+length {
		if s.cutAt > 0 && out.End >= s.cutAt && s.opened.Load() == 1 {
			return out, errors.New("the address expired")
		}
		if out.End >= end {
			return out, io.EOF
		}
		sec := int(out.End / time.Second)
		for i := range media.SubtitleSampleRate / 10 {
			v := 0.0
			if s.seconds[sec] == '1' {
				v = s.level(sec) * math.Copysign(1, math.Sin(float64(i)/5))
			}
			out.Samples = append(out.Samples, int16(v))
		}
		out.End += 100 * time.Millisecond
	}
	return out, nil
}

func (*speech) Close() {}

// asr answers each request with a line a second of speech, named by the
// second it is of; plain has no times.
func asr(t *testing.T, plain bool, answer func(n int32, w http.ResponseWriter) bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	n := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer r.MultipartForm.RemoveAll()
		data, _ := io.ReadAll(f)
		if answer != nil && !answer(n.Add(1), w) {
			return
		} else if answer == nil {
			n.Add(1)
		}
		pcm := data[44:]
		var segs, texts []string
		const step = 2 * media.SubtitleSampleRate / 10 // a tenth of a second
		for i := 0; i*step < len(pcm); {
			level := func(i int) int {
				if i*step >= len(pcm) {
					return -1
				}
				return int(math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[i*step:])))))
			}
			from, v := i, level(i)
			for i++; level(i) == v; i++ {
			}
			if v == 0 {
				continue
			}
			sec := (v - 1000) / 100
			texts = append(texts, fmt.Sprintf("s%d", sec))
			segs = append(segs, fmt.Sprintf(`{"start":%.1f,"end":%.1f,"text":"s%d"}`, float64(from)/10, float64(i)/10, sec))
		}
		if plain {
			fmt.Fprintf(w, `{"text":%q}`, strings.Join(texts, " "))
			return
		}
		fmt.Fprintf(w, `{"language":"english","text":"x","segments":[%s]}`, strings.Join(segs, ","))
	}))
	t.Cleanup(srv.Close)
	return srv, n
}

func batchOf(seconds, file string) (Batch, *speech) {
	s := &speech{seconds: seconds, opened: new(atomic.Int32), from: time.Hour}
	return Batch{
		Key: "bili:BV1:1", Duration: time.Duration(len(seconds)) * time.Second, File: file, retry: time.Millisecond,
		open: func(context.Context) (subtitleAudio, error) { s.opened.Add(1); return s, nil },
	}, s
}

// checkCues wants each second of speech once, where it is in the video.
func checkCues(t *testing.T, seconds string, cues []Cue) {
	t.Helper()
	i := 0
	for sec, c := range seconds {
		if c != '1' {
			continue
		}
		if i >= len(cues) {
			t.Fatalf("only %d lines", len(cues))
		}
		if q := cues[i]; q.Text != fmt.Sprintf("s%d", sec) || q.Start.Round(time.Millisecond) != time.Duration(sec)*time.Second || (q.End-q.Start).Round(time.Millisecond) != time.Second {
			t.Fatalf("line %d = %+v, want second %d", i, q, sec)
		}
		i++
	}
	if i != len(cues) {
		t.Fatalf("%d lines, want %d", len(cues), i)
	}
}

// Stretches are cut at pauses and put together where they are in the video,
// silence costs no request, and the sound is opened anew when it breaks off.
func TestTranscribeAll(t *testing.T) {
	t.Parallel()
	seconds := strings.Repeat("1", 25) + "0" + strings.Repeat("1", 20) + strings.Repeat("0", 70) + "111110" + strings.Repeat("1", 12)
	srv, requests := asr(t, false, func(n int32, w http.ResponseWriter) bool {
		if n == 2 {
			w.WriteHeader(http.StatusTooManyRequests)
		}
		return n != 2
	})
	b, s := batchOf(seconds, "")
	s.cutAt = 40 * time.Second
	var last BatchProgress
	b.Progress = func(p BatchProgress) {
		if p.Done < last.Done {
			t.Errorf("went back from %v to %v", last.Done, p.Done)
		}
		last = p
	}
	out, err := TranscribeAll(t.Context(), Config{BaseURL: srv.URL, APIKey: "k", TranslateMode: TranslateLLM}, b)
	if err != nil {
		t.Fatal(err)
	}
	checkCues(t, seconds, out.Cues)
	if out.Lang != "en" || out.End != b.Duration || last.Done != b.Duration || last.Resumed != 0 {
		t.Errorf("result %q to %v, progress %+v", out.Lang, out.End, last)
	}
	if n := s.opened.Load(); n != 2 {
		t.Errorf("opened %d times", n)
	}
	if n := requests.Load(); n > 6 {
		t.Errorf("%d requests", n)
	}
}

// An endpoint without times gets shorter stretches, each a line.
func TestTranscribeAllWithoutTimes(t *testing.T) {
	t.Parallel()
	srv, _ := asr(t, true, nil)
	b, _ := batchOf(strings.Repeat("1", 40), "")
	out, err := TranscribeAll(t.Context(), Config{BaseURL: srv.URL, Language: "ja"}, b)
	if err != nil || out.Lang != "ja" || len(out.Cues) != 4 {
		t.Fatalf("%+v, %v", out, err)
	}
	var texts []string
	for i, c := range out.Cues {
		if c.End-c.Start > vodChunk || i > 0 && c.Start != out.Cues[i-1].End {
			t.Errorf("line %d = %v–%v", i, c.Start, c.End)
		}
		texts = append(texts, strings.Fields(c.Text)...)
	}
	if len(texts) != 40 || texts[39] != "s39" {
		t.Errorf("texts = %q", texts)
	}
}

// Stopped part way, it goes on from there with the same model and language,
// and starts over with another.
func TestTranscribeAllResumes(t *testing.T) {
	t.Parallel()
	seconds := strings.Repeat("1111111110", 12)
	file := filepath.Join(t.TempDir(), "a", "part.jsonl")
	broken := true
	srv, requests := asr(t, false, func(n int32, w http.ResponseWriter) bool {
		if broken && n > 2 {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	})
	cfg := Config{BaseURL: srv.URL, APIKey: "LEAKMARK-key", Model: "m"}
	b, _ := batchOf(seconds, file)
	_, err := TranscribeAll(t.Context(), cfg, b)
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "LEAKMARK") || requests.Load() != 3 {
		t.Fatalf("a wrong key: %v after %d requests", err, requests.Load())
	}
	kept, _ := os.ReadFile(file)
	if strings.Contains(string(kept), "LEAKMARK") || strings.Count(string(kept), "\n") != 3 {
		t.Fatalf("kept %s", kept)
	}
	// Killed in the middle of a line.
	if err := os.WriteFile(file, append(kept, `{"start":6000`...), 0o600); err != nil {
		t.Fatal(err)
	}
	broken = false
	requests.Store(0)
	b, s := batchOf(seconds, file)
	var first BatchProgress
	b.Progress = func(p BatchProgress) {
		if first.Done == 0 {
			first = p
		}
	}
	out, err := TranscribeAll(t.Context(), cfg, b)
	if err != nil {
		t.Fatal(err)
	}
	checkCues(t, seconds, out.Cues)
	if first.Chunks != 2 || first.Resumed != first.Done || s.from != first.Done || first.Done < 50*time.Second || requests.Load() > 3 {
		t.Errorf("went on from %+v, read from %v, %d requests", first, s.from, requests.Load())
	}

	// Done, it asks for nothing but the end of the sound.
	requests.Store(0)
	if out, err := TranscribeAll(t.Context(), cfg, b); err != nil || requests.Load() != 0 {
		t.Errorf("again: %v, %d requests", err, requests.Load())
	} else {
		checkCues(t, seconds, out.Cues)
	}
	for name, change := range map[string]func(*Config, *Batch){
		"model":    func(c *Config, _ *Batch) { c.Model = "other" },
		"language": func(c *Config, _ *Batch) { c.Language = "ja" },
		"sound":    func(_ *Config, b *Batch) { b.Key = "bili:BV1:2" },
	} {
		requests.Store(0)
		c, b := cfg, b
		change(&c, &b)
		if _, err := TranscribeAll(t.Context(), c, b); err != nil || requests.Load() < 4 {
			t.Errorf("another %s: %v, %d requests", name, err, requests.Load())
		}
	}
}

func TestTranscribeAllStops(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	srv, _ := asr(t, false, func(n int32, w http.ResponseWriter) bool {
		if n == 2 {
			cancel()
		}
		return true
	})
	b, _ := batchOf(strings.Repeat("1111111110", 20), "")
	if _, err := TranscribeAll(ctx, Config{BaseURL: srv.URL}, b); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	if _, err := TranscribeAll(t.Context(), Config{}, b); err == nil {
		t.Error("without an endpoint")
	}
	b, s := batchOf("1111", "")
	b.Duration = time.Minute // more than the sound has: believed the second time
	if out, err := TranscribeAll(t.Context(), Config{BaseURL: srv.URL}, b); err != nil || out.End != 4*time.Second || s.opened.Load() != 2 {
		t.Errorf("a short sound = %v, %v, opened %d times", out.End, err, s.opened.Load())
	}
	b.open = func(context.Context) (subtitleAudio, error) { return nil, errors.New("gone") }
	if _, err := TranscribeAll(t.Context(), Config{BaseURL: srv.URL}, b); err == nil || err.Error() != "gone" {
		t.Errorf("no sound: %v", err)
	}
}

func TestBatchChunks(t *testing.T) {
	for d, want := range map[time.Duration]int{0: 0, time.Second: 1, 30 * time.Second: 1, 10 * time.Minute: 20, 31 * time.Second: 2} {
		if got := BatchChunks(d); got != want {
			t.Errorf("BatchChunks(%v) = %d, want %d", d, got, want)
		}
	}
}
