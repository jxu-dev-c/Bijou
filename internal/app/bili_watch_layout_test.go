package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/bili"
)

// A saved legacy layout must neither fork the shared UI nor get overwritten.
func TestBiliLegacyLayoutUsesSharedWatchPage(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{loggedIn: true, account: bili.Account{MID: 1, Name: "测试号"}}
	a, tt := newBiliPlayingApp(t, svc)
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.biliWatchLayout = "immersive"
	tt.SetSize(1920, 1080)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"经典布局", "沉浸布局", "发弹幕", "投币", "一键三连", "清屏", "分屏", "旋转画面", "详情", "打开浏览器"} {
		if _, ok := tt.Access(label); ok {
			t.Fatalf("unexpected legacy control %s", label)
		}
	}
	if a.bili.player.drawerTab != biliDrawerTabComments || countText(tt, "评论区测试片") != 1 {
		t.Fatalf("watch page: %q", tt.Texts())
	}
	if err := tt.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	if !a.favorites.Has("bili", a.bili.player.video.BVID) {
		t.Fatal("video was not saved locally")
	}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	next := testApp(&app{posted: make(chan func(), 16)})
	next.loadSettings(a.settingsFile)
	if !next.biliImmersiveWatch() {
		t.Fatal("saved legacy preference lost")
	}
}

func countText(tt interface{ Texts() []string }, want string) int {
	n := 0
	for _, s := range tt.Texts() {
		if s == want {
			n++
		}
	}
	return n
}

