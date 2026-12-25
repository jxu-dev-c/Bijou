// Package agentchat runs the AI chat in Bijou's window on an agent the user
// has: Codex, Claude Code or OpenCode. It brings no agent of its own. What it
// has is a folder (Home) where each of them gets a configuration of Bijou's,
// apart from the user's settings, instructions, skills and MCP servers, and
// the Agent Client Protocol (agentclientprotocol.com), which all three speak:
// OpenCode itself, the others through the protocol's own adapters.
//
// The user's login is the one thing the chat takes from their setup.
package agentchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Runtime is an agent the user may have.
type Runtime struct {
	ID   string // for settings.json
	Name string
	cmd  string // its command
	min  string // the oldest version that works
}

// Runtimes are those the chat can run, the first one found being the default.
var Runtimes = []Runtime{
	{ID: "codex", Name: "Codex", cmd: "codex", min: "0.166.0"},         // as the adapter's minimumCodexVersion
	{ID: "claude", Name: "Claude Code", cmd: "claude", min: "2.1.327"}, // as the adapter's minimumClaudeCodeVersion
	{ID: "opencode", Name: "OpenCode", cmd: "opencode", min: "2.0.0"},  // before, OPENCODE_CONFIG_DIR added to the user's configuration
}

// Installed are the Runtimes on this computer. It may take a moment, as it
// asks the user's shell.
func Installed() []Runtime {
	env := userEnv()
	return slices.DeleteFunc(slices.Clone(Runtimes), func(rt Runtime) bool { return env.look(rt.cmd) == "" })
}

// ErrLogin is what Open and Prompt fail with when the agent has no login.
var ErrLogin = errors.New("没有登录")

// UserError is an error whose message is for the user as it is.
type UserError string

func (e UserError) Error() string { return string(e) }

func userError(format string, args ...any) error { return UserError(fmt.Sprintf(format, args...)) }

// launch is how a runtime starts.
type launch struct {
	args []string
	env  environ
	meta map[string]any // for new and resumed sessions
	mode string         // the mode to put the session in, "" to leave it
}

// prepare writes rt's configuration and is how to start it.
func (h Home) prepare(ctx context.Context, rt Runtime, progress func(string)) (launch, error) {
	env := userEnv()
	bin := env.look(rt.cmd)
	if bin == "" {
		return launch{}, userError("没有找到 %s", rt.Name)
	}
	if rt.ID == "codex" {
		// Resolve the shared login before replacing the user's CODEX_HOME.
		if err := h.writeCodex(env); err != nil {
			return launch{}, err
		}
		env = h.codexEnv(env)
	}
	v, err := version(ctx, env, bin)
	if err != nil {
		return launch{}, fmt.Errorf("%s 运行不了：%w", rt.Name, err)
	}
	if older(v, rt.min) {
		return launch{}, userError("%s 的版本是 %s，请更新到 %s 以上", rt.Name, v, rt.min)
	}
	env, err = h.withCLI(env)
	if err != nil {
		return launch{}, err
	}
	switch rt.ID {
	case "codex":
		return h.codex(ctx, env, bin, progress)
	case "claude":
		return h.claude(ctx, env, bin, progress)
	case "opencode":
		if err := h.writeOpenCode(); err != nil {
			return launch{}, err
		}
		return launch{args: []string{bin, "acp"}, env: h.openCodeEnv(env)}, nil
	}
	return launch{}, fmt.Errorf("agentchat: no runtime %q", rt.ID)
}

func (h Home) openCodeEnv(env environ) environ {
	return env.with(
		"OPENCODE_CONFIG_DIR="+h.path("opencode"),
		"OPENCODE_CONFIG_PROJECT_DISABLE=1", "OPENCODE_DISABLE_PROJECT_CONFIG=1",
		"OPENCODE_DISABLE_CLAUDE_CODE=1",
	)
}

// Codex also discovers ~/.agents/skills outside CODEX_HOME. Give it a
// private home instead of walking the user's skills to disable them.
// Even listing those can follow links into protected folders on macOS.
func (h Home) codexEnv(env environ) environ {
	dir := h.path("codex")
	return env.with("CODEX_HOME="+dir, homeVar()+"="+dir)
}

