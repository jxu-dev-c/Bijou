//go:build linux && !android

// Linux decodes and renders video natively via GStreamer through mygo/ui/video
// paired with the in-memory loopback HTTP/HLS header proxy (proxy.go).
package media

import (
	"context"
	"errors"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// NativeAvailable is false on Linux because ui.Video draws directly inside
// MyGo's OpenGL GPU compositor without a separate OS overlay view.
const NativeAvailable = false

// ErrNoSystemPlayer reports a Linux host missing the GStreamer runtime.
var ErrNoSystemPlayer = video.ErrUnsupported

// PreferH264 prefers H.264 streams on Linux machines without HEVC hardware
// decoding (e.g. older Intel Haswell GPUs) or when BIJOU_PREFER_H264=1.
var PreferH264 = !SupportsHEVCHardware()

var (
	hwCodecOnce sync.Once
	hwHEVC      bool
	hwAV1       bool
)

func probeLinuxHWCodecs() {
	hwCodecOnce.Do(func() {
		if envTruthy(os.Getenv("BIJOU_PREFER_H264")) {
			hwHEVC, hwAV1 = false, false
			return
		}
		hevc, av1 := probeGStreamerHWDecoders()
		hwHEVC, hwAV1 = hevc, av1
	})
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func probeGStreamerHWDecoders() (hevc, av1 bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, plugin := range []string{"va", "nvcodec"} {
		out, err := exec.CommandContext(ctx, "gst-inspect-1.0", plugin).Output()
		if err != nil {
			continue
		}
		s := string(out)
		if strings.Contains(s, "vah265dec:") || strings.Contains(s, "nvh265dec:") {
			hevc = true
		}
		if strings.Contains(s, "vaav1dec:") || strings.Contains(s, "nvav1dec:") {
			av1 = true
		}
		if hevc && av1 {
			return hevc, av1
		}
	}
	return hevc, av1
}

// SupportsHEVCHardware reports whether the local GPU exposes a GStreamer VA-API
// or NVDEC HEVC hardware decoder.
func SupportsHEVCHardware() bool {
	probeLinuxHWCodecs()
	return hwHEVC
}

// SupportsAV1Hardware reports whether the local GPU exposes a GStreamer VA-API
// or NVDEC AV1 hardware decoder.
func SupportsAV1Hardware() bool {
	probeLinuxHWCodecs()
	return hwAV1
}

// SABRSupportsAV1 reports whether a YouTube SABR stream in AV1 plays with
// hardware decoding on Linux.
func SABRSupportsAV1() bool { return SupportsAV1Hardware() }

const (
	fragStartBack = 3000 // ms
	fragStartHold = 0    // ms
)

const sampleRate = 48000

// Live wraps a mygo/ui/video player (GStreamer) and owns any loopback proxy
// route created for custom HTTP headers / HLS / DASH / SABR.
type Live struct {
	subtitleInput subtitleLocation
	mu            sync.Mutex
	vp            *ui.VideoPlayer
	release       func()
	vod           bool
	paused        bool
	closed        bool
	speed         float64
	muted         bool
	pendingSeek   time.Duration
	hasPending    bool
	seeking       bool
	seekTarget    time.Duration
	seekSince     time.Time

	userVol     float64
	normEnabled bool
	meta        LoudnessMeta
	leveler     *ScalarLeveler
	appliedVol  float64
}

func newLive(vp *ui.VideoPlayer, release func(), vod bool, opts StreamOptions) *Live {
	l := &Live{
		vp:          vp,
		release:     release,
		vod:         vod,
		paused:      true,
		speed:       1,
		muted:       true,
		userVol:     1,
		normEnabled: opts.LoudnessNorm,
		meta:        opts.Loudness,
		leveler:     NewScalarLeveler(opts.Loudness),
	}
	if l.normEnabled {
		l.applyVolumeLocked()
	}
	noteLiveOpen()
	VideoDiagf("player open vod=%v", vod)
	return l
}

func OpenLiveWithOptions(ctx context.Context, source string, opts StreamOptions) (*Live, error) {
	return openStreamOptions(ctx, source, opts, false)
}
func OpenNative(ctx context.Context, source string, headers map[string]string, vod bool) (*Live, error) {
	return openStreamOptions(ctx, source, StreamOptions{Headers: headers}, vod)
}
func OpenVideo(ctx context.Context, source string, headers map[string]string) (*Live, error) {
	return openStreamOptions(ctx, source, StreamOptions{Headers: headers}, true)
}
func OpenVideoWithOptions(ctx context.Context, source string, opts StreamOptions) (*Live, error) {
	return openStreamOptions(ctx, source, opts, true)
}
func OpenNativeWithOptions(ctx context.Context, source string, opts StreamOptions, vod bool) (*Live, error) {
	return openStreamOptions(ctx, source, opts, vod)
}

func openStreamOptions(ctx context.Context, source string, opts StreamOptions, vod bool) (*Live, error) {
	if source == "" && opts.DASH == nil && opts.SABR == nil {
		return nil, errors.New("media: empty stream address")
	}
	var (
		norm    string
		isLocal bool
		err     error
	)
	if opts.DASH == nil && opts.SABR == nil {
		norm, isLocal, err = normalizeLocalSource(source)
		if err != nil {
			return nil, err
		}
	}
	var (
		vp      *ui.VideoPlayer
		release func()
		input   = norm
	)
	if isLocal {
		if _, err := validateHTTPHeaders(opts.Headers); err != nil {
			return nil, err
		}
		vp, err = openVideoFile(norm)
		if err != nil {
			return nil, err
		}
	} else {
		proxyURL, rel, err := localProxy.registerOptions(ctx, norm, opts, vod)
		if err != nil {
			return nil, err
		}
		vp, err = openVideoURL(proxyURL)
		if err != nil {
			rel()
			return nil, err
		}
		release, input = rel, proxyURL
	}
	l := newLive(vp, release, vod, opts)
	l.subtitleInput.url = input
	return l, nil
}

func openVideoURL(pu string) (*ui.VideoPlayer, error) {
	vp, err := video.OpenURL(pu)
	if err != nil {
		return nil, err
	}
	vp.SetMuted(true)
	vp.Pause()
	return vp, nil
}

func openVideoFile(path string) (*ui.VideoPlayer, error) {
	vp, err := video.Open(path)
	if err != nil {
		return nil, err
	}
	vp.SetMuted(true)
	vp.Pause()
	return vp, nil
}

func (l *Live) Player() *ui.VideoPlayer {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.vp
}

func (l *Live) Sync() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	if l.hasPending && (l.vp.Ready() || l.vp.Duration() > 0) {
		at := l.pendingSeek
		l.hasPending = false
		l.seeking = true
		l.seekTarget = at
		l.seekSince = time.Now()
		l.vp.Seek(at)
	}
	if l.seeking && !l.hasPending {
		pos := l.vp.Position()
		diff := pos - l.seekTarget
		if diff < 0 {
			diff = -diff
		}
		if diff < 1500*time.Millisecond || time.Since(l.seekSince) > 1500*time.Millisecond {
			l.seeking = false
		}
	}
}

func (l *Live) Position() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return 0
	}
	if l.hasPending {
		return l.pendingSeek
	}
	return l.vp.Position()
}

