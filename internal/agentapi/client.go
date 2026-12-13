package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Client is the CLI's connection to the running app.
type Client struct {
	hc *http.Client
}

// Dial connects to the app on the socket at path, each request then given
// timeout. An app that does not answer there is CodeAppNotRunning.
func Dial(path string, timeout time.Duration) (*Client, error) {
	c, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return nil, notRunning()
	}
	c.Close()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}
	return &Client{hc: &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: dial}}}, nil
}

func notRunning() *Error {
	return NewError(CodeAppNotRunning, "Bijou 没有运行")
}

// Get asks route, with query q, and reads its answer into out. A failure
// the app answers is its *Error.
func (c *Client) Get(ctx context.Context, route string, q url.Values, out any) error {
	u := "http://bijou" + route
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
			return notRunning() // it quit since Dial
		}
		return NewError(CodeInternal, fmt.Sprintf("Bijou 没有回应：%v", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var body struct {
			Error *Error `json:"error"`
		}
		if json.NewDecoder(resp.Body).Decode(&body) == nil && body.Error != nil {
			body.Error.Status = resp.StatusCode
			return body.Error
		}
		return NewError(CodeInternal, "Bijou 回应了 "+resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
