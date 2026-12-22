package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

func TestPanelBelowTheVideoInEveryMode(t *testing.T) {
	t.Parallel()
	type setup struct {
		view  func(c *ui.Context)
		head  string // the name of a control in the panel's head
		close func()
	}
	modes := []struct {
		name string
		open func(a *app, theater bool) setup
	}{
		{"B 站直播", func(a *app, theater bool) setup {
			b := &biliApp{live: &biliLivePlayer{room: bili.LiveRoom{RoomID: 7, UName: "主播乙"}, drawerOpen: true, drawerInit: true}}
			a.bili = b
			return setup{func(c *ui.Context) { a.biliLivePlayerView(c, b, &biliPage{}) }, onOff(theater, "主播乙", "收起互动栏"), func() { b.live.drawerOpen = false }}
		}},
		{"YouTube", func(a *app, _ bool) setup {
			y := &ytApp{player: &ytPlayer{video: yt.Video{ID: "v1", Author: "频道丙"}, drawerOpen: true, drawerInit: true}}
			y.player.comments = newYTCommentFeed()
			y.player.comments.items = []yt.Comment{{ID: "c", Text: "Hello"}}
			a.yt = y
			return setup{func(c *ui.Context) { a.ytPlayerView(c, y) }, "收起侧栏", func() { y.player.drawerOpen = false }}
		}},
	}
	for _, m := range modes {
		name := m.name
		for _, theater := range []bool{false, true} {
			a := &app{commentsBelow: true, theater: theater}
			s := m.open(a, theater)
			tt := ui.NewTester(func(c *ui.Context) {
				testViewMu.Lock()
				defer testViewMu.Unlock()
				ui.Column(c).Fill().Children(func() { s.view(c) })
			}, 1100, 760)
			tt.Frame()
			tt.Frame()
			shot(t, tt, fmt.Sprintf("below-%s-%v.png", name, theater))
			split, ok := tt.Access("互动面板分隔条")
			if !ok {
				t.Fatalf("%s (网页全屏 %v): no divider, the panel is not under the video; texts %q", name, theater, tt.Texts())
			}
			divY := split.Bounds.Y + split.Bounds.H - a.commentsH - 6
			info, ok := tt.Access(s.head)
			head := info.Bounds
			if !ok || head.Y <= divY {
				t.Fatalf("%s (网页全屏 %v): divider at %v, panel head %q at %+v (%v): want it under the video", name, theater, divY, s.head, head, ok)
			}
			if head.X+head.W < 1100-200 && s.head != "主播乙" {
				t.Fatalf("%s (网页全屏 %v): the panel's close button at x %v: the panel does not span the window", name, theater, head.X)
			}
			s.close()
			tt.Frame()
			if _, ok := tt.Access("互动面板分隔条"); ok {
				t.Fatalf("%s (网页全屏 %v): closed, the panel still splits the room", name, theater)
			}
		}
	}
}
