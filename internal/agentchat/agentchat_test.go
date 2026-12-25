package agentchat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// The test binary is the agent too, as open starts one.
func TestMain(m *testing.M) {
	if os.Getenv("BIJOU_FAKE_AGENT") != "" {
		a := &fakeAgent{}
		a.conn = acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
		<-a.conn.Done()
		return
	}
	os.Exit(m.Run())
}

type fakeAgent struct {
	acp.Agent // what the chat never calls
	conn      *acp.AgentSideConnection
	mode      acp.SessionModeId
}

func (a *fakeAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	var caps acp.AgentCapabilities
	switch os.Getenv("BIJOU_FAKE_AGENT") {
	case "resume":
		caps.SessionCapabilities.Resume = &acp.SessionResumeCapabilities{}
	case "load":
		caps.LoadSession = true
	}
	return acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber, AgentCapabilities: caps}, nil
}

func (a *fakeAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{SessionId: "s"}, nil
}

func (a *fakeAgent) ResumeSession(_ context.Context, r acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	if r.SessionId != "saved" {
		return acp.ResumeSessionResponse{}, errors.New("missing")
	}
	a.mode = "resumed"
	return acp.ResumeSessionResponse{}, nil
}

func (a *fakeAgent) LoadSession(ctx context.Context, r acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	if r.SessionId != "saved" {
		return acp.LoadSessionResponse{}, errors.New("missing")
	}
	a.mode = "loaded"
	return acp.LoadSessionResponse{}, a.conn.SessionUpdate(ctx, acp.SessionNotification{SessionId: r.SessionId, Update: acp.UpdateAgentMessageText("old answer")})
}

func (a *fakeAgent) SetSessionMode(_ context.Context, r acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	a.mode = r.ModeId
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }

