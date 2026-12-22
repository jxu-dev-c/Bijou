package app

import (
	"cmp"
	"context"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jxu-dev-c/Bijou/internal/agentchat"
)

// AI 对话: a chat with an agent the user has (internal/agentchat). Beside a
// video it is a tab of the page's panel, over one that fills the window a
// capsule at its top right (chat_capsule.go), and elsewhere it floats at the
// window's bottom.

// chatAgent is an agentchat.Session.
type chatAgent interface {
	Prompt(ctx context.Context, text string) error
	Cancel()
	SetOption(ctx context.Context, id, value string) ([]agentchat.Option, error)
	Done() <-chan struct{}
	Close()
}

type chatKind uint8

const (
	chatMine chatKind = iota
	chatAnswer
	chatTool
	chatError
)

type chatMessage struct {
	id   int
	kind chatKind
	text string
	tool string // its ID
	done bool
	bad  bool
}

// chatQuestion is leave the agent waits for.
type chatQuestion struct {
	agentchat.Question
	reply chan string
}

type chatState struct {
	hidden bool                         // 显示 AI 对话 is off
	agent  string                       // the runtime's ID, "" for the first found
	picks  map[string]map[string]string // by runtime and option, what the user chose

	open    bool
	focus   bool // the field takes the focus as the box opens
	input   string
	field   ui.Handle
	list    ui.ListState
	tabOf   *int        // the selected tab of the panel last built
	stage   chatStage   // of the player on the page, set as it builds
	over    bool        // the pointer is on the pill
	grow    bool        // it was closed to the home page's gem, which the field grows from
	capsule chatCapsule // where a video fills the window
	md      markdown.Options

	looking, looked bool
	found           []agentchat.Runtime

	messages []*chatMessage
	next     int
	options  []agentchat.Option
	session  chatAgent
	run      int             // of the session; what an earlier one still says is dropped
	ctx      context.Context // ends with the session
	stop     context.CancelFunc
	opening  bool
	then     []func(error) // what waits for the session
	failed   string        // why there is none
	busy     bool          // an answer is coming
	progress string        // what opening the session waits for
	login    bool          // the agent has no login
	signing  bool          // the browser has the login page
	ask      *chatQuestion
	asks     []*chatQuestion // after it
	turn     int             // of the messages sent
	setting  bool            // an option is on its way to the agent
	signStop context.CancelFunc

	// The tests' own, nil for agentchat's.
	installed func() []agentchat.Runtime
	signIn    func(context.Context, agentchat.Runtime) error
	start     func(ctx context.Context, rt agentchat.Runtime, h agentchat.Handler, progress func(string)) (chatAgent, error)
}

// chatStage is where a player's picture is, how much of its bottom the
// controls take, how much of its top is black, and how far the controls show.
type chatStage struct {
	bounds          ui.Rect
	bar, top, alpha float32
}

const (
	chatWidth  float32 = 560
	chatLineW  float32 = 360 // on one line
	chatHeight float32 = 560
	chatPillH  float32 = 36
	chatBottom float32 = 18
	chatLeastH float32 = 240

	// chatRoom is what a page leaves under its last row for the pill, or the
	// field on one line.
	chatRoom = chatBottom + roundSize + 2*islandPad + 10
)

func (a *app) chatHome() agentchat.Home {
	exe, _ := os.Executable()
	return agentchat.Home{Dir: filepath.Join(filepath.Dir(a.settingsFile), "agent"), CLI: bundledCLI(exe)}
}

// chatRuntime is the agent that answers, false when the user has none.
func (s *chatState) runtime() (agentchat.Runtime, bool) {
	if i := slices.IndexFunc(s.found, func(rt agentchat.Runtime) bool { return rt.ID == s.agent }); i >= 0 {
		return s.found[i], true
	}
	if len(s.found) > 0 {
		return s.found[0], true
	}
	return agentchat.Runtime{}, false
}

func (a *app) toggleChat() {
	s := &a.chat
	if s.hidden {
		return
	}
	if open, tab := a.chatDock(); open != nil {
		*open = !*open || *tab != chatTabID
		if *open {
			*tab = chatTabID
		}
		s.open = *open
	} else {
		s.open = !s.open
	}
	s.focus = s.open
	if s.open {
		a.chatLook()
	}
}

// chatLook finds the agents on this computer, off the UI thread.
func (a *app) chatLook() {
	s := &a.chat
	if s.looking || s.looked {
		return
	}
	s.looking = true
	installed := agentchat.Installed
	if s.installed != nil {
		installed = s.installed
	}
	go func() {
		found := installed()
		a.post(func() { s.looking, s.looked, s.found = false, true, found })
	}()
}

func (s *chatState) add(kind chatKind, text string) *chatMessage {
	s.next++
	m := &chatMessage{id: s.next, kind: kind, text: text, done: kind != chatAnswer}
	s.messages = append(s.messages, m)
	return m
}

func (s *chatState) last() *chatMessage {
	if len(s.messages) == 0 {
		return nil
	}
	return s.messages[len(s.messages)-1]
}

