package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	return c.do(ctx, http.MethodGet, route, q, nil, out)
}

// Post sends route body as JSON, and reads its answer into out.
func (c *Client) Post(ctx context.Context, route string, body, out any) error {
	return c.do(ctx, http.MethodPost, route, nil, body, out)
}

func (c *Client) do(ctx context.Context, method, route string, q url.Values, body, out any) error {
	resp, err := send(ctx, c.hc, method, route, q, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return noAnswer(err)
	}
	return nil
}

// send is a request's answer, its body open, unless it failed.
func send(ctx context.Context, hc *http.Client, method, route string, q url.Values, body any) (*http.Response, error) {
	u := "http://bijou" + route
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, in)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ne, ok := errors.AsType[*net.OpError](err); ok && ne.Op == "dial" {
			return nil, notRunning() // it quit since Dial
		}
		return nil, noAnswer(err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	var failed struct {
		Error *Error `json:"error"`
	}
	if json.NewDecoder(resp.Body).Decode(&failed) == nil && failed.Error != nil {
		failed.Error.Status = resp.StatusCode
		return nil, failed.Error
	}
	return nil, NewError(CodeInternal, "Bijou 回应了 "+resp.Status)
}

func noAnswer(err error) *Error {
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return NewError(CodeInternal, "Bijou 没有及时回应，可以用 --timeout 等久一点")
	}
	return NewError(CodeInternal, fmt.Sprintf("Bijou 没有回应：%v", err))
}
