package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/companion"
)

func newImportCore(t *testing.T) *Core {
	t.Helper()
	return &Core{
		env:   &env{profileDir: filepath.Join(t.TempDir(), "Bijou"), cacheDir: t.TempDir(), settings: openSettings("")},
		modes: map[Mode]*lazyMode{ModeBili: {mode: ModeBili}},
	}
}

func TestSlowUploadDoesNotHoldProfiles(t *testing.T) {
	c := newImportCore(t)
	pr, pw := io.Pipe()
	var got map[string]string
	done := make(chan error, 1)
	go func() {
		_, err := c.usingModes(func(r *http.Request) (any, error) {
			return nil, decodeBody(r, &got)
		})(httptest.NewRequest("POST", "/api/v1/play", pr))
		done <- err
	}()
	io.WriteString(pw, `{"url":`)
	if !c.profileMu.TryLock() {
		t.Fatal("a request still uploading its body blocks companion import")
	}
	c.profileMu.Unlock()
	io.WriteString(pw, `"https://tv.example/config"}`)
	pw.Close()
	if err := <-done; err != nil || got["url"] != "https://tv.example/config" {
		t.Fatalf("body = %v, %v", got, err)
	}
}

func TestOverlappingSyncsKeepNewestSnapshot(t *testing.T) {
	var mu sync.Mutex
	exports := 0
	firstHeld := make(chan struct{})
	release := make(chan struct{})
	srv := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "PC"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			mu.Lock()
			exports++
			n := exports
			mu.Unlock()
			if n == 1 {
				close(firstHeld)
				<-release
			}
			return companion.Export{Files: []companion.File{
				{Path: "bilibili-session.json", Data: fmt.Appendf(nil, `{"SESSDATA":"snapshot-%d"}`, n)},
			}}, nil
		},
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c := startCore(t, Config{DeviceID: "tv", DeviceName: "TV"})
	events := dialWS(t, c, "/api/v1/events")
	code, _ := srv.NewCode()
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srv.Port(), "code": code}, nil); st != 200 {
		t.Fatalf("pair: %d", st)
	}
	<-firstHeld // the core's own sync after pairing has the older snapshot
	synced := make(chan int, 1)
	go func() { synced <- call(t, c, "POST", "/api/v1/companion/sync", nil, nil) }() // the TV app's sync
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := exports
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	if st := <-synced; st != 200 {
		t.Fatalf("sync: %d", st)
	}
	readEvent(t, events, EvToast) // the pairing's own sync has finished
	mu.Lock()
	want := fmt.Sprintf(`{"SESSDATA":"snapshot-%d"}`, exports)
	mu.Unlock()
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "bilibili-session.json")); err != nil || string(got) != want {
		t.Fatalf("session after overlapping syncs = %s, %v; want %s", got, err, want)
	}
}
