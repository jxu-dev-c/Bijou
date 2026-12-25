package agentchat

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// environ is a process's environment, as os.Environ has it.
type environ []string

func (e environ) get(name string) string {
	for _, kv := range slices.Backward(e) {
		if k, v, ok := strings.Cut(kv, "="); ok && sameVar(k, name) {
			return v
		}
	}
	return ""
}

// with is e with each of kvs, as NAME=value, in place of what e has.
func (e environ) with(kvs ...string) environ {
	out := slices.Clone(e)
	for _, kv := range kvs {
		name, _, _ := strings.Cut(kv, "=")
		out = slices.DeleteFunc(out, func(old string) bool {
			k, _, _ := strings.Cut(old, "=")
			return sameVar(k, name)
		})
		out = append(out, kv)
	}
	return out
}

func sameVar(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

// homeVar names the home directory used by os.UserHomeDir and Codex.
func homeVar() string {
	if runtime.GOOS == "windows" {
		return "USERPROFILE"
	}
	return "HOME"
}

// look finds a program on e's PATH, "" where there is none.
func (e environ) look(name string) string {
	for _, dir := range filepath.SplitList(e.get("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil { // which knows Windows' extensions
			return path
		}
	}
	return ""
}

// agentVars start the names of the variables that set an agent up. The
// user's set up the user's agent and not this one, but for loginVars, which
// say who the user is.
var agentVars = []string{"ANTHROPIC_", "CLAUDE", "CODEX", "OPENAI_", "OPENCODE", "ENABLE_CLAUDEAI_"}

var loginVars = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"ANTHROPIC_VERTEX_PROJECT_ID", "ANTHROPIC_FOUNDRY_API_KEY", "ANTHROPIC_FOUNDRY_RESOURCE",
	"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	"CLAUDE_CONFIG_DIR", "CODEX_HOME", // where the logins are
	"OPENAI_API_KEY", "OPENCODE_API_KEY",
}

func withoutAgentVars(e environ) environ {
	return slices.DeleteFunc(slices.Clone(e), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return !slices.Contains(loginVars, name) &&
			slices.ContainsFunc(agentVars, func(p string) bool { return strings.HasPrefix(name, p) })
	})
}

// userEnv is the environment a terminal of the user's has: an app opened
// from the Finder or a dock gets almost none, and would not find an agent
// that npm, Homebrew or a version manager installed.
var userEnv = sync.OnceValue(func() environ {
	env := environ(os.Environ())
	if runtime.GOOS != "windows" {
		if shell := shellEnv(env.get("SHELL")); shell.get("PATH") != "" {
			env = shell
		}
	}
	path := filepath.SplitList(env.get("PATH"))
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS != "windows" {
		// Where the agents' own installers put them.
		for _, dir := range []string{home + "/.local/bin", home + "/.opencode/bin", home + "/.bun/bin", "/opt/homebrew/bin", "/usr/local/bin"} {
			if !slices.Contains(path, dir) {
				path = append(path, dir)
			}
		}
	}
	return withoutAgentVars(env).with("PATH=" + strings.Join(path, string(filepath.ListSeparator)))
})

const envMark = "__bijou_env__"

// shellEnv is the environment of a login shell, nil if it does not tell:
// what the user's startup files print is outside the marks.
func shellEnv(shell string) environ {
	if !filepath.IsAbs(shell) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "printf "+envMark+"; /usr/bin/env -0; printf "+envMark)
	cmd.WaitDelay = time.Second // what the files left running may hold the pipe
	ownSession(cmd)
	out, _ := cmd.Output()
	_, rest, ok := bytes.Cut(out, []byte(envMark))
	body, _, closed := bytes.Cut(rest, []byte(envMark))
	if !ok || !closed {
		return nil
	}
	var env environ
	for kv := range strings.SplitSeq(string(body), "\x00") {
		if strings.Contains(kv, "=") {
			env = append(env, kv)
		}
	}
	return env
}