// The four controls float over the description in one row, clear of the composer.
func TestBiliWatchTabsFloatAtBottom(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	a, tt := newBiliPlayingApp(t, svc)
	svc.detailFn = func(_ context.Context, bvid string) (bili.VideoDetail, error) {
		v := bili.Video{AID: 300, BVID: bvid, CID: 3001, Title: "分P沉浸测试", Duration: time.Minute}
		return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 3001, Index: 1, Part: "上"}, {CID: 3002, Index: 2, Part: "下"}}}, nil
	}
	a.biliLoadDetail(a.bili.player)
	waitUntil(t, a, tt, "parts loaded", func() bool { return len(a.bili.player.detail.Pages) == 2 })
	bp := a.bili.player
	bp.comments.total = 12345
	bp.paused = true
	bp.video.Desc = strings.Repeat("这一期有上下两集。展开简介，按钮应当浮在文字上方。", 135)
	names := []string{"相关推荐", "评论 1.2万", "选集", "AI"}
	for _, size := range [][2]int{{960, 620}, {1680, 1000}, {1100, 760}} {
		tt.SetSize(size[0], size[1])
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		w, h := float32(size[0]), float32(size[1])
		var left, right float32
		for i, name := range names {
			tab, ok := tt.Access(name)
			if !ok {
				t.Fatalf("%s missing from the watch tabs: %q", name, tt.Texts())
			}
			b := tab.Bounds
			if b.Y+b.H != h-watchRailGap || b.W != watchRailW || b.H != watchRailW || b.X <= right {
				t.Fatalf("%v: %s at %+v after x=%v", size, name, b, right)
			}
			if i == 0 {
				left = b.X
			}
			right = b.X + b.W
		}
		foot, ok := tt.Access("评论输入框")
		if !ok || abs32(left+right-w) > 1 || right >= foot.Bounds.X {
			t.Fatalf("%v: tabs from %v to %v, composer at %+v", size, left, right, foot.Bounds)
		}
		if !bp.descOpen {
			click(t, tt, "展开")
			tt.Advance(time.Second)
			tt.Frame()
		}
		desc, ok := tt.Access("简介")
		if !ok || desc.Bounds.Y >= h-watchRailGap-watchRailW || desc.Bounds.Y+desc.Bounds.H < h-1 {
			t.Fatalf("%v: description should reach the bottom behind the tabs: %+v", size, desc.Bounds)
		}
		tab, _ := tt.Access("评论 1.2万")
		y := bp.footScroll.Y
		tt.Scroll(tab.Bounds.X+watchRailW/2, h-36, 0, 90)
		tt.Frame()
		if next, _ := tt.Access("评论 1.2万"); bp.footScroll.Y <= y || next.Bounds.Y != h-watchRailGap-watchRailW {
			t.Fatalf("%v: scroll %v, floating tabs at %+v", size, bp.footScroll.Y, next.Bounds)
		}
		tt.Move(180, 300)
		tt.Advance(time.Second)
	}
	if err := tt.Click("选集"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !bp.drawerOpen || bp.drawerTab != biliDrawerTabParts {
		t.Fatalf("选集 did not show: open %v, tab %d", bp.drawerOpen, bp.drawerTab)
	}
	if err := tt.Click("选集"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if bp.drawerOpen {
		t.Fatal("the tab that shows did not close the panel")
	}
	if err := tt.Click("相关推荐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !bp.drawerOpen || bp.drawerTab != biliDrawerTabRelated {
		t.Fatal("another did not open it")
	}

	// 全屏 has the picture alone, and the chat at its top right.
	a.theater, a.winFS = true, true
	tt.Frame()
	tt.Frame()
	for _, name := range []string{"相关推荐", "评论 1.2万", "选集", "AI", "切换侧栏"} {
		if _, ok := tt.Access(name); ok {
			t.Errorf("%s shows in 全屏", name)
		}
	}
	if gem, ok := tt.Access("AI 对话"); !ok || gem.Bounds.X < 1100-90 || gem.Bounds.Y > 20 {
		t.Errorf("the chat in 全屏: %+v, %v", gem.Bounds, ok)
	}
}

func TestBiliWatchEmptyComments(t *testing.T) {
	svc := &stubBiliService{
		commentsFn: func(context.Context, int64, string, int) (bili.CommentPage, error) {
			return bili.CommentPage{}, nil
		},
		relatedFn: func(context.Context, string) ([]bili.Video, error) { return nil, nil },
	}
	a, tt := newBiliPlayingApp(t, svc)
	bp := a.bili.player
	bp.paused = true
	tt.Frame()
	if bp.drawerOpen {
		t.Fatal("empty panel opened")
	}
	for _, label := range []string{"评论", "评论输入框", "相关推荐"} {
		if _, ok := tt.Access(label); ok {
			t.Errorf("unexpected %s on an empty video", label)
		}
	}
	bp.related = []bili.Video{{BVID: "BV1related", Title: "相关视频"}}
	tt.Frame()
	if bp.drawerOpen {
		t.Fatal("recommendations opened without a click")
	}
	if err := tt.Click("相关推荐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !bp.drawerOpen || !tt.HasText("相关视频") {
		t.Fatal("recommendations did not open")
	}
	bp.related = nil
	tt.Frame()
	if bp.drawerOpen || a.chat.open {
		t.Fatal("a disappearing tab left the panel open")
	}
}

func TestWatchPanelToggleInWindowAndTheater(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	bp.paused = true
	tt.Frame()
	if err := tt.Click("评论"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if bp.drawerOpen {
		t.Fatal("panel stayed open")
	}
	if err := tt.Click("评论"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !bp.drawerOpen {
		t.Fatal("panel did not reopen")
	}
	a.theater = true
	tt.Frame()
	tt.Frame()
	if err := tt.Click("切换侧栏"); err != nil {
		t.Fatal(err)
	}
	if !bp.drawerOpen {
		t.Fatal("panel did not open in theater")
	}
}

// biliPipApp is a B 站 video in two parts playing at 10s, its bullet comments
// due then, as 小窗 is to take it.
func biliPipApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	svc := &stubBiliService{}
	a, tt := newBiliPlayingApp(t, svc)
	svc.detailFn = func(_ context.Context, bvid string) (bili.VideoDetail, error) {
		v := bili.Video{AID: 300, BVID: bvid, CID: 3001, Title: "小窗测试片", Duration: 3 * time.Minute}
		return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 3001, Index: 1, Part: "上", Duration: 3 * time.Minute}, {CID: 3002, Index: 2, Part: "下", Duration: 3 * time.Minute}}}, nil
	}
	a.biliLoadDetail(a.bili.player)
	waitUntil(t, a, tt, "parts and stream", func() bool {
		bp := a.bili.player
		return len(bp.detail.Pages) == 2 && bp.pl.vp != nil && !bp.loading
	})
	biliAt(a.bili.player, 10*time.Second)
	return a, tt
}

