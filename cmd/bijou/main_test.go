package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/hub"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// sockDir is short: a socket's path may not pass 104 bytes on macOS, which
// t.TempDir's often does.
var sockDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bj")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sockDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

var sockN atomic.Int64

// app is a running app that answers what a test gives it, and panics on
// anything else.
type app struct {
	agentapi.Provider
	st agentapi.Status
}

func (a *app) Favorites(context.Context) (agentapi.Favorites, error) {
	return agentapi.FavoritesOf([]hub.Favorite{{Item: hub.Item{Source: hub.YouTube, ID: "yt1", Title: "Saved", Duration: time.Minute}, SavedAt: time.Now()}}, true), nil
}

func (a *app) Status() agentapi.Status { return a.st }

// testCLI is a run's paths, a socket of its own and no settings.json, and
// its output.
func testCLI(t *testing.T) (cli, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	return cli{
		paths: agentapi.Paths{
			Data: dir, Cache: filepath.Join(dir, "cache"), Settings: filepath.Join(dir, "settings.json"),
			Log: filepath.Join(dir, "logs", "app.log"), Socket: filepath.Join(sockDir, fmt.Sprintf("%d.sock", sockN.Add(1))),
		},
		stdout: &out, stderr: &errOut,
	}, &out, &errOut
}

func serve(t *testing.T, c cli, st agentapi.Status) {
	t.Helper()
	serveApp(t, c, &app{st: st})
}

func serveApp(t *testing.T, c cli, p agentapi.Provider) {
	t.Helper()
	srv, err := agentapi.Listen(c.paths.Socket, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
}

func decodeStatus(t *testing.T, out *bytes.Buffer) agentapi.Status {
	t.Helper()
	var st agentapi.Status
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("stdout is not a status: %v\n%s", err, out)
	}
	return st
}

// #20's acceptance: with the app running and reading on, status answers;
// with reading off it exits 6; with the app not running it answers from
// settings.json with running false and exits 0.
func TestStatus(t *testing.T) {
	t.Parallel()
	t.Run("not running", func(t *testing.T) {
		t.Parallel()
		c, out, errOut := testCLI(t)
		if code := run([]string{"status"}, c); code != exitOK {
			t.Fatalf("exit %d; %s", code, errOut)
		}
		st := decodeStatus(t, out)
		if st.Schema != agentapi.StatusSchema || st.Running || st.AgentRead || st.Socket != c.paths.Socket || st.DataDir != c.paths.Data {
			t.Fatalf("status = %+v", st)
		}
		if !strings.Contains(errOut.String(), "设置 → 通用 → 本机 Agent") {
			t.Fatalf("no hint where to turn reading on: %q", errOut)
		}
	})
	t.Run("not running, reading on", func(t *testing.T) {
		t.Parallel()
		c, out, errOut := testCLI(t)
		os.WriteFile(c.paths.Settings, []byte(`{"agentRead":true,"agentControl":true}`), 0o644)
		if code := run([]string{"status"}, c); code != exitOK {
			t.Fatalf("exit %d; %s", code, errOut)
		}
		if st := decodeStatus(t, out); st.Running || !st.AgentRead || !st.AgentControl {
			t.Fatalf("status = %+v", st)
		}
		if errOut.Len() > 0 {
			t.Fatalf("stderr: %q", errOut)
		}
	})
	t.Run("running, reading off", func(t *testing.T) {
		t.Parallel()
		c, out, errOut := testCLI(t)
		serve(t, c, agentapi.Status{Version: "0.3.0", Modes: agentapi.ModeStates(nil, nil)})
		if code := run([]string{"status"}, c); code != exitDisabled {
			t.Fatalf("exit %d, want %d", code, exitDisabled)
		}
		if st := decodeStatus(t, out); !st.Running || st.AgentRead || st.Version != "0.3.0" {
			t.Fatalf("status = %+v", st)
		}
		if !strings.Contains(errOut.String(), "本机 Agent") {
			t.Fatalf("no hint: %q", errOut)
		}
	})
	t.Run("running, reading on", func(t *testing.T) {
		t.Parallel()
		c, out, errOut := testCLI(t)
		serve(t, c, agentapi.Status{Version: "0.3.0", AgentRead: true, Modes: agentapi.ModeStates(nil, nil)})
		if code := run([]string{"status"}, c); code != exitOK {
			t.Fatalf("exit %d; %s", code, errOut)
		}
		if st := decodeStatus(t, out); !st.Running || !st.AgentRead || st.Socket != c.paths.Socket {
			t.Fatalf("status = %+v", st)
		}
		if errOut.Len() > 0 {
			t.Fatalf("stderr: %q", errOut)
		}
	})
}

