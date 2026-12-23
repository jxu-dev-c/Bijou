package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jxu-dev-c/Bijou/internal/agentchat"
	"github.com/jxu-dev-c/Bijou/internal/bili"
)

// fakeAgent answers each prompt with say.
type fakeAgent struct {
	id      string
	resumed string
	h       agentchat.Handler
	say     func(ctx context.Context, f *fakeAgent, text string) error
	prompts []string
	mu      sync.Mutex // set
	set     []string
	done    chan struct{}
	closed  chan struct{}
	cancel  chan struct{}
}

func (f *fakeAgent) ID() string { return f.id }
func (f *fakeAgent) Prompt(ctx context.Context, text string) error {
	f.prompts = append(f.prompts, text)
	return f.say(ctx, f, text)
}
func (f *fakeAgent) Cancel() { close(f.cancel) }
func (f *fakeAgent) SetOption(_ context.Context, id, value string) ([]agentchat.Option, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set = append(f.set, id+"="+value)
	return []agentchat.Option{fakeModel(value)}, nil
}
func (f *fakeAgent) options() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.set)
}
func (f *fakeAgent) Done() <-chan struct{} { return f.done }
func (f *fakeAgent) Close()                { close(f.closed) }

func fakeModel(value string) agentchat.Option {
	return agentchat.Option{ID: "model", Name: "Model", Value: value, Choices: []agentchat.Choice{
		{Value: "big", Name: "GPT-6.3-Astra"}, {Value: "small", Name: "Small"},
	}}
}

// withAgents gives a's chat the agents named, all answering with say.
func withAgents(a *app, say func(ctx context.Context, f *fakeAgent, text string) error, ids ...string) *[]*fakeAgent {
	var started []*fakeAgent
	a.chat.installed = func() []agentchat.Runtime {
		var out []agentchat.Runtime
		for _, id := range ids {
			for _, rt := range agentchat.Runtimes {
				if rt.ID == id {
					out = append(out, rt)
				}
			}
		}
		return out
	}
	a.chat.start = func(_ context.Context, rt agentchat.Runtime, id string, h agentchat.Handler, _ func(string)) (chatAgent, error) {
		f := &fakeAgent{resumed: id, id: id, h: h, say: say, done: make(chan struct{}), closed: make(chan struct{}), cancel: make(chan struct{})}
		if id == "" {
			f.id = fmt.Sprintf("%s-%d", rt.ID, len(started)+1)
		}
		started = append(started, f)
		h.Options([]agentchat.Option{fakeModel("big"), {ID: "effort", Name: "Effort", Value: "m", Choices: []agentchat.Choice{{Value: "m", Name: "Medium"}}}})
		return f, nil
	}
	return &started
}

func openChat(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Frame()
	waitUntil(t, a, tt, "agents looked for", func() bool { return a.chat.looked })
	tt.Frame()
	tt.Advance(time.Second) // the box has come in
}

func chatIdle(a *app) func() bool { return func() bool { return !a.chat.busy } }

const chatSample = "这一段在讲**评论区**怎么用：\n\n1. 先看热评\n2. 再看时间排序\n\n```go\nfmt.Println(\"bijou\")\n```\n\n详见 [原视频](https://example.com)。"