func biliAt(bp *biliPlayer, at time.Duration) {
	fp := bp.pl.vp.(*fakeVideoPlayer)
	fp.mu.Lock()
	fp.pos, fp.playing = at, true
	fp.mu.Unlock()
	bp.paused, bp.dmLoading, bp.dmLoaded = false, false, true
	bp.danmaku = []bili.Danmaku{{At: 9500 * time.Millisecond, Text: "前方高能"}, {At: 9800 * time.Millisecond, Text: "好看"}}
	bp.dm = dmField{}
}

// #297: the bar's 小窗 takes the video there, with its progress, 上一集 and
// 下一集 for a video in parts, and its bullet comments, which the main
// window, showing 小窗播放中, flies no more; 下一集 keeps 小窗 open.
func TestBiliPipPlaysTheVideo(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	bp := a.bili.player
	bp.paused = true // the bar stays
	tt.Frame()
	if err := tt.Click("小窗"); err != nil {
		t.Fatalf("小窗: %v", err)
	}
	if !a.pipOn {
		t.Fatal("小窗 did not open")
	}
	biliAt(bp, 10*time.Second)
	tt.Frame()
	if !tt.HasText("小窗播放中") {
		t.Fatalf("the main window shows no 小窗播放中: %q", tt.Texts())
	}
	if _, ok := tt.Access("旋转画面"); ok {
		t.Fatal("旋转画面 over 小窗播放中")
	}
	if n := len(bp.dm.lane); n != 0 {
		t.Fatalf("the main window flies %d comments with 小窗 on", n)
	}

	pt := newPipTester(a, 480, 270)
	// Keep the PiP clock and its simulated player at the same instant:
	// rendering delays under -race must not move a comment into the future.
	a.now = pt.Now
	pt.Move(240, 100)
	pt.Frame()
	if len(bp.dm.lane) != 0 {
		t.Fatal("PiP ignored the disabled danmaku switch")
	}
	if err := tt.Click("弹幕开关"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if n := len(bp.dm.lane); n != 2 {
		t.Fatalf("小窗 flies %d comments, want 2", n)
	}
	if !pt.HasText("小窗测试片 · P1") {
		t.Fatalf("小窗's title: %q", pt.Texts())
	}
	if _, ok := pt.Find("进度"); !ok {
		t.Fatalf("no progress in 小窗: %q", pt.Texts())
	}
	if ai, ok := pt.Access("上一集"); !ok || !ai.Disabled {
		t.Fatalf("上一集 on P1: %+v, found %v", ai, ok)
	}
	if err := pt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !bp.paused {
		t.Fatal("小窗's 暂停 left the video playing")
	}
	if err := pt.Click("下一集"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if a.bili.player.partIdx != 1 || !a.pipOn {
		t.Fatalf("下一集: part %d, 小窗 %v", a.bili.player.partIdx, a.pipOn)
	}
	if a.bili.player.pl.vp == nil && !pt.HasText("正在解析 B 站播放流…") {
		t.Fatalf("小窗 loading P2: %q", pt.Texts())
	}
	waitUntil(t, a, tt, "P2 streams", func() bool { return a.bili.player.pl.vp != nil && !a.bili.player.loading })
	pt.Frame()
	if !pt.HasText("小窗测试片 · P2") || pt.HasText("在主窗口里选一个视频播放") {
		t.Fatalf("小窗 on P2: %q", pt.Texts())
	}

	if err := tt.Click("回到这里播放"); err != nil {
		t.Fatal(err)
	}
	if a.pipOn {
		t.Fatal("回到这里播放 left 小窗 open")
	}
}

// #59: opening 小窗 releases the main surface's active player immediately so a
// pending paint in the main window cannot reclaim the native layer, and video-bg
// lets pointer events reach the draggable PiP container so double-click toggles
// playback instead of zooming or getting swallowed.
func TestBiliPipDoubleClickTogglesPlayAndReleasesMainSurface(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	bp := a.bili.player
	a.mainVideo.player = &streamPlayer{}
	bp.paused = true
	tt.Frame()
	if err := tt.Click("小窗"); err != nil {
		t.Fatalf("小窗: %v", err)
	}
	if !a.pipOn {
		t.Fatal("小窗 did not open")
	}
	if a.mainVideo.player != nil {
		t.Fatal("setPip(true) left a.mainVideo.player set")
	}

	biliAt(bp, 10*time.Second)
	pt := newPipTester(a, 480, 270)
	pt.Frame()
	// Double-click the video canvas (above the bottom controls bar).
	pt.ClickAt(240, 100)
	pt.Frame()
	pt.ClickAt(240, 100)
	pt.Frame()
	if !bp.paused {
		t.Fatal("double-clicking 小窗 did not pause playback (video-bg may be swallowing DragWindow pointer events)")
	}
	pt.Advance(time.Second)
	pt.ClickAt(240, 100)
	pt.Frame()
	pt.ClickAt(240, 100)
	pt.Frame()
	if bp.paused {
		t.Fatal("second double-click on 小窗 did not resume playback")
	}
}

// #297: with the main window minimized under 小窗, the video moves on to its
// next part as one ends, as its stage would.
func TestBiliPipFollowsWhileMinimized(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	a.setPip(true)
	bp := a.bili.player
	biliAt(bp, bp.duration())
	a.followVideo()
	if !bp.finished {
		t.Fatal("followVideo did not see P1 end")
	}
	waitUntil(t, a, tt, "P2 under 小窗", func() bool { return a.bili.player.partIdx == 1 && a.pipOn })
}

// #297: 小窗 closes as the player goes (back, another mode), and 自动小窗播放
// takes a B 站 video there as the user leaves the app.
func TestBiliPipLeavesWithThePlayer(t *testing.T) {
	t.Parallel()
	a, tt := biliPipApp(t)
	a.blurAction = blurPip
	a.leftApp()
	if !a.pipOn {
		t.Fatal("left the app with 自动小窗播放, 小窗 did not open")
	}
	a.cameBack()
	if a.pipOn {
		t.Fatal("came back, 小窗 stays")
	}

	a.setPip(true)
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pipOn {
		t.Fatal("back from the player, 小窗 stays")
	}

	a.biliOpenVideo(bili.Video{AID: 301, BVID: "BV1cm0000002", CID: 3011, Title: "第二个", Duration: time.Minute})
	tt.Frame()
	a.setPip(true)
	a.switchMode(modeYouTube)
	if a.pipOn {
		t.Fatal("left B 站, 小窗 stays")
	}
}

// #297: a live room plays in 小窗 too, with its bullet comments and no
// progress or episodes; leaving the room closes it.
func TestBiliLivePip(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.livePlayURLFn = func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
		return bili.LivePlayback{RoomID: roomID, LiveStatus: 1, Quality: 10000, QualityLabel: "原画", URLs: []string{"https://live.example/a.flv"}}, nil
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 7, Title: "深夜电台", UName: "主播"})
	waitUntil(t, a, tt, "live playing", func() bool { return a.bili.live != nil && a.bili.live.pl.vp != nil && !a.bili.live.loading })
	lp := a.bili.live
	lp.paused = true // the bar stays
	tt.SetSize(1400, 860)
	tt.Frame()
	if _, ok := tt.Access("切换侧栏"); ok {
		t.Fatal("#296: the live bar has 收起栏 out of 网页全屏")
	}
	if err := tt.Click("小窗"); err != nil {
		t.Fatalf("live 小窗: %v", err)
	}
	if !a.pipOn {
		t.Fatal("live 小窗 did not open")
	}
	lp.paused = false
	lp.startedAt = time.Now().Add(-10 * time.Second)
	lp.screenDMs = []bili.Danmaku{{At: 9500 * time.Millisecond, Text: "晚上好"}}
	lp.dm = dmField{}
	tt.Frame()
	if !tt.HasText("小窗播放中") || len(lp.dm.lane) != 0 {
		t.Fatalf("main window under live 小窗: %d comments, %q", len(lp.dm.lane), tt.Texts())
	}
	pt := newPipTester(a, 480, 270)
	pt.Move(240, 100)
	pt.Frame()
	if len(lp.dm.lane) != 1 || !pt.HasText("深夜电台") {
		t.Fatalf("live 小窗: %d comments, %q", len(lp.dm.lane), pt.Texts())
	}
	for _, gone := range []string{"进度", "上一集", "下一集"} {
		if _, ok := pt.Access(gone); ok {
			t.Fatalf("live 小窗 has %s", gone)
		}
	}
	if err := pt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !lp.paused {
		t.Fatal("live 小窗's 暂停 left it playing")
	}
	a.biliPop()
	if a.pipOn {
		t.Fatal("left the live room, 小窗 stays")
	}
}

