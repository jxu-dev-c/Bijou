package yt

import (
	"testing"
	"time"
)

func TestWebVTT(t *testing.T) {
	raw := "\uFEFFWEBVTT\n\nNOTE ignored comment\n\n1\n00:00:01.000 --> 00:00:03.500 align:center\n<c.color>Hello &amp; <b>world</b></c>\n\n00:04.000 --> 00:06.250\nSecond line\nPart two\n"
	cues := parseWebVTT(raw)
	if len(cues) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(cues), cues)
	}
	if cues[0].Text != "Hello & world" {
		t.Fatalf("cue[0].Text = %q, want %q", cues[0].Text, "Hello & world")
	}
	if cues[1].Start != 4*time.Second || cues[1].End != 6250*time.Millisecond || cues[1].Text != "Second line\nPart two" {
		t.Fatalf("second cue = %+v", cues[1])
	}
}
