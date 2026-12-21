package app

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// agentBridge is the app as the bijou CLI reads it (#20): the agent's two
// switches, which the UI thread keeps, and what the agent server answers
// from its own goroutines, which the UI thread publishes.
type agentBridge struct {
	read     bool // 允许本机 Agent 读取
	control  bool // 允许本机 Agent 控制播放; what it allows comes with the control commands
	app      *app // for what onUI asks the UI thread, and what locks itself
	status   atomic.Pointer[agentapi.Status]
	settings atomic.Pointer[[]byte] // settings.json as it would be saved now
	now      atomic.Pointer[agentapi.NowPlaying]
	biliSite agentSite
	ytSite   agentSite
	events   agentapi.Broker
	jobs     agentJobs
	srv      *agentapi.Server
	done     chan struct{} // closed as it stops serving
}

// agentUIWait is how long a request waits for the UI thread.
const agentUIWait = 3 * time.Second

// onUI runs fn on the UI thread and is what it returns. When ctx ends, or
// the UI thread does not come to it in agentUIWait, fn never runs: what the
// agent was told failed does not happen later.
func onUI[T any](ctx context.Context, a *app, fn func() (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, agentUIWait)
	defer cancel()
	var (
		out  T
		err  error
		took atomic.Bool // by fn, or by giving up
		done = make(chan struct{})
	)
	go a.post(func() {
		if took.CompareAndSwap(false, true) {
			defer close(done)
			out, err = fn()
		}
	})
	select {
	case <-done:
		return out, err
	case <-ctx.Done():
		if took.CompareAndSwap(false, true) {
			return out, agentapi.NewError(agentapi.CodeInternal, "Bijou 正忙，没有及时处理")
		}
		<-done // it has begun, and is quick
		return out, err
	}
}

// Status is agentapi.Provider's, as are those that follow.
func (b *agentBridge) Status() agentapi.Status {
	if st := b.status.Load(); st != nil {
		return *st
	}
	return agentapi.Status{}
}

func (b *agentBridge) Events() *agentapi.Broker { return &b.events }

func (b *agentBridge) Config(_ context.Context, key string) (agentapi.Config, error) {
	var raw []byte
	if p := b.settings.Load(); p != nil {
		raw = *p
	}
	return localdata.Config(raw, key, true)
}

func (b *agentBridge) Searches(_ context.Context, q agentapi.ListQuery) (agentapi.Searches, error) {
	return localdata.Searches(b.app.hub, q, true), nil
}

func (b *agentBridge) Favorites(context.Context) (agentapi.Favorites, error) {
	rows, err := b.app.favorites.List()
	if err != nil {
		return agentapi.Favorites{}, agentapi.NewError(agentapi.CodeInternal, "无法读取收藏")
	}
	return agentapi.FavoritesOf(rows, true), nil
}

// Downloads are YouTube's, from its file until YouTube is first opened.
func (b *agentBridge) Downloads(ctx context.Context) (agentapi.Downloads, error) {
	return onUI(ctx, b.app, func() (agentapi.Downloads, error) {
		out := agentapi.Downloads{Schema: agentapi.DownloadsSchema, Live: true, Items: []agentapi.Download{}}
		y := b.app.yt
		if y == nil {
			dir := b.app.ytDir()
			if dir == "" {
				return out, nil
			}
			items, err := localdata.ReadDownloads(filepath.Join(dir, "youtube-downloads.json"))
			if err == nil {
				out.Items = items
			}
			return out, err
		}
		for _, j := range y.downloads {
			out.Items = append(out.Items, agentapi.Download{
				Source: hub.YouTube, ID: j.VideoID, Title: j.Title, Path: j.Dst,
				Completed: j.Completed, Error: agentapi.PublicText(j.Error),
			})
		}
		return out, nil
	})
}

// publishAgent puts what s holds for the agent where its server reads it.
// saveSettings calls it each time the settings change.
func (a *app) publishAgent(s settings) {
	st := agentapi.Status{
		Version:      appVersion(),
		AgentRead:    s.AgentRead,
		AgentControl: s.AgentControl,
		CacheDir:     a.cacheDir,
		LogFile:      LogFile(),
		Modes:        agentapi.ModeStates(s.ModeOrder, s.HiddenModes),
	}
	if a.settingsFile != "" {
		st.DataDir = filepath.Dir(a.settingsFile)
	}
	if raw, err := json.Marshal(s); err == nil {
		a.agent.settings.Store(&raw)
	}
	a.agent.status.Store(&st)
	if !s.AgentRead {
		a.agent.now.Store(nil) // stale by the time it may be read again
		a.agent.events.End(agentapi.ReadDisabled())
		a.agent.jobs.stop() // it was the agent that spent the user's money
	}
}

// startAgent serves the bijou CLI on agent.sock beside the settings. It runs
// once the single-instance lock is held and the settings are loaded; with
// it not serving, bijou finds the app not running.
func (a *app) startAgent() {
	if a.settingsFile == "" {
		return
	}
	a.agent.app, a.agent.done = a, make(chan struct{})
	a.publishAgent(a.current())
	srv, err := agentapi.Listen(filepath.Join(filepath.Dir(a.settingsFile), "agent.sock"), &a.agent)
	if err != nil {
		log.Printf("agent: %v", err)
		return
	}
	a.agent.srv = srv
}

// close stops serving and removes the socket file.
func (b *agentBridge) close() {
	b.jobs.stop() // the next one of the same video goes on from there
	if b.srv != nil {
		b.events.End(agentapi.NewError(agentapi.CodeAppNotRunning, "Bijou 已退出"))
		for range 20 { // a moment to say so
			if b.events.Watching() == 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if err := b.srv.Close(); err != nil {
			log.Printf("agent: %v", err)
		}
		b.srv = nil
		close(b.done)
	}
}
