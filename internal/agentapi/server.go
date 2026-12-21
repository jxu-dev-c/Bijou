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
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Routes, under /agent/v1/.
const (
	RouteStatus     = "/agent/v1/status"
	RouteNow        = "/agent/v1/now"
	RouteConfig     = "/agent/v1/config"
	RouteHistory    = "/agent/v1/history"
	RouteSearches   = "/agent/v1/searches"
	RouteDownloads  = "/agent/v1/downloads"
	RouteFavorites  = "/agent/v1/favorites"
	RouteAccounts   = "/agent/v1/accounts"
	RouteLibrary    = "/agent/v1/library"
	RouteEvents     = "/agent/v1/events"
	RouteControl    = "/agent/v1/control"
	RouteVideo      = "/agent/v1/video"
	RouteTranscript = "/agent/v1/transcript"
	RouteTracks     = "/agent/v1/transcript/tracks"
	RouteTranscribe = "/agent/v1/transcript/asr"
	RouteJob        = "/agent/v1/transcript/job"
	RouteJobCancel  = "/agent/v1/transcript/cancel"
	RouteContext    = "/agent/v1/context"
	RouteResolve    = "/agent/v1/resolve"
	RouteSearch     = "/agent/v1/search"
	RouteFrame      = "/agent/v1/frame"
	RouteComments   = "/agent/v1/comments"
	RouteDanmaku    = "/agent/v1/danmaku"
	RouteSegments   = "/agent/v1/segments"
	RouteNotes      = "/agent/v1/notes"
	RouteNote       = "/agent/v1/notes/show"
	RouteNoteAdd    = "/agent/v1/notes/add"
	RouteNoteEdit   = "/agent/v1/notes/edit"
	RouteNoteRm     = "/agent/v1/notes/rm"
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

	Accounts(ctx context.Context, refresh bool) (Accounts, error)
	Library(ctx context.Context, q LibraryQuery) (Library, error)

	// Events are what happens in the app, for those who watch.
	Events() *Broker

	// Control answers how the player stands after; the server has seen that
	// both switches are on.
	Control(ctx context.Context, q Control) (Controlled, error)

	VideoInfo(ctx context.Context, target string) (VideoInfo, error)
	Transcript(ctx context.Context, q TranscriptQuery) (Transcript, error)
	TranscriptTracks(ctx context.Context, target string) (Tracks, error)

	Transcribe(ctx context.Context, q Transcribe) (TranscriptJob, error)
	TranscriptJob(ctx context.Context, id string) (TranscriptJob, error)
	CancelTranscript(ctx context.Context, id string) (TranscriptJob, error)

	Context(ctx context.Context, q ContextQuery) (Context, error)
	Resolve(ctx context.Context, text string) (Resolved, error)
	Search(ctx context.Context, text string, q ListQuery) (SearchResults, error)
	Frame(ctx context.Context, q FrameQuery) (Frame, error)
	Comments(ctx context.Context, q CommentsQuery) (Comments, error)
	Danmaku(ctx context.Context, q DanmakuQuery) (Danmaku, error)
	Segments(ctx context.Context, target string) (Segments, error)

	Notes(ctx context.Context, q NotesQuery) (Notes, error)
	Note(ctx context.Context, id string) (OneNote, error)
	NoteAdd(ctx context.Context, n NoteAdd) (OneNote, error)
	NoteEdit(ctx context.Context, n NoteEdit) (OneNote, error)
	NoteRemove(ctx context.Context, id string) (OneNote, error)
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
	get(RouteAccounts, func(r *http.Request) (any, error) {
		return s.p.Accounts(r.Context(), r.URL.Query().Get("refresh") == "1")
	})
	query(mux, RouteLibrary, ParseLibraryQuery, s.p.Library)
	mux.HandleFunc("GET "+RouteEvents, func(w http.ResponseWriter, r *http.Request) { serveEvents(w, r, s.p) })
	post(mux, RouteControl, s.p.Control)
	get(RouteVideo, func(r *http.Request) (any, error) { return s.p.VideoInfo(r.Context(), r.URL.Query().Get("target")) })
	get(RouteTracks, func(r *http.Request) (any, error) {
		return s.p.TranscriptTracks(r.Context(), r.URL.Query().Get("target"))
	})
	query(mux, RouteTranscript, ParseTranscriptQuery, s.p.Transcript)
	post(mux, RouteTranscribe, s.p.Transcribe)
	get(RouteJob, func(r *http.Request) (any, error) { return s.p.TranscriptJob(r.Context(), r.URL.Query().Get("id")) })
	post(mux, RouteJobCancel, func(ctx context.Context, q JobID) (TranscriptJob, error) { return s.p.CancelTranscript(ctx, q.ID) })
	query(mux, RouteContext, ParseContextQuery, s.p.Context)
	query(mux, RouteFrame, ParseFrameQuery, s.p.Frame)
	query(mux, RouteComments, ParseCommentsQuery, s.p.Comments)
	query(mux, RouteDanmaku, ParseDanmakuQuery, s.p.Danmaku)
	get(RouteSegments, func(r *http.Request) (any, error) { return s.p.Segments(r.Context(), r.URL.Query().Get("target")) })
	get(RouteResolve, func(r *http.Request) (any, error) { return s.p.Resolve(r.Context(), r.URL.Query().Get("target")) })
	get(RouteSearch, func(r *http.Request) (any, error) {
		q, err := ParseListQuery(r.URL.Query())
		if err != nil {
			return nil, err
		}
		return s.p.Search(r.Context(), r.URL.Query().Get("q"), q)
	})
	query(mux, RouteNotes, ParseNotesQuery, s.p.Notes)
	get(RouteNote, func(r *http.Request) (any, error) { return s.p.Note(r.Context(), r.URL.Query().Get("id")) })
	post(mux, RouteNoteAdd, s.p.NoteAdd)
	post(mux, RouteNoteEdit, s.p.NoteEdit)
	post(mux, RouteNoteRm, func(ctx context.Context, n NoteID) (OneNote, error) { return s.p.NoteRemove(ctx, n.ID) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, NewError(CodeNotFound, fmt.Sprintf("没有 %s %s", r.Method, r.URL.Path)))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aw := &auditWriter{ResponseWriter: w, code: "ok", r: r, start: time.Now()}
		// status is how the user sees the switch is off.
		st := s.p.Status()
		switch {
		case r.URL.Path == RouteControl && !(st.AgentRead && st.AgentControl): // it tells what plays, too
			writeError(aw, ControlDisabled(st))
		case r.URL.Path != RouteStatus && !st.AgentRead:
			writeError(aw, ReadDisabled())
		default:
			mux.ServeHTTP(aw, r)
		}
		aw.log()
	})
}

