// Package agentapi is the bijou CLI's way into the running app (#19, #20):
// HTTP/1.1 with JSON bodies over a Unix domain socket beside settings.json,
// under /agent/v1/. It holds the server, the client and the schema they
// share, and nothing of the UI, so cmd/bijou builds without mygo or cgo.
package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/hub"
	"github.com/jxu-dev-c/Bijou/internal/profile"
)

// StatusSchema names the shape and version of status's answer, in its schema
// field, as each answer's schema does.
const StatusSchema = "bijou.status/v1"

// Error codes, which every route and the CLI share (docs/agent-cli.md).
const (
	CodeAppNotRunning = "app_not_running"
	CodeAgentDisabled = "agent_disabled"
	CodeUnsupported   = "unsupported"
	CodeNeedsLogin    = "needs_login"
	CodeRestricted    = "restricted"
	CodeNoTranscript  = "no_transcript"
	CodeNotFound      = "not_found"
	CodeBadRequest    = "bad_request"
	CodeBusy          = "busy"     // another job runs, of which there is one at a time
	CodeInternal      = "internal" // anything else that failed
)

// Actions an error asks of the user, as internal/core's do of the TV.
const (
	ActionNone     = "none"
	ActionLaunch   = "launch"   // open Bijou
	ActionSettings = "settings" // turn the agent's switch on in Bijou's settings
	ActionLogin    = "login"    // sign in to the mode
)

// Error is what a request that fails answers, as {"error": {...}}: the
// code, message and action of internal/core's errors, and its HTTP status.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Action  string `json:"action"`
	// LastFocused goes with not_found for a slot that plays nothing.
	LastFocused *LastFocused `json:"lastFocused,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// NewError is an error of code, with the status and action that code has.
func NewError(code, message string) *Error {
	e := &Error{Code: code, Message: message, Action: ActionNone, Status: http.StatusInternalServerError}
	switch code {
	case CodeBadRequest:
		e.Status = http.StatusBadRequest
	case CodeNotFound, CodeNoTranscript:
		e.Status = http.StatusNotFound
	case CodeBusy:
		e.Status = http.StatusConflict
	case CodeUnsupported:
		e.Status = http.StatusNotImplemented
	case CodeNeedsLogin:
		e.Status, e.Action = http.StatusUnauthorized, ActionLogin
	case CodeRestricted:
		e.Status = http.StatusForbidden
	case CodeAgentDisabled:
		e.Status, e.Action = http.StatusForbidden, ActionSettings
	case CodeAppNotRunning:
		e.Status, e.Action = http.StatusServiceUnavailable, ActionLaunch
	}
	return e
}

// ReadDisabled is what a command answers while the user has not let the
// agent read.
func ReadDisabled() *Error {
	return NewError(CodeAgentDisabled, "Bijou 没有允许本机 Agent 读取：在设置 → 通用 → 本机 Agent 里打开")
}

// AsError is err as bijou answers it, what it names of the network without
// signatures.
func AsError(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return NewError(CodeInternal, "请求超时")
	}
	return NewError(CodeInternal, PublicText(err.Error()))
}

// Code is err's error code: CodeInternal for an error that is not an *Error.
func Code(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return CodeInternal
}

// Status is what bijou status answers: whether the app runs, where it
// keeps its data, the agent's two switches and the modes it lists.
type Status struct {
	Schema       string      `json:"schema"`
	Running      bool        `json:"running"`
	Version      string      `json:"version,omitempty"` // the app's, known while it runs
	AgentRead    bool        `json:"agentRead"`
	AgentControl bool        `json:"agentControl"`
	DataDir      string      `json:"dataDir"`
	CacheDir     string      `json:"cacheDir"`
	LogFile      string      `json:"logFile"`
	Socket       string      `json:"socket"`
	Modes        []ModeState `json:"modes"`
}

// ModeState tells whether a mode is in the app's lists (not hiddenModes).
type ModeState struct {
	Source  hub.Source `json:"source"`
	Enabled bool       `json:"enabled"`
}

// Modes are the app's modes in its own order: the source Target and Item
// name each by, and the name settings.json keeps it by (appMode.String).
var Modes = []struct {
	Source  hub.Source
	Setting string
}{
	{hub.Bili, "bilibili"},
	{hub.YouTube, "youtube"},
}

// ModeStates are Modes with each one hidden left out of the lists.
func ModeStates(order, hidden []string) []ModeState {
	out := make([]ModeState, len(Modes))
	for i, m := range Modes {
		out[i] = ModeState{Source: m.Source, Enabled: true}
		for _, h := range hidden {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == m.Setting || h == string(m.Source) {
				out[i].Enabled = false
			}
		}
	}
	// Upgrading a profile can leave both remaining sources hidden.
	// Match the desktop's first visible channel, not always the first ID.
	for _, m := range out {
		if m.Enabled {
			return out
		}
	}
	for _, name := range order {
		for i, m := range Modes {
			if name == m.Setting {
				out[i].Enabled = true
				return out
			}
		}
	}
	out[0].Enabled = true
	return out
}

// Paths are where the app keeps what bijou reads.
type Paths struct {
	Data     string // beside the settings: Bijou under the config folder
	Cache    string
	Settings string
	Log      string
	Socket   string
}

// DefaultPaths are the app's paths for this user.
func DefaultPaths() (Paths, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	data := profile.Dir(config)
	return Paths{
		Data:     data,
		Cache:    filepath.Join(cache, "Bijou"),
		Settings: filepath.Join(data, "settings.json"),
		Log:      filepath.Join(data, "logs", "app.log"),
		Socket:   filepath.Join(data, "agent.sock"),
	}, nil
}

// OfflineStatus is the status of an app that does not run, read from its
// settings.json as the app reads it: no file is a first launch's, and a
// damaged one leaves the defaults, both switches off.
func OfflineStatus(p Paths) Status {
	var s struct {
		AgentRead    bool     `json:"agentRead"`
		AgentControl bool     `json:"agentControl"`
		ModeOrder    []string `json:"modeOrder"`
		HiddenModes  []string `json:"hiddenModes"`
	}
	if b, err := os.ReadFile(p.Settings); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return Status{
		Schema:       StatusSchema,
		AgentRead:    s.AgentRead,
		AgentControl: s.AgentControl,
		DataDir:      p.Data,
		CacheDir:     p.Cache,
		LogFile:      p.Log,
		Socket:       p.Socket,
		Modes:        ModeStates(s.ModeOrder, s.HiddenModes),
	}
}
