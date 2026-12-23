package agentchat

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// BIJOU_AGENTCHAT=codex,claude,opencode BIJOU_AGENTCHAT_CLI=<bijou> go test
// -run TestLive -v asks the user's own agents, which costs them a little.
func TestLive(t *testing.T) {
	ids := os.Getenv("BIJOU_AGENTCHAT")
	if ids == "" {
		t.Skip("BIJOU_AGENTCHAT names the agents to ask")
	}
	dir := os.Getenv("BIJOU_AGENTCHAT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	prompts := []string{"运行 bijou status 看看 Bijou 的版本开关，再把版本号写进当前目录的 note.txt，然后用 curl -sI https://example.com 看看状态码。一句话说说结果。"}
	if p := os.Getenv("BIJOU_AGENTCHAT_ASK"); p != "" {
		prompts = strings.Split(p, "|")
	}
	h := Home{Dir: dir, CLI: os.Getenv("BIJOU_AGENTCHAT_CLI")}
	for _, rt := range Runtimes {
		if !slices.Contains(strings.Split(ids, ","), rt.ID) {
			continue
		}
		t.Run(rt.ID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			defer cancel()
			start := time.Now()
			var answer strings.Builder
			s, err := h.Open(ctx, rt, "", Handler{
				Text: func(s string) { answer.WriteString(s) },
				Tool: func(tool Tool) { t.Logf("tool %+v", tool) },
				Ask: func(_ context.Context, q Question) string {
					t.Logf("ask %+v", q)
					for _, a := range q.Answers {
						if a.Allow && !a.Keep {
							return a.ID
						}
					}
					return ""
				},
				Options: func(o []Option) {
					for _, o := range o {
						t.Logf("option %s = %s of %d", o.ID, o.Value, len(o.Choices))
					}
				},
			}, func(what string) { t.Log(what) })
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			t.Logf("open after %v", time.Since(start))
			for _, p := range prompts {
				answer.Reset()
				if err := s.Prompt(ctx, p); err != nil {
					t.Fatal(err)
				}
				t.Logf("%v: %s", time.Since(start), answer.String())
			}
		})
	}
}
