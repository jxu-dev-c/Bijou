package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"slices"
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