func TestBiliDanmakuComposerKeyboard(t *testing.T) {
	sent := make(chan string, 2)
	svc := &stubBiliService{loggedIn: true, account: bili.Account{MID: 1, Name: "测试号"}}
	svc.sendDanmakuFn = func(_ context.Context, _, _ int64, _ time.Duration, text string, _ uint32, _ int) (int64, error) {
		sent <- text
		return 1, nil
	}
	a, tt := newBiliPlayingApp(t, svc)
	bp := a.bili.player
	waitUntil(t, a, tt, "playing", func() bool { return bp.pl.vp != nil && !bp.loading })
	bp.paused, a.dmOff = true, true
	tt.SetSize(960, 620)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"弹幕开关", "弹幕输入框"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !a.biliBullets || !a.dmOff {
		t.Fatal("Bilibili switch leaked to other providers")
	}
	if b, ok := tt.Access("发送弹幕"); !ok || !b.Disabled {
		t.Fatal("empty message should not submit")
	}
	tt.Type("hello")
	tt.Key(0, ui.KeySpace)
	tt.Type("world")
	tt.Frame()
	draft := bp.dmDraft
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !bp.paused || a.bili.player != bp || draft == "" || bp.dmDraft != draft || len(sent) > 0 {
		t.Fatalf("Esc/space affected playback or sent a draft: %q", draft)
	}
	if err := tt.Click("弹幕输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, a, tt, "send with return", func() bool { return !bp.dmSending && bp.dmDraft == "" && len(sent) > 0 })
	if got := <-sent; len(sent) != 0 || got != draft || !bp.paused {
		t.Fatalf("Return sent %q (draft %q), %d duplicates, paused=%v", got, draft, len(sent), bp.paused)
	}
}

func TestBiliDanmakuInputPinsControls(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "playing", func() bool { return a.bili.player.pl.vp != nil })
	if err := tt.Click("弹幕输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Type("未发送")
	tt.Move(12, 12)
	idle := func() {
		tt.Frame()
		tt.Advance(controlsHideAfter + time.Second)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}
	idle()
	if _, ok := tt.Access("弹幕输入框"); !ok {
		t.Fatal("player controls disappeared during editing")
	}
	tt.Key(0, ui.KeyEscape)
	idle()
	if _, ok := tt.Access("弹幕输入框"); ok || !a.biliPlaying() || a.bili.player.dmDraft != "未发送" {
		t.Fatal("Esc should release focus, allow the controls to hide and retain the draft")
	}
}

// #18: focusing the danmaku input shows only the caret, with no highlight
// behind the field.
func TestBiliDanmakuInputFocusHasNoHighlight(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "playing", func() bool { return a.bili.player.pl.vp != nil })
	tt.Move(400, 300)
	tt.Frame()
	r, ok := tt.Find("弹幕输入框")
	if !ok {
		t.Fatal("no danmaku input")
	}
	// A point in the field away from the placeholder and the caret.
	x, y := int(r.X+r.W-6), int(r.Y+r.H/2)
	before := tt.Image().RGBAAt(x, y)
	if err := tt.Click("弹幕输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("弹幕输入框") {
		t.Fatal("input not focused")
	}
	if after := tt.Image().RGBAAt(x, y); after != before {
		t.Fatalf("focus changed the field from %v to %v", before, after)
	}
}