func TestChatAnswers(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	started := withAgents(a, func(_ context.Context, f *fakeAgent, text string) error {
		f.h.Tool(agentchat.Tool{ID: "1", Title: "bijou now"})
		f.h.Tool(agentchat.Tool{ID: "1", Title: "bijou now", Done: true})
		f.h.Text("这一段在讲**评论")
		f.h.Text(chatSample[len("这一段在讲**评论"):])
		return nil
	}, "codex", "claude")
	a.agent.read = true
	tt.Frame()
	chatShoot(t, tt, "pill")
	openChat(t, a, tt)
	chatShoot(t, tt, "empty")
	field, ok := tt.Access("AI 对话输入框")
	if !ok || field.Placeholder != "总结这个视频" {
		t.Fatalf("first suggestion missing from field: %q", field.Placeholder)
	}
	if _, ok := tt.Access("总结这个视频"); ok {
		t.Error("the first suggestion is also a button")
	}
	if send, ok := tt.Access("发送"); !ok || send.Bounds.Y >= field.Bounds.Y+field.Bounds.H {
		t.Errorf("send %v is not beside the field %v", send.Bounds, field.Bounds)
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	tt.Frame()
	tt.Frame()
	chatShoot(t, tt, "answer")

	var kinds []chatKind
	for _, m := range a.chat.messages {
		kinds = append(kinds, m.Kind)
		if !m.done {
			t.Errorf("%q is not done", m.Text)
		}
	}
	if len(kinds) != 3 || kinds[0] != chatMine || kinds[1] != chatTrace || kinds[2] != chatAnswer {
		t.Fatalf("messages %v", kinds)
	}
	if got := a.chat.messages[0].Text; got != "总结这个视频" {
		t.Errorf("sent %q", got)
	}
	if got := a.chat.messages[2].Text; got != chatSample {
		t.Errorf("answer %q", got)
	}

	// The next message goes to the same agent.
	a.chatSend("然后呢")
	waitUntil(t, a, tt, "the second answer", chatIdle(a))
	if len(*started) != 1 || len((*started)[0].prompts) != 2 {
		t.Errorf("%d agents started", len(*started))
	}

	// What was chosen is there in the next chat too, and that is another agent.
	a.chatSetOption("model", "small")
	waitUntil(t, a, tt, "the model", func() bool { return len((*started)[0].options()) == 1 })
	tt.Frame()
	heading, ok := tt.Access("想知道什么？")
	newChat, found := tt.Access("新对话")
	if !ok || !found || newChat.Bounds.Y > heading.Bounds.Y+heading.Bounds.H || newChat.Bounds.Y+newChat.Bounds.H < heading.Bounds.Y {
		t.Errorf("new chat %v is not beside the heading %v", newChat.Bounds, heading.Bounds)
	}
	if err := tt.Click("新对话"); err != nil {
		t.Fatal(err)
	}
	<-(*started)[0].closed
	if len(a.chat.messages) != 0 {
		t.Error("a new chat keeps the messages")
	}
	a.chatSend("再来")
	waitUntil(t, a, tt, "the third answer", chatIdle(a))
	if got := (*started)[1].options(); len(got) != 1 || got[0] != "model=small" {
		t.Errorf("options set %v", got)
	}

}

func TestChatAsks(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	got := make(chan string, 1)
	withAgents(a, func(ctx context.Context, f *fakeAgent, _ string) error {
		got <- f.h.Ask(ctx, agentchat.Question{Title: "rm note.txt", Answers: []agentchat.Answer{
			{ID: "yes", Name: "Yes, proceed", Allow: true},
			{ID: "always", Name: "Yes, and don't ask again for commands that start with `rm`", Allow: true, Keep: true},
			{ID: "bypass", Name: "Yes, and bypass permissions", Allow: true, Keep: true},
			{ID: "no", Name: "No"},
		}})
		return nil
	}, "claude")
	openChat(t, a, tt)
	for label, want := range map[string]string{"允许": "yes", "Yes, and don't ask again for commands that start with `rm`": "always", "Yes, and bypass permissions": "bypass", "拒绝": "no"} {
		a.chatSend("删掉")
		waitUntil(t, a, tt, "the question", func() bool { return a.chat.ask != nil })
		tt.Frame()
		if label == "允许" {
			chatShoot(t, tt, "ask")
		}
		if label != "允许" && label != "拒绝" { // one that allows more is a click further
			if _, ok := tt.Access(label); ok {
				t.Errorf("%s shows at once", label)
			}
			if err := tt.Click("更多选项"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if want == "always" {
				chatShoot(t, tt, "ask-more")
			}
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if id := <-got; id != want {
			t.Errorf("%s answers %q, want %q", label, id, want)
		}
		waitUntil(t, a, tt, "the end", chatIdle(a))
	}
	// A new chat leaves no agent waiting.
	a.chatSend("删掉")
	waitUntil(t, a, tt, "the question", func() bool { return a.chat.ask != nil })
	a.chatNew()
	if id := <-got; id != "" {
		t.Errorf("a dropped question answers %q", id)
	}
}

func TestChatStops(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error {
		f.h.Text("说到一半")
		<-f.cancel
		return nil
	}, "codex")
	openChat(t, a, tt)
	a.chatSend("讲讲")
	waitUntil(t, a, tt, "some answer", func() bool { return len(a.chat.messages) == 2 })
	tt.Frame()
	if err := tt.Click("停止"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "the stop", func() bool { return !a.chat.busy && a.chat.stopping == nil })
	if a.chat.session == nil || a.chat.messages[1].Text != "说到一半" {
		t.Error("stopping keeps the chat and what was said")
	}
}

func TestChatWithoutAnswer(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	fail := agentchat.ErrLogin
	withAgents(a, func(context.Context, *fakeAgent, string) error { return fail }, "claude")
	openChat(t, a, tt)
	chatShoot(t, tt, "permission")
	if !tt.HasText("AI 还看不到你在看什么") {
		t.Error("nothing says that the agent may not read")
	}
	if err := tt.Click("允许读取"); err != nil {
		t.Fatal(err)
	}
	if !a.agent.read {
		t.Error("允许读取 does not allow it")
	}
	a.chatSend("你好")
	waitUntil(t, a, tt, "the end", chatIdle(a))
	tt.Frame()
	if !a.chat.login || !tt.HasText("Claude Code 没有登录") {
		t.Error("nothing says that there is no login")
	}
	chatShoot(t, tt, "login")

	fail = errors.New("boom")
	a.chatSend("你好")
	waitUntil(t, a, tt, "the end", chatIdle(a))
	if m := a.chat.last(); m.Kind != chatError || a.chat.login {
		t.Errorf("last message %+v", m)
	}
}

func newLiveApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a, tt, _ := newBiliTestApp(t, &stubBiliService{})
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 7, Title: "深夜电台", UName: "主播"})
	a.bili.live.paused = true // the controls stay
	tt.SetSize(1280, 760)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// Over a live picture, what is clicked and typed in the box is not the