func (l *Live) Duration() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || !l.vod || l.vp == nil {
		return 0
	}
	return l.vp.Duration()
}

func (l *Live) Play() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.paused = false
	l.vp.SetMuted(l.muted)
	l.applyVolumeLocked()
	l.vp.SetRate(l.speed)
	l.vp.Play()
	VideoDiagf("player play muted=%v rate=%v", l.muted, l.speed)
}

func (l *Live) Pause() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.paused = true
	l.vp.Pause()
	VideoDiagf("player pause")
}

func (l *Live) SetSpeed(speed float64) {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.speed = speed
	if !l.paused {
		l.vp.SetRate(speed)
	}
}

func (l *Live) SetMuted(muted bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.muted = muted
	l.vp.SetMuted(muted)
	l.applyVolumeLocked()
}

func (l *Live) SetVolume(volume float64) {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.userVol = max(0, min(1, volume))
	l.applyVolumeLocked()
}

func (l *Live) Seeking() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hasPending || l.seeking
}

func (l *Live) Seek(at time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	at = max(0, at)
	if dur := l.vp.Duration(); dur > 0 {
		at = min(at, max(0, dur-time.Millisecond))
	}
	VideoDiagf("player seek %v ready=%v", at, l.vp.Ready())
	if !l.vp.Ready() && l.vp.Duration() == 0 {
		l.pendingSeek = at
		l.hasPending = true
		l.seeking = true
		l.seekTarget = at
		l.seekSince = time.Now()
		return
	}
	l.hasPending = false
	l.seeking = true
	l.seekTarget = at
	l.seekSince = time.Now()
	l.vp.Seek(at)
}

