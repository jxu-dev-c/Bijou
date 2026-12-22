package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// The skill that tells an agent bijou is there. It says little, and leaves
// the rest to bijou help and -h.

//go:embed skill/SKILL.md
var skillMD string

//go:embed skill/install.mjs
var skillInstaller string

// skillsPackage finds the agents and installs for them:
// github.com/vercel-labs/skills, at a version tried with install.mjs.
const skillsPackage = "skills@1.11.0"

const (
	skillSchema        = "bijou.skill/v1"
	skillInstallSchema = "bijou.skillInstall/v1"
	skillTimeout       = 3 * time.Minute // npm downloads the package
)

type skillTarget struct {
	Agent   string `json:"agent"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message,omitempty"` // why it failed
}

type skillInstalled struct {
	Schema    string        `json:"schema"`
	Installed []skillTarget `json:"installed"`
	Failed    []skillTarget `json:"failed"`
}

func skillShow(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		v := struct {
			Schema  string `json:"schema"`
			Content string `json:"content"`
		}{skillSchema, skillMD}
		return r.show(v, func(w io.Writer) { io.WriteString(w, skillMD) })
	}
}

func skillInstall(fs *flag.FlagSet) func(r *request) error {
	agent := fs.String("agent", "", "只装给这些 Agent，逗号分隔，如 claude-code,codex；默认是检测到的全部")
	return func(r *request) error {
		var agents []string
		for a := range strings.SplitSeq(*agent, ",") {
			if a = strings.TrimSpace(a); a != "" {
				agents = append(agents, a)
			}
		}
		res, err := installSkill(r, agents)
		if err != nil {
			return err
		}
		if len(res.Installed)+len(res.Failed) == 0 {
			return agentapi.NewError(agentapi.CodeNotFound, "没有检测到 Agent，可以用 --agent 指定，如 --agent claude-code")
		}
		if err := r.show(res, func(w io.Writer) {
			for _, t := range res.Installed {
				row(w, "已安装", t.Agent, t.Path)
			}
			for _, t := range res.Failed {
				row(w, "没装上", t.Agent, t.Message)
			}
		}); err != nil {
			return err
		}
		if len(res.Failed) > 0 {
			return exitErr(exitError)
		}
		return nil
	}
}

// installSkill has skillsPackage install the skill, all of it from a
// directory that is gone afterwards.
func installSkill(r *request, agents []string) (skillInstalled, error) {
	res := skillInstalled{Schema: skillInstallSchema, Installed: []skillTarget{}, Failed: []skillTarget{}}
	for _, tool := range []string{"npm", "node"} {
		if _, err := exec.LookPath(tool); err != nil {
			return res, agentapi.NewError(agentapi.CodeUnsupported, "安装 skill 需要 Node.js 22.20 或更新的版本；也可以把 bijou skill show 的输出存成 Agent 的 skills/bijou/SKILL.md")
		}
	}
	dir, err := os.MkdirTemp("", "bijou-skill-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(dir)
	if err := os.Mkdir(filepath.Join(dir, "bijou"), 0o755); err != nil {
		return res, err
	}
	for name, text := range map[string]string{"bijou/SKILL.md": skillMD, "install.mjs": skillInstaller} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			return res, err
		}
	}
	ctx, cancel := context.WithTimeout(r.ctx, r.timeout)
	defer cancel()
	if _, err := runIn(ctx, dir, "npm", "install", "--prefix", dir, "--engine-strict", "--ignore-scripts", "--no-audit", "--no-fund", "--loglevel=error", skillsPackage); err != nil {
		return res, err
	}
	out, err := runIn(ctx, dir, "node", append([]string{"install.mjs"}, agents...)...)
	if err != nil {
		return res, err
	}
	return res, json.Unmarshal(out, &res)
}

// runIn is what a program run in dir prints; its error says what the
// program did.
func runIn(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second // npm's children may hold its pipes
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		return nil, agentapi.NewError(agentapi.CodeInternal, "没装完就停了："+ctx.Err().Error())
	case err != nil:
		return nil, agentapi.NewError(agentapi.CodeInternal, fmt.Sprintf("%s 出错（%v）：%s", name, err, strings.TrimSpace(stderr.String())))
	}
	return out, nil
}