// The gap between the button groups should show the unaltered picture.
func TestWatchControlsLeavePictureClear(t *testing.T) {
	const w, h = 1280, 180
	a, bp := &app{}, &biliPlayer{paused: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(white).Children(func() {
			a.biliControls(c, bp, time.Minute, w, 1, true)
		})
	}, w, h)
	for _, mode := range []string{"window", "theater", "fullscreen"} {
		a.theater, a.winFS = mode != "window", mode == "fullscreen"
		tt.Frame()
		play, ok := tt.Find("播放")
		if !ok {
			t.Fatalf("%s: missing play button", mode)
		}
		img := tt.Image()
		if got, want := img.RGBAAt(w/2, int(play.Y+play.H/2)), img.RGBAAt(w/2, 0); got != want {
			t.Errorf("%s: gap between controls is %v, picture is %v", mode, got, want)
		}
	}
}

// The end buttons must be concentric with the rounded ends of the control strip.
func TestWatchGlassPadding(t *testing.T) {
	a := &app{}
	var open bool
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Center().Children(func() {
			watchGlass(c).Label("controls").Children(func() {
				a.watchSpeed(c, watchHUD{source: modeBili, speed: &open})
				watchIcon(c.Key("full"), iconExpand, "全屏", false)
			})
		})
	}, 320, 100)
	for _, speed := range []float64{1, 1.25, 0.5} {
		a.speeds[modeBili] = speed
		tt.Frame()
		glass, ok := tt.Find("controls")
		first, firstOK := tt.Find("倍速")
		last, lastOK := tt.Find("全屏")
		if !ok || !firstOK || !lastOK {
			t.Fatal("missing player controls")
		}
		left, right := first.X-glass.X, glass.X+glass.W-(last.X+last.W)
		top, bottom := first.Y-glass.Y, glass.Y+glass.H-(first.Y+first.H)
		if left <= 0 || max(left, right, top, bottom)-min(left, right, top, bottom) > 0.01 {
			t.Errorf("%g× padding: left %g right %g top %g bottom %g", speed, left, right, top, bottom)
		}
	}
}

