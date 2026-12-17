package app

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
)

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImagesClearAndInFlightLoad(t *testing.T) {
	t.Parallel()
	var none *images
	none.clear() // nil-safe

	raw := testPNGBytes(t, 16, 16)
	release := make(chan struct{})
	done := make(chan func(), 16)
	var failCalls int

	im := newImages(func(url string) ([]byte, error) {
		switch url {
		case "inflight", "inflight-full":
			<-release
			return raw, nil
		case "inflight-err":
			<-release
			return nil, errors.New("boom")
		default:
			return raw, nil
		}
	}, func(fn func()) { done <- fn })
	im.failed = func(error) { failCalls++ }

	// Populate cache and verify clear() drops entries and resets accounted bytes.
	im.get("cached")
	(<-done)()
	if len(im.m) != 1 || im.bytes != 16*16*4 {
		t.Fatalf("before clear: len=%d bytes=%d", len(im.m), im.bytes)
	}

	// Start in-flight loads (standard key, @full key, and erroring load).
	im.get("inflight")
	im.getFull("inflight-full")
	im.get("inflight-err")
	if len(im.m) != 4 {
		t.Fatalf("expected 4 entries before clear, got %d", len(im.m))
	}

	im.clear()
	if len(im.m) != 0 || im.bytes != 0 {
		t.Fatalf("after clear: len=%d bytes=%d, want 0/0", len(im.m), im.bytes)
	}

	// Let the pre-clear loads finish and run their posted callbacks.
	close(release)
	for range 3 {
		(<-done)()
	}
	if len(im.m) != 0 || im.bytes != 0 || failCalls != 0 {
		t.Fatalf("stale callbacks corrupted cleared cache: len=%d bytes=%d failCalls=%d", len(im.m), im.bytes, failCalls)
	}

	// Re-requesting a key after clear() works cleanly and accounts bytes once.
	im.get("inflight")
	(<-done)()
	if len(im.m) != 1 || im.bytes != 16*16*4 || im.get("inflight") == nil {
		t.Fatalf("post-clear reload failed: len=%d bytes=%d", len(im.m), im.bytes)
	}
}
