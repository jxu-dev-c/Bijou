package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func shoot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	fmt.Println("wrote", path)
}

// fakeCover draws "shape:#rrggbb": an upright (tall 9:16, poster 3:4) or wide
// cover striped so a crop shows.
func fakeCover(u string) ([]byte, error) {
	shape, hex, _ := strings.Cut(u, ":")
	w, h := 640, 360
	switch shape {
	case "tall":
		w, h = 360, 640
	case "poster":
		w, h = 360, 480
	}
	var r, g, b uint8
	fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b)
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			k := 0.55 + 0.45*float64(y)/float64(h)
			if (x/40+y/40)%2 == 0 {
				k *= 0.85
			}
			m.Set(x, y, color.RGBA{uint8(float64(r) * k), uint8(float64(g) * k), uint8(float64(b) * k), 255})
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, m)
	return buf.Bytes(), err
}