// settle ends the answer that was coming.
func (s *chatState) settle() {
	for _, m := range s.messages {
		m.done = true
	}
	s.busy, s.progress = false, ""
	s.dismiss()
}

// answer gives the agent the answer to what it asked, if it asked.
func (s *chatState) answer(id string) {
	if s.ask != nil {
		s.ask.reply <- id
		s.ask = nil
	}
	if len(s.asks) > 0 {
		s.ask, s.asks = s.asks[0], s.asks[1:]
	}
}

// dismiss answers all of them with no.
func (s *chatState) dismiss() {
	for s.ask != nil {
		s.answer("")
	}
}

func (a *app) chatSend(text string) {
	s := &a.chat
	text = strings.TrimSpace(text)
	if _, ok := s.runtime(); text == "" || s.busy || !ok {
		return
	}
	s.add(chatMine, text)
	s.input, s.busy = "", true
	s.turn++
	s.list.ScrollToEnd()
	a.chatConnect(func(err error) {
		if err != nil {
			a.chatAnswered(err)
			return
		}
		run, session, ctx := s.run, s.session, s.ctx
		go func() {
			err := session.Prompt(ctx, text)
			a.post(func() {
				if s.run == run {
					a.chatAnswered(err)
				}
			})
		}()
	})
}

func (a *app) chatAnswered(err error) {
	s := &a.chat
	s.settle()
	switch {
	case err == nil:
	case errors.Is(err, agentchat.ErrLogin):
		a.chatDropSession()
		s.login = true
	default:
		log.Printf("chat: %v", err)
		s.add(chatError, chatErrorText(err))
	}
}

// chatConnect starts the agent unless it runs, then calls then.
func (a *app) chatConnect(then func(error)) {
	s := &a.chat
	rt, ok := s.runtime()
	if !ok {
		return
	}
	if s.session != nil {
		then(nil)
		return
	}
	s.then = append(s.then, then)
	if s.opening {
		return
	}
	s.opening, s.login, s.failed = true, false, ""
	s.progress = "正在启动 " + rt.Name + "…"
	s.ctx, s.stop = context.WithCancel(context.Background())
	run, ctx, picks := s.run, s.ctx, s.picks[rt.ID]
	on := func(fn func()) { // on the UI thread, unless another chat has begun
		a.post(func() {
			if s.run == run {
				fn()
			}
		})
	}
	start := s.start
	if start == nil {
		home := a.chatHome()
		start = func(ctx context.Context, rt agentchat.Runtime, h agentchat.Handler, progress func(string)) (chatAgent, error) {
			session, err := home.Open(ctx, rt, h, progress)
			if err != nil {
				return nil, err // and no nil session in an interface
			}
			return session, nil
		}
	}
	handler := a.chatHandler(ctx, on)
	go func() {
		session, err := start(ctx, rt, handler, func(what string) { on(func() { s.progress = what }) })
		var options []agentchat.Option
		if err == nil {
			options = chatPick(ctx, session, picks)
		}
		a.post(func() {
			if s.run != run {
				if err == nil {
					go session.Close()
				}
				return
			}
			s.opening, s.progress = false, ""
			switch {
			case err == nil:
				s.session = session
				if options != nil {
					s.options = options
				}
				go func() {
					<-session.Done()
					on(func() { // the next message starts another
						if s.session == session {
							s.session, s.failed = nil, "Agent 退出了"
						}
					})
				}()
			case errors.Is(err, agentchat.ErrLogin):
				s.login = true
			default:
				s.failed = chatErrorText(err)
			}
			waiting := s.then
			s.then = nil
			for _, then := range waiting {
				then(err)
			}
		})
	}()
}

func chatErrorText(err error) string {
	if e, ok := errors.AsType[agentchat.UserError](err); ok {
		return e.Error()
	}
	return "出错了：" + err.Error()
}

// chatPick puts what the user chose before into a new session: the model
// first, as the rest are choices of its. One no longer there is left alone.
func chatPick(ctx context.Context, session chatAgent, picks map[string]string) []agentchat.Option {
	ids := slices.SortedFunc(maps.Keys(picks), func(x, y string) int {
		if mx, my := strings.Contains(x, "model"), strings.Contains(y, "model"); mx != my {
			return onOff(mx, -1, 1)
		}
		return strings.Compare(x, y)
	})
	var options []agentchat.Option
	for _, id := range ids {
		if got, err := session.SetOption(ctx, id, picks[id]); err == nil {
			options = got
		}
	}
	return options
}