func (l *Live) Rewind() error {
	l.Seek(0)
	return nil
}

func (l *Live) Frame() (ui.VideoFrame, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return ui.VideoFrame{}, io.EOF
	}
	if err := l.vp.Err(); err != nil {
		return ui.VideoFrame{}, err
	}
	if l.vod && l.vp.Ended() {
		return ui.VideoFrame{}, io.EOF
	}
	return ui.VideoFrame{Duration: time.Second / 30}, nil
}

func (l *Live) SetLoop(loop bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.vp.SetLoop(loop)
}

func (l *Live) Next() (ui.VideoFrame, error) {
	return l.Frame()
}

func (l *Live) WaitReady() (int, int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return 0, 0, io.EOF
	}
	if err := l.vp.Err(); err != nil {
		return 0, 0, err
	}
	w, h := l.vp.Size()
	return w, h, nil
}

func (l *Live) UntilEnd() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.vod || l.closed || l.vp == nil {
		return time.Hour
	}
	dur := l.vp.Duration()
	if dur <= 0 {
		return time.Hour
	}
	return max(0, dur-l.vp.Position())
}

func (l *Live) UsePixels() error { return nil }

func (l *Live) Snapshot() (*image.RGBA, error) {
	return nil, errors.New("media: Linux video renders directly in the window")
}

func (l *Live) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	noteLiveClose()
	vp := l.vp
	l.vp = nil
	rel := l.release
	l.release = nil
	l.mu.Unlock()
	if rel != nil {
		rel()
	}
	if vp != nil {
		vp.Close()
	}
	return nil
}

// --- Offline file decoder stubs (streaming uses Live / mygo/ui/video) ---

type File struct {
	Duration time.Duration
	W, H     int
}

func Open(path string) (*File, error) {
	return nil, errors.New("media: offline file decoding is not yet implemented on Linux")
}

func (f *File) Close() {}

type VideoDecoder struct{}

func (f *File) Video() (*VideoDecoder, error) {
	return nil, errors.New("media: offline video decoding is not yet implemented on Linux")
}

func (v *VideoDecoder) Rewind() error                { return io.EOF }
func (v *VideoDecoder) RewindTo(time.Duration) error { return io.EOF }
func (v *VideoDecoder) Next() (ui.VideoFrame, error) { return ui.VideoFrame{}, io.EOF }
func (v *VideoDecoder) Close() error                 { return nil }

type AudioDecoder struct{}

func (f *File) Audio() (*AudioDecoder, error) {
	return nil, errors.New("media: offline audio decoding is not yet implemented on Linux")
}

func (a *AudioDecoder) SampleRate() int               { return sampleRate }
func (a *AudioDecoder) Channels() int                 { return 2 }
func (a *AudioDecoder) Len() int64                    { return 0 }
func (a *AudioDecoder) SetPosition(frame int64) error { return io.EOF }
func (a *AudioDecoder) Read(buf []float32) (int, error) {
	return 0, io.EOF
}
func (a *AudioDecoder) Close() error { return nil }
