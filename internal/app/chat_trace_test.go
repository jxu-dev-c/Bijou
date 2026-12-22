package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentchat"
)

func TestChatTrace(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 944)
	answer := make(chan struct{})
	withAgents(a, func(ctx context.Context, f *fakeAgent, text string) error {
		if text == "再问" {
			f.h.Text("第二条回答")
			f.h.Tool(agentchat.Tool{ID: "1", Title: "另一次查询", Done: true, Error: true})
			return nil
		}
		f.h.Text("先看简介")
		for i := range 8 {
			if i == 4 {
				f.h.Text("再看字幕")
			}
			f.h.Tool(agentchat.Tool{ID: fmt.Sprint(i), Title: fmt.Sprintf("查询 %d", i), Done: true})
		}
		select {
		case <-answer:
			f.h.Text("第一条回答")
		case <-ctx.Done():
		}
		return nil
	}, "codex")
	openChat(t, a, tt)
	a.chatSend("总结")
	waitUntil(t, a, tt, "progress", func() bool { return tt.HasText("查询 7") })
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	if !tt.HasText("再看字幕") {
		t.Fatalf("hid progress while answering %q", tt.Texts())
	}
	close(answer)
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	settle()
	const label = "8 次工具调用"
	check := func(open bool) {
		t.Helper()
		n, ok := tt.Access(label)
		if !ok || n.Expanded != open || !tt.HasText("第一条回答") || tt.HasText("再看字幕") != open || tt.HasText("查询 1") != open {
			t.Fatalf("expanded=%v, got %q", open, tt.Texts())
		}
	}
	check(false)
	for _, open := range []bool{true, false} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle()
		check(open)
	}
	a.chatSend("再问")
	waitUntil(t, a, tt, "the second answer", chatIdle(a))
	settle()
	check(false)
	if !tt.HasText("第二条回答") || !tt.HasText("1 次工具调用，1 次失败") {
		t.Fatalf("lost the answer or reused an earlier tool: %q", tt.Texts())
	}
}