func (a *app) chatHandler(session context.Context, on func(func())) agentchat.Handler {
	s := &a.chat
	return agentchat.Handler{
		Text: func(text string) {
			on(func() {
				m := s.last()
				if m == nil || m.kind != chatAnswer || m.done {
					m = s.add(chatAnswer, "")
				}
				m.text += text
			})
		},
		Tool: func(t agentchat.Tool) {
			on(func() {
				i := slices.IndexFunc(s.messages, func(m *chatMessage) bool { return m.kind == chatTool && m.tool == t.ID })
				var m *chatMessage
				if i >= 0 {
					m = s.messages[i]
				} else {
					if last := s.last(); last != nil {
						last.done = true
					}
					m = s.add(chatTool, "")
					m.tool = t.ID
				}
				m.text, m.done, m.bad = t.Title, t.Done, t.Error
			})
		},
		Options: func(o []agentchat.Option) { on(func() { s.options = o }) },
		Ask: func(ctx context.Context, q agentchat.Question) string {
			ask := &chatQuestion{Question: q, reply: make(chan string, 1)}
			on(func() {
				if s.ask != nil { // one at a time
					s.asks = append(s.asks, ask)
					return
				}
				s.ask = ask
			})
			select {
			case <-session.Done(): // on drops what comes after it
				return ""
			case id := <-ask.reply:
				return id
			case <-ctx.Done():
				on(func() {
					if s.ask == ask {
						s.answer("")
					}
					s.asks = slices.DeleteFunc(s.asks, func(q *chatQuestion) bool { return q == ask })
				})
				return ""
			}
		},
	}
}

// chatStop ends the answer that is coming, and keeps the chat.
func (a *app) chatStop() {
	s := &a.chat
	if s.session == nil { // still opening
		a.chatDropSession()
		s.settle()
		return
	}
	s.dismiss()
	go s.session.Cancel()
	run, turn := s.run, s.turn
	time.AfterFunc(chatStopGrace, func() {
		a.post(func() {
			if s.run == run && s.turn == turn && s.busy {
				a.chatDropSession()
				s.settle()
				s.add(chatError, "Agent 没有停下来，已经把它关掉")
			}
		})
	})
}

// chatStopGrace is how long an agent has to stop by itself.
var chatStopGrace = 5 * time.Second

// chatDropSession ends the agent.
func (a *app) chatDropSession() {
	s := &a.chat
	s.run++
	s.dismiss()
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	if s.session != nil {
		go s.session.Close()
		s.session = nil
	}
	s.opening, s.setting, s.then, s.progress = false, false, nil, ""
}

// chatNew begins another chat.
func (a *app) chatNew() {
	a.chatDropSession()
	s := &a.chat
	s.settle()
	if s.signStop != nil { // a login goes on for this chat alone
		s.signStop()
		s.signing, s.signStop = false, nil
	}
	s.messages, s.login, s.failed, s.list = nil, false, "", ui.ListState{}
}

// chatKey is ⌘J, which does nothing under a page or a dialog.
func (a *app) chatKey() {
	if a.chatHasRoom() {
		a.toggleChat()
	}
}

// chatHide is 显示 AI 对话: off, no agent stays running either.
func (a *app) chatHide(hide bool) {
	a.chat.hidden = hide
	if hide {
		a.chatNew()
		a.chat.open = false
	}
}

// chatClose ends the agent as the window closes.
func (a *app) chatClose() {
	session := a.chat.session
	a.chat.session = nil
	a.chatDropSession()
	if a.chat.signStop != nil {
		a.chat.signStop()
	}
	if session != nil {
		session.Close()
	}
}

func (a *app) chatPickAgent(id string) {
	if rt, ok := a.chat.runtime(); ok && rt.ID == id {
		return
	}
	a.chatNew()
	a.chat.agent, a.chat.options = id, nil
}

// chatSetOption chooses value, one at a time, and keeps it for the chats to
// come once the agent has taken it.
func (a *app) chatSetOption(id, value string) {
	s := &a.chat
	rt, ok := s.runtime()
	if !ok || s.session == nil || s.setting {
		return
	}
	s.setting = true
	run, session := s.run, s.session
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		options, err := session.SetOption(ctx, id, value)
		a.post(func() {
			if s.run != run {
				return
			}
			s.setting = false
			if err != nil {
				log.Printf("chat: set %s: %v", id, err)
				a.toast = "没能切换"
				return
			}
			s.options = options
			// settings are compared with what was saved: maps of their own.
			picks, mine := maps.Clone(s.picks), maps.Clone(s.picks[rt.ID])
			if picks == nil {
				picks = map[string]map[string]string{}
			}
			if mine == nil {
				mine = map[string]string{}
			}
			mine[id] = value
			picks[rt.ID] = mine
			s.picks = picks
		})
	}()
}

func (a *app) chatLogin(rt agentchat.Runtime) {
	s := &a.chat
	if s.signing {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.signing, s.signStop = true, cancel
	login := a.chatHome().Login
	if s.signIn != nil {
		login = s.signIn
	}
	go func() {
		err := login(ctx, rt)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			s.signing, s.signStop = false, nil
			if err != nil {
				log.Printf("chat: login %s: %v", rt.ID, err)
				a.toast = "没有登录成功"
				return
			}
			s.login = false // the settings connect again
			// Ask again what the login stopped.
			if m := s.last(); m != nil && m.kind == chatMine && !s.busy {
				s.messages = s.messages[:len(s.messages)-1]
				a.chatSend(m.text)
			}
		})
	}()
}

