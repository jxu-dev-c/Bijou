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
	agents := withAgents(a, func(ctx context.Context, f *fakeAgent, _ string) error {
		if len(f.prompts) == 1 {
			select {
			case <-f.cancel:
				return context.Canceled
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		f.h.Text("收到")
		return nil
	}, "codex")
	t.Cleanup(a.chatClose)
	a.bili.player.drawerOpen = false
	a.theater, a.winFS = true, true
	tt.Frame()
	openChat(t, a, tt)
	tt.Type("未发送的草稿")
	tt.Frame()
	a.toggleChat()
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle()
	}
	// Invalid settings let us click the gem without opening a real microphone.
	a.aiSub.cfg = aisub.Config{BaseURL: "invalid"}
	tt.Move(1250, 32)
	settle()
	click("按下录音，再按发送")
	if !tt.HasText("请先在设置的 AI 字幕中配置语音识别") {
		t.Fatal("the capsule swallowed the gem click")
	}

	record := func() context.Context {
		ctx, cancel := context.WithCancel(t.Context())
		a.beginVoice(true, cancel, func() {})
		settle()
		return ctx
	}
	a.setVolume(0.7, false)
	ctx := record()
	if _, muted := a.playbackVolume(); !muted {
		t.Fatal("recording should mute playback")
	}
	a.winFS = false
	settle()
	if gain, _ := a.playbackVolume(); ctx.Err() == nil || gain != 0.7 || len(a.chat.messages) != 0 {
		t.Fatal("switching modes should discard the recording and restore sound")
	}

	ctx = record()
	click("结束录音并发送")
	if gain, _ := a.playbackVolume(); gain != 0.7 || !tt.HasText("正在转写…") {
		t.Fatal("send should restore sound before transcription finishes")
	}
	click("取消语音输入")
	if ctx.Err() == nil || len(a.chat.messages) != 0 {
		t.Fatal("cancel should discard the transcript")
	}

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"text":"语音问题"}`))
	}))
	defer endpoint.Close()
	a.aiSub.cfg.BaseURL = endpoint.URL
	samples := make([]int16, media.SubtitleSampleRate)
	for i := range samples {
		samples[i] = int16(i%1000 - 500)
	}
	send := func() {
		ctx := record()
		click("结束录音并发送")
		go a.transcribeVoice(ctx, a.chat.chatThread, a.chat.voice, a.aiSub.cfg, samples)
	}
	send()
	waitUntil(t, a, tt, "voice sent", func() bool { return a.chat.session != nil })
	a.winFS = true
	settle()
	if _, ready := tt.Access("按下录音，再按发送"); ready || !tt.HasText("思考中…") {
		t.Fatal("the question should stay in progress across a mode change")
	}
	click("停止回答")
	if _, ready := tt.Access("按下录音，再按发送"); !ready {
		t.Fatal("stop should immediately restore the gem")
	}
	send()
	waitUntil(t, a, tt, "follow-up", func() bool { return a.chat.voice == nil && !a.chat.busy })
	settle()
	if len(*agents) != 1 || !slices.Equal((*agents)[0].prompts, []string{"语音问题", "语音问题"}) ||
		!tt.HasText("收到") || a.chat.input != "未发送的草稿" {
		t.Fatal("send each question once in the same session and preserve the draft")
	}
}
