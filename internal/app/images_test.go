package app

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sync/atomic"
	"testing"
)

// A picture loads once however often it is asked for, a failed one is not
// asked for again, and past keepPictures those not shown in a frame go.
func TestImages(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	var fetches atomic.Int32
	done := make(chan func(), 1000)
	im := newImages(func(url string) ([]byte, error) {
		fetches.Add(1)
		if url == "bad" {
			return nil, errors.New("404")
		}
		return buf.Bytes(), nil
	}, func(fn func()) { done <- fn })
	settle := func(n int) {
		for range n {
			(<-done)()
		}
	}

	if im.get("a") != nil || im.get("a") != nil || im.get("bad") != nil {
		t.Fatal("a picture before it loaded")
	}
	settle(2)
	if im.get("a") == nil || im.get("bad") != nil {
		t.Fatal("after loading: a missing, or bad there")
	}
	if n := fetches.Load(); n != 2 {
		t.Fatalf("%d fetches for a, a, bad, a, bad", n)
	}

	im.sweep() // few pictures: all stay
	for i := range keepPictures + 10 {
		im.get(fmt.Sprint("k", i))
		settle(1)
	}
	im.sweep()  // the frame that showed them all
	im.get("a") // the next frame shows only a
	im.sweep()
	if len(im.m) != 1 || im.m["a"] == nil {
		t.Fatalf("after sweeping %d pictures", len(im.m))
	}
	var none *images
	if none.get("a") != nil {
		t.Fatal("a nil images had a picture")
	}
	none.sweep()
}

func TestAnimatedWebPShowsFirstFrame(t *testing.T) {
	t.Parallel()
	const redThenBlue = "524946468400000057454250565038580a00000002000000030000030000" +
		"414e494d06000000ffffffff0000414e4d46280000000000000000000300" +
		"00030000fa0000025650384c0f0000002f03c000000710e58ffe0722a2ff" +
		"0100414e4d4628000000000000000000030000030000fa0000005650384c" +
		"0f0000002f03c000000710d1fefe0722a2ff0100"
	data, err := hex.DecodeString(redThenBlue)
	if err != nil {
		t.Fatal(err)
	}
	bmp, preview, err := decodePictureEdgeBytes(data, emojiEdge)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := bmp.Size(); w != 4 || h != 4 {
		t.Fatalf("preview size %dx%d", w, h)
	}
	img, _, err := image.Decode(bytes.NewReader(preview))
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := img.At(0, 0).RGBA()
	if r <= b {
		t.Fatalf("preview is missing the red first frame: r=%d b=%d", r, b)
	}
}

func TestImagesSizedAndReleasePixels(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 800, 800)))
	done := make(chan func(), 4)
	im := newImages(func(string) ([]byte, error) { return buf.Bytes(), nil }, func(fn func()) { done <- fn })
	im.releasePixels = true

	if im.getSized("av", avatarEdge) != nil {
		t.Fatal("returned picture before load")
	}
	(<-done)()
	im.sweep() // frame 0 -> 1
	bmp := im.getSized("av", avatarEdge)
	if bmp == nil {
		t.Fatal("missing loaded avatar")
	}
	if w, h := bmp.Size(); w != avatarEdge || h != avatarEdge {
		t.Fatalf("avatar scaled to %dx%d, want %dx%d", w, h, avatarEdge, avatarEdge)
	}
	im.sweep() // frame 1 -> 2 (drawn=2; GPU paints frame 1 after sweep)
	if im.m["av"].released {
		t.Fatal("released pixels before GPU upload frame")
	}
	im.getSized("av", avatarEdge)
	im.sweep() // frame 2 -> 3 (frame >= drawn -> ReleasePixels called)
	if !im.m["av"].released {
		t.Fatal("did not release CPU pixels after GPU upload frame")
	}
}

func TestImagesFullUsesHigherResolutionThanThumbnail(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1200, 900)))
	done := make(chan func(), 4)
	im := newImages(func(string) ([]byte, error) { return buf.Bytes(), nil }, func(fn func()) { done <- fn })

	im.getSized("same", commentPicEdge)
	(<-done)()
	thumb := im.getSized("same", commentPicEdge)
	if w, _ := thumb.Size(); w != commentPicEdge {
		t.Fatalf("thumb width %d, want %d", w, commentPicEdge)
	}

	im.getFull("same")
	(<-done)()
	full, _ := im.getFull("same")
	if full == nil {
		t.Fatal("missing full image")
	}
	if w, h := full.Size(); w != 1200 || h != 900 {
		t.Fatalf("full size %dx%d, want 1200x900", w, h)
	}
}

// A card may already have released its CPU pixels when playback starts.
// Its disk-cache hit must still supply both images without another request.
func TestBiliPosterReusesVisibleCard(t *testing.T) {
	const url = "https://i0.hdslb.com/bfs/archive/cover.jpg"
	raw, err := fakeCover("wide:#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"@672w_378h_1c.jpg", "@384w_216h_1c.jpg", "@360w_480h_1c.jpg"} {
		t.Run(suffix, func(t *testing.T) {
			done := make(chan func(), 1)
			im := newImages(func(string) ([]byte, error) {
				return nil, errors.New("offline")
			}, func(fn func()) { done <- fn })
			im.cacheDir, im.releasePixels = t.TempDir(), true
			key := url + suffix
			writeCoverCache(im.cacheDir, key, coverEdge, raw)
			im.getSized(key, coverEdge)
			(<-done)()
			card := im.getSized(key, coverEdge)
			im.sweep()
			im.sweep()
			b := &biliApp{img: im}
			p := b.poster(url)
			if p == nil || p.bmp == nil || p.bmp != card || len(im.m) != 1 {
				t.Fatal("did not reuse the visible Bilibili thumbnail")
			}
			if small := p.ambientPixels(); small == nil || small.RGBAAt(10, 10).R < 100 {
				t.Fatal("the cached card lost its ambient color after GPU upload")
			}
		})
	}
}
