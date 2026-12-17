package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func waitCoverFile(t testing.TB, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("cover cache did not write %s", path)
}

func TestImagesDiskCoverCacheAndPrune(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 120, 120)))

	var fetches atomic.Int32
	done := make(chan func(), 16)
	im1 := newImages(func(url string) ([]byte, error) {
		fetches.Add(1)
		return buf.Bytes(), nil
	}, func(fn func()) { done <- fn })
	im1.cacheDir = dir

	im1.getSized("https://example.com/c1.png", coverEdge)
	(<-done)()
	if fetches.Load() != 1 {
		t.Fatalf("first load fetches=%d, want 1", fetches.Load())
	}

	waitCoverFile(t, coverCacheFile(dir, "https://example.com/c1.png", coverEdge))

	// Second images instance with the same cacheDir serves from disk without fetching.
	im2 := newImages(func(url string) ([]byte, error) {
		fetches.Add(1)
		return buf.Bytes(), nil
	}, func(fn func()) { done <- fn })
	im2.cacheDir = dir

	im2.getSized("https://example.com/c1.png", coverEdge)
	(<-done)()
	if fetches.Load() != 1 {
		t.Fatalf("second load hit network: fetches=%d, want 1", fetches.Load())
	}
	if im2.getSized("https://example.com/c1.png", coverEdge) == nil {
		t.Fatal("disk-cached bitmap not loaded")
	}

	// Prune keeps only the newest keep files.
	for i := range 10 {
		p := filepath.Join(dir, fmt.Sprintf("f%d.img", i))
		_ = os.WriteFile(p, []byte("x"), 0o644)
		mt := time.Now().Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(p, mt, mt)
	}
	pruneCoverCache(dir, 4)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("after prune: %d files, want 4", len(entries))
	}
}