// Measure visible ink, not the font's line box. At 2x one pixel is half a point.
func TestWatchSpeedHover(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "playing", func() bool { return a.bili.player.pl.vp != nil })
	tt.SetSize(1240, 760)
	tt.SetScale(2)
	tt.Move(400, 300)
	for _, speed := range []float64{1, 1.25, 0.5} {
		a.speeds[modeBili] = speed
		tt.Frame()
		r, ok := tt.Find("倍速")
		if !ok || r.H != watchTarget || (speed == 1 && r.W != r.H) || (speed != 1 && r.W <= r.H) {
			t.Fatalf("%g× button at %+v", speed, r)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		img := tt.Image()
		// Sample above the label, inside the hover fill but outside the glyphs.
		x, y := int(2*r.X+r.W), int(2*r.Y)+8
		if img.RGBAAt(x, y).R <= img.RGBAAt(int(2*r.X)+2, y).R {
			t.Errorf("%g× has no rounded highlight", speed)
		}
		if speed != 1 {
			continue
		}
		x0, y0, size := int(2*r.X), int(2*r.Y), int(2*r.H)
		left, right, top, bottom := size, size, size, size
		for y := range size {
			for x := range size {
				if img.RGBAAt(x0+x, y0+y).R >= 140 {
					left, right = min(left, x), min(right, size-1-x)
					top, bottom = min(top, y), min(bottom, size-1-y)
				}
			}
		}
		if left == size || max(left, right, top, bottom)-min(left, right, top, bottom) > 1 {
			t.Fatalf("1× insets at 2x: left %d right %d top %d bottom %d", left, right, top, bottom)
		}
	}
}