// chatHasRoom is false over a page or a dialog.
func (a *app) chatHasRoom() bool {
	return !a.chat.hidden && !a.overlayOpen() && a.currentPage().dialog() == nil && (a.contentPage() == 0 || a.libraryPage())
}

// chatFloats reports whether the pill or the box shows: not on a page whose
// panel has the chat's tab. In 剧场 only what the capsule opens counts. The
// pill leaves the picture alone in 分屏, where ⌘J opens the chat.
func (a *app) chatFloats() bool {
	if !a.chatHasRoom() {
		return false
	}
	if open, _ := a.chatDock(); open != nil {
		return false
	}
	return a.chat.open || !a.theater && !a.clear && !a.split.on
}

// chatTabID is the chat's tab, beside those of each site's.
const chatTabID = 100

// chatDock is the panel of the watch page that shows, whether it is open and
// its tab; nil where the chat floats.
func (a *app) chatDock() (open *bool, tab *int) {
	switch {
	case a.contentPage() != 0 || a.bijouHomeOpen || a.chatInCapsule():
	case a.biliPlaying() && a.bili.player != nil:
		return &a.bili.player.drawerOpen, &a.bili.player.drawerTab
	case a.ytPlaying() && a.yt.player != nil:
		return &a.yt.player.drawerOpen, &a.yt.player.drawerTab
	}
	return nil, nil
}

// chatTab adds the chat's to a panel's tabs. The next video's panel opens at
// it as well while the chat is open.
func (a *app) chatTab(c *ui.Context, selected *int, tabs []watchTab) []watchTab {
	s := &a.chat
	if s.hidden {
		return tabs
	}
	if s.tabOf != selected {
		s.tabOf = selected
		if s.open {
			*selected = chatTabID
		}
	}
	return append(tabs, watchTab{
		id: chatTabID, label: "AI", gem: true, busy: s.busy && s.ask == nil,
		body: func(in panelInsets) { a.chatLook(); a.chatBody(c, in) },
		foot: func() { a.chatComposer(c, chatDocked) },
	})
}

func (a *app) chatView(c *ui.Context) {
	s := &a.chat
	stage := s.stage
	s.stage = chatStage{}
	if a.chatInCapsule() {
		a.chatCapsuleView(c, stage)
		return
	}
	s.capsule = chatCapsule{}
	if open, _ := a.chatDock(); open != nil && !*open {
		s.open = false // it closed with the panel
	}
	if !a.chatFloats() {
		return
	}
	w, h := c.Size()
	onHome := a.homeTab() != homeNone
	left := onOff(a.showsPlayer() || a.theater || onHome, 0, a.pageLeft()-16)
	right, bottom, alpha := float32(0), chatBottom, float32(1)
	if r := stage.bounds; r.W >= chatWidth+32 || !s.open && r.W > 0 {
		// Under the picture, off what is beside it; the pill of a picture
		// that reaches the bottom is on it, over its controls, and comes and
		// goes with them.
		left, right = r.X, w-r.X-r.W
		if !s.open && r.Y+r.H > h-chatBottom-chatPillH {
			bottom = h - r.Y - r.H + stage.bar + 8
			if !s.over && !s.busy {
				alpha = stage.alpha
			}
		}
	}
	if alpha <= 0.01 {
		return
	}
	if onHome {
		bottom = homeBottom
	}
	wrap := ui.Row(c.Key("chat")).Absolute().Left(left).Right(right).Bottom(bottom).ZIndex(45).
		Justify(ui.Center).PassThrough()
	wrap.Children(func() {
		if onHome && !s.open && s.ask == nil {
			// The gem of the rail beside a video, which the field grows from.
			b := railButton(c.Key("chat-gem"), watchTab{label: "AI 对话", gem: true, busy: s.busy}, false, railEnd).Role(ui.RoleButton)
			if s.grow = true; b.Clicked() {
				a.toggleChat()
			}
			return
		}
		if !s.open {
			a.chatPill(c, alpha)
			return
		}
		s.over = false
		a.chatBox(c, min(chatWidth, w-left-right-32), max(chatLeastH, min(chatHeight, h-topBarHeight-chatBottom-24)))
	})
}

// chatPill opens the chat where it floats. It is what the field grows from.
func (a *app) chatPill(c *ui.Context, alpha float32) {
	s := &a.chat
	ui.Box(c.Key("chat-pill-at")).Opacity(alpha).Children(func() {
		b := ui.ButtonBase(c.Key("chat-pill")).Row().Height(chatPillH).PaddingX(16).Gap(8).Radius(chatPillH / 2).
			AlignItems(ui.Center).FocusRing(true).Label(tl("AI 对话")).Tooltip(tl("AI 对话（" + chatKeyName + "）"))
		floating(c, b, a.chatOnPicture())
		s.over = b.Hovered()
		b.Children(func() {
			gem(c, iconMD, b.Hovered() || s.ask != nil, s.busy && s.ask == nil)
			text := a.chatIdeas()[0]
			switch {
			case s.ask != nil:
				text = "AI 在等你确认"
			case s.busy:
				text = "正在回答…"
			case len(s.messages) > 0:
				text = "继续对话"
			}
			ui.Text(c, tl(text)).FontSize(13.5).FontWeight(500).TextColor(onOff(b.Hovered(), pal.strong, pal.text)).SingleLine()
		})
		if b.Clicked() {
			a.toggleChat()
		}
	})
}

