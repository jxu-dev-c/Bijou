package core

import (
	"context"
	"encoding/json"
	"time"
)

const webEvalTimeout = 20 * time.Second

// bridgeEval runs js, the body of an async function, in the TV's WebView at
// pageURL. The script the app evaluates resolves to the JSON of what the
// body returns; the app awaits it and answers it as result.value. A blank
// page is an empty document at pageURL's origin, fetched from nowhere: the
// WebView reaches the network without the proxy the core uses (#142).
func bridgeEval(ctx context.Context, b *bridge, pageURL, js string, blank bool) ([]byte, error) {
	wrapped := "(async () => { " + js + "\n})().then(v => JSON.stringify(v === undefined ? null : v))"
	timeout := webEvalTimeout
	if dl, ok := ctx.Deadline(); ok {
		timeout = time.Until(dl)
	}
	raw, err := b.Call(ctx, "webview.eval", map[string]any{
		"url": pageURL, "js": wrapped, "timeoutMs": timeout.Milliseconds(), "blank": blank,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return unquoteJSON(res.Value), nil
}

// unquoteJSON reads a value the app may have answered as the JSON text
// itself or as a string holding it.
func unquoteJSON(v json.RawMessage) []byte {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return []byte(s)
	}
	return v
}