// With the panel closed the page has no search or links over the picture, and
// its rail hides with the pointer at rest, wherever on the page that is.
func TestWatchWideHidesToolsAndRail(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "playing", func() bool { return bp.pl.vp != nil && !bp.loading })
	tt.SetSize(1280, 800)
	settle := func() {
		t.Helper()
		for range 4 {
			tt.Frame()
			tt.Advance(400 * time.Millisecond)
		}
		tt.Frame()
	}
	rest := func() {
		t.Helper()
		tt.Advance(controlsHideAfter)
		settle()
	}
	tools := []string{"搜索来源", "观看历史", "历史", "设置"}
	bp.paused, bp.drawerOpen = false, true
	settle()
	if _, ok := tt.Access("历史"); !ok {
		t.Fatalf("no links beside an open panel: %q", tt.Texts())
	}
	rest()
	if a.railIdle {
		t.Fatal("the rail of an open panel hid")
	}

	bp.drawerOpen = false
	tt.Move(40, 400) // off the picture
	settle()
	for _, name := range tools {
		if _, ok := tt.Access(name); ok {
			t.Errorf("%s shows with the panel closed", name)
		}
	}
	for _, name := range []string{"返回", "首页"} {
		if _, ok := tt.Access(name); !ok {
			t.Errorf("no %s with the panel closed", name)
		}
	}
	if a.railIdle {
		t.Fatal("the rail hid as the pointer moved")
	}
	rest()
	if !a.railIdle {
		t.Fatal("the rail stays with the pointer at rest")
	}
	tt.Move(60, 420)
	tt.Frame()
	if a.railIdle {
		t.Fatal("the rail did not come back as the pointer moved")
	}

	tab, ok := tt.Access("评论")
	if !ok {
		t.Fatalf("no rail: %q", tt.Texts())
	}
	tt.Move(tab.Bounds.X+tab.Bounds.W/2, tab.Bounds.Y+tab.Bounds.H/2)
	settle()
	rest()
	if a.railIdle {
		t.Fatal("the rail hid under the pointer")
	}
	tt.Move(60, 420)
	settle()
	rest()
	if !a.railIdle {
		t.Fatal("the rail stays after the pointer left it")
	}
	bp.paused = true
	settle()
	if a.railIdle {
		t.Fatal("the rail is hidden while paused, when the controls show")
	}
}

