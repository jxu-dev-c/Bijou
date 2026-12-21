package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/hub"
)

// 设置 → 通用 → 本机 Agent holds the agent's two switches (#20): off on a
// first launch, what the socket beside the settings answers as soon as one
// is flipped, and kept in settings.json.
func TestAgentSwitches(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := testApp(&app{})
	a.loadSettings(file)
	a.startAgent()
	t.Cleanup(a.agent.close)
	sock := filepath.Join(filepath.Dir(file), "agent.sock")
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("agent.sock beside the settings: %v, %v", fi, err)
	}
	cl, err := agentapi.Dial(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	status := func() agentapi.Status {
		t.Helper()
		var st agentapi.Status
		if err := cl.Get(context.Background(), agentapi.RouteStatus, nil, &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	other := func() string {
		return agentapi.Code(cl.Get(context.Background(), "/agent/v1/nope", nil, &struct{}{}))
	}

	st := status()
	if !st.Running || st.AgentRead || st.AgentControl || st.DataDir != filepath.Dir(file) || st.Socket != sock {
		t.Fatalf("first launch's status = %+v", st)
	}
	hidden := func(st agentapi.Status) (out []string) {
		for _, m := range st.Modes {
			if !m.Enabled {
				out = append(out, string(m.Source))
			}
		}
		return out
	}
	if h := hidden(st); len(h) != 0 {
		t.Fatalf("first launch hides %v, as the app's lists %v", h, a.modes.shown())
	}
	if code := other(); code != agentapi.CodeAgentDisabled {
		t.Fatalf("with reading off another route answers %q", code)
	}

	tt := newTester(a)
	a.openSettings(settingsGeneral)
	tt.Frame()
	for range 20 {
		if r, ok := tt.Find("允许本机 Agent 控制播放"); ok && r.Y+r.H < 700 {
			break
		}
		tt.Scroll(550, 500, 0, 120)
		tt.Frame()
	}
	if err := tt.Click("允许本机 Agent 读取开关"); err != nil {
		t.Fatalf("no read switch: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if st := status(); !st.AgentRead || st.AgentControl {
		t.Fatalf("after turning reading on: %+v", st)
	}
	if code := other(); code != agentapi.CodeNotFound {
		t.Fatalf("with reading on an unknown route answers %q", code)
	}
	a.setFavorite(hub.Item{Source: hub.Bili, ID: "BV1", Title: "本机收藏"}, true)
	var list agentapi.Favorites
	if err := cl.Get(t.Context(), agentapi.RouteFavorites, nil, &list); err != nil || len(list.Items) != 1 || list.Items[0].Title != "本机收藏" {
		t.Fatalf("app favorites: %+v, %v", list, err)
	}
	if err := tt.Click("允许本机 Agent 控制播放开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st := status(); !st.AgentRead || !st.AgentControl {
		t.Fatalf("after turning control on: %+v", st)
	}

	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(b, &saved); err != nil || saved["agentRead"] != true || saved["agentControl"] != true {
		t.Fatalf("settings.json = %s", b)
	}
	if off := agentapi.OfflineStatus(agentapi.Paths{Settings: file}); !off.AgentRead || !off.AgentControl {
		t.Fatalf("bijou reads the saved switches as %+v", off)
	}
	again := testApp(&app{})
	again.loadSettings(file)
	if !again.agent.read || !again.agent.control {
		t.Fatal("the switches did not outlive a restart")
	}

	a.agent.close()
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatalf("agent.sock left after quitting: %v", err)
	}
	if _, err := agentapi.Dial(sock, time.Second); agentapi.Code(err) != agentapi.CodeAppNotRunning {
		t.Fatalf("after quitting bijou finds %v", err)
	}
}

// bijou finds the app's files where the app keeps them, and names its
// modes as the app does, when the app does not run to say.
func TestAgentPathsAndModesAreTheApps(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	t.Setenv("LocalAppData", filepath.Join(home, "LocalAppData"))
	p, err := agentapi.DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if p.Settings != settingsFile() || p.Log != LogFile() || p.Data != filepath.Dir(settingsFile()) ||
		p.Socket != filepath.Join(filepath.Dir(settingsFile()), "agent.sock") || p.Cache != filepath.Join(cache, "Bijou") {
		t.Fatalf("bijou's paths %+v; the app's settings %s, log %s", p, settingsFile(), LogFile())
	}

	if len(agentapi.Modes) != modeCount {
		t.Fatalf("bijou knows %d modes, the app %d", len(agentapi.Modes), modeCount)
	}
	for i, m := range agentapi.Modes {
		if m.Setting != appMode(i).String() || hubSourceMode(m.Source) != appMode(i) {
			t.Errorf("bijou's mode %d is %+v, the app's %s", i, m, appMode(i))
		}
	}
}
