package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// chatCapsule is the chat over a video that fills the window: its gem at the
// top right, in the black over the picture where there is some, which opens
// into the field, says that it is at work, and into the answer, which folds
// away after a while and comes back under the pointer. It is never glass, as
// that shows nothing of a native picture.
type chatCapsule struct {
	on         bool // it was there in the last frame
	shown      int  // the last answer to have been put up
	until      time.Time
	readyUntil time.Time // keep the gem visible after cancel or stop
}

const (
	chatCapsuleH    float32 = 40
	chatCapsuleEdge float32 = 1.5
	chatCapsuleStay         = 7 * time.Second // of an answer, longer under the pointer
)

type capsulePhase uint8

const (
	capsuleIdle      capsulePhase = iota
	capsuleFolded                 // there is an answer to look back at
	capsuleTyping                 // in the field
	capsuleThinking               // no words yet
	capsuleAnswering              // an answer, whole or on its way
	capsuleAsking                 // the agent waits for leave, or lacks a login
)

var chatCapsuleFill = ui.Hex("#1d1f25")

// chatInCapsule reports whether the chat is a capsule: over a video that fills
// the window without a panel beside it that has the chat's tab.
func (a *app) chatInCapsule() bool {
	if !a.theater || !a.immersed() {
		return false
	}
	if a.fullScreen() {
		return true
	}
	switch {
	case a.biliPlaying() && a.bili.player != nil:
		return !a.bili.player.drawerOpen
	case a.ytPlaying() && a.yt.player != nil:
		return !a.yt.player.drawerOpen
	}
	return true
}

// lastAnswer is what the agent said last to the last question, or what went
// wrong, nil before it has.
func (s *chatState) lastAnswer() *chatMessage {
	for _, m := range slices.Backward(s.messages) {
		switch m.Kind {
		case chatAnswer, chatError:
			if strings.TrimSpace(m.Text) != "" {
				return m
			}
		case chatMine:
			return nil
		}
	}
	return nil
}

func (a *app) capsulePhase(now time.Time, over bool) capsulePhase {
	s := &a.chat
	answer := s.lastAnswer()
	switch {
	case s.ask != nil || s.login:
		return capsuleAsking
	case s.busy && answer != nil && s.last() == answer:
		return capsuleAnswering
	case s.busy:
		return capsuleThinking
	case s.open:
		return capsuleTyping
	case answer == nil:
		return capsuleIdle
	case over || now.Before(s.capsule.until):
		return capsuleAnswering
	}
	return capsuleFolded
}

