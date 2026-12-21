package agentapi

import (
	"slices"
	"testing"
)

func TestTimestamps(t *testing.T) {
	for in, want := range map[string][]float64{
		"3:21 这里笑死":              {201},
		"1:02:03 和 03：21，再看3:21": {3723, 201},
		"比例 16:9，日期 2026:12:21":  nil,
		"99:59 太晚了":              nil,
		"5:61 没有":                nil,
		"没有时间":                   nil,
		"[00:05]-[00:10]":        {5, 10},
	} {
		if got := Timestamps(in, 4000); !slices.Equal(got, want) {
			t.Errorf("%q = %v, want %v", in, got, want)
		}
	}
	if got := Timestamps("99:59", 0); !slices.Equal(got, []float64{5999}) {
		t.Errorf("of unknown length = %v", got)
	}
}

func TestPeaks(t *testing.T) {
	var items []DanmakuItem
	add := func(at float64, texts ...string) {
		for _, s := range texts {
			items = append(items, DanmakuItem{At: at, Text: s})
		}
	}
	for i := range 60 { // one each ten seconds
		at := float64(i * 10)
		add(at, "路过")
		switch i {
		case 12:
			add(at+5, "哈哈哈哈", "哈哈哈", "名场面", "哈哈哈哈哈哈哈", "  ")
		case 40:
			add(at+9.9, "前方高能", "高能", "前方高能")
		case 50:
			add(at+1, "一", "二", "三", "四", "五", "六", "七")
		}
	}
	got := Peaks(items)
	if len(got) != 3 || got[0].Start != 120 || got[0].End != 130 || got[0].Count != 6 || got[1].Start != 400 || got[1].Count != 4 || got[2].Start != 500 {
		t.Fatalf("peaks = %+v", got)
	}
	if !slices.Equal(got[0].Samples, []string{"哈哈哈哈", "路过", "名场面"}) || got[1].Samples[0] != "前方高能" || len(got[2].Samples) != danmakuSamples {
		t.Fatalf("samples = %q, %q, %q", got[0].Samples, got[1].Samples, got[2].Samples)
	}
	if p := Peaks(nil); p == nil || len(p) != 0 {
		t.Fatalf("of nothing = %v", p)
	}
	if p := Peaks(items[:10]); len(p) != 0 {
		t.Fatalf("an even stretch has peaks: %v", p)
	}
}

func TestExtrasQueries(t *testing.T) {
	if q, err := ParseCommentsQuery(CommentsQuery{Target: "main", Replies: true}.Values()); err != nil || q.Top != DefaultComments || q.Sort != SortHot || !q.Replies {
		t.Errorf("comments = %+v, %v", q, err)
	}
	if q, err := ParseFrameQuery(FrameQuery{UI: true}.Values()); err != nil || q.MaxWidth != DefaultFrameWidth || !q.UI {
		t.Errorf("frame = %+v, %v", q, err)
	}
	if q, err := ParseDanmakuQuery(DanmakuQuery{From: "1:00", Peaks: true}.Values()); err != nil || q.Limit != DefaultDanmaku || q.From != "1:00" || !q.Peaks {
		t.Errorf("danmaku = %+v, %v", q, err)
	}
	for name, v := range map[string]CommentsQuery{"sort": {Sort: "old"}, "top": {Top: MaxComments + 1}} {
		if _, err := ParseCommentsQuery(v.Values()); Code(err) != CodeBadRequest || err == nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseDanmakuQuery(DanmakuQuery{To: "soon"}.Values()); Code(err) != CodeBadRequest || err == nil {
		t.Errorf("--to soon: %v", err)
	}
}