// Switching from a long comment count to a short neighbor must leave the
// pointer on the same button throughout the horizontal expansion.
func TestWatchRailExpandsUnderPointer(t *testing.T) {
	tabs := []watchTab{
		{id: 0, icon: iconWatchRelated, label: "Related"},
		{id: 1, icon: iconWatchComments, label: "Comments", count: "88,888,888"},
		{id: 2, icon: iconWatchChapters, label: "Chapters"},
		{id: 3, gem: true, label: "AI"},
	}
	const w, h = 960, 620
	a := &app{}
	open, selected := true, 1
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			a.watchRail(c, watchPanelW(w), tabs, watchPage{open: &open, selected: &selected})
		})
	}, w, h)
	button := func(i int) ui.Rect {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleTab, tabs[i].name())
		if !ok {
			t.Fatalf("missing %s: %q", tabs[i].name(), tt.Texts())
		}
		return b.Bounds
	}
	for _, reduced := range []bool{false, true} {
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(100, 300)
		tt.Advance(time.Second)
		tt.Frame()
		first := button(0)
		for _, i := range []int{0, 1, 2, 3, 2, 1, 0} {
			r := button(i)
			x := r.X + r.W/2
			tt.Move(x, r.Y+r.H/2)
			for range 12 {
				tt.Advance(time.Second / 60)
				r = button(i)
				if x < r.X || x > r.X+r.W || r.H != watchRailW || r.Y != first.Y {
					t.Fatalf("pointer at %v lost %s at %+v", x, tabs[i].name(), r)
				}
				if last := button(3); last.X+last.W > w-watchPanelW(w) {
					t.Fatalf("%s pushes the rail over the panel: %+v", tabs[i].name(), last)
				}
			}
			if r.W <= watchRailW || countText(tt, tabs[i].name()) < 2 {
				t.Fatalf("%s did not expand: %+v, %q", tabs[i].name(), r, tt.Texts())
			}
		}
		tt.Move(100, 300)
		tt.Advance(time.Second)
		tt.Frame()
		if got := button(0); got != first {
			t.Errorf("rail didn't recenter: %+v, want %+v", got, first)
		}
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Related") || button(0).W <= watchRailW {
		t.Fatal("keyboard focus did not reveal the tab name")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !open || selected != 0 {
		t.Fatal("Enter did not open the focused tab")
	}
}

// The rail fades while scrolling in the panel and returns on pointer movement.
func TestWatchRailGoesWhileThePanelScrolls(t *testing.T) {
	svc := &stubBiliService{}
	svc.commentsFn = func(context.Context, int64, string, int) (bili.CommentPage, error) {
		var all []bili.Comment
		for i := range 40 {
			all = append(all, bili.Comment{RPID: int64(800 + i), MID: 7, Author: "观众", Content: fmt.Sprintf("第 %d 条", i+1)})
		}
		return bili.CommentPage{Items: all, Total: 40}, nil
	}
	a, tt := newBiliPlayingApp(t, svc)
	bp := a.bili.player
	a.now = tt.Now
	bp.paused, bp.drawerOpen, bp.drawerTab = true, true, biliDrawerTabComments
	tt.SetSize(1280, 800)
	run := func(d time.Duration) {
		for ; d > 0; d -= 50 * time.Millisecond {
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
		}
		tt.Frame()
	}
	run(time.Second)
	rail, ok := tt.Access("AI")
	first, seen := tt.Find("第 1 条")
	if !ok || !seen || a.railShown != 1 {
		t.Fatalf("rail %v, comments %v, shown %v", ok, seen, a.railShown)
	}
	if first.X+first.W > 1280 || rail.Bounds.X+rail.Bounds.W >= first.X {
		t.Fatalf("the rail at %+v covers the panel", rail.Bounds)
	}
	scroll := func(x, y float32, n int) {
		for range n {
			tt.Scroll(x, y, 0, 6)
			run(50 * time.Millisecond)
		}
	}
	row := func() float32 { r, _ := tt.Find("第 6 条"); return r.Y }

	from := row()
	scroll(first.X, 400, 6)
	if row() == from {
		t.Error("the list did not scroll")
	}
	if a.railShown != 1 {
		t.Errorf("a short scroll: the rail shows %v", a.railShown)
	}
	scroll(first.X, 400, 9)
	if a.railShown > 0.1 {
		t.Errorf("a longer one: the rail shows %v", a.railShown)
	}
	// The pointer goes for a button while the list goes on.
	tt.Move(first.X+40, 380)
	scroll(first.X+40, 380, 5)
	if a.railShown != 1 {
		t.Errorf("the pointer moved: the rail shows %v", a.railShown)
	}
	scroll(first.X+40, 380, 12)
	run(time.Second)
	if a.railShown != 1 {
		t.Errorf("after scrolling: the rail shows %v", a.railShown)
	}

	from = row()
	scroll(rail.Bounds.X+20, rail.Bounds.Y+20, 6)
	if row() != from || a.railShown != 1 {
		t.Errorf("scrolling outside the panel moved its list from %v to %v, the rail shows %v", from, row(), a.railShown)
	}
}