func (a *app) chatCapsuleView(c *ui.Context, stage chatStage) {
	s := &a.chat
	if !a.chatHasRoom() || a.pipOn {
		return
	}
	now := c.Now()
	if !s.capsule.on { // the window was just filled: only what goes on stays
		s.capsule = chatCapsule{on: true}
		s.open = false
		if m := s.lastAnswer(); m != nil {
			s.capsule.shown = m.id
		}
	}
	if m := s.lastAnswer(); m != nil && m.done && !s.busy && m.id != s.capsule.shown {
		s.capsule.shown, s.capsule.until = m.id, now.Add(chatCapsuleStay)
	}
	if s.looked && s.messages == nil {
		s.capsule.until = time.Time{}
	}

	w, h := c.Size()
	_, right := a.windowButtonsInset(c, 20)
	if r := stage.bounds; r.W > 0 {
		right = max(right, w-r.X-r.W+20) // off a panel beside the picture
	}
	shell := ui.Box(c.Key("chat-capsule")).Absolute().Top(10).Right(right).Radius(chatCapsuleH/2 + chatCapsuleEdge).Padding(chatCapsuleEdge).ZIndex(45).Label(tl("AI 对话"))
	over := shell.Hovered()
	phase := a.capsulePhase(now, over)
	if phase == capsuleAnswering && !s.busy {
		if over && now.Before(s.capsule.until) {
			s.capsule.until = now.Add(max(2*time.Second, s.capsule.until.Sub(now))) // it is being read
		}
		if left := s.capsule.until.Sub(now); left > 0 {
			c.After(left)
		}
	}
	quiet := phase == capsuleIdle || phase == capsuleFolded
	if quiet {
		// On the picture it comes and goes with the controls.
		alpha := stage.alpha
		if stage.top >= chatCapsuleH+10 && !a.clear || over {
			alpha = 1
		}
		if left := s.capsule.readyUntil.Sub(now); left > 0 {
			alpha = 1
			c.After(left)
		}
		if alpha <= 0.01 {
			return
		}
		shell.Opacity(alpha)
	}

	_, ok := s.runtime()
	none := s.looked && !ok
	room := min(w-right-20, 446)
	if stage.bounds.W > 0 {
		room = min(room, stage.bounds.W-40)
	}
	controls := chatCapsuleH
	if s.busy {
		controls += chatCapsuleH // a separate stop button beside the progress indicator
	}
	width := map[capsulePhase]float32{capsuleTyping: 320, capsuleAnswering: 446, capsuleAsking: 446}[phase]
	status := onOff(s.progress != "", s.progress, "正在看…")
	var transcript string
	if phase == capsuleThinking {
		if m := s.last(); m != nil && m.Kind == chatTool && !m.done {
			status = m.Text
		}
		// Keep the voice confirmation in place through intermediate tool calls.
		for _, m := range slices.Backward(s.messages) {
			if m.Kind == chatMine {
				if m.spoken {
					status, transcript = "思考中…", m.Text
				}
				break
			}
		}
		if s.stopping != nil {
			status, transcript = "发送中…", ""
		}
		textW, _ := c.MeasureText(0, ui.Span{Text: tl(status), Size: 14.5})
		width = controls + 40 + textW
		if transcript != "" {
			width += iconSM + 8
		}
	}
	if phase == capsuleTyping {
		switch {
		case s.voice != nil:
			width = onOff[float32](s.voice.stop != nil, 310, 204)
		case none || !a.agent.read && s.input == "":
			width = 400
		}
	}
	width = max(chatCapsuleH+2*chatCapsuleEdge, min(width, room))
	shown := shell.AnimateTo("w", width, snappy)
	shell.Width(shown)
	switch phase {
	case capsuleTyping, capsuleThinking:
		shell.LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: ui.Hex("#5b8def"), At: 0}, {Color: ui.Hex("#8f7bf0"), At: 0.5}, {Color: ui.Hex("#e27bc8"), At: 1}}})
	case capsuleAnswering, capsuleAsking:
		shell.Background(ui.RGB(78, 80, 86)).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.35))
	}

	content := max(0, width-2*chatCapsuleEdge-controls)
	shell.Children(func() {
		box := ui.Row(c.Key("inside")).FillWidth().MinHeight(chatCapsuleH).Radius(chatCapsuleH / 2).Clip().AlignItems(ui.Center).Justify(ui.End)
		if !quiet {
			box.Background(chatCapsuleFill).HandleInput(func(ev ui.InputEvent) bool { // Leave clicks to the field and its buttons.
				return ev.Kind == ui.InputScroll
			})
		}
		box.Children(func() {
			ui.Row(c.Key("content")).Width(max(0, shown-2*chatCapsuleEdge-controls)).Shrink(0).Clip().AlignItems(ui.Start).Children(func() {
				// As wide as it will be, so that nothing wraps on the way.
				line := func(key string) ui.Element {
					return ui.Row(c.Key(key)).Width(content).Height(chatCapsuleH).Shrink(0).Padding(0, 0, 0, 18).Gap(8).AlignItems(ui.Center)
				}
				switch phase {
				case capsuleTyping:
					line("typing").Children(func() { a.chatCapsuleField(c, none) })
				case capsuleThinking:
					line("thinking").Children(func() {
						if transcript != "" {
							ui.Icon(c, iconCheck).Size(iconSM, iconSM).TextColor(vid.text).Label(tl("已发送"))
						}
						label := ui.Text(c, tl(status)).Role(ui.RoleStatus).FontSize(14.5).TextColor(vid.text).SingleLine().Shrink(1).MinWidth(0)
						if transcript != "" {
							label.Tooltip(rawStr(transcript))
						}
					})
				case capsuleAnswering:
					a.chatCapsuleAnswer(c, s.lastAnswer(), content, h)
				case capsuleAsking:
					ui.Column(c.Key("asking")).Width(content).Shrink(0).Padding(6, 0, 10, 8).AlignItems(ui.Stretch).Children(func() {
						if s.ask != nil {
							a.chatAskCard(c, s.ask)
						} else if rt, ok := s.runtime(); ok {
							a.chatNeeds(c, rt)
						}
					})
				}
			})
			if s.busy && roundButton(c.Key("stop-answer"), iconStop, "停止回答", false, true).MarginX((chatCapsuleH-roundSize)/2).Clicked() {
				a.chatStop()
				s.capsule.readyUntil = now.Add(chatCapsuleStay)
			}
			a.chatCapsuleGem(c, phase, over)
		})
	})
}

