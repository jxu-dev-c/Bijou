package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jxu-dev-c/Bijou/internal/companion"
)

// Turning on 客厅伴侣服务 serves a TV that pairs by the code shown: it gets
// this machine's sign-ins, and the setting is saved.
func TestCompanionServiceServesAPairedTV(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	sess := filepath.Join(root, "Bijou", "bilibili-session.json")
	if err := os.MkdirAll(filepath.Dir(sess), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(sess, []byte(`{"SESSDATA":"desk"}`), 0o600)

	a := &app{settingsFile: filepath.Join(root, "Bijou", "settings.json")}
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil || !a.current().Companion {
		t.Fatalf("service not on: %q", a.comp.err)
	}
	code, _ := a.comp.srv.NewCode()
	tv := companion.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv-1", "客厅电视")
	ctx := context.Background()
	if _, err := tv.Pair(ctx, "127.0.0.1", a.comp.srv.Port(), code); err != nil {
		t.Fatal(err)
	}
	info, err := tv.Ping(ctx)
	if err != nil || !slices.Contains(info.Capabilities, companion.CapYTSign) {
		t.Fatalf("YouTube unavailable on paired desktop: %v, %v", info, err)
	}
	exp, err := tv.Export(ctx, companion.PartSessions)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Files) != 1 || exp.Files[0].Path != "bilibili-session.json" || string(exp.Files[0].Data) != `{"SESSDATA":"desk"}` {
		t.Fatalf("export = %+v", exp.Files)
	}
	a.setCompanion(false, false)
	if a.comp.srv != nil || a.current().Companion {
		t.Fatal("service still on")
	}
}

func TestCompanionOnlyExportsTVSettings(t *testing.T) {
	home := t.TempDir()
	for _, env := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(env, home)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Bijou")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	config := `{"proxyUrl":"http://localhost:7890","danmakuBlock":["spoiler"],"aiSub":{"apiKey":"private"},"unknown":"obsolete"}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := companionExport(t.Context(), []string{companion.PartConfig, "unknown"})
	if err != nil || len(exp.Files) != 1 || exp.Files[0].Path != "settings.json" || string(exp.Files[0].Data) != `{"proxyUrl":"http://localhost:7890","danmakuBlock":["spoiler"]}` {
		t.Fatalf("settings sent to TV = %+v, %v", exp.Files, err)
	}
}
