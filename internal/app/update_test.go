package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A newer version shows as a compact pill in the top-right bar (never over the
// video controls), opens a release-notes page on click, tracks download
// progress in both page and pill, allows retry on failure, and can be
// dismissed with 稍后再说.
func TestUpdatePillAndPage(t *testing.T) {
	t.Parallel()
	a := testApp(&app{posted: make(chan func(), 8)})
	tt := newTester(a)
	tt.SetTitleBar(ui.TitleBar{Right: 138}) // Windows and Linux caption buttons

	a.upd.check = func(context.Context) (*release, error) { return nil, nil }
	a.checkUpdate(false)
	waitUntil(t, a, tt, "update check", func() bool { return !a.upd.checking })
	if tt.HasText("新版本 v9.9.9") || !a.upd.latest || a.upd.checking {
		t.Fatalf("up to date: latest %v, checking %v", a.upd.latest, a.upd.checking)
	}

	halfway := make(chan bool)
	a.upd.check = func(context.Context) (*release, error) {
		return &release{
			Version: "9.9.9",
			Notes:   "- 评论图片支持点击查看大图\n- 评论区底部新增发评论、表情和图片",
			install: func(_ context.Context, progress func(done, total int64)) error {
				progress(50, 100)
				<-halfway
				return errors.New("boom")
			},
		}, nil
	}
	a.checkUpdate(false)
	waitUntil(t, a, tt, "update check", func() bool { return !a.upd.checking })

	pillRect, ok := tt.Find("有新版本 v9.9.9")
	if !ok {
		t.Fatalf("missing top-right update pill: %q", tt.Texts())
	}
	if pillRect.Y+pillRect.H > topBarHeight {
		t.Fatalf("update pill must stay in top bar (<= %d), got %+v", topBarHeight, pillRect)
	}
	click(t, tt, "搜索")
	tt.Advance(time.Second)
	tt.Frame()
	pillRect, ok = tt.Find("有新版本 v9.9.9")
	searchRect, hasSearch := tt.Find("搜索")
	sourceRect, hasSource := tt.Find("搜索来源")
	if !ok || !hasSearch || !hasSource || searchRect.W <= 0 || pillRect.X+pillRect.W > searchRect.X || searchRect.X+searchRect.W > sourceRect.X || sourceRect.X+sourceRect.W > 1100-138 {
		t.Fatalf("search, source and update must clear each other and window buttons: search=%+v source=%+v pill=%+v", searchRect, sourceRect, pillRect)
	}

	if err := tt.Click("有新版本 v9.9.9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.onPage(pageUpdate) || !a.mainVideo.off {
		t.Fatalf("page did not open or hide native video: open=%v videoOff=%v", a.onPage(pageUpdate), a.mainVideo.off)
	}
	if !tt.HasText("发现新版本 v9.9.9") || !tt.HasText("评论图片支持点击查看大图") {
		t.Fatalf("page missing version or notes: %q", tt.Texts())
	}

	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitUntil(t, a, tt, "progress", func() bool { return a.upd.progress > 0 })
	if !tt.HasText("正在下载更新，可以放到后台继续看视频") || !tt.HasText("50%") || tt.HasText("下载 50%") {
		t.Fatalf("downloading progress missing: %q", tt.Texts())
	}
	a.checkUpdate(false) // a check while it installs does nothing
	if a.upd.checking {
		t.Fatal("a check while installing")
	}

	close(halfway)
	waitUntil(t, a, tt, "install", func() bool { return !a.upd.busy })
	if !tt.HasText("更新没装上：boom") || !tt.HasText("重试更新") || a.upd.busy {
		t.Fatalf("failed state wrong: busy=%v texts=%q", a.upd.busy, tt.Texts())
	}

	if err := tt.Click("稍后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.onPage(pageUpdate) || !a.upd.dismissed {
		t.Fatalf("later did not dismiss page: open=%v dismissed=%v", a.onPage(pageUpdate), a.upd.dismissed)
	}
	// Clear error to confirm a dismissed clean update hides the top-right pill.
	a.upd.err = ""
	tt.Frame()
	if _, ok := tt.Find("有新版本 v9.9.9"); ok {
		t.Fatal("dismissed update pill should hide until next check")
	}
}

// A download on a slow network is never cut off by a deadline over the whole
// install, which ended a 12 MB update as context deadline exceeded (#286).
func TestUpdateInstallHasNoTotalDeadline(t *testing.T) {
	t.Parallel()
	a := &app{posted: make(chan func(), 8)}
	deadline := make(chan bool, 1)
	a.upd.found = &release{Version: "9.9.9", install: func(ctx context.Context, _ func(done, total int64)) error {
		_, ok := ctx.Deadline()
		deadline <- ok
		return nil
	}}
	a.installUpdate()
	select {
	case ok := <-deadline:
		if ok {
			t.Fatal("installing has a deadline: a slow download that keeps arriving gets cut off")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("install never ran")
	}
}

// 后台下载 puts the page away while the download goes on in the pill; once
// installed the app waits to be relaunched instead of cutting the video off
// (#131).
func TestUpdateDownloadsBehindTheVideo(t *testing.T) {
	t.Parallel()
	a := testApp(&app{posted: make(chan func(), 8)})
	tt := newTester(a)
	halfway := make(chan bool)
	a.upd.check = func(context.Context) (*release, error) {
		return &release{Version: "9.9.9", install: func(_ context.Context, progress func(done, total int64)) error {
			progress(50, 100)
			<-halfway
			return nil
		}}, nil
	}
	a.checkUpdate(false)
	waitUntil(t, a, tt, "update check", func() bool { return !a.upd.checking })
	a.pushPage(pageUpdate)
	tt.Frame()
	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitUntil(t, a, tt, "progress", func() bool { return a.upd.progress > 0 })
	if err := tt.Click("后台下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.onPage(pageUpdate) || !tt.HasText("下载 50%") {
		t.Fatalf("后台下载 should close the page and keep the progress in the pill: open %v, texts %q", a.onPage(pageUpdate), tt.Texts())
	}

	close(halfway)
	waitUntil(t, a, tt, "install", func() bool { return !a.upd.busy })
	if !a.upd.ready || a.onPage(pageUpdate) || !tt.HasText("重启更新") {
		t.Fatalf("installed behind the video, it should wait for a relaunch: ready %v, texts %q", a.upd.ready, tt.Texts())
	}
	if err := tt.Click("有新版本 v9.9.9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("v9.9.9 已下载好") || !tt.HasText("立即重启") || !tt.HasText("稍后重启") {
		t.Fatalf("the page should offer the relaunch: %q", tt.Texts())
	}
}
