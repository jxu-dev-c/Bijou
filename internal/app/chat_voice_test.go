package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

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
	voice := &chatVoice{cancel: cancel, stop: func() {}}
	a.chat.voice = voice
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
	a.chat.voice = &chatVoice{cancel: cancel, stop: func() {}}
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
	agents := withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { f.h.Text("收到"); return nil }, "codex")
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
	// Invalid settings let the test click the gem without opening a real microphone.
	click("按下录音，再按发送")
	if !tt.HasText("请先在设置的 AI 字幕中配置语音识别") {
		t.Fatal("the capsule swallowed the gem click")
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"text":"语音问题"}`)) }))
	defer endpoint.Close()
	a.aiSub.cfg.BaseURL = endpoint.URL
	for turn := 0; turn < 3; turn++ {
		ctx, cancel := context.WithCancel(t.Context())
		capture, stop := context.WithCancel(ctx)
		a.chat.open = true
		a.chat.voice = &chatVoice{autoSend: true, cancel: cancel, stop: stop}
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
		click("结束录音并发送")
		if capture.Err() == nil || ctx.Err() != nil {
			t.Fatal("stop must end capture without cancelling transcription")
		}
		samples := make([]int16, media.SubtitleSampleRate)
		for i := range samples {
			samples[i] = int16(i%1000 - 500)
		}
		go a.transcribeVoice(ctx, a.chat.chatThread, a.chat.voice, a.aiSub.cfg, samples)
		waitUntil(t, a, tt, "automatic voice answer", func() bool { return a.chat.voice == nil && !a.chat.busy })
		cancel()
		stop()
		settle()
		if len(*agents) != 1 || len((*agents)[0].prompts) != turn || (*agents)[0].prompts[turn-1] != "语音问题" || a.chat.input != "未发送的草稿" || a.chat.open {
			t.Fatal("voice must send once in the same session and preserve the draft")
		}
		if _, ok := tt.Access("按下录音，再按发送"); !ok {
			t.Fatal("no follow-up after the reply")
		}
	}
}
