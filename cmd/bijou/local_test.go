package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/leaktest"
)

// offlineCommands answer from the app's files when it does not run.
var offlineCommands = [][]string{
	{"status"},
	{"config", "get"},
	{"config", "get", "aiSub"},
	{"config", "get", "aiSub.apiKey"},
	{"config", "get", "proxyUrl"},
	{"history", "--local"},
	{"searches"},
	{"downloads"},
	{"favorites"},
	{"notes", "list"},
	{"notes", "list", "--target", "bili:BV1xx411c7mD"},
	{"notes", "show", "n_1"},
	{"notes", "export"},
}

func decode[T any](t *testing.T, out *bytes.Buffer) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	return v
}

// With the app not running, bijou reads its files: no secret comes out, in
// JSON or as text, and nothing in the data directory changes.
func TestOfflineCommands(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "text"} {
		c, out, errOut := testCLI(t)
		leaktest.Write(t, c.paths.Data)
		before := leaktest.Snapshot(t, c.paths.Data)
		for _, args := range offlineCommands {
			out.Reset()
			format := format
			if format == "text" && slices.Equal(args, []string{"notes", "export"}) {
				format = "md"
			}
			name := strings.Join(args, " ") + " as " + format
			if code := run(append(slices.Clone(args), "--format", format), c); code != exitOK || out.Len() == 0 {
				t.Errorf("%s: exit %d; %q %s", name, code, out, errOut)
			}
			leaktest.Check(t, name, append(out.Bytes(), errOut.Bytes()...))
			if format == "json" && !strings.Contains(out.String(), `"live":false`) && args[0] != "status" && args[1] != "show" {
				t.Errorf("%s does not say it is not live: %s", name, out)
			}
		}
		if after := leaktest.Snapshot(t, c.paths.Data); after != before {
			t.Errorf("the data directory changed:\n%s\nwas\n%s", after, before)
		}
	}
}

// The read switch holds for the files as for the app: off, or never turned
// on, the commands exit 6.
func TestOfflineCommandsNeedReading(t *testing.T) {
	t.Parallel()
	for _, settings := range []string{"", `{"agentRead":false}`, `{"agentRead":tr`} {
		c, out, _ := testCLI(t)
		leaktest.Write(t, c.paths.Data)
		os.Remove(c.paths.Settings)
		if settings != "" {
			os.WriteFile(c.paths.Settings, []byte(settings), 0o600)
		}
		for _, args := range offlineCommands[1:] {
			out.Reset()
			if code := run(append([]string{"--json"}, args...), c); code != exitDisabled || !strings.Contains(out.String(), `"agent_disabled"`) {
				t.Errorf("%q with settings %q: exit %d; %s", args, settings, code, out)
			}
		}
	}
}

func TestOfflineAnswers(t *testing.T) {
	t.Parallel()
	c, out, _ := testCLI(t)
	leaktest.Write(t, c.paths.Data)
	do := func(args ...string) *bytes.Buffer {
		t.Helper()
		out.Reset()
		if code := run(args, c); code != exitOK {
			t.Fatalf("%q: exit %d; %s", args, code, out)
		}
		return out
	}

	// What the user deleted, and a removed platform's, are not given.
	h := decode[agentapi.History](t, do("history", "--local"))
	if len(h.Items) != 2 || !h.Items[0].Live || h.Items[1].ID != "BV1xx411c7mD" || h.Items[1].Pos != 60 {
		t.Fatalf("history = %+v", h)
	}
	if h = decode[agentapi.History](t, do("history", "--source", "bili", "--unfinished", "--limit", "1")); len(h.Items) != 1 || h.Items[0].Source != "bili" {
		t.Fatalf("history of bili = %+v", h)
	}
	if h = decode[agentapi.History](t, do("history", "--since", "2026-12-14")); len(h.Items) != 1 {
		t.Fatalf("history since = %+v", h)
	}
	if s := decode[agentapi.Searches](t, do("searches", "--source", "bili")); len(s.Items) != 1 || s.Items[0].Query != "全局" || s.Items[0].Source != "" {
		t.Fatalf("searches = %+v", s)
	}
	if d := decode[agentapi.Downloads](t, do("downloads")); len(d.Items) != 1 || d.Items[0].Path != "/tmp/a.mp4" || d.Items[0].Completed || d.Items[0].Error == "" {
		t.Fatalf("downloads = %+v", d)
	}
	if f := decode[agentapi.Favorites](t, do("favorites")); len(f.Items) != 1 || f.Items[0].Ref != 123 {
		t.Fatalf("favorites = %+v", f)
	}
	for key, want := range map[string]any{
		"volume": 0.4, "danmaku": true, "aiSub.apiKey": "<redacted:set>", "aiSub.model": "whisper-1",
		"keyBindings.speedUp": "Shift+Period", "proxyUrl": "http://127.0.0.1:7890",
		"aiSub.baseUrl": "https://asr.example.com/v1", "subtitles": true,
	} {
		if got := decode[agentapi.Config](t, do("config", "get", key)); got.Value != want || got.Key != key {
			t.Errorf("config get %s = %v, want %v", key, got.Value, want)
		}
	}
	for _, args := range [][]string{{"config", "get", "douyinToken"}, {"config", "get", "aiSub.oldSecret"}, {"config", "get", "volume.x"}, {"history", "--source", "douyin"}, {"history", "--limit", "-1"}} {
		if code := run(args, c); code != exitUsage {
			t.Errorf("%q: exit %d, want %d", args, code, exitUsage)
		}
	}
}

// A profile upgraded from the app's old name stays where it was.
func TestLegacyProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	t.Setenv("LocalAppData", filepath.Join(home, "LocalAppData"))
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(config, "Douyin")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	leaktest.Write(t, legacy)
	c, out, _ := testCLI(t)
	if c.paths, err = agentapi.DefaultPaths(); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"history"}, c); code != exitOK || len(decode[agentapi.History](t, out).Items) != 2 {
		t.Fatalf("exit %d; %s", code, out)
	}
}
