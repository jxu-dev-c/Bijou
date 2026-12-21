package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Routes, under /agent/v1/.
const (
	RouteStatus    = "/agent/v1/status"
	RouteNow       = "/agent/v1/now"
	RouteConfig    = "/agent/v1/config"
	RouteHistory   = "/agent/v1/history"
	RouteSearches  = "/agent/v1/searches"
	RouteDownloads = "/agent/v1/downloads"
	RouteFavorites = "/agent/v1/favorites"
)

// Provider is the running app, as the server reads it. Its methods are
// called off the UI thread, and give up when ctx ends.
type Provider interface {
	// Status is the app's status; the server fills in Schema, Running
	// and Socket.
	Status() Status

	Now(ctx context.Context) (NowPlaying, error)
	Config(ctx context.Context, key string) (Config, error)
	History(ctx context.Context, q ListQuery) (History, error)
	Searches(ctx context.Context, q ListQuery) (Searches, error)
	Downloads(ctx context.Context) (Downloads, error)
	Favorites(ctx context.Context) (Favorites, error)
}

// Server answers the bijou CLI on a Unix domain socket.
type Server struct {
	p    Provider
	path string
	srv  *http.Server
}

// Listen serves p on the socket at path. A socket file left by an app that
// crashed is removed first; one another app still answers on is an error.
// The socket is the user's alone (0600). No TCP port is opened.
func Listen(path string, p Provider) (*Server, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, fmt.Errorf("agent: another app answers on %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("agent: remove stale socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	// Windows keeps the socket to the user by its folder's ACL; it has no
	// mode bits to set.
	if err := os.Chmod(path, 0o600); err != nil && runtime.GOOS != "windows" {
		ln.Close()
		return nil, err
	}
	s := &Server{p: p, path: path}
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go s.srv.Serve(ln)
	return s, nil
}

// Close stops serving and removes the socket file.
func (s *Server) Close() error {
	err := s.srv.Close()
	if rmErr := os.Remove(s.path); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) && err == nil {
		err = rmErr
	}
	return err
}

// Handler is the server's routes: each request but status needs the agent's
// read switch on, and each writes one line to the log, without what it
// answered.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+RouteStatus, func(w http.ResponseWriter, r *http.Request) {
		st := s.p.Status()
		st.Schema, st.Running, st.Socket = StatusSchema, true, s.path
		writeJSON(w, http.StatusOK, st)
	})
	get := func(route string, answer func(r *http.Request) (any, error)) {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) { answerJSON(w, r, answer) })
	}
	list := func(route string, answer func(ctx context.Context, q ListQuery) (any, error)) {
		get(route, func(r *http.Request) (any, error) {
			q, err := ParseListQuery(r.URL.Query())
			if err != nil {
				return nil, err
			}
			return answer(r.Context(), q)
		})
	}
	get(RouteNow, func(r *http.Request) (any, error) { return s.p.Now(r.Context()) })
	get(RouteConfig, func(r *http.Request) (any, error) { return s.p.Config(r.Context(), r.URL.Query().Get("key")) })
	get(RouteDownloads, func(r *http.Request) (any, error) { return s.p.Downloads(r.Context()) })
	get(RouteFavorites, func(r *http.Request) (any, error) { return s.p.Favorites(r.Context()) })
	list(RouteHistory, func(ctx context.Context, q ListQuery) (any, error) { return s.p.History(ctx, q) })
	list(RouteSearches, func(ctx context.Context, q ListQuery) (any, error) { return s.p.Searches(ctx, q) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, NewError(CodeNotFound, fmt.Sprintf("没有 %s %s", r.Method, r.URL.Path)))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		aw := &auditWriter{ResponseWriter: w, code: "ok"}
		// status is how the user sees the switch is off.
		if r.URL.Path != RouteStatus && !s.p.Status().AgentRead {
			writeError(aw, ReadDisabled())
		} else {
			mux.ServeHTTP(aw, r)
		}
		log.Printf("agent: %s %s target=%q %v %s", r.Method, r.URL.Path, r.URL.Query().Get("target"),
			time.Since(start).Round(time.Microsecond), aw.code)
	})
}

func answerJSON(w http.ResponseWriter, r *http.Request, answer func(r *http.Request) (any, error)) {
	v, err := answer(r)
	if err != nil {
		writeError(w, AsError(err))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// auditWriter keeps the error code a request answered, for its log line.
type auditWriter struct {
	http.ResponseWriter
	code string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, e *Error) {
	if aw, ok := w.(*auditWriter); ok {
		aw.code = e.Code
	}
	writeJSON(w, e.Status, map[string]*Error{"error": e})
}
