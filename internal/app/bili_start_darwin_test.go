package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

// Delay creation of the display layer as a busy UI can do after WaitReady.
// AVPlayer drives the audio from this clock, even before it has a video output.
func TestBiliNativeWaitsForFirstPicture(t *testing.T) {
	testNativeStart(t, modeBili, false)
}

func TestBiliNativeWaitsForHDReserve(t *testing.T) {
	testNativeStart(t, modeBili, true)
}

func TestYTNativeWaitsForHDReserve(t *testing.T) {
	testNativeStart(t, modeYouTube, true)
}

func testNativeStart(t *testing.T, mode appMode, hd bool) {
	if testing.Short() {
		t.Skip("AVPlayer integration")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	video, width, height := "testsrc2=size=320x180:rate=30", 320, 180
	if hd {
		video, width, height = "color=size=1920x1080:rate=30", 1920, 1080
	}
	for _, track := range []struct{ name, input, codec string }{
		{"v", video, "libx264"},
		{"a", "sine=sample_rate=48000", "aac"},
	} {
		out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", track.input,
			"-t", "12", "-c", track.codec, "-g", "30", "-movflags", "+frag_keyframe+empty_moov+default_base_moof+global_sidx",
			"-frag_duration", "1000000", filepath.Join(dir, track.name+".mp4")).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}
	files := http.FileServer(http.Dir(dir))
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var holdFrom, holdRest int64
	rest := make(chan struct{})
	// Keep one second less than each service needs for a 1080p start.
	startSeconds := 6
	if mode == modeYouTube {
		startSeconds = 3
	}
	if hd {
		data, err := os.ReadFile(filepath.Join(dir, "v.mp4"))
		if err != nil {
			t.Fatal(err)
		}
		index, err := media.ParseSIDX(data, 0)
		if err != nil || len(index.Refs) < startSeconds+2 {
			t.Fatalf("missing segment index: %v", err)
		}
		holdFrom = int64(index.Refs[startSeconds-1].Offset)
		// After release, allow the profile to start but keep the old
		// eight-second threshold out of reach.
		holdRest = int64(index.Refs[startSeconds+1].Offset)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, _, ok := media.ParseByteRange(strings.TrimPrefix(r.Header.Get("Range"), "bytes="))
		if hd && r.URL.Path == "/v.mp4" && ok && start >= holdFrom {
			wait := release
			if start >= holdRest {
				wait = rest
			}
			select {
			case <-wait:
			case <-r.Context().Done():
				return
			}
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	defer close(rest)
	defer unblock()
	src := &media.DASHSource{
		Video: media.DASHTrack{URLs: []string{srv.URL + "/v.mp4"}, Width: width, Height: height},
		Audio: &media.DASHTrack{URLs: []string{srv.URL + "/a.mp4"}},
	}
	a := &app{mode: mode}
	opts := media.StreamOptions{Client: srv.Client(), DASH: src}
	var pl players
	var err error
	if mode == modeYouTube {
		// Both proxies feed AVPlayer fragmented MP4. Use the same local
		// fragments to exercise YouTube's immediate handoff before WaitReady.
		live, e := media.OpenNativeWithOptions(t.Context(), src.Video.URLs[0], opts, true)
		if e != nil {
			t.Fatal(e)
		}
		pl = newYTNativePlayers(live, media.StreamOptions{SABR: &media.SABRSource{Video: media.SABRTrack{Width: width, Height: height}}})
	} else {
		pl, err = a.biliStreamOpener("test")(t.Context(), src.Video.URLs[0], opts, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	onMain := func(fn func()) {
		t.Helper()
		done := make(chan struct{})
		block := objc.NewBlock(func(_ objc.Block) { fn(); close(done) })
		defer block.Release()
		objc.ID(objc.GetClass("NSOperationQueue")).Send(objc.RegisterName("mainQueue")).Send(objc.RegisterName("addOperationWithBlock:"), block)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("main queue did not run")
		}
	}
	defer onMain(pl.close)
	var position func() time.Duration
	if mode == modeYouTube {
		yp := &ytPlayer{pl: pl}
		a.yt = &ytApp{player: yp, stack: []*ytPage{{kind: ytPagePlayer}}}
		yp.applySpeed(1)
		yp.playMedia(0, true)
		position = yp.at
	} else {
		bp := &biliPlayer{pl: pl}
		a.bili = &biliApp{player: bp, stack: []*biliPage{{kind: biliPagePlayer}}}
		bp.playMedia(0, true)
		position = bp.at
	}
	start := position()
	time.Sleep(350 * time.Millisecond)
	if at := position(); at > start+10*time.Millisecond {
		t.Fatalf("audio clock moved from %v to %v without a layer", start, at)
	}
	sp := pl.vp.(*streamPlayer)
	// Even a minimized window must prepare the layer for autoplay.
	onMain(a.followVideo)
	if sp.layer == nil {
		t.Fatal("minimized playback did not prepare the native layer")
	}
	if hd {
		for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			at := position()
			buffered := pl.live.BufferedUntil(at) - at
			if videoPictureReady(sp) && buffered >= time.Duration(startSeconds-2)*time.Second {
				time.Sleep(100 * time.Millisecond)
				if at = position(); at > start+10*time.Millisecond || buffered >= time.Duration(startSeconds)*time.Second {
					t.Fatalf("expected a paused first picture with a partial buffer: at=%v ahead=%v", at, buffered)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no partial buffer: at=%v ahead=%v", at, buffered)
			}
		}
		unblock()
	}
	for end := time.Now().Add(4 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		at := position()
		if at > start+50*time.Millisecond {
			if !videoPictureReady(sp) {
				t.Fatal("audio clock started before the first picture")
			}
			break
		}
		if time.Now().After(end) {
			t.Fatalf("playback never started: ready=%v, at=%v, err=%v", videoPictureReady(sp), at, sp.Err())
		}
	}
}

// Pausing cancels the pending start. Resuming waits for the first picture
// even when the native layer fails and the player falls back to pixels.
func TestBiliNativePauseAndFallback(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{}
	pl, err := a.biliStreamOpener("test")(t.Context(), "file://"+path, media.StreamOptions{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer pl.close()
	sp := pl.vp.(*streamPlayer)
	bp := &biliPlayer{pl: pl}
	tt := ui.NewTester(func(c *ui.Context) { a.biliStageStatusOverlay(c, bp) }, 320, 180)
	buffering := func() bool {
		tt.Frame()
		_, ok := tt.Access("正在缓冲")
		return ok
	}
	bp.playMedia(0, false)
	if buffering() || !sp.playOnPicture {
		t.Fatal("first picture must stay pending without a spinner")
	}
	bp.paused = true
	bp.pauseMedia()
	if buffering() || sp.playOnPicture {
		t.Fatal("pause left the pending start or its indicator active")
	}
	bp.paused = false
	bp.seekMedia(500 * time.Millisecond)
	bp.applySpeed(1.5)
	bp.playMedia(0, false)
	if buffering() || !sp.playOnPicture {
		t.Fatal("resuming before the first picture should also wait silently")
	}
	sp.fallback(errors.New("test layer failure"))
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		at := bp.at()
		if videoPictureReady(sp) && at > 550*time.Millisecond {
			if buffering() {
				t.Fatal("loading indicator still visible after playback began")
			}
			break
		}
		if sp.Err() != nil || time.Now().After(end) {
			t.Fatalf("pixel fallback failed to resume: at=%v, err=%v", at, sp.Err())
		}
	}
}
