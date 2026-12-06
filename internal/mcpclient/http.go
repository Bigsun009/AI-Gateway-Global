package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type httpSession struct {
	http                              *http.Client
	endpoint, token, session, version string
}

// Run lists tools when name is empty, or calls one advertised tool with explicit
// arguments. The returned flag is the tool's application-level isError value.
func Run(ctx context.Context, endpoint, token, name string, args json.RawMessage) (json.RawMessage, bool, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Opaque != "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return nil, false, errors.New("MCP endpoint must be an HTTP(S) URL without credentials, query or fragment")
	}
	host, err := netip.ParseAddr(u.Hostname())
	if err != nil || !host.IsLoopback() || host.Zone() != "" {
		return nil, false, errors.New("MCP endpoint must use a loopback IP address")
	}
	if len(token) > 4096 || (token != "" && strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0) {
		return nil, false, errors.New("invalid MCP bearer token")
	}
	if err := validateArguments(name, args); err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, sessionTimeout)
	defer cancel()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	defer tr.CloseIdleConnections()
	httpWire := httpSession{
		http: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		endpoint: u.String(), token: token,
	}
	defer httpWire.close(ctx)
	return (&client{exchange: httpWire.exchange}).run(ctx, name, args)
}

func (c *httpSession) send(ctx context.Context, method string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("could not create MCP request")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	if c.session != "" {
		req.Header.Set("MCP-Session-Id", c.session)
	}
	if c.version != "" {
		req.Header.Set("MCP-Protocol-Version", c.version)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("MCP HTTP request failed")
	}
	return resp, nil
}

func (c *httpSession) close(ctx context.Context) {
	if c.session == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if resp, err := c.send(ctx, http.MethodDelete, nil); err == nil {
		resp.Body.Close()
	}
}

func (c *httpSession) exchange(ctx context.Context, b []byte, id int, version string) (json.RawMessage, error) {
	c.version = version
	resp, err := c.send(ctx, http.MethodPost, b)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if id == 0 {
		if resp.StatusCode != http.StatusAccepted {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if version == "" {
		session := resp.Header.Get("MCP-Session-Id")
		if len(session) > 4096 || strings.IndexFunc(session, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return nil, errors.New("invalid MCP session ID")
		}
		c.session = session
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, errors.New("invalid MCP response content type")
	}
	return readReply(resp.Body, media, id)
}