// query answers route's requests, each a Q in its URL.
func query[Q, A any](mux *http.ServeMux, route string, parse func(url.Values) (Q, error), answer func(ctx context.Context, q Q) (A, error)) {
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		answerJSON(w, r, func(r *http.Request) (any, error) {
			q, err := parse(r.URL.Query())
			if err != nil {
				return nil, err
			}
			return answer(r.Context(), q)
		})
	})
}

// maxBody is the most a request may send.
const maxBody = 1 << 20

// post answers route's requests, each a Q as JSON.
func post[Q interface{ audit() string }, A any](mux *http.ServeMux, route string, answer func(ctx context.Context, q Q) (A, error)) {
	mux.HandleFunc("POST "+route, func(w http.ResponseWriter, r *http.Request) {
		answerJSON(w, r, func(r *http.Request) (any, error) {
			var q Q
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&q); err != nil {
				if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
					return nil, NewError(CodeBadRequest, "请求太大")
				}
				return nil, NewError(CodeBadRequest, "请求读不出来")
			}
			if aw, ok := w.(*auditWriter); ok {
				aw.target = q.audit()
			}
			return answer(r.Context(), q)
		})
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

// auditWriter keeps the error code a request answered and what it was
// about, for its log line.
type auditWriter struct {
	http.ResponseWriter
	code, target string
	r            *http.Request
	start        time.Time
	logged       bool
}

// log writes the request's line, once: a stream's as it begins.
func (w *auditWriter) log() {
	if w.logged {
		return
	}
	w.logged = true
	if w.target == "" {
		w.target = w.r.URL.Query().Get("target")
	}
	what := ""
	if w.r.URL.Path == RouteControl {
		what = "control "
	}
	log.Printf("agent: %s%s %s target=%q %v %s", what, w.r.Method, w.r.URL.Path, PublicText(w.target),
		time.Since(w.start).Round(time.Microsecond), w.code)
}

// Unwrap lets http.ResponseController flush an event stream.
func (w *auditWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
