package media

import (
	"bytes"
	"testing"
)

func BenchmarkSplitAnnexB(b *testing.B) {
	nal := bytes.Repeat([]byte{0x65, 0, 0, 3}, 8192)
	data := []byte{9, 9}
	for i := range 16 {
		if i%2 == 0 {
			data = append(data, 0)
		}
		data = append(data, 0, 0, 1)
		data = append(data, nal...)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for range b.N {
		units := splitAnnexBNALUs(data)
		if len(units) != 16 {
			b.Fatalf("NAL units=%d", len(units))
		}
		for _, unit := range units {
			if len(unit) != len(nal) || unit[0] != 0x65 || unit[len(unit)-1] != 3 {
				b.Fatalf("NAL unit payload length=%d", len(unit))
			}
		}
	}
}