func (a *fakeAgent) Prompt(ctx context.Context, r acp.PromptRequest) (acp.PromptResponse, error) {
	say := func(u acp.SessionUpdate) {
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{SessionId: r.SessionId, Update: u})
	}
	switch text := r.Prompt[0].Text.Text; text {
	case "login":
		return acp.PromptResponse{}, acp.NewAuthRequired(nil)
	case "exit":
		os.Exit(3)
	case "ask":
		var call acp.ToolCallUpdate
		if err := json.Unmarshal([]byte(`{"toolCallId":"1","title":"Remove a file","rawInput":{"command":"rm x"}}`), &call); err != nil {
			return acp.PromptResponse{}, err
		}
		res, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: r.SessionId,
			ToolCall:  call,
			Options: []acp.PermissionOption{
				{OptionId: "y", Name: "Yes", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "a", Name: "Always", Kind: acp.PermissionOptionKindAllowAlways},
				{OptionId: "n", Name: "No", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if res.Outcome.Selected != nil {
			say(acp.UpdateAgentMessageText("chose " + string(res.Outcome.Selected.OptionId)))
		} else {
			say(acp.UpdateAgentMessageText("chose none"))
		}
	default:
		say(acp.StartToolCall("1", "bijou now", acp.WithStartStatus(acp.ToolCallStatusInProgress)))
		say(acp.UpdateToolCall("1", acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
		say(acp.UpdateAgentMessageText(string(a.mode) + ": "))
		say(acp.UpdateAgentMessageText(text))
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func TestSession(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := Home{Dir: t.TempDir()}
	if err := h.write("x", nil); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	var tools []Tool
	var asked Question
	answer := "y"
	handler := Handler{
		Text: func(s string) { said.WriteString(s) },
		Tool: func(t Tool) { tools = append(tools, t) },
		Ask:  func(_ context.Context, q Question) string { asked = q; return answer },
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s, err := h.open(ctx, launch{args: []string{exe}, env: environ(os.Environ()).with("BIJOU_FAKE_AGENT=1"), mode: "default"}, "", handler)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	prompt := func(text string) string {
		t.Helper()
		said.Reset()
		if err := s.Prompt(ctx, text); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return said.String()
	}
	if got := prompt("你好"); got != "default: 你好" {
		t.Errorf("answer %q", got)
	}
	if want := []Tool{{ID: "1", Title: "bijou now"}, {ID: "1", Title: "bijou now", Done: true}}; !slices.Equal(tools, want) {
		t.Errorf("tools %+v", tools)
	}
	if got := prompt("ask"); got != "chose y" {
		t.Errorf("answer %q", got)
	}
	if asked.Title != "Remove a file" || asked.Detail != "rm x" ||
		!slices.Equal(asked.Answers, []Answer{{"y", "Yes", true, false}, {"a", "Always", true, true}, {"n", "No", false, false}}) {
		t.Errorf("asked %+v", asked)
	}
	answer = ""
	if got := prompt("ask"); got != "chose none" {
		t.Errorf("answer %q", got)
	}
	if err := s.Prompt(ctx, "login"); !errors.Is(err, ErrLogin) {
		t.Errorf("no login: %v", err)
	}
	if err := s.Prompt(ctx, "exit"); err == nil {
		t.Error("an agent that ended has answered")
	}
	select {
	case <-s.Done():
	case <-ctx.Done():
		t.Error("the end of the agent goes unseen")
	}
}

func TestResume(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := Home{Dir: t.TempDir()}
	if err := h.write("x", nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, id, want string }{
		{"resume", "saved", "resumed: next"},
		{"load", "saved", "loaded: next"},
		{"resume", "expired", ""},
		{"unsupported", "saved", ""},
	} {
		t.Run(tc.method+"-"+tc.id, func(t *testing.T) {
			var said strings.Builder
			l := launch{args: []string{exe}, env: environ(os.Environ()).with("BIJOU_FAKE_AGENT=" + tc.method)}
			s, err := h.open(t.Context(), l, tc.id, Handler{Text: func(text string) { said.WriteString(text) }})
			if _, ok := errors.AsType[UserError](err); tc.want == "" && ok {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if s.ID() != tc.id || tc.want == "" {
				t.Fatalf("unexpected session %q", s.ID())
			}
			if err := s.Prompt(t.Context(), "next"); err != nil {
				t.Fatal(err)
			}
			if said.String() != tc.want {
				t.Errorf("got %q, want %q", said.String(), tc.want)
			}
		})
	}
}

func TestAgentVars(t *testing.T) {
	in := environ{"PATH=/bin", "CLAUDE_CONFIG_DIR=/c", "CLAUDE_CODE_EFFORT_LEVEL=max", "ANTHROPIC_API_KEY=k", "ANTHROPIC_MODEL=m", "OPENCODE_CONFIG=/x", "CODEX_HOME=/d"}
	if got, want := withoutAgentVars(in), (environ{"PATH=/bin", "CLAUDE_CONFIG_DIR=/c", "ANTHROPIC_API_KEY=k", "CODEX_HOME=/d"}); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := in.with("PATH=/usr/bin").get("PATH"); got != "/usr/bin" {
		t.Errorf("PATH %q", got)
	}
}

func TestOlder(t *testing.T) {
	for _, tc := range []struct {
		v, than string
		want    bool
	}{{"2.1.9", "2.1.10", true}, {"2.1.10", "2.1.10", false}, {"3.0.0", "2.9.9", false}, {"0.99.0", "0.166.0", true}} {
		if got := older(tc.v, tc.than); got != tc.want {
			t.Errorf("older(%s, %s) = %v", tc.v, tc.than, got)
		}
	}
}

// The user's instructions, skills and settings stay out of Bijou's configuration.
func TestConfigurations(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	put := func(path, text string) {
		t.Helper()
		path = filepath.Join(user, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(".codex/AGENTS.md", "USER RULE")
	put(".codex/auth.json", "{}")
	put(".agents/skills/theirs/SKILL.md", "USER SKILL")
	if runtime.GOOS != "windows" {
		put("Documents/linked/SKILL.md", "USER SKILL")
		if err := os.Symlink(filepath.Join(user, "Documents", "linked"), filepath.Join(user, ".agents", "skills", "linked")); err != nil {
			t.Fatal(err)
		}
	}

	h := Home{Dir: filepath.Join(user, "agent")}
	put("agent/codex/config.toml", "[[skills.config]]\npath = \"Documents/linked/SKILL.md\"\nenabled = false\n")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(h.path(filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for start := 1; start <= 2; start++ {
		if err := h.write("codex", map[string]string{"auth.lock": ""}); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(h.writeCodex(environ{}), h.writeClaude(), h.writeOpenCode()); err != nil {
			t.Fatal(err)
		}
		config := read("codex/config.toml")
		if strings.Contains(config, "skills.config") || strings.Contains(config, "Documents") {
			t.Errorf("personal skills in config.toml on start %d:\n%s", start, config)
		}
	}
	for _, name := range []string{"codex/skills/bijou/SKILL.md", "claude/plugin/skills/bijou/SKILL.md", "opencode/skills/bijou/SKILL.md"} {
		if !strings.Contains(read(name), "name: bijou") {
			t.Errorf("%s is not the skill", name)
		}
	}
	for _, name := range []string{"codex/AGENTS.md", "opencode/AGENTS.md"} {
		if read(name) != instructions {
			t.Errorf("%s is not Bijou's", name)
		}
	}
	for _, name := range []string{"claude/settings.json", "claude/plugin/.claude-plugin/plugin.json", "opencode/opencode.json"} {
		if !json.Valid([]byte(read(name))) {
			t.Errorf("%s is not JSON", name)
		}
	}
	config := read("codex/config.toml")
	homeKey := "HOME"
	if runtime.GOOS == "windows" {
		homeKey = "USERPROFILE"
	}
	env := h.codexEnv(environ{homeKey + "=" + user, "CODEX_HOME=" + filepath.Join(user, ".codex")})
	if env.get(homeKey) != h.path("codex") || env.get("CODEX_HOME") != h.path("codex") {
		t.Errorf("Codex can discover personal skills: %q", env)
	}
	if !strings.Contains(config, "[shell_environment_policy.set]\n"+homeKey+" = "+tomlString(user)) {
		t.Errorf("bijou CLI lost the user's profile:\n%s", config)
	}
	// The agents keep their own tools, files and network.
	if !strings.Contains(config, `sandbox_mode = "workspace-write"`) || !strings.Contains(config, "network_access = true") {
		t.Errorf("config.toml:\n%s", config)
	}
	if runtime.GOOS != "windows" {
		for _, name := range []string{"auth.json", "auth.lock"} {
			if to, err := os.Readlink(h.path("codex", name)); err != nil || to != filepath.Join(user, ".codex", name) {
				t.Errorf("%s is %q, %v", name, to, err)
			}
		}
		// A login of the chat's own is not written through the link.
		ours := h.path("codex", "auth.json")
		if err := unshareFile(ours); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ours, []byte("ours"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(unshareFile(ours), h.writeCodex(environ{})); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(user, ".codex", "auth.json")); string(b) != "{}" || read("codex/auth.json") != "ours" {
			t.Errorf("the user's login is %q, the chat's %q", b, read("codex/auth.json"))
		}
	}
}

func TestShareFileKeepsOwnLogin(t *testing.T) {
	dir := t.TempDir()
	theirs, ours := filepath.Join(dir, "theirs"), filepath.Join(dir, "ours")
	for path, text := range map[string]string{theirs: "theirs", ours: "ours"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := shareFile(theirs, ours); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ours); string(b) != "ours" {
		t.Errorf("a login of the chat's own became %q", b)
	}
}
