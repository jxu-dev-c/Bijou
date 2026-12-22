package media

import (
	"image"
	"testing"
)

func BenchmarkSurroundImages(b *testing.B) {
	if err := loadCG(); err != nil {
		b.Fatal(err)
	}
	blur := image.NewAlpha(image.Rect(0, 0, 700, 425))
	shade := image.NewAlpha(image.Rect(0, 0, 467, 284))
	b.ReportAllocs()
	for b.Loop() {
		for _, m := range []*image.Alpha{blur, shade, shade} {
			cfRelease(alphaImage(m))
		}
	}
}
