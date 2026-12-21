package app

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// bijou://open?src=bili&id=BV…&p=2&t=754 opens a video in the app (#27), as
// notes exported with --links bijou have it. Any page may hold one, so
// ParseAppLink takes nothing but a video and a time; a click is the user's
// own, and asks no switch of 本机 Agent.

// appLinks holds what was clicked before the window could open it.
type appLinks struct {
	ready bool
	early string // the last one
}

// clickedLink opens raw, at once or when the window is ready. It runs on
// the UI goroutine.
func (a *app) clickedLink(raw string) {
	if !a.links.ready {
		a.links.early = raw
		return
	}
	go a.post(func() { a.openAppLink(raw) }) // post draws what comes of it
}

func (a *app) openAppLink(raw string) {
	t, sec, err := agentapi.ParseAppLink(raw)
	if err != nil {
		log.Printf("bijou: link: %v", err)
		a.toast = "这个 bijou:// 链接打不开"
		return
	}
	if a.win != nil {
		mygo.App.Focus()
	}
	b := &a.agent
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		v, err := b.recorded(ctx, t)
		a.post(func() {
			if err != nil || v.Target.Part > 1 && v.CID == 0 {
				log.Printf("bijou: link: %v", err)
				a.toast = "没能打开链接里的视频"
				return
			}
			a.openAgentVideo(v, time.Duration(sec*float64(time.Second)))
		})
	}()
}

// linksReady opens the link the app was started with, if by one.
func (a *app) linksReady() {
	a.links.ready = true
	if raw := a.links.early; raw != "" {
		a.links.early = ""
		a.clickedLink(raw)
	}
}