// chatOnPicture reports whether the chat floats over a player, whose picture
// glass shows nothing of.
func (a *app) chatOnPicture() bool { return a.chatFloats() && a.showsPlayer() && !a.bijouHomeOpen }

// chatBox is the chat where it floats: its field, on one line until there are
// messages, which a sheet over it has.
func (a *app) chatBox(c *ui.Context, w, h float32) {
	s := &a.chat
	_, ok := s.runtime()
	none := s.looked && !ok
	if a.chatAtStart() && !none {
		w = min(chatLineW, w)
	}
	box := ui.Column(c.Key("chat-box")).MaxHeight(h).Gap(10).AlignItems(ui.Stretch).PassThrough().Label(tl("AI 对话"))
	if s.grow {
		box.Jump("w", watchRailW)
		s.grow = false
	} else if a.homeTab() == homeNone {
		box.Transition(ui.ElementTransition{Animation: &snappy, Enter: &ui.Motion{Y: 14, Scale: 0.97}})
	}
	box.Width(box.AnimateTo("w", w, snappy))
	box.Children(func() {
		if len(s.messages) > 0 || none {
			sheet := ui.Column(c.Key("chat-sheet")).MinHeight(0).Radius(panelRadius).Clip().AlignItems(ui.Stretch)
			if len(s.messages) > 0 {
				box.Height(h)
				sheet.Grow(1)
			}
			floating(c, sheet, true).Children(func() {
				a.chatBody(c, panelInsets{top: 18, bottom: 18})
				if none { // no field, whose button closes it
					a.chatCloseButton(c).Absolute().Top(islandPad).Right(islandPad)
				}
			})
		}
		a.chatComposer(c, chatFloating)
	})
}

// chatBody is what was said, or what there is to say.
func (a *app) chatBody(c *ui.Context, in panelInsets) {
	s := &a.chat
	_, ok := s.runtime()
	switch {
	case !s.looked:
		panelBlank(c, in, "正在查找这台电脑上的 Agent…", "", true)
	case !ok:
		panelBlank(c, in, "没有找到 Agent", "装好 Codex、Claude Code 或 OpenCode 中的一个，就能在这里对话", false)
	case len(s.messages) == 0:
		ui.Column(c.Key("chat-empty")).Grow(1).MinHeight(0).Padding(in.top, 16, in.bottom, 16).Gap(8).Center().Children(func() {
			gem(c, iconDock, true, false)
			ui.Text(c, tl("想知道什么？")).FontSize(17).FontWeight(650).TextColor(pal.strong).Margin(4, 0, 10, 0)
			ideas := a.chatIdeas()
			if a.chatOffersIdea() {
				ideas = ideas[1:] // the field already offers the first
			}
			for _, idea := range ideas {
				if panelPill(c.Key(idea), idea, true).Clicked() {
					s.focus = true
					a.chatSend(tl(idea))
				}
			}
		})
	default:
		ui.Row(c.Key("chat-heading")).Padding(in.top, 16, 0, 16).Gap(4).Center().Children(func() {
			ui.Text(c, tl("想知道什么？")).FontSize(14).FontWeight(600).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
			if quietButton(c.Key("chat-new"), iconCompose, "新对话", "", pal.muted).Height(roundSize).Tooltip(tl("新对话")).Clicked() {
				a.chatNew()
				s.focus = true
			}
		})
		in.top = 8
		if len(s.messages) > 0 {
			a.chatMessages(c, in)
		}
	}
}

// chatSettingsRows are 设置 → AI 对话: whether it shows, who answers, and the
// agent's own choices, which it tells once it runs.
func (a *app) chatSettingsRows(c *ui.Context, row func(string, string, func())) {
	s := &a.chat
	row("显示 AI 对话", "播放页右侧的「AI」标签和其他页面底部的对话框，用这台电脑上的 Codex、Claude Code 或 OpenCode 回答（"+chatKeyName+"）", func() {
		on := !s.hidden
		if ui.Switch(c.Key("chatShown"), &on).Label(tl("显示 AI 对话开关")).Changed() {
			a.chatHide(!on)
		}
	})
	if s.hidden {
		return
	}
	a.chatLook()
	rt, ok := s.runtime()
	if !ok {
		row("Agent", onOff(s.looked, "装好 Codex、Claude Code 或 OpenCode 中的一个，就能在这里对话", "正在查找这台电脑上的 Agent…"), func() {})
		return
	}
	row("Agent", "换 Agent 会开始新对话", func() {
		names := make([]string, len(s.found))
		for i, f := range s.found {
			names[i] = f.Name
		}
		pick := rt.Name
		if trSelect(c.Key("chat-agent"), &pick, names).Label(tl("选择 Agent")).Changed() {
			a.chatPickAgent(s.found[slices.Index(names, pick)].ID)
		}
	})
	rt, _ = s.runtime()
	switch {
	case s.login:
		row(rt.Name+" 没有登录", chatLoginDetail(rt), func() { a.chatLoginButton(c, rt) })
	case s.failed != "":
		row("没能启动 "+rt.Name, s.failed, func() {
			if ui.Button(c.Key("chat-retry"), tl("重试")).Clicked() {
				a.chatConnect(func(error) {})
			}
		})
	case s.session == nil && !s.opening:
		a.chatConnect(func(error) {})
	}
	if len(s.options) == 0 && s.opening {
		row("模型", s.progress, func() { ui.Spinner(c).Size(iconSM, iconSM) })
	}
	for _, o := range s.options {
		row(chatOptionName(o), "", func() { a.chatOption(c, o) })
	}
}

