package app

import (
	"log"
	"path/filepath"
	"sync/atomic"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// agentBridge is the app as the bijou CLI reads it (#20): the agent's two
// switches, which the UI thread keeps, and the status the agent server
// answers from its own goroutines, which the UI thread publishes.
type agentBridge struct {
	read      bool // 允许本机 Agent 读取
	control   bool // 允许本机 Agent 控制播放; what it allows comes with the control commands
	favorites *hub.Favorites
	status    atomic.Pointer[agentapi.Status]
	srv       *agentapi.Server
}

func (b *agentBridge) Favorites() ([]hub.Favorite, error) {
	return b.favorites.List()
}

// Status is agentapi.Provider's.
func (b *agentBridge) Status() agentapi.Status {
	if st := b.status.Load(); st != nil {
		return *st
	}
	return agentapi.Status{}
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
	a.agent.status.Store(&st)
}

// startAgent serves the bijou CLI on agent.sock beside the settings. It runs
// once the single-instance lock is held and the settings are loaded; with
// it not serving, bijou finds the app not running.
func (a *app) startAgent() {
	if a.settingsFile == "" {
		return
	}
	a.agent.favorites = &a.favorites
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
	if b.srv != nil {
		if err := b.srv.Close(); err != nil {
			log.Printf("agent: %v", err)
		}
		b.srv = nil
	}
}
