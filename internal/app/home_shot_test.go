package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/yt"
)

var coverHues = []string{"#d9534f", "#5b8def", "#e0a030", "#3fb27f", "#9b59b6", "#e67e22", "#16a085", "#c0392b", "#2c7be5"}

// homeApp is on the home page, its feeds in.
func homeApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := newHubApp(t)
	b, y := a.ensureBili(), a.ensureYT()
	b.img.fetch, y.img.fetch = fakeCover, fakeCover
	l := b.homeList(0)
	l.loaded, l.hasMore = true, true
	y.home.loaded = true
	for i := range 16 {
		cover := "wide:" + coverHues[i%len(coverHues)]
		l.items = append(l.items, bili.Video{BVID: fmt.Sprintf("BV%d", i), Title: fmt.Sprintf("第 %d 个清晨，风停下来以后湖面平得像镜子，一开始以为是静止的图片", i+1), Cover: cover, Duration: 162 * time.Second, Owner: bili.Author{Name: "慢速风景"}})
		y.home.items = append(y.home.items, yt.Video{ID: fmt.Sprintf("yt%d", i), Title: fmt.Sprintf("Harbour lights, part %d", i+1), Author: "North Studio", Cover: "wide:" + coverHues[(i+4)%len(coverHues)], DurationSec: 1897})
	}
	a.hub.Record(hub.Item{Source: hub.YouTube, ID: "yt0", Title: "Harbour lights, part 1", Author: "North Studio", Cover: y.home.items[0].Cover, Duration: 1897 * time.Second, Progress: 500 * time.Second})
	for i := range 4 {
		v := l.items[i]
		a.hub.Record(hub.Item{Source: hub.Bili, ID: v.BVID, Title: v.Title, Author: v.Owner.Name, Cover: v.Cover, Duration: v.Duration, Progress: time.Minute, WatchedAt: time.Now().Add(-time.Hour * time.Duration(20*i))})
		a.setFavorite(biliFavorite(v), true)
	}
	a.toast = ""
	a.openVideos(modeBili)
	tt := newTesterSized(a, 1224, 756)
	tt.SetTitleBar(ui.TitleBar{Height: 66, Left: 79, Bottom: 33})
	tt.Frame()
	return a, tt
}

// TestHomeShots writes the home page to $BIJOU_HOME_SHOT.
func TestHomeShots(t *testing.T) {
	dir := os.Getenv("BIJOU_HOME_SHOT")
	if dir == "" {
		t.Skip("no BIJOU_HOME_SHOT")
	}
	a, tt := homeApp(t)
	tt.SetScale(2)
	snap := func(name string) {
		t.Helper()
		for range 14 {
			postFrames(a, tt, 1)
			tt.Advance(60 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
		shoot(t, tt, filepath.Join(dir, a.theme+"-"+name+".png"))
	}
	for _, a.theme = range []string{"dark", "light"} {
		tt.Move(700, 300)
		snap("rest")
		click(t, tt, "切换视图")
		snap("grid")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		click(t, tt, "切换模式")
		tt.Move(700, 300)
		snap("sources")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		for _, mode := range []appMode{modeBili, modeYouTube} {
			a.openChannel(mode)
			tt.Frame()
			click(t, tt, "切换模式")
			tt.Move(700, 300)
			snap(mode.String() + "-sources")
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			click(t, tt, "主页")
		}
		tt.Move(40, 400)
		snap("hover")
		tt.Move(700, 300)
		click(t, tt, "搜索")
		snap("search")
		tt.Key(0, ui.KeyEscape)
		a.agent.read = true
		withAgents(a, nil, "codex")
		click(t, tt, "AI 对话")
		snap("ask")
		tt.Key(0, ui.KeyEscape)
		click(t, tt, "历史")
		waitUntil(t, a, tt, "history", func() bool { return !a.hubUI.loading })
		tt.Move(700, 300)
		snap("history")
		click(t, tt, "收藏")
		snap("saved")
		click(t, tt, "下载")
		a.yt.downloads = []*ytDownloadJob{{VideoID: "a", Title: "Harbour", Dst: "/a.mp4", status: "下载 42%"}, {VideoID: "b", Title: "Harbour 2", Dst: "/b.mp4", Completed: true}}
		tt.Move(700, 300)
		snap("downloads")
		click(t, tt, "主页")
	}
}
