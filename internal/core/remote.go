package core

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"douyin/internal/sharelink"
)

// The phone's web remote: the TV shows remoteWebUrl as a QR code, and the
// phone's browser pushes searches, links, sources, a proxy, cookies and
// remote keys to the TV without an app or typing on the TV.

//go:embed remote.html
var remoteHTML []byte

func (c *Core) remoteRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /remote", func(w http.ResponseWriter, r *http.Request) {
		if !c.remoteAuthorized(r) {
			http.Error(w, "二维码已失效，请在电视上重新打开手机助手", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(remoteHTML)
		// The TV shows that the scan reached it (#306).
		c.env.events.Emit(EvToast, map[string]string{"message": "手机已连接扫码助手", "level": "info"})
	})
	h := func(pattern string, fn func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !c.remoteAuthorized(r) {
				writeError(w, &Error{Status: http.StatusForbidden, Code: "unauthorized", Message: "二维码已失效", Action: ActionNone})
				return
			}
			c.handle(fn)(w, r)
		})
	}
	h("POST /remote/api/search", c.remoteSearch)
	h("POST /remote/api/open", c.remoteOpen)
	h("POST /remote/api/source", c.usingModes(c.remoteSource))
	h("POST /remote/api/proxy", c.usingModes(c.remoteProxy))
	h("POST /remote/api/cookie", c.usingModes(c.remoteCookie))
	h("POST /remote/api/key", c.remotePressKey)
	// The page checks the TV is still there, for its connection line.
	h("POST /remote/api/ping", func(*http.Request) (any, error) {
		return map[string]any{"ok": true, "name": c.cfg.DeviceName}, nil
	})
	return mux
}

// remoteAuthorized checks the remote's key, which the QR code's URL holds
// and the page sends back with each request.
func (c *Core) remoteAuthorized(r *http.Request) bool {
	k := r.URL.Query().Get("k")
	if h := r.Header.Get("X-Remote-Key"); h != "" {
		k = h
	}
	return k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(c.remoteKey)) == 1
}

func (c *Core) remoteSearch(r *http.Request) (any, error) {
	var body struct {
		Query string `json:"query"`
		Mode  string `json:"mode"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.Query = strings.TrimSpace(body.Query)
	if body.Query == "" {
		return nil, errBadRequest("搜索词是空的")
	}
	if _, ok := parseMode(body.Mode); !ok {
		body.Mode = "all"
	}
	c.env.events.Emit(EvRemoteSearch, map[string]string{"query": body.Query, "mode": body.Mode})
	return map[string]bool{"ok": true}, nil
}

func (c *Core) remoteOpen(r *http.Request) (any, error) {
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	target, ok := parseOpen(body.Text)
	if !ok {
		q := strings.TrimSpace(body.Text)
		if q == "" {
			return nil, errBadRequest("内容是空的")
		}
		c.env.events.Emit(EvRemoteSearch, map[string]string{"query": q, "mode": "all"})
		return map[string]any{"ok": true, "searched": true}, nil
	}
	c.env.events.Emit(EvRemoteOpen, target)
	return map[string]any{"ok": true, "source": target.Source, "id": target.ID}, nil
}

// openTarget is remote.open's payload.
type openTarget struct {
	Source Mode   `json:"source"`
	ID     string `json:"id"`
	URL    string `json:"url,omitempty"`
}

// parseOpen reads what a phone shared: a BV or av number, or a link to a
// video on one of the modes' sites (see sharelink.Parse).
func parseOpen(text string) (openTarget, bool) {
	l, ok := sharelink.Parse(text)
	return openTarget{Source: Mode(l.Source), ID: l.ID, URL: l.URL}, ok
}

func (c *Core) remoteSource(r *http.Request) (any, error) {
	var in TVSourceInput
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	return c.addTVSource(r.Context(), in)
}

func (c *Core) remoteProxy(r *http.Request) (any, error) {
	var body struct {
		ProxyURL string `json:"proxyUrl"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	patch, _ := json.Marshal(map[string]string{"proxyUrl": strings.TrimSpace(body.ProxyURL)})
	s, err := c.applySettings(patch)
	if err != nil {
		return nil, err
	}
	c.env.events.Emit(EvRemoteProxy, map[string]string{"proxyUrl": s.ProxyURL})
	return map[string]bool{"ok": true}, nil
}

func (c *Core) remoteCookie(r *http.Request) (any, error) {
	var body struct {
		Mode string          `json:"mode"`
		Data json.RawMessage `json:"data"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	m, ok := parseMode(body.Mode)
	if !ok {
		return nil, errBadRequest("请选择要登录的模式")
	}
	a, err := c.modeLocked(m)
	if err != nil {
		return nil, err
	}
	data := []byte(body.Data)
	var s string // pasted text arrives as a JSON string
	if json.Unmarshal(body.Data, &s) == nil {
		data = []byte(s)
	}
	st, err := c.importAuth(r.Context(), m, a, data)
	if err != nil {
		return nil, err
	}
	c.env.events.Emit(EvToast, map[string]string{"message": modeMeta[m].Label + " 已导入登录", "level": "info"})
	return st, nil
}

var remoteKeys = map[string]bool{"up": true, "down": true, "left": true, "right": true, "ok": true, "back": true, "menu": true, "play_pause": true}

func (c *Core) remotePressKey(r *http.Request) (any, error) {
	var body struct {
		Key string `json:"key"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	if !remoteKeys[body.Key] {
		return nil, errBadRequest("未知按键：" + body.Key)
	}
	c.env.events.Emit(EvRemoteKey, map[string]string{"key": body.Key})
	return map[string]bool{"ok": true}, nil
}
