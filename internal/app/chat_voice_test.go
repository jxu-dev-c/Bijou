package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/aisub"
	"github.com/jxu-dev-c/Bijou/internal/media"
)

func TestChatVoiceDraft(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	agents := withAgents(a, nil, "codex")
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.FormValue("model") != "speech" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.Write([]byte(`{"text":"  今天天气如何？ "}`))
	}))
	defer endpoint.Close()
	a.aiSub.cfg = aisub.Config{BaseURL: endpoint.URL + "/v1", Model: "speech", TranslateMode: aisub.TranslateLLM}
	a.openBijouHome()
	openChat(t, a, tt)
	tt.Type("请回答：")
	tt.Frame()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	voice := a.beginVoice(false, cancel, func() {})
	samples := make([]int16, media.SubtitleSampleRate)
	for i := range samples {
		samples[i] = int16(i%1000 - 500)
	}
	go a.transcribeVoice(ctx, a.chat.chatThread, voice, a.aiSub.cfg, samples)
	waitUntil(t, a, tt, "transcribed draft", func() bool { return a.chat.voice == nil })
	if a.chat.input != "请回答：今天天气如何？" || len(*agents) != 0 {
		t.Fatalf("draft %q, agents %d", a.chat.input, len(*agents))
	}
	tt.Frame()
	a.beginVoice(false, cancel, func() {})
	tt.Frame()
	if err := tt.Click("取消语音输入"); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || a.chat.voice != nil || a.chat.input != "请回答：今天天气如何？" {
		t.Fatal("cancel must stop voice input and preserve the draft")
	}
}

func TestVoiceLevelsFollowMicrophone(t *testing.T) {
	const frame = media.SubtitleSampleRate / 20
	samples := make([]int16, 2*frame+5)
	for i := range samples[frame:] {
		samples[frame+i] = int16(1-2*(i%2)) * int16(120+1000*(i/frame))
	}
	var stream bytes.Buffer
	if err := binary.Write(&stream, binary.LittleEndian, samples); err != nil {
		t.Fatal(err)
	}
	var levels []float32
	got := readVoice(&stream, func(level float32) { levels = append(levels, level) })
	if !slices.Equal(got, samples) || len(levels) != 3 || levels[0] != 0 || levels[1] <= 0 || levels[2] <= levels[1] {
		t.Fatalf("got %d samples and levels %v", len(got), levels)
	}
}

