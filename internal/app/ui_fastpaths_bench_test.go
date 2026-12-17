package app

import (
	"fmt"
	"testing"
)

func BenchmarkUIFastpaths(b *testing.B) {
	b.Run("BiliLinks", func(b *testing.B) {
		a := &app{}
		const text = "看 https://www.bilibili.com/video/BV1xx411c7mu 和 BV1xx411c7mu！"
		b.ReportAllocs()
		for b.Loop() {
			if got := a.biliLinkify(nil, text); len(got) != 5 {
				b.Fatalf("wrong links: %v", got)
			}
		}
	})
	b.Run("DanmakuAfter512Comments", func(b *testing.B) {
		a := &app{}
		text := make([]string, 512)
		for i := range text {
			text[i] = fmt.Sprintf("评论 %d", i)
		}
		b.ReportAllocs()
		var stable int
		for b.Loop() {
			original := a.danmakuText("正在飞的弹幕")
			for _, s := range text {
				a.danmakuText(s)
			}
			if a.danmakuText("正在飞的弹幕") == original {
				stable++
			}
		}
		b.ReportMetric(float64(stable)/float64(b.N), "reused-shape/op")
	})
}