// JSON when stdout is not a terminal, text when it is; --json, --pretty and
// --format before or after the command; a bad command line exits 2.
func TestFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		tty  bool
		code int
		out  string // in stdout
	}{
		{[]string{"status"}, false, exitOK, `{"schema":"bijou.status/v1"`},
		{[]string{"status"}, true, exitOK, "running       false\n"},
		{[]string{"--json", "status"}, true, exitOK, `{"schema":"bijou.status/v1"`},
		{[]string{"status", "--json"}, true, exitOK, `{"schema":"bijou.status/v1"`},
		{[]string{"--pretty", "status"}, true, exitOK, "{\n  \"schema\": \"bijou.status/v1\""},
		{[]string{"status", "--format", "text"}, false, exitOK, "agentRead     off\n"},
		{[]string{"--format=json", "--timeout", "2s", "status"}, true, exitOK, `{"schema"`},
		{[]string{"status", "--format", "yaml"}, false, exitUsage, ""},
		{[]string{"status", "extra"}, false, exitUsage, ""},
		{[]string{"status", "--nope"}, false, exitUsage, ""},
		{[]string{"nope"}, false, exitUsage, ""},
		{nil, false, exitUsage, ""},
		{[]string{"help"}, false, exitOK, "用法：bijou"},
		{[]string{"-h"}, false, exitOK, "用法：bijou"},
	} {
		c, out, errOut := testCLI(t)
		c.tty = tc.tty
		if code := run(tc.args, c); code != tc.code || !strings.Contains(out.String(), tc.out) {
			t.Errorf("bijou %q (tty %v): exit %d, want %d; stdout %q, stderr %q", tc.args, tc.tty, code, tc.code, out, errOut)
		}
	}
}

func TestExitCodes(t *testing.T) {
	for code, want := range map[string]int{
		agentapi.CodeBadRequest:    2,
		agentapi.CodeAppNotRunning: 3,
		agentapi.CodeUnsupported:   4,
		agentapi.CodeNeedsLogin:    5,
		agentapi.CodeAgentDisabled: 6,
		agentapi.CodeNotFound:      1,
		agentapi.CodeRestricted:    1,
		agentapi.CodeNoTranscript:  1,
		agentapi.CodeInternal:      1,
		agentapi.CodeBusy:          1,
	} {
		if got := exitCode(code); got != want {
			t.Errorf("exitCode(%s) = %d, want %d", code, got, want)
		}
	}
}

func TestFavorites(t *testing.T) {
	c, out, _ := testCLI(t)
	serve(t, c, agentapi.Status{AgentRead: true})
	if got := run([]string{"favorites", "--json"}, c); got != exitOK {
		t.Fatalf("exit %d: %s", got, out)
	}
	var list agentapi.Favorites
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || !list.Live || len(list.Items) != 1 || list.Items[0].Dur != 60 || list.Items[0].SavedAt.IsZero() {
		t.Fatalf("bad favorites: %s", out)
	}
}

// Flags may come after a command's other arguments, and -10s is one of
// those.
func TestParseArgs(t *testing.T) {
	for _, tc := range []struct {
		args, rest []string
		target     string
		by         bool
	}{
		{[]string{"text", "--target", "main", "--by", "more"}, []string{"text", "more"}, "main", true},
		{[]string{"--target=main", "-10s"}, []string{"-10s"}, "main", false},
		{[]string{"-10s", "-target", "main"}, []string{"-10s"}, "main", false},
		{[]string{"--by", "--", "--target", "x"}, []string{"--target", "x"}, "", true},
		{[]string{"--target", "--"}, nil, "--", false},
		{[]string{"-"}, []string{"-"}, "", false},
	} {
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		target, by := fs.String("target", "", ""), fs.Bool("by", false, "")
		rest, err := parseArgs(fs, tc.args)
		if err != nil || !slices.Equal(rest, tc.rest) || *target != tc.target || *by != tc.by {
			t.Errorf("%q: %q target %q by %v, %v", tc.args, rest, *target, *by, err)
		}
	}
}
