package app

import (
	"context"
	"os"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentchat"
)

// Switch both dimensions, then reopen against the same settings directory.
func TestChatHistory(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	say := func(_ context.Context, f *fakeAgent, text string) error {
		f.h.Tool(agentchat.Tool{ID: "1", Title: "bijou now", Done: true})
		f.h.Text("答：" + text)
		return nil
	}
	started := withAgents(a, say, "codex", "claude")
	openChat(t, a, tt)
	ask := func(text string) string {
		t.Helper()
		a.chatSend(text)
		waitUntil(t, a, tt, text, chatIdle(a))
		return a.chat.session.ID()
	}
	first := a.bili.player.video.BVID
	id := ask("第一个视频")
	a.chat.input = "接着说"
	a.bili.player.video.BVID = "BV1next"
	tt.Frame()
	second := ask("第二个视频")
	a.bili.player.video.BVID = first
	tt.Frame()
	if len(*started) != 2 || a.chat.session != nil || a.chat.input != "接着说" || len(a.chat.messages) != 3 || a.chat.last().Text != "答：第一个视频" {
		t.Fatal("returning should restore the first transcript and draft without launching an agent")
	}
	if err := tt.Click("1 次工具调用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("bijou now") {
		t.Fatal("lost the tool call after reload")
	}
	if ask("追问") != id || (*started)[2].resumed != id || second == id {
		t.Fatal("did not resume the first session")
	}
	a.chatPickAgent("claude")
	if len(a.chat.messages) != 0 {
		t.Fatal("Claude inherited Codex history")
	}
	claude := ask("问 Claude")
	a.openBijouHome()
	tt.Frame()
	home := ask("问首页")
	a.chatPickAgent("codex")
	if len(a.chat.messages) != 0 {
		t.Fatal("Codex inherited Claude's home chat")
	}
	a.bijouHomeOpen = false
	tt.Frame()
	if len(a.chat.messages) != 6 || a.chat.last().Text != "答：追问" {
		t.Fatal("lost Codex history after switching agents")
	}
	a.chatNew()
	a.chatClose()

	restarted, view := newBiliPlayingApp(t, &stubBiliService{})
	restarted.settingsFile = a.settingsFile
	started = withAgents(restarted, say, "codex", "claude")
	openChat(t, restarted, view)
	if len(restarted.chat.messages) != 0 {
		t.Fatal("new chat did not clear the current saved conversation")
	}
	restarted.chatPickAgent("claude")
	if restarted.chat.last() == nil || restarted.chat.last().Text != "答：问 Claude" {
		t.Fatal("Claude history not restored after restart")
	}
	restarted.chatSend("继续")
	waitUntil(t, restarted, view, "resume Claude", chatIdle(restarted))
	if len(*started) != 1 || (*started)[0].resumed != claude {
		t.Fatal("wrong Claude session after restart")
	}
	restarted.openBijouHome()
	view.Frame()
	if restarted.chat.sessionID != home || restarted.chat.last().Text != "答：问首页" {
		t.Fatal("home history not restored")
	}
	restarted.chatHide(true)
	restarted.openSettings(settingsChat)
	view.Frame()
	for _, label := range []string{"清空记录", "确认清空"} {
		if _, err := os.Stat(restarted.chatHistoryDir()); err != nil {
			t.Fatal("cleared before confirmation", err)
		}
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	restarted.chatClose()
	if _, err := os.Stat(restarted.chatHistoryDir()); !os.IsNotExist(err) {
		t.Fatalf("history still exists: %v", err)
	}
}
