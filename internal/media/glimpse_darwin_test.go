package media

import (
	"image"
	"path/filepath"
	"testing"
	"time"
)

// Glimpse gives small pictures of a stream opened without pixels, one that is
// paused included, and leaves nothing attached.
func TestGlimpse(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	live, err := OpenNative(t.Context(), "file://"+path, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, _, err := live.WaitReady(); err != nil {
		t.Fatal(err)
	}
	for _, paused := range []bool{false, true} {
		if live.Play(); paused {
			live.Pause()
		}
		var got *image.RGBA
		for end := time.Now().Add(3 * time.Second); got == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no picture (paused %v)", paused)
			}
			if got = live.Glimpse(nil); got == nil {
				if _, err := live.Frame(); err != nil { // services the seek
					live.Seek(0)
				}
			}
		}
		if s := got.Bounds().Size(); s != image.Pt(160, 90) {
			t.Fatalf("picture of %v", s)
		}
		if live.out != 0 {
			t.Fatal("a full pixel output is attached")
		}
		if live.EndGlimpse(); live.glimpse != 0 {
			t.Fatal("the small output stays")
		}
	}
}