// Keep the same target for speaking, sending, and asking a follow-up.
func (a *app) chatCapsuleGem(c *ui.Context, phase capsulePhase, over bool) {
	s := &a.chat
	// Repeated clicks in the send position must never cancel a turn.
	if s.busy || s.voice != nil && s.voice.stop == nil {
		ui.Box(c.Key("progress")).Size(chatCapsuleH, chatCapsuleH).Shrink(0).Center().
			HandleInput(func(ev ui.InputEvent) bool {
				return ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerUp
			}).Children(func() {
			ui.Spinner(c).Size(iconMD, iconMD).TextColor(white).PassThrough()
		})
		return
	}
	voice := voiceSupported && a.aiSub.cfg.BaseURL != "" && (!s.looked || len(s.found) > 0)
	label := "AI 对话"
	switch {
	case s.voice != nil:
		label = "结束录音并发送"
	case phase == capsuleTyping || phase == capsuleAsking:
		label = "收起"
	case voice:
		label = "按下录音，再按发送"
	}
	b := ui.ButtonBase(c.Key("gem-button")).Size(chatCapsuleH, chatCapsuleH).Radius(chatCapsuleH / 2).Center().Shrink(0).FocusRing(true).Label(tl(label))
	if voice && phase != capsuleAsking && phase != capsuleTyping {
		b.Tooltip(tl(label))
	} else if phase == capsuleIdle || phase == capsuleFolded {
		b.Tooltip(tl("AI 对话（" + chatKeyName + "）"))
	}
	hot := over || b.FocusVisible()
	b.Opacity(b.AnimateTo("lit", onOff[float32](phase == capsuleIdle && !hot, 0.6, 1), snappy))
	b.Children(func() {
		if s.voice != nil {
			ui.Box(c).Size(30, 30).Radius(15).Background(ui.Hex("#fa586b")).Center().Children(func() { ui.Icon(c, iconSend).Size(iconMD, iconMD).TextColor(white) })
		} else {
			gem(c, iconDock, hot || phase == capsuleTyping, false)
		}
	})
	if !b.Clicked() {
		return
	}
	switch {
	case s.voice != nil:
		s.voice.finishCapture()
	case phase == capsuleAsking:
		s.login = false
	case voice && phase != capsuleTyping:
		a.chatLook()
		a.startVoice(true)
	default:
		a.toggleChat()
	}
}

func (a *app) chatCapsuleField(c *ui.Context, none bool) {
	s := &a.chat
	if s.voice != nil {
		a.voiceControls(c)
		return
	}
	if none {
		ui.Text(c, tl("没有找到 Agent")).FontSize(14.5).TextColor(vid.text).SingleLine().Tooltip(tl("装好 Codex、Claude Code 或 OpenCode 中的一个，就能在这里对话"))
		return
	}
	in := ui.TextInputBase(c.Key("field"), &s.input).Bind(&s.field).Grow(1).Shrink(1).MinWidth(0).Height(36).FontSize(15).TextColor(white).FocusRing(false).
		Placeholder(tl("问点什么，回车发送")).PlaceholderColor(ui.Hex("#b4bac5")).Label(tl("AI 对话输入框"))
	if s.focus {
		s.focus = false
		in.Focus()
	}
	if !a.agent.read && s.input == "" && panelPill(c.Key("chat-allow-read"), "允许读取", false).Shrink(0).Tooltip(tl("可读取播放内容、字幕、历史和收藏")).Clicked() {
		a.agent.read, s.focus = true, true
	}
	if in.Submitted() && strings.TrimSpace(s.input) != "" && !s.busy {
		if _, ok := s.runtime(); ok {
			s.open = false
			a.chatSend(s.input)
		}
	}
}

func (a *app) chatCapsuleAnswer(c *ui.Context, m *chatMessage, w, winH float32) {
	if m == nil {
		return
	}
	ui.Scroll(c.Key("answer")).Width(w).MaxHeight(max(120, winH*0.5)).Shrink(0).Padding(13, 6, 13, 20).AlignItems(ui.Stretch).Children(func() {
		if m.Kind == chatError {
			ui.Text(c, tl(m.Text)).FontSize(14.5).LineHeight(1.55).TextColor(vid.text).Selectable()
			return
		}
		a.chatMarkdown(14.5)
		if m.done {
			markdown.View(c, m.Text, &a.chat.md)
		} else {
			markdown.Stream(c, m.Text, &a.chat.md)
		}
	})
}
