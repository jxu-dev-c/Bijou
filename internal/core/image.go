package core

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// image routes each cover through its own client and proxy policy.
func (c *Core) image(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw := q.Get("url")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		writeError(w, errBadRequest("图片地址无效"))
		return
	}
	m, ok := parseMode(q.Get("source"))
	if !ok {
		writeError(w, errBadRequest("未知的图片来源"))
		return
	}
	a, err := c.mode(m)
	if err != nil {
		writeError(w, asError(err))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	data, ct, ok, err := a.Image(ctx, raw)
	if err != nil {
		writeError(w, asError(err))
		return
	}
	if !ok {
		writeError(w, ErrUnsupported("该来源没有图片"))
		return
	}
	writeImage(w, ct, data)
}

func writeImage(w http.ResponseWriter, ct string, data []byte) {
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}
