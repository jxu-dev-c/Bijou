package main

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The skill stays short, and names only commands bijou has.
func TestSkillShow(t *testing.T) {
	t.Parallel()
	c, out, errOut := testCLI(t)
	if code := run([]string{"skill", "show"}, c); code != exitOK {
		t.Fatalf("exit %d; %s", code, errOut)
	}
	md := out.String()
	if !strings.HasPrefix(md, "---\nname: bijou\ndescription: ") {
		t.Errorf("frontmatter: %q", md)
	}
	if n := strings.Count(md, "\n"); n > 30 {
		t.Errorf("SKILL.md has %d lines; details belong in bijou help and -h", n)
	}
	for _, m := range regexp.MustCompile("`bijou ([a-z ]+)").FindAllStringSubmatch(md, -1) {
		name := strings.TrimSpace(m[1])
		if _, _, ok := find(strings.Fields(name)); name != "" && name != "help" && !ok {
			t.Errorf("SKILL.md names %q, which bijou does not have", name)
		}
	}
}

// fakeNode puts an npm that does nothing and a node that runs script on PATH.
func fakeNode(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"npm": "exit 0", "node": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestSkillInstall(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		args         []string
		code         int
		want         string
	}{
		{"detected", `[ $# = 1 ] && [ -f bijou/SKILL.md ] && echo '{"installed":[{"agent":"codex","path":"/x"}],"failed":[]}'`, nil, exitOK, `{"schema":"bijou.skillInstall/v1","installed":[{"agent":"codex","path":"/x"}],"failed":[]}`},
		{"named", `echo "{\"installed\":[{\"agent\":\"$2+$3\"}],\"failed\":[]}"`, []string{"--agent", "codex, pi"}, exitOK, `"codex+pi"`},
		{"none", `echo '{"installed":[],"failed":[]}'`, nil, exitError, `"not_found"`},
		{"one failed", `echo '{"installed":[],"failed":[{"agent":"codex","message":"no"}]}'`, nil, exitError, `"message":"no"`},
		{"broken", `echo boom >&2; exit 1`, nil, exitError, "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeNode(t, tc.script)
			c, out, errOut := testCLI(t)
			if code := run(append([]string{"skill", "install"}, tc.args...), c); code != tc.code || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("exit %d, want %d; %s%s", code, tc.code, out, errOut)
			}
		})
	}
	t.Run("no node", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		c, out, _ := testCLI(t)
		if code := run([]string{"skill", "install"}, c); code != exitUnsupported || !strings.Contains(out.String(), "bijou skill show") {
			t.Fatalf("exit %d; %s", code, out)
		}
	})
}