// chatOptionName names the agents' choices, each in its own words, alike.
func chatOptionName(o agentchat.Option) string {
	switch name := strings.ToLower(o.Name); {
	case strings.Contains(name, "model"):
		return "模型"
	case strings.Contains(name, "effort") || strings.Contains(name, "reasoning") || strings.Contains(name, "thought") || strings.Contains(name, "thinking"):
		return "思考强度"
	}
	return o.Name
}

func (a *app) chatOption(c *ui.Context, o agentchat.Option) {
	names, now := make([]string, len(o.Choices)), ""
	for i, choice := range o.Choices {
		names[i] = choice.Name
		if choice.Value == o.Value {
			now = choice.Name
		}
	}
	if trSelect(c.Key("chat-option:"+o.ID), &now, names).Label(tl(chatOptionName(o))).MaxWidth(260).Disabled(a.chat.setting || a.chat.session == nil).Changed() {
		if i := slices.Index(names, now); i >= 0 {
			a.chatSetOption(o.ID, o.Choices[i].Value)
		}
	}
}

// chatIdeas are a few questions to begin with, the likeliest first.
func (a *app) chatIdeas() []string {
	switch {
	case !a.showsPlayer() || a.bijouHomeOpen:
		return []string{"我最近在看什么？", "从我的收藏里挑一个现在看"}
	case a.biliLivePlaying():
		return []string{"刚才说的是什么意思？", "看看现在的画面"}
	}
	return []string{"总结这个视频", "刚才说的是什么意思？", "看看现在的画面"}
}

func (a *app) chatMessages(c *ui.Context, in panelInsets) {
	s := &a.chat
	s.list.Key = func(i int) any {
		if i == len(s.messages) {
			return 0
		}
		return s.messages[i].id
	}
	s.list.FollowEnd = true
	s.list.FollowAnimation = &ui.Smooth
	a.chatMarkdown(13.5)
	count := len(s.messages)
	waiting := s.busy && s.ask == nil && (s.last().kind != chatAnswer || s.last().done)
	in.list(ui.List(c.Key("chat-list"), &s.list, count+onOff(waiting, 1, 0), func(i int) {
		if i == count {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				gem(c, iconSM, false, true)
				ui.Text(c, tl(onOff(s.progress != "", s.progress, "正在回答…"))).Role(ui.RoleStatus).FontSize(13).TextColor(pal.muted).SingleLine()
			})
			return
		}
		a.chatMessageView(c, s.messages[i])
	}), 18).Gap(12).Justify(ui.End)
}

// chatMarkdown has the answers drawn from now on in the page's colors.
func (a *app) chatMarkdown(size float32) {
	s := &a.chat
	s.md.Theme = &markdown.Theme{
		FontSize: size, Text: pal.text, Muted: pal.muted, Strong: pal.strong, Link: pal.accent,
		CodeBackground: pal.pillBg, CodeBlockBackground: pal.pillBg, CodeBlockBorder: pal.hover,
		Rule: pal.hairline, TableBorder: pal.hairline, QuoteBar: pal.accent.Alpha(0.5), QuoteText: pal.muted,
	}
	s.md.OnLink = a.chatLink
}

// chatLink opens a link of an answer's: a video's in Bijou.
func (a *app) chatLink(url string) {
	switch {
	case strings.HasPrefix(url, "bijou://"):
		a.openAppLink(url)
	case ui.SafeToOpen(url) && a.win != nil:
		if err := mygo.Shell.OpenExternal(url); err != nil {
			a.toast = "打不开这个链接"
		}
	}
}

func (a *app) chatMessageView(c *ui.Context, m *chatMessage) {
	switch m.kind {
	case chatMine:
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			rawText(c, m.text).Selectable().FontSize(13.5).TextColor(pal.strong).Padding(8, 14).Radius(18).
				Background(pal.press).MaxWidth(400)
		})
	case chatAnswer:
		ui.Column(c).Children(func() {
			if m.done {
				markdown.View(c, m.text, &a.chat.md)
			} else {
				markdown.Stream(c, m.text, &a.chat.md)
			}
		})
	case chatTool:
		icon := onOff(m.bad, iconClose, iconCheck)
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			if m.done {
				ui.Icon(c, icon).Size(iconXS, iconXS).TextColor(pal.faint)
			} else {
				ui.Spinner(c).Size(iconXS, iconXS)
			}
			rawText(c, m.text).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(rawStr(m.text))
		})
	case chatError:
		ui.Text(c, tl(m.text)).Selectable().FontSize(12.5).TextColor(pal.text).Padding(8, 14).Radius(14).Background(pal.pillBg)
	}
}

