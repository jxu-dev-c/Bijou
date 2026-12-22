package agentchat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The adapters that speak ACP for Codex and Claude Code, each pinned with
// all it depends on by its package-lock.json.
//
//go:embed npm
var npmFiles embed.FS

const minNode = "22.0.0"

// adapter installs name's ACP adapter unless it is there, and is the command
// that runs it. Codex and Claude Code themselves are optional dependencies of
// the adapters, which --omit=optional leaves out: the user's own run.
func (h Home) adapter(ctx context.Context, env environ, name, pkg string, progress func(string)) ([]string, error) {
	node, npm := env.look("node"), env.look("npm")
	if node == "" || npm == "" {
		return nil, userError("%s 需要 Node.js 22 或更新的版本来连接", name)
	}
	if v, err := version(ctx, env, node); err != nil || older(v, minNode) {
		return nil, userError("需要 Node.js 22 或更新的版本，现在是 %s", v)
	}
	manifest, err := npmFiles.ReadFile("npm/" + pkg + "/package.json")
	if err != nil {
		return nil, err
	}
	lock, err := npmFiles.ReadFile("npm/" + pkg + "/package-lock.json")
	if err != nil {
		return nil, err
	}
	dir := h.path("adapters", fmt.Sprintf("%s-%.4x", pkg, sha256.Sum256(lock)))
	run := []string{node, filepath.Join(dir, "node_modules", "@agentclientprotocol", pkg, "dist", "index.js")}
	if _, err := os.Stat(run[1]); err == nil {
		return run, nil
	}

	progress("第一次使用，正在下载连接组件…")
	if err := os.MkdirAll(h.path("adapters"), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(h.path("adapters"), "tmp-") // renamed once whole
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for file, b := range map[string][]byte{"package.json": manifest, "package-lock.json": lock} {
		if err := os.WriteFile(filepath.Join(tmp, file), b, 0o600); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err := output(ctx, env, tmp, npm, "ci", "--omit=optional", "--ignore-scripts", "--no-audit", "--no-fund", "--loglevel=error"); err != nil {
		return nil, fmt.Errorf("连接组件没装好：%w", err)
	}
	old, _ := filepath.Glob(h.path("adapters", pkg+"-*"))
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	for _, o := range old {
		os.RemoveAll(o)
	}
	return run, nil
}

// output is what a program run in dir prints; its error says what the
// program did.
func output(ctx context.Context, env environ, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = time.Second // its children may hold its pipes
	quiet(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if err != nil {
		if said := strings.TrimSpace(stderr.String()); said != "" {
			err = fmt.Errorf("%w：%s", err, said)
		}
	}
	return out, err
}