func TestChatFullScreenVoicePointer(t *testing.T) {
	if !voiceSupported {
		t.Skip("microphone capture unavailable")
	}
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	reply, finish := make(chan struct{}), make(chan struct{})
	agents := withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error {
		select {
		case <-reply:
			f.h.Text("这段在讲如何搭帐篷")
		case <-t.Context().Done():
			return nil
		}
		select {
		case <-finish:
			f.h.Text("，先固定四角。")
		case <-t.Context().Done():
		}
		return nil
	}, "codex")
	a.bili.player.drawerOpen = false
	a.theater, a.winFS = true, true
	tt.Frame()
	openChat(t, a, tt)
	tt.Type("未发送的草稿")
	tt.Frame()
	a.toggleChat()
	a.aiSub.cfg = aisub.Config{BaseURL: "invalid"}
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	tt.Move(1250, 32)
	settle()
	click := func(label string) {
		t.Helper()
		n, ok := tt.Access(label)
		if !ok || n.Bounds.Y > 60 || n.Bounds.X < 640 {
			t.Fatalf("missing full-screen %s: %+v %v", label, n.Bounds, tt.Texts())
		}
		b := n.Bounds
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		settle()
	}
	checkCentered := func(label string) {
		t.Helper()
		shell, found := tt.Access("AI 对话")
		button, ok := tt.Access(label)
		center := func(r ui.Rect) float32 { return r.Y + r.H/2 }
		if dy := center(button.Bounds) - center(shell.Bounds); !found || !ok || dy < -0.5 || dy > 0.5 {
			t.Fatalf("%s offset %g from capsule center: %v vs %v", label, dy, button.Bounds, shell.Bounds)
		}
	}
	// Invalid settings let the test click the gem without opening a real microphone.
	click("按下录音，再按发送")
	if !tt.HasText("请先在设置的 AI 字幕中配置语音识别") {
		t.Fatal("the capsule swallowed the gem click")
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"text":"这段在讲什么？"}`)) }))
	defer endpoint.Close()
	a.aiSub.cfg.BaseURL = endpoint.URL
	for turn := 0; turn < 3; turn++ {
		ctx, cancel := context.WithCancel(t.Context())
		capture, stop := context.WithCancel(ctx)
		v := a.beginVoice(true, cancel, stop)
		v.levels = [40]float32{
			0, .1, .2, .3, .15, .05, .3, .6, .9, .6, .4, .2, .1, 0, .1, .15, .4, .3, .1, .05,
			.15, .3, .65, .8, .5, .35, .15, .1, .2, .4, .6, .4, .25, .1, .3, .4, .2, .1, .05, 0,
		}
		settle()
		if _, ok := tt.Access("AI 对话输入框"); ok {
			t.Fatal("recording should replace the field")
		}
		if turn == 0 {
			click("取消语音输入")
			if ctx.Err() == nil || a.chat.open || len(*agents) > 0 {
				t.Fatal("cancel must discard the turn")
			}
			cancel()
			stop()
			continue
		}
		chatShoot(t, tt, "voice-recording")
		send, _ := tt.Access("结束录音并发送")
		b := send.Bounds
		clickAgain := func() {
			t.Helper()
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			settle()
			if _, ok := tt.Access("按下录音，再按发送"); ok {
				t.Fatal("recording enabled before the answer finished")
			}
		}
		click("结束录音并发送")
		clickAgain()
		chatShoot(t, tt, "voice-transcribing")
		if !tt.HasText("正在转写…") || a.chat.voice == nil {
			t.Fatal("repeated click discarded transcription")
		}
		if capture.Err() == nil || ctx.Err() != nil {
			t.Fatal("stop must end capture without cancelling transcription")
		}
		samples := make([]int16, media.SubtitleSampleRate)
		for i := range samples {
			samples[i] = int16(i%1000 - 500)
		}
		go a.transcribeVoice(ctx, a.chat.chatThread, a.chat.voice, a.aiSub.cfg, samples)
		if turn == 1 {
			waitUntil(t, a, tt, "voice sent", func() bool { return a.chat.busy && a.chat.session != nil })
			settle()
			clickAgain()
			tt.Key(ui.Cmd, ui.KeyJ)
			settle()
			chatShoot(t, tt, "voice-thinking")
			if _, sent := tt.Access("已发送"); a.chat.open || !sent || !tt.HasText("思考中…") {
				t.Fatalf("missing send confirmation: %q", tt.Texts())
			}
			if stop, ok := tt.Access("停止回答"); !ok || stop.Bounds.X+stop.Bounds.W > b.X {
				t.Fatal("stop must be separate from send")
			}
			a.chat.add(chatTool, "读取字幕")
			settle()
			if !tt.HasText("思考中…") {
				t.Fatal("a tool call displaced the voice confirmation")
			}
			close(reply)
			waitUntil(t, a, tt, "partial reply", func() bool { return a.chat.lastAnswer() != nil })
			settle()
			clickAgain()
			chatShoot(t, tt, "voice-answering")
			checkCentered("停止回答")
			if !tt.HasText("这段在讲如何搭帐篷") || !a.chat.busy {
				t.Fatal("reply should stay visible while streaming")
			}
			a.winFS = false // a display change must not interrupt a streaming answer
			settle()
			if !a.chat.busy || !tt.HasText("这段在讲如何搭帐篷") {
				t.Fatal("switching to theater interrupted the answer")
			}
			select {
			case <-(*agents)[0].cancel:
				t.Fatal("clicking the former send button stopped the agent")
			default:
			}
			close(finish)
		}
		waitUntil(t, a, tt, "automatic voice answer", func() bool { return a.chat.voice == nil && !a.chat.busy })
		cancel()
		stop()
		tt.Move(640, 400)
		settle()
		chatShoot(t, tt, "voice-ready")
		if !tt.HasText("这段在讲如何搭帐篷，先固定四角。") {
			t.Fatal("the complete answer should remain visible for follow-up")
		}
		if len(*agents) != 1 || len((*agents)[0].prompts) != turn || (*agents)[0].prompts[turn-1] != "这段在讲什么？" || a.chat.input != "未发送的草稿" || a.chat.open {
			t.Fatal("voice must send once in the same session and preserve the draft")
		}
		checkCentered("按下录音，再按发送")
	}
}

func TestChatVoicePlaybackVolume(t *testing.T) {
	bili, live, yt := &fakeVideoPlayer{playing: true}, &fakeVideoPlayer{playing: true}, &fakeVideoPlayer{playing: true}
	a := &app{
		bili: &biliApp{player: &biliPlayer{pl: players{vp: bili}}, live: &biliLivePlayer{pl: players{vp: live}}},
		yt:   &ytApp{player: &ytPlayer{pl: players{vp: yt}}},
	}
	a.chat.chatThread = &a.chat.player
	check := func(gain float64, muted bool) {
		t.Helper()
		for _, p := range []*fakeVideoPlayer{bili, live, yt} {
			if p.volume != gain || p.muted != muted || !p.playing {
				t.Fatalf("playing %t, gain %g, muted %t, want %g, %t", p.playing, p.volume, p.muted, gain, muted)
			}
		}
	}
	a.setVolume(0.7, false)
	a.beginVoice(false, func() {}, func() {})
	check(0.7, false)
	a.setVolume(0.6, false)
	check(0.6, false)
	a.chat.cancelVoice()

	a.setVolume(0.7, false)
	v := a.beginVoice(true, func() {}, func() {})
	check(0, true)
	if a.muted || a.volume != 0.7 {
		t.Fatal("recording changed saved sound settings")
	}
	a.setVolume(0.4, false)
	a.bili.player.playMedia(a.playbackVolume())
	check(0, true)
	v.finishCapture()
	check(0.4, false)
	a.dismissVoice(a.chat.chatThread)
	a.beginVoice(true, func() {}, func() {})
	a.chat.reset()
	check(0.4, false)
	a.setVolume(0.6, true)
	a.beginVoice(true, func() {}, func() {})
	a.chat.cancelVoice()
	check(0, true)
}

func TestChatFullScreenVoiceRestart(t *testing.T) {
	testChatGemRestart(t, true)
}

func TestChatTheaterVoiceRestart(t *testing.T) {
	testChatGemRestart(t, false)
}

func testChatGemRestart(t *testing.T, full bool) {
	if !voiceSupported {
		t.Skip("microphone capture unavailable")
	}
	// Drive the real gem and capture process without opening a microphone.
	dir := t.TempDir()
	bin := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n/bin/cat \"$0.pcm\"\nexec /bin/sleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin+".pcm", bytes.Repeat([]byte{0, 8, 0, 248}, 3*media.SubtitleSampleRate/40), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	release := make(chan struct{})
	agents := withAgents(a, func(ctx context.Context, f *fakeAgent, q string) error {
		if q == "第二问" {
			select {
			case <-f.cancel:
			case <-ctx.Done():
				return ctx.Err()
			}
			f.h.Text("迟到的回答")
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			return context.Canceled
		}
		f.h.Text("新回答")
		return nil
	}, "codex")
	a.theater, a.winFS, a.clear = true, full, true
	a.bili.player.drawerOpen = false
	tt.Frame()
	openChat(t, a, tt)
	a.toggleChat()
	t.Cleanup(a.chatClose)

	requests := make(chan string, 3)
	requests <- "第一问"
	requests <- "第二问"
	requests <- "第三问"
	close(requests)
	started, cancelled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := <-requests
		if q == "第一问" {
			r.ParseMultipartForm(1 << 20)
			close(started)
			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-t.Context().Done():
			}
			return
		}
		w.Write([]byte(`{"text":"` + q + `"}`))
	}))
	t.Cleanup(server.Close)
	a.aiSub.cfg = aisub.Config{BaseURL: server.URL}
	settle := func() { tt.Frame(); tt.Advance(500 * time.Millisecond); tt.Frame() }
	tt.Move(1250, 32)
	settle()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v, texts %v", label, err, tt.Texts())
		}
		settle()
	}
	checkReady := func() {
		t.Helper()
		tt.Move(640, 400)
		tt.Advance(controlsHideAfter + time.Second)
		settle()
		if _, ok := tt.Access("按下录音，再按发送"); !ok {
			t.Fatalf("gem disappeared with the player controls: %v", tt.Texts())
		}
	}
	record := func() {
		t.Helper()
		click("按下录音，再按发送")
		waitUntil(t, a, tt, "microphone", func() bool { return a.chat.voice != nil && a.chat.voice.levels[37] > 0 })
	}
	speak := func() {
		t.Helper()
		record()
		click("结束录音并发送")
	}
	a.setVolume(0.7, false)
	record()
	a.winFS = !full
	settle()
	if gain, muted := a.playbackVolume(); a.chat.voice != nil || a.chat.open || muted || gain != 0.7 {
		t.Fatalf("switching modes should cancel recording and restore audio, gain=%g muted=%v", gain, muted)
	}
	checkReady()
	speak()
	waitUntil(t, a, tt, "transcription request", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	a.winFS = full
	settle()
	if !tt.HasText("正在转写…") {
		t.Fatal("changing the window cancelled transcription after send")
	}
	click("取消语音输入")
	checkReady()
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("transcription request still running")
	}
	if a.chat.voice != nil || len(a.chat.messages) != 0 {
		t.Fatal("cancel sent the transcript")
	}
	speak()
	waitUntil(t, a, tt, "thinking", func() bool { return a.chat.busy && a.chat.session != nil })
	settle()
	click("停止回答")
	checkReady()
	speak()
	waitUntil(t, a, tt, "next transcript", func() bool { return a.chat.busy && a.chat.voice == nil })
	settle()
	if _, sent := tt.Access("已发送"); sent || !tt.HasText("发送中…") {
		t.Fatal("next question marked sent before cancellation completed")
	}
	close(release)
	waitUntil(t, a, tt, "new answer", chatIdle(a))
	settle()
	if !tt.HasText("新回答") {
		t.Fatalf("missing new answer: %v", tt.Texts())
	}
	if len(*agents) != 1 || !slices.Equal((*agents)[0].prompts, []string{"第二问", "第三问"}) {
		t.Fatal("unexpected prompts or session restart")
	}
	for _, m := range a.chat.messages {
		if m.Text == "迟到的回答" || m.Kind == chatError {
			t.Fatalf("cancelled reply leaked: %+v", m)
		}
	}
}

func TestChatVoiceFollowsGem(t *testing.T) {
	if !voiceSupported {
		t.Skip("microphone capture unavailable")
	}
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	withAgents(a, nil, "codex")
	a.theater = true
	a.aiSub.cfg = aisub.Config{BaseURL: "invalid"} // expose the gem without opening the microphone
	settle := func() { tt.Frame(); tt.Advance(500 * time.Millisecond); tt.Frame() }
	for _, transcribing := range []bool{false, true} {
		a.bili.player.drawerOpen = false
		a.winFS = true
		tt.Move(1250, 32)
		settle()
		if _, ok := tt.Access("按下录音，再按发送"); !ok {
			t.Fatal("missing voice gem")
		}
		ctx, cancel := context.WithCancel(t.Context())
		v := a.beginVoice(true, cancel, func() {})
		if transcribing {
			v.finishCapture()
		}
		settle()
		a.winFS = false
		a.bili.player.drawerOpen = true // the sidebar replaces the top-right gem
		settle()
		if ctx.Err() == nil || a.chat.voice != nil || a.chat.open || len(a.chat.messages) != 0 {
			t.Fatalf("voice input survived removal of the gem, transcribing=%v", transcribing)
		}
		if _, ok := tt.Access("按下录音，再按发送"); ok {
			t.Fatal("sidebar still offers direct voice sending")
		}
		cancel()
	}
}
