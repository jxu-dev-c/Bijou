package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/media"
)

// Delay creation of the display layer as a busy UI can do after WaitReady.
// AVPlayer drives the audio from this clock, even before it has a video output.
func TestBiliNativeWaitsForFirstPicture(t *testing.T) {
	if testing.Short() {
		t.Skip("AVPlayer integration")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	for _, track := range []struct{ name, input, codec string }{
		{"v", "testsrc2=size=320x180:rate=30", "libx264"},
		{"a", "sine=sample_rate=48000", "aac"},
	} {
		out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", track.input,
			"-t", "6", "-c", track.codec, "-g", "30", "-movflags", "+frag_keyframe+empty_moov+default_base_moof+global_sidx",
			"-frag_duration", "1000000", filepath.Join(dir, track.name+".mp4")).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	src := &media.DASHSource{
		Video: media.DASHTrack{URLs: []string{srv.URL + "/v.mp4"}, Width: 320, Height: 180},
		Audio: &media.DASHTrack{URLs: []string{srv.URL + "/a.mp4"}},
	}
	a := &app{}
	pl, err := a.biliStreamOpener("test")(t.Context(), src.Video.URLs[0], media.StreamOptions{Client: srv.Client(), DASH: src}, true)
	if err != nil {
		t.Fatal(err)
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
	bp := &biliPlayer{pl: pl}
	bp.playMedia(0, false)
	start := bp.at()
	time.Sleep(350 * time.Millisecond)
	if at := bp.at(); at > start+10*time.Millisecond {
		t.Fatalf("audio clock moved from %v to %v without a layer", start, at)
	}
	sp := pl.vp.(*streamPlayer)
	// Even a minimized window must prepare the layer for autoplay.
	a.mode = modeBili
	a.bili = &biliApp{player: bp, stack: []*biliPage{{kind: biliPagePlayer}}}
	onMain(a.followVideo)
	if sp.layer == nil {
		t.Fatal("minimized playback did not prepare the native layer")
	}
	for end := time.Now().Add(4 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		at := bp.at()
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
	if !buffering() {
		t.Fatal("no loading indicator while waiting for the first picture")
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
	if !buffering() {
		t.Fatal("resume did not show the wait for the first picture")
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