// player's.
func TestChatFloatsOverLive(t *testing.T) {
	a, tt := newLiveApp(t)
	withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { f.h.Text(chatSample); return nil }, "codex")
	openChat(t, a, tt)
	a.chatSend("讲讲")
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	tt.Frame()
	chatShoot(t, tt, "live-open")
	field, ok := tt.Access("AI 对话输入框")
	if !ok {
		t.Fatal("no box")
	}
	a.bili.live.paused = true                      // opening the stream may have cleared it
	tt.ClickAt(field.Bounds.X, field.Bounds.Y-200) // among the messages
	tt.Frame()
	if !a.bili.live.paused {
		t.Error("the click reached the video")
	}
	if err := tt.Click("AI 对话输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Type("k m")
	tt.Frame()
	if a.chat.input != "k m" || !a.bili.live.paused || a.muted {
		t.Errorf("typed %q", a.chat.input)
	}
	tt.Key(0, ui.KeyEnter)
	if a.chat.input != "" || a.chat.messages[len(a.chat.messages)-1].Text != "k m" {
		t.Errorf("Enter leaves %q", a.chat.input)
	}
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	a.escape()
	if a.chat.open || !a.biliLivePlaying() {
		t.Error("Escape closes the box, and nothing under it")
	}
}

// Beside a video the chat is a tab, which the next video's panel opens at
// too. Away from the page a separate chat floats.
func TestChatTab(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { f.h.Text("好"); return nil }, "codex")
	bp := a.bili.player
	tt.Frame()
	if a.chatFloats() {
		t.Error("a pill beside the tab")
	}
	if err := tt.Click("AI"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if bp.drawerTab != chatTabID || !a.chat.open || a.chatFloats() {
		t.Errorf("tab %d, open %v", bp.drawerTab, a.chat.open)
	}
	waitUntil(t, a, tt, "agents looked for", func() bool { return a.chat.looked })
	a.chatSend("讲讲")
	waitUntil(t, a, tt, "the answer", chatIdle(a))

	a.bili.player = &biliPlayer{video: bp.video, drawerOpen: true, drawerInit: true, drawerTab: biliDrawerTabComments, comments: bp.comments, detailLoaded: true}
	tt.Frame()
	if a.bili.player.drawerTab != chatTabID {
		t.Error("the next video's panel is at another tab")
	}
	a.bili.player = bp

	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Frame()
	if bp.drawerOpen || a.chat.open || a.chatFloats() {
		t.Error("the shortcut closes the panel, and leaves no pill beside its tab")
	}
	if err := tt.Click("AI"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !bp.drawerOpen || bp.drawerTab != chatTabID {
		t.Error("the tab opens the panel at the chat")
	}
	a.openBijouHome()
	tt.Frame()
	chatShoot(t, tt, "home-open")
	if !a.chatFloats() || !a.chat.open || tt.HasText("讲讲") || len(a.chat.messages) != 0 {
		t.Error("the home chat should open without the video history")
	}
}

func TestChatSeparateSessions(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	hold := make(chan struct{})
	started := withAgents(a, func(ctx context.Context, f *fakeAgent, text string) error {
		if text == "视频" {
			select {
			case <-hold:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		f.h.Text("回答" + text)
		return nil
	}, "codex")
	defer a.chatClose()
	openChat(t, a, tt)
	a.chatSend("视频")
	waitUntil(t, a, tt, "video session", func() bool { return a.chat.session != nil })
	a.chat.input = "视频草稿"
	a.openBijouHome()
	tt.Frame()
	if a.chat.busy || a.chat.input != "" || len(a.chat.messages) != 0 {
		t.Fatal("video prompt or draft leaked into home")
	}
	a.chatSend("首页")
	waitUntil(t, a, tt, "home answer", chatIdle(a))
	close(hold)
	waitUntil(t, a, tt, "background video answer", func() bool { return !a.chat.player.busy })
	if len(a.chat.messages) != 2 || a.chat.last().Text != "回答首页" {
		t.Fatal("the background answer went to home")
	}
	a.chat.input = "首页草稿"
	a.bijouHomeOpen = false
	tt.Frame()
	if len(a.chat.messages) != 2 || a.chat.last().Text != "回答视频" || a.chat.input != "视频草稿" {
		t.Fatal("returning to the video lost its answer or draft")
	}
	a.chatSend("追问")
	waitUntil(t, a, tt, "video follow-up", chatIdle(a))
	if len(*started) != 2 || !slices.Equal((*started)[0].prompts, []string{"视频", "追问"}) || !slices.Equal((*started)[1].prompts, []string{"首页"}) {
		t.Fatal("prompts went to the wrong agent session")
	}
	a.bili.player.video.BVID = "BV1next"
	tt.Frame()
	if len(a.chat.messages) != 0 || a.chat.input != "" || a.chat.session != nil {
		t.Fatal("next video inherited the previous session")
	}
	a.openBijouHome()
	tt.Frame()
	if a.chat.session != (*started)[1] || len(a.chat.messages) != 2 || a.chat.last().Text != "回答首页" || a.chat.input != "首页草稿" {
		t.Fatal("switching videos changed the home conversation")
	}
	a.bijouHomeOpen = false
	tt.Frame()
	a.chatSend("新视频")
	waitUntil(t, a, tt, "next video answer", chatIdle(a))
	a.openBijouHome()
	tt.Frame()
	a.chatNew()
	a.bijouHomeOpen = false
	tt.Frame()
	if len(a.chat.messages) != 2 || a.chat.last().Text != "回答新视频" {
		t.Fatal("new chat at home cleared the player")
	}
}

// The pill is off the player's controls. A live picture reaches the window's
// bottom: the pill is on it, and goes with its controls.
func TestChatPillKeepsOffControls(t *testing.T) {
	check := func(tt *ui.Tester, names ...string) {
		t.Helper()
		pill, ok := tt.Access("AI 对话")
		if !ok {
			t.Fatal("no pill")
		}
		for _, name := range names {
			if n, ok := tt.Access(name); !ok || overlap(pill.Bounds, n.Bounds) {
				t.Errorf("the pill %v is over %s %v", pill.Bounds, name, n.Bounds)
			}
		}
	}
	_, tt := newLiveApp(t)
	tt.Advance(time.Second)
	chatShoot(t, tt, "live")
	check(tt, "全屏", "音量", "刷新直播流")
}

func overlap(a, b ui.Rect) bool {
	r := videoIntersection(a, b)
	return r.W > 0 && r.H > 0
}

func TestChatPlace(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	withAgents(a, nil)
	a.theme = "dark"
	a.openBijouHome()
	openChat(t, a, tt)
	if !tt.HasText("没有找到 Agent") {
		t.Error("nothing says that there is no agent")
	}
	chatShoot(t, tt, "none-dark")
	if err := tt.Click("收起"); err != nil || a.chat.open {
		t.Errorf("without an agent the box does not close: %v", err)
	}
	a.chat.open = true
	a.pushPage(pageSettings)
	if a.chatFloats() {
		t.Error("over the settings")
	}
	a.chatHide(true)
	a.backPage()
	tt.Frame()
	if a.chat.open || a.chatFloats() {
		t.Error("shows while 显示 AI 对话 is off")
	}
	a.chatHide(false)
	a.bijouHomeOpen = false
	a.bili.player.drawerOpen = false
	a.theater = true
	if a.chatFloats() {
		t.Error("the pill is over a video that fills the window")
	}
	a.chatKey()
	if a.bili.player.drawerOpen || !a.chat.open {
		t.Error("the shortcut opens it over the video")
	}
}

// chatShoot writes the window to $BIJOU_CHAT_SHOTS, if set.
func chatShoot(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("BIJOU_CHAT_SHOTS"); dir != "" {
		tt.Advance(time.Second) // what moves has arrived
		tt.Frame()
		shoot(t, tt, filepath.Join(dir, name+".png"))
	}
}

// The agent is chosen in settings. It runs there to tell its models, and
// the next message goes to the same one.
func TestChatSettings(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	started := withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { f.h.Text("好"); return nil }, "codex", "claude")
	openChat(t, a, tt)
	if len(*started) != 0 {
		t.Error("an agent runs before it is asked")
	}
	if _, ok := tt.Access("选择 Agent"); ok {
		t.Error("the agent is chosen in the chat")
	}
	if _, ok := tt.Access("AI 对话设置"); ok || tt.HasText("Codex") {
		t.Error("agent settings in the composer")
	}
	a.pushPage(pageSettings)
	tt.Frame()
	if err := tt.Click("AI 对话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitUntil(t, a, tt, "the agent", func() bool { return a.chat.session != nil })
	tt.Frame()
	chatShoot(t, tt, "settings")
	for _, name := range []string{"选择 Agent", "模型", "思考强度"} {
		if _, ok := tt.Access(name); !ok {
			t.Errorf("no %s in the settings", name)
		}
	}
	a.chatPickAgent("claude")
	<-(*started)[0].closed
	tt.Frame()
	waitUntil(t, a, tt, "the other agent", func() bool { return a.chat.session != nil })
	a.backPage()
	tt.Frame()
	if a.bili.player.drawerTab != chatTabID {
		t.Error("back from the settings the chat is gone")
	}
	a.chatSend("你好")
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	if len(*started) != 2 {
		t.Errorf("%d agents started, want 2", len(*started))
	}
	if s := a.current(); s.ChatAgent != "claude" {
		t.Errorf("saved agent %q", s.ChatAgent)
	}
}

// Two tools may ask at once: each waits for its own answer.
func TestChatAsksInTurn(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	got := make(chan string, 2)
	withAgents(a, func(ctx context.Context, f *fakeAgent, _ string) error {
		var wg sync.WaitGroup
		for _, title := range []string{"one", "two"} {
			wg.Go(func() {
				got <- title + ":" + f.h.Ask(ctx, agentchat.Question{Title: title, Answers: []agentchat.Answer{{ID: title, Name: "Yes", Allow: true}, {ID: "no", Name: "No"}}})
			})
		}
		wg.Wait()
		return nil
	}, "codex")
	openChat(t, a, tt)
	a.chatSend("做两件事")
	waitUntil(t, a, tt, "both questions", func() bool { return a.chat.ask != nil && len(a.chat.asks) == 1 })
	for range 2 {
		title := a.chat.ask.Title
		tt.Frame()
		if err := tt.Click("允许"); err != nil {
			t.Fatal(err)
		}
		if id := <-got; id != title+":"+title {
			t.Errorf("%s answered %q", title, id)
		}
	}
	waitUntil(t, a, tt, "the end", chatIdle(a))
}

func TestChatStopsAgentThatDoesNot(t *testing.T) {
	defer func(d time.Duration) { chatStopGrace = d }(chatStopGrace)
	chatStopGrace = 10 * time.Millisecond
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	started := withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error {
		<-f.closed
		return nil
	}, "codex")
	openChat(t, a, tt)
	a.chatSend("讲讲")
	waitUntil(t, a, tt, "the agent", func() bool { return a.chat.session != nil })
	a.chatStop()
	if !a.chat.busy || a.chat.stopping != nil {
		t.Fatal("sidebar should wait for the agent to stop")
	}
	waitUntil(t, a, tt, "the stop", chatIdle(a))
	<-(*started)[0].closed
	if a.chat.session != nil || a.chat.last().Kind != chatError {
		t.Error("the agent that hangs is still there")
	}
}

func TestChatRestartAfterStopTimeout(t *testing.T) {
	defer func(d time.Duration) { chatStopGrace = d }(chatStopGrace)
	chatStopGrace = 50 * time.Millisecond
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	started := withAgents(a, func(_ context.Context, f *fakeAgent, text string) error {
		if text == "第一问" {
			<-f.closed
			f.h.Text("旧回答")
			return nil
		}
		f.h.Text("新回答")
		return nil
	}, "codex")
	a.theater, a.winFS = true, true
	openChat(t, a, tt)
	a.chatSend("第一问")
	waitUntil(t, a, tt, "agent", func() bool { return a.chat.session != nil })
	a.chatStop()
	a.chatSend("不要发送")
	a.chatStop()
	a.chatSend("重新提问")
	waitUntil(t, a, tt, "resumed answer", chatIdle(a))
	if len(*started) != 2 || (*started)[1].resumed != (*started)[0].id ||
		!slices.Equal((*started)[1].prompts, []string{"重新提问"}) || a.chat.last().Text != "新回答" {
		t.Fatal("a stalled cancellation lost or duplicated the next question")
	}
}

// A login that ends after its chat is over is not the next chat's.
func TestChatLoginEndsWithChat(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	started := withAgents(a, func(context.Context, *fakeAgent, string) error { return agentchat.ErrLogin }, "codex", "claude")
	ended := make(chan struct{})
	a.chat.signIn = func(ctx context.Context, _ agentchat.Runtime) error { <-ctx.Done(); close(ended); return nil }
	openChat(t, a, tt)
	a.chatSend("你好")
	waitUntil(t, a, tt, "no login", func() bool { return a.chat.login })
	rt, _ := a.chat.runtime()
	a.chatLogin(rt)
	a.chatPickAgent("claude")
	<-ended
	if a.chat.signing {
		t.Error("the login goes on")
	}
	a.chatSend("你好")
	waitUntil(t, a, tt, "no login", func() bool { return a.chat.login })
	time.Sleep(20 * time.Millisecond) // for the old one's end, were it to come
	waitUntil(t, a, tt, "idle", chatIdle(a))
	if !a.chat.login || len(*started) != 2 || len(a.chat.messages) != 1 {
		t.Errorf("login %v, %d agents, %d messages", a.chat.login, len(*started), len(a.chat.messages))
	}
}

func TestChatPicksModelFirst(t *testing.T) {
	f := &fakeAgent{}
	chatPick(t.Context(), f, map[string]string{"effort": "high", "model": "small", "a": "b"})
	if want := []string{"model=small", "a=b", "effort=high"}; !slices.Equal(f.options(), want) {
		t.Errorf("set %v, want %v", f.options(), want)
	}
}

// Over a video that fills the window the chat is its gem, at the top right: it
// opens into the field, then the answer, which folds away and comes back under
// the pointer.
func TestChatCapsule(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	hold := make(chan struct{})
	started := withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { <-hold; f.h.Text("一片高山湖"); return nil }, "codex")
	bp := a.bili.player
	bp.drawerOpen = false
	a.theater, a.winFS, a.agent.read = true, true, true
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	tt.Move(640, 400)
	settle()
	if err := tt.Click("AI 对话"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "agents looked for", func() bool { return a.chat.looked })
	settle()
	field, ok := tt.Access("AI 对话输入框")
	if !ok || bp.drawerOpen || field.Bounds.Y > 60 || field.Bounds.X < 640 {
		t.Fatalf("the field at %+v, %v", field.Bounds, ok)
	}
	tt.Key(0, ui.KeyEscape)
	settle()
	if a.chat.open || !a.theater {
		t.Fatalf("Esc closes the field alone: open %v, theater %v", a.chat.open, a.theater)
	}
	tt.Key(ui.Cmd, ui.KeyJ)
	settle()
	tt.Type("这是哪里？")
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, a, tt, "the agent", func() bool { return a.chat.progress == "" })
	settle()
	if !a.chat.busy || a.chat.open || !tt.HasText("正在看…") {
		t.Fatalf("busy %v, open %v: %q", a.chat.busy, a.chat.open, tt.Texts())
	}
	close(hold)
	waitUntil(t, a, tt, "the answer", chatIdle(a))
	settle()
	if !tt.HasText("一片高山湖") || len(*started) != 1 {
		t.Fatalf("no answer: %q", tt.Texts())
	}
	tt.Move(640, 400) // off it
	settle()
	tt.Advance(chatCapsuleStay + time.Second)
	settle()
	if tt.HasText("一片高山湖") {
		t.Error("the answer stays over the video")
	}
	tt.Move(640, 420) // the controls, and the gem with them
	settle()
	gem, ok := tt.Access("AI 对话")
	if !ok {
		t.Fatal("no gem")
	}
	tt.Move(gem.Bounds.X+22, gem.Bounds.Y+22)
	settle()
	if !tt.HasText("一片高山湖") {
		t.Error("the pointer does not bring the answer back")
	}
	a.winFS, a.theater = false, false
	settle()
	if _, ok := tt.Access("AI"); !ok {
		t.Error("back in the window the chat is a tab again")
	}
}