func (a *app) chatLoginButton(c *ui.Context, rt agentchat.Runtime) {
	if rt.LoginHint() != "" {
		return
	}
	if chatAnswerButton(c.Key("chat-login-button"), tl(onOff(a.chat.signing, "在浏览器里登录…", "登录")), true).Disabled(a.chat.signing).Clicked() {
		a.chatLogin(rt)
	}
}

// chatPlainAnswers are the agents' names for just yes and just no, which the
// buttons say in the app's words. Any other says what it allows, and shows
// as the agent has it.
var chatPlainAnswers = []string{
	"yes", "allow", "yes, proceed", "yes, just this once", "allow once",
	"no", "reject", "cancel", "deny", "no, continue without running it", "no, continue without permissions",
}

func (a *app) chatAskCard(c *ui.Context, q *chatQuestion) {
	answer := func(id string) {
		if a.chat.ask == q {
			a.chat.answer(id)
		}
	}
	var yes, no *agentchat.Answer
	var others []agentchat.Answer
	for i := range q.Answers {
		an := &q.Answers[i]
		plain := !an.Keep && slices.Contains(chatPlainAnswers, strings.ToLower(an.Name))
		switch {
		case plain && an.Allow && yes == nil:
			yes = an
		case plain && !an.Allow && no == nil:
			no = an
		default:
			others = append(others, *an)
		}
	}
	ui.Column(c.Key("chat-ask")).Padding(8, 8, 2, 10).Gap(8).Shrink(0).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, tl("允许这个操作吗？")).FontSize(14).FontWeight(650).TextColor(pal.strong)
		if q.Title != "" && q.Title != q.Detail {
			rawText(c, q.Title).FontSize(12.5).TextColor(pal.text).MaxLines(3).Tooltip(rawStr(q.Title))
		}
		if q.Detail != "" {
			// All of it, as what is out of sight would be allowed too.
			ui.Scroll(c.Key("chat-ask-detail")).MaxHeight(132).Padding(8, 10).Radius(12).Background(pal.pillBg).Label(tl("操作内容")).Children(func() {
				rawText(c, q.Detail).FontSize(12).TextColor(pal.text).Selectable()
			})
		}
		ui.Row(c.Key("answers")).Gap(8).Children(func() {
			if chatAnswerButton(c.Key("拒绝"), tl("拒绝"), false).Grow(1).Basis(0).Clicked() {
				if no != nil {
					answer(no.ID)
				} else {
					answer("")
				}
			}
			ui.Row(c.Key("allow")).Grow(1).Basis(0).Gap(2).Children(func() {
				if yes != nil {
					b := chatAnswerButton(c.Key("允许"), tl("允许"), true).Grow(1)
					if len(others) > 0 {
						b.Radius(17, 5, 5, 17)
					}
					if b.Clicked() {
						answer(yes.ID)
					}
				}
				if len(others) > 0 {
					a.chatMoreAnswers(c, yes != nil, others, answer)
				}
			})
		})
	})
}

// chatMoreAnswers are the agent's other answers, as those that allow more than
// this once, in a menu of 允许's.
func (a *app) chatMoreAnswers(c *ui.Context, beside bool, answers []agentchat.Answer, answer func(id string)) {
	more := ui.ButtonBase(c.Key("more")).Height(34).Center().FocusRing(true).Label(tl("更多选项")).Tooltip(tl("更多选项"))
	if beside {
		more.Width(34).Radius(5, 17, 17, 5)
	} else {
		more.Grow(1).Radius(17)
	}
	more.Background(bijouHoverColor(more, pal.ink(more.Hovered()))).Children(func() {
		if !beside {
			ui.Text(c, tl("更多选项")).FontSize(13).FontWeight(500).TextColor(pal.bg)
		}
		ui.Icon(c, iconChevronUp).Size(iconSM, iconSM).TextColor(pal.bg)
	})
	open := ui.Local(more, "open", func() bool { return false })
	if more.Clicked() {
		*open = !*open
	}
	ui.PopoverBase(c.Key("answers-menu"), more, open, func(panel ui.Element) {
		panel.AttachTo(more, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Padding(5).Gap(2).Width(280).Radius(16).
			AlignItems(ui.Stretch).Role(ui.RoleMenu).FocusGroup(ui.Vertical).
			Transition(ui.ElementTransition{Animation: &snappy, Enter: &ui.Motion{Scale: 0.96, Y: 4}, Exit: &ui.Motion{Scale: 0.98}})
		floating(c, panel, true).Children(func() {
			for _, an := range answers { // whole, as it says what it allows
				b := ui.ButtonBase(c.Key(an.ID)).Role(ui.RoleMenuItem).MinHeight(32).Padding(7, 11).Radius(11).AlignItems(ui.Center).Justify(ui.Start).Label(rawStr(an.Name))
				if b.Hovered() || b.FocusVisible() {
					b.Background(pal.press)
				}
				b.Children(func() { rawText(c, an.Name).FontSize(12.5).TextColor(pal.text).Shrink(1).MinWidth(0) })
				if b.Clicked() {
					*open = false
					answer(an.ID)
				}
			}
		})
	})
}

func chatAnswerButton(c *ui.Context, label string, primary bool) ui.Element {
	b := ui.ButtonBase(c).MinHeight(34).Padding(7, 14).Radius(17).Center().FocusRing(true).Label(rawStr(label))
	bg := onOff(primary, pal.ink(b.Hovered()), onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg))
	return b.Background(bijouHoverColor(b, bg)).Children(func() {
		rawText(c, label).FontSize(13).FontWeight(500).TextColor(onOff(primary, pal.bg, pal.text)).TextAlign(ui.Center).Shrink(1).MinWidth(0)
	})
}

