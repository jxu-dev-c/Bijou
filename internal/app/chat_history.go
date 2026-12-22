package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// The transcript can be read without starting an agent. Only that agent can
// resume its session, so the same video has one file per runtime.
type chatHistory struct {
	Session  string
	Draft    string
	Messages []*chatMessage
}

func (v chatVideo) key() string {
	switch {
	case v.youtube != "":
		return "yt:" + v.youtube
	case v.room != 0:
		return biliLiveID(v.room)
	case v.episode != 0:
		return biliEpisodeID(v.episode)
	case v.season != 0:
		return biliSeasonID(v.season)
	case v.bvid != "":
		return fmt.Sprintf("bili:%s:%d", v.bvid, v.part)
	}
	return ""
}

func (a *app) chatHistoryDir() string {
	return filepath.Join(filepath.Dir(a.settingsFile), "agent", "history")
}

// Called after selecting a page and after changing agents. Read at most
// once per switch, and never use an unresolved video's ID for the home chat.
func (a *app) restoreChat() {
	s := a.chat.chatThread
	if s == nil || s.file != "" || a.chat.hidden || a.settingsFile == "" {
		return
	}
	rt, ok := a.chat.runtime()
	if !ok {
		return
	}
	key := "home"
	if s == &a.chat.player {
		key = a.chat.video.key()
		if key == "" {
			return
		}
	}
	s.file = filepath.Join(a.chatHistoryDir(), fmt.Sprintf("%s-%x.json", rt.ID, sha256.Sum256([]byte(key))))
	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var h chatHistory
	if err == nil {
		err = json.Unmarshal(data, &h)
	}
	if err != nil {
		log.Printf("chat: read history: %v", err)
		a.toast = "无法读取对话记录"
		return
	}
	for _, m := range h.Messages {
		if m == nil || m.Kind > chatError {
			a.toast = "无法读取对话记录"
			return
		}
		s.next++
		m.id, m.done = s.next, true
		for i, step := range m.Steps {
			if step == nil || (step.Kind != chatTool && step.Kind != chatAnswer) {
				a.toast = "无法读取对话记录"
				return
			}
			step.id, step.done = i+1, true
		}
	}
	s.sessionID, s.savedDraft, s.messages = h.Session, h.Draft, h.Messages
	if s.input == "" {
		s.input = h.Draft
	}
	s.list.ScrollToEnd()
}

// Only write when putting a conversation away, never on each streaming update.
func (a *app) putAwayChat(s *chatThread) {
	if s.file != "" && (s.turn > 0 || s.input != s.savedDraft) {
		s.settle()
		h := chatHistory{Draft: s.input, Messages: s.messages}
		if len(s.messages) > 0 {
			h.Session = s.sessionID
		}
		data, err := json.Marshal(h)
		if err == nil {
			err = hub.WriteAtomic(s.file, data)
		}
		if err != nil {
			log.Printf("chat: save history: %v", err)
			a.toast = "无法保存对话记录"
		}
	}
	s.reset()
}

func (a *app) clearChatHistory() {
	if a.settingsFile != "" {
		if err := os.RemoveAll(a.chatHistoryDir()); err != nil {
			a.toast = "无法清空对话记录"
			return
		}
	}
	a.chat.home.reset()
	a.chat.player.reset()
	a.toast = "已清空对话记录"
}