// Until there are messages the box is one line, which the last row of a page
// scrolls clear of.
func TestChatFloatsOnOneLine(t *testing.T) {
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	tt.SetSize(1280, 800)
	withAgents(a, func(_ context.Context, f *fakeAgent, _ string) error { f.h.Text("好"); return nil }, "codex")
	a.openBijouHome()
	tt.Frame()
	if !tt.HasText("我最近在看什么？") {
		t.Error("the pill does not show the first suggestion")
	}
	openChat(t, a, tt)
	line := func(names ...string) {
		t.Helper()
		for _, name := range names {
			if n, ok := tt.Access(name); !ok || n.Bounds.Y < 800-chatRoom {
				t.Errorf("%s at %v, above the line", name, n.Bounds)
			}
		}
	}
	line("AI 对话输入框", "允许读取", "收起")
	if n, _ := tt.Access("发送"); !n.Disabled {
		t.Error("the empty field sends with no leave to read")
	}
	if err := tt.Click("允许读取"); err != nil || !a.agent.read {
		t.Errorf("允许读取 does not allow it: %v", err)
	}
	tt.Frame()
	line("AI 对话输入框", "发送", "收起")
	if tt.HasText("从我的收藏里挑一个现在看") {
		t.Error("more than one suggestion")
	}
	if _, ok := tt.Access("允许读取"); ok {
		t.Error("允许读取 stays once allowed")
	}

	// What is written takes the suggestion's place, and is what is sent.
	tt.Type("在吗")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, a, tt, "the answer", func() bool { return !a.chat.busy && len(a.chat.messages) == 2 })
	if got := a.chat.messages[0].Text; got != "在吗" {
		t.Errorf("sent %q", got)
	}

	// Empty, the field sends the suggestion.
	a.chatNew()
	a.chat.focus = true
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, a, tt, "the answer", func() bool { return !a.chat.busy && len(a.chat.messages) == 2 })
	if got := a.chat.messages[0].Text; got != "我最近在看什么？" {
		t.Errorf("sent %q", got)
	}
	// Not once there are messages.
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n := len(a.chat.messages); n != 2 {
		t.Errorf("%d messages after Enter in the empty field", n)
	}
}
