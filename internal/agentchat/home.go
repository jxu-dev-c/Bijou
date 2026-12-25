package agentchat

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/jxu-dev-c/Bijou/internal/skill"
)

//go:embed instructions.md
var instructions string

const generated = "Bijou 生成的，每次启动 AI 对话时重写。"

// Home is the chat's own folder, beside Bijou's settings. Each agent has a
// folder in it with the configuration Bijou writes for it, in the agent's
// own format: the bijou skill, and leave to run bijou unasked. The agent's
// own tools and what they ask before doing stay as the agent has them.
//
//	adapters/          what speaks ACP for Codex and Claude Code (adapter.go)
//	workspace/         where the agents run
//	codex/             CODEX_HOME: config.toml, AGENTS.md, rules/, skills/
//	claude/            settings.json, plugin/skills/, and login/ for a login of its own
//	opencode/          OPENCODE_CONFIG_DIR: opencode.json, AGENTS.md, skills/
type Home struct {
	Dir string // the folder
	CLI string // the bijou command, "" to find it on the user's PATH
}

func (h Home) path(elem ...string) string {
	return filepath.Join(append([]string{h.Dir}, elem...)...)
}

func (h Home) workspace() string { return h.path("workspace") }

// write writes the files, named from dir, that are not already so.
func (h Home) write(dir string, files map[string]string) error {
	if err := os.MkdirAll(h.workspace(), 0o700); err != nil {
		return err
	}
	for name, text := range files {
		path := h.path(dir, filepath.FromSlash(name))
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, []byte(text)) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func jsonFile(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err) // maps of strings
	}
	return string(b) + "\n"
}

func (h Home) writeClaude() error {
	return h.write("claude", map[string]string{
		"settings.json": jsonFile(map[string]any{
			"permissions": map[string]any{
				"defaultMode": "default",
				"allow":       []string{"Bash(bijou:*)", "Skill(bijou:bijou)", "WebSearch", "WebFetch"},
			},
			"effortLevel":        "medium",
			"idleCompaction":     false,
			"autoCompactEnabled": true,
		}),
		"plugin/.claude-plugin/plugin.json": jsonFile(map[string]any{
			"name": "bijou", "version": "1.0.0", "description": generated,
		}),
		"plugin/skills/bijou/SKILL.md": skill.MD,
	})
}

func (h Home) writeOpenCode() error {
	return h.write("opencode", map[string]string{
		"opencode.json": jsonFile(map[string]any{
			"$schema":    "https://opencode.ai/config.json",
			"autoupdate": false,
			"share":      "disabled",
			// ~/.agents, where the user's skills are, is read wherever the
			// configuration is.
			"permissions": []map[string]string{
				{"action": "skill", "resource": "*", "effect": "deny"},
				{"action": "skill", "resource": "bijou", "effect": "allow"},
			},
		}),
		"AGENTS.md":             instructions,
		"skills/bijou/SKILL.md": skill.MD,
	})
}

func (h Home) writeCodex(env environ) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	err = h.write("codex", map[string]string{
		"config.toml":           codexConfig(home),
		"AGENTS.md":             instructions,
		"skills/bijou/SKILL.md": skill.MD,
		// What a rule allows runs outside the sandbox, which bijou needs to
		// reach the app's socket.
		"rules/default.rules": "# " + generated + "\n" +
			`prefix_rule(pattern = ["bijou"], decision = "allow")` + "\n",
	})
	if err != nil {
		return err
	}
	theirs := env.get("CODEX_HOME")
	if theirs == "" {
		theirs = filepath.Join(home, ".codex")
	}
	if err := shareFile(filepath.Join(theirs, "auth.json"), h.path("codex", "auth.json")); err != nil {
		return err
	}
	return shareLock(h.path("codex", "auth.json"), filepath.Join(theirs, "auth.lock"), h.path("codex", "auth.lock"))
}

// shareLock has Codex lock a login that is shared by the user's lock, which
// is beside the login and holds nothing: one it made here goes.
func shareLock(login, theirs, ours string) error {
	if fi, err := os.Lstat(login); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return unshareFile(ours)
	}
	if to, err := os.Readlink(ours); err == nil && to == theirs {
		return nil
	}
	if err := os.Remove(ours); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Symlink(theirs, ours) // Codex makes the file where there is none
}

// unshareFile takes away the link shareFile made, and no file.
func unshareFile(ours string) error {
	fi, err := os.Lstat(ours)
	if errors.Is(err, fs.ErrNotExist) || err == nil && fi.Mode()&fs.ModeSymlink == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	return os.Remove(ours)
}

// shareFile makes ours a link to theirs, unless ours is a file of its own:
// a login of the chat's. Codex renews a login in the file a link names, so
// the two stay one. Where the system makes no links (Windows, mostly), the
// chat needs a login of its own; a copy would end the user's when renewed.
func shareFile(theirs, ours string) error {
	if fi, err := os.Lstat(ours); err == nil {
		if fi.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		if err := os.Remove(ours); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(theirs); err == nil {
		_ = os.Symlink(theirs, ours)
	}
	return nil
}

// Only commands run by Codex get the original home, so the bijou CLI
// finds the app's settings and socket even with a private Codex home.
func codexConfig(home string) string {
	return "# " + generated + `
approval_policy = "on-request"
sandbox_mode = "workspace-write"
web_search = "live"
check_for_update_on_startup = false
cli_auth_credentials_store = "file"
# No AGENTS.md of a folder around this one.
project_root_markers = []

[sandbox_workspace_write]
network_access = true

[history]
persistence = "none"

[features]
# The connectors of the user's ChatGPT account.
apps = false

[shell_environment_policy.set]
` + homeVar() + " = " + tomlString(home) + "\n"
}

// tomlString quotes s as TOML's basic string, whose escapes are JSON's.
func tomlString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}
	return string(b)
}