// chatPlace is where the chat's field shows.
type chatPlace uint8

const (
	chatDocked   chatPlace = iota // in its tab
	chatFloating                  // on other pages
)

// chatComposer is the chat's island: the field, or in its place what the agent
// waits for.
func (a *app) chatComposer(c *ui.Context, at chatPlace) {
	s := &a.chat
	rt, ok := s.runtime()
	if s.looked && !ok {
		return
	}
	if s.ask != nil {
		island(c, "chat-composer", a.chatOnPicture()).Children(func() { a.chatAskCard(c, s.ask) })
		return
	}
	v := composer{
		key: "chat-composer", hint: "问点什么…", label: "AI 对话输入框", send: "发送",
		draft: &s.input, field: &s.field, focus: &s.focus, solid: a.chatOnPicture(),
		subtleFocus: true, submit: func() { a.chatSend(s.input) },
	}
	if a.chatOffersIdea() {
		v.idea = a.chatIdeas()[0]
		v.submit = func() { a.chatSend(cmp.Or(s.input, tl(v.idea))) }
	}
	if at == chatFloating && a.chatAtStart() {
		v.lead = func() { gem(c, iconMD, c.Focused(s.field), false) }
		v.inline = func() { a.chatInline(c) }
	} else {
		if s.login || !a.agent.read {
			needs := island(c, "chat-needs", v.solid)
			if at == chatDocked {
				needs.Margin(0, 0, 8, 0)
			}
			needs.Children(func() { a.chatNeeds(c, rt) })
		}
		if at == chatFloating {
			v.inline = func() { a.chatCloseButton(c) }
		}
	}
	if s.busy {
		v.stop = a.chatStop
	}
	v.draw(c)
}

// chatNeeds is what the agent lacks to answer: a login, or leave to read.
func (a *app) chatNeeds(c *ui.Context, rt agentchat.Runtime) {
	need := func(key, title, detail string, button func()) {
		ui.Row(c.Key(key)).Padding(6, 4, 6, 10).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(pal.strong)
				ui.Text(c, tl(detail)).FontSize(12).TextColor(pal.muted).MaxLines(4)
			})
			button()
		})
	}
	switch {
	case a.chat.login:
		need("chat-login", rt.Name+" 没有登录", chatLoginDetail(rt), func() { a.chatLoginButton(c, rt) })
	case !a.agent.read:
		need("chat-read", "AI 还看不到你在看什么", "可读取播放内容、字幕、历史和收藏", func() {
			if chatAnswerButton(c.Key("chat-allow-read"), tl("允许读取"), true).Clicked() {
				a.agent.read = true
			}
		})
	}
}

func (a *app) chatAtStart() bool { return len(a.chat.messages) == 0 && !a.chat.login }

// Only offer an empty-field submission if the agent can read its context.
func (a *app) chatOffersIdea() bool { return a.chatAtStart() && a.agent.read }

// chatInline is what the field has beside it on one line: until something is
// written, leave to read if it lacks it.
func (a *app) chatInline(c *ui.Context) {
	if !a.agent.read && a.chat.input == "" &&
		panelPill(c.Key("chat-allow-read"), "允许读取", false).Shrink(0).Tooltip(tl("可读取播放内容、字幕、历史和收藏")).Clicked() {
		a.agent.read = true
		a.chat.focus = true
	}
	a.chatCloseButton(c)
}

func chatLoginDetail(rt agentchat.Runtime) string {
	return cmp.Or(rt.LoginHint(), "登录只给 Bijou 用，不影响你自己的设置")
}

func (a *app) chatCloseButton(c *ui.Context) ui.Element {
	return quietButton(c.Key("chat-close"), iconChevronDown, "收起", "", pal.muted).Height(roundSize).Tooltip(tl("收起")).OnClick(a.toggleChat)
}
