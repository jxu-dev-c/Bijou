package app

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentchat"
	"github.com/jxu-dev-c/Bijou/internal/bili"
)

// stillVideo is a video of one picture.
type stillVideo struct{ img *image.RGBA }

func (d stillVideo) Next() (ui.VideoFrame, error) {
	return ui.VideoFrame{Image: d.img, Duration: 262 * time.Second}, nil
}
func (stillVideo) Rewind() error { return nil }

// TestWatchShots writes the watch page to $BIJOU_WATCH_SHOT, playing the
// pictures in $BIJOU_WATCH_PICTURES.
func TestWatchShots(t *testing.T) {
	dir := os.Getenv("BIJOU_WATCH_SHOT")
	if dir == "" {
		t.Skip("no BIJOU_WATCH_SHOT")
	}
	files, _ := filepath.Glob(filepath.Join(os.Getenv("BIJOU_WATCH_PICTURES"), "*.jpg"))
	for i, file := range files {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Run(fmt.Sprint(i), func(t *testing.T) { watchShots(t, filepath.Join(dir, fmt.Sprint(i)), img) })
	}
}

func watchShots(t *testing.T, dir string, img image.Image) {
	svc := &stubBiliService{}
	svc.commentsFn = func(context.Context, int64, string, int) (bili.CommentPage, error) {
		var all []bili.Comment
		for i, text := range []string{"水面平得像镜子，一开始以为是静止的图片。", "1:20 这里最好看，截了一张当壁纸。", "我也拍过一张，没有你这么好的天气。", "没有配乐反而更好，风声很清楚。", "每天下班回来放一段，心情会好很多。", "希望出一个一小时的版本。", "请问是在哪里拍的？想暑假去一次，不知道那时候人多不多。"} {
			m := bili.Comment{RPID: int64(800 + i), MID: int64(70 + i), Author: []string{"早起的北风", "山脚下的猫", "一杯热茶", "小满", "晚睡的人", "路过的云", "阿远"}[i], Content: text, Likes: int64(372 / (i + 1)), Location: "广西", Created: time.Now().Add(-time.Hour * time.Duration(9*i+1))}
			if i%3 == 0 {
				m.ReplyCount, m.PreviewReplies = 2, []bili.Comment{{RPID: int64(900 + i), MID: 99, Author: "慢慢走", Content: "同感，看了三遍。"}}
			}
			all = append(all, m)
		}
		return bili.CommentPage{Items: all, Total: 1284}, nil
	}
	svc.relatedFn = func(context.Context, string) ([]bili.Video, error) {
		var all []bili.Video
		for i := range 9 {
			all = append(all, bili.Video{AID: int64(400 + i), BVID: fmt.Sprintf("BV1cm000010%d", i), CID: 1, Title: fmt.Sprintf("湖边的第 %d 个清晨，风停下来以后", i+1), Cover: "wide:#4080c0", Duration: 5 * time.Minute, Owner: bili.Author{Name: "慢速风景"}, Stat: bili.Stat{View: 46000}})
		}
		return all, nil
	}
	a, tt := newBiliPlayingApp(t, svc)
	a.bili.img.fetch = fakeCover
	bp := a.bili.player
	waitUntil(t, a, tt, "stream", func() bool { return bp.pl.vp != nil })
	bp.video.Title, bp.video.Desc = "湖与远山", "草地尽头是一片湖，再远是带积雪的山脉。\n拍摄于清晨，没有配乐，只有风声。\n\n00:00 草地\n01:20 湖面\n02:40 远山"
	bp.video.Stat.View, bp.video.Stat.Like, bp.video.Stat.Favorite = 46000, 1303, 220
	small := shrunk(img, 1280)
	vp, err := ui.NewVideoPlayer(stillVideo{small})
	if err != nil {
		t.Fatal(err)
	}
	bp.pl.vp.Close()
	bp.pl.vp, bp.paused = vp, true
	src := shrunk(img, thumbEdge)
	tt.SetScale(1)
	snap := func(name string) {
		t.Helper()
		for range 12 {
			tt.Frame()
			if m := &a.mainVideo.ambient; m.covered || m.source == nil {
				m.source, m.fresh, m.covered = src, true, false
			}
			tt.Advance(150 * time.Millisecond)
			time.Sleep(10 * time.Millisecond)
			for more := true; more; {
				select {
				case fn := <-a.posted:
					fn()
				default:
					more = false
				}
			}
		}
		tt.Frame()
		shoot(t, tt, filepath.Join(dir, name+".png"))
	}
	tt.SetSize(1224, 756)
	bp.drawerOpen, bp.drawerTab = true, biliDrawerTabComments
	snap("comments")
	bp.drawerTab = biliDrawerTabRelated
	snap("related")
	bp.descOpen = true
	snap("desc")
	bp.descOpen = false
	bp.drawerOpen = false
	snap("wide")
	tt.SetSize(960, 620)
	bp.drawerOpen = true
	snap("small")
	tt.SetSize(1680, 1000)
	snap("large")
	tt.SetSize(1224, 756)
	a.commentsBelow = true
	snap("below")
	a.commentsBelow = false

	withAgents(a, func(ctx context.Context, f *fakeAgent, _ string) error {
		f.h.Tool(agentchat.Tool{ID: "1", Title: "bijou now"})
		<-ctx.Done()
		return nil
	}, "codex")
	a.agent.read = true
	bp.drawerTab = chatTabID
	snap("chat")
	a.theater, a.winFS = true, true
	bp.drawerOpen = false
	tt.SetSize(1280, 800)
	snap("full-idle")
	a.chatKey()
	snap("full-typing")
	a.chat.open, a.chat.busy = false, true
	a.chat.messages = []*chatMessage{{id: 1, Kind: chatMine, Text: "这是哪里？", done: true}}
	snap("full-thinking")
	a.chat.busy = false
	a.chat.messages = append(a.chat.messages, &chatMessage{id: 2, Kind: chatAnswer, done: true, Text: "画面里是**内华达山脉东侧**的一片高山湖，远处带雪的是主脊。从光线看是清晨，水面没有风。"})
	tt.Move(640, 400)
	tt.Frame()
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "full-answer-mid.png"))
	tt.Advance(time.Second)
	tt.Frame()
	shoot(t, tt, filepath.Join(dir, "full-answer.png"))
	tt.Advance(8 * time.Second)
	snap("full-folded")
	a.winFS = false
	bp.drawerOpen, bp.drawerTab = true, biliDrawerTabComments
	snap("theater-panel")
	a.theater = false
	a.splitOpen()
	tt.Frame()
	a.splitSwap()
	bp.drawerOpen = false
	tt.SetSize(1500, 800)
	snap("split")
	a.splitClose()

	lp := &biliLivePlayer{room: bili.LiveRoom{RoomID: 7, UID: 9, Title: "湖边直播，风停了", UName: "慢速风景", AreaName: "户外", Online: 23000}, startedAt: time.Now(), wsOnline: true}
	for i, m := range []string{"来了来了", "今天天气真好", "水面像镜子一样", "主播晚上好，这个机位太漂亮了"} {
		lp.messages = append(lp.messages, biliLiveMsg{seq: int64(i), kind: bili.LiveEventDanmaku, user: "观众" + fmt.Sprint(i), text: m})
	}
	a.biliOpenLive(lp.room)
	a.bili.live.closeAll()
	a.bili.live = lp
	if vp, err = ui.NewVideoPlayer(stillVideo{small}); err != nil {
		t.Fatal(err)
	}
	lp.pl.vp = vp
	tt.SetSize(1224, 756)
	snap("live")
	lp.drawerOpen = false
	snap("live-wide")
	a.theater = true
	snap("live-theater")
}
