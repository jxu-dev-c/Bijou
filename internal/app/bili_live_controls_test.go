package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

func TestBiliLivePlaybackSettings(t *testing.T) {
	lp := &biliLivePlayer{room: bili.LiveRoom{RoomID: 7}, paused: true}
	lp.pb.AcceptQualities = []bili.LiveQuality{{QN: 400, Label: "蓝光"}, {QN: 250, Label: "超清"}}
	a := &app{mode: modeBili, theater: true, clear: true, bili: &biliApp{live: lp}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.biliLivePlayerView(c, a.bili, &biliPage{}) })
	}, theaterMinW, 360)
	tt.Frame()
	tt.Frame()
	for _, name := range []string{"网页全屏", "字幕", "画质", "弹幕设置"} {
		if _, ok := tt.Access(name); ok {
			t.Errorf("unexpected live bar button %s", name)
		}
	}
	for _, name := range []string{"播放设置", "小窗", "全屏", "切换侧栏"} {
		if r, ok := tt.Find(name); !ok || r.X+r.W > theaterMinW {
			t.Errorf("missing or clipped live bar button %s at %+v", name, r)
		}
	}
	click(t, tt, "播放设置")
	if _, ok := tt.Access("倍速"); ok {
		t.Fatal("live playback offered speed control")
	}
	click(t, tt, "弹幕")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "live-settings.png")
	click(t, tt, "字重：粗体")
	if a.danmakuStyle().Weight != dmWeightNormal {
		t.Fatal("cannot adjust danmaku from live playback settings")
	}
	click(t, tt, "字幕")
	click(t, tt, "关闭字幕")
	click(t, tt, "播放设置")
	click(t, tt, "清晰度")
	click(t, tt, "超清")
	if lp.wantQN != 250 {
		t.Fatalf("selected quality %d", lp.wantQN)
	}
	click(t, tt, "返回")
	if a.theater {
		t.Fatal("cannot leave window theater with 清屏 on")
	}
}
