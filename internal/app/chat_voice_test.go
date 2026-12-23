package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
	if err := tt.Click("语音输入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.chat.voice.pcm = make([]int16, media.SubtitleSampleRate)
	for i := range a.chat.voice.pcm {
		a.chat.voice.pcm[i] = int16(i%1000 - 500)
	}
	tt.Frame()
	if err := tt.Click("转写"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "transcribed draft", func() bool { return a.chat.voice == nil })
	if a.chat.input != "请回答：今天天气如何？" || len(*agents) != 0 {
		t.Fatalf("draft %q, agents %d", a.chat.input, len(*agents))
	}
	tt.Frame()
	if err := tt.Click("语音输入"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.chat.voice.cancel = cancel
	tt.Frame()
	if err := tt.Click("取消语音输入"); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || a.chat.voice != nil || a.chat.input != "请回答：今天天气如何？" {
		t.Fatal("cancel must stop voice input and preserve the draft")
	}
}