func (h Home) codex(ctx context.Context, env environ, bin string, progress func(string)) (launch, error) {
	env = env.with("CODEX_PATH=" + bin)
	if _, err := output(ctx, env, h.workspace(), bin, "login", "status"); err != nil {
		if ctx.Err() != nil {
			return launch{}, ctx.Err()
		}
		return launch{}, ErrLogin
	}
	args, err := h.adapter(ctx, env, "Codex", "codex-acp", progress)
	return launch{args: args, env: env, mode: "workspace-write"}, err
}

func (h Home) claude(ctx context.Context, env environ, bin string, progress func(string)) (launch, error) {
	if err := h.writeClaude(); err != nil {
		return launch{}, err
	}
	env = env.with("CLAUDE_CODE_EXECUTABLE="+bin, "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "ENABLE_CLAUDEAI_MCP_SERVERS=false")
	// The login is where the user's CLAUDE_CONFIG_DIR says, in the keychain
	// on macOS. None of the settings there load (settingSources, below).
	if !h.claudeSignedIn(ctx, env, bin) {
		if env = env.with("CLAUDE_CONFIG_DIR=" + h.path("claude", "login")); !h.claudeSignedIn(ctx, env, bin) {
			if ctx.Err() != nil {
				return launch{}, ctx.Err()
			}
			return launch{}, ErrLogin
		}
	}
	args, err := h.adapter(ctx, env, "Claude Code", "claude-agent-acp", progress)
	return launch{args: args, env: env, mode: "default", meta: map[string]any{
		"systemPrompt": map[string]any{"append": instructions}, // after Claude Code's own
		"claudeCode": map[string]any{"options": map[string]any{
			"settingSources":  []string{},
			"settings":        h.path("claude", "settings.json"),
			"plugins":         []map[string]any{{"type": "local", "path": h.path("claude", "plugin")}},
			"strictMcpConfig": true,
			"persistSession":  true,
			// The adapter itself reads the user's settings, whatever
			// settingSources says: these and settings.json go before them, and
			// the mode is set as the session starts.
			"model":  "default",
			"effort": "medium",
		}},
	}}, err
}

func (h Home) claudeSignedIn(ctx context.Context, env environ, bin string) bool {
	out, _ := output(ctx, env, h.workspace(), bin, "--setting-sources", "", "auth", "status")
	var status struct {
		LoggedIn bool `json:"loggedIn"`
	}
	return json.Unmarshal(out, &status) == nil && status.LoggedIn
}

// LoginHint is how the user signs in to rt themselves, for one Login cannot.
func (rt Runtime) LoginHint() string {
	if rt.ID == "opencode" {
		return "在终端运行 opencode auth login 登录"
	}
	return ""
}

// Login signs in to rt for the chat alone: the agent opens the browser, and
// Login returns when the user is done there.
func (h Home) Login(ctx context.Context, rt Runtime) error {
	env := userEnv()
	bin := env.look(rt.cmd)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var err error
	switch rt.ID {
	case "codex":
		// Codex writes through a link: the login would replace the user's.
		if err := unshareFile(h.path("codex", "auth.json")); err != nil {
			return err
		}
		_, err = output(ctx, h.codexEnv(env), h.workspace(), bin, "login")
	case "claude":
		_, err = output(ctx, env.with("CLAUDE_CONFIG_DIR="+h.path("claude", "login")), h.workspace(), bin, "auth", "login", "--claudeai")
	default:
		return UserError(rt.LoginHint())
	}
	return err
}

var versionRE = regexp.MustCompile(`\d+\.\d+\.\d+`)

func version(ctx context.Context, env environ, bin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := output(ctx, env, "", bin, "--version")
	if err != nil {
		return "", err
	}
	v := versionRE.FindString(string(out))
	if v == "" {
		return "", fmt.Errorf("%s --version: %q", bin, out)
	}
	return v, nil
}

func older(v, than string) bool {
	parts := func(s string) (n [3]int) {
		for i, p := range strings.SplitN(s, ".", 3) {
			n[i], _ = strconv.Atoi(p)
		}
		return n
	}
	a, b := parts(v), parts(than)
	return slices.Compare(a[:], b[:]) < 0
}
