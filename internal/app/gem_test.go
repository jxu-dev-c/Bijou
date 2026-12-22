package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The gem is on every page: it asks for frames only while it moves.
func TestGemRests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		busy, still bool
		moves       bool
	}{
		{name: "at rest"},
		{name: "busy", busy: true, moves: true},
		{name: "busy with less motion", busy: true, still: true},
	} {
		hot := false
		tt := ui.NewTesterWith(func(c *ui.Context) { gem(c, iconMD, hot, tc.busy) }, 40, 40,
			ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.still}})
		tt.Frame()
		if got := tt.FramePending(); got != tc.moves {
			t.Errorf("%s: moves %v, want %v", tc.name, got, tc.moves)
		}
		if tc.busy {
			continue
		}
		hot = true
		tt.Frame()
		if !tt.FramePending() {
			t.Error("no glint as it turns hot")
		}
		tt.Advance(time.Second)
		tt.Frame()
		if tt.FramePending() {
			t.Error("the glint goes on")
		}
	}
}
