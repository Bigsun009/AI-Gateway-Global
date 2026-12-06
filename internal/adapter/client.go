package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
)

const MaxResponse = 16 << 20

// ErrNotDispatched means no HTTP connection was ever acquired for this request.
// Any failure after acquisition remains ambiguous.
var ErrNotDispatched = errors.New("upstream not dispatched")

type Client struct {
	base, key string
	http      *http.Client
	control   *http.Client
	health    pathHealth
}

func New(base, key string) *Client {
	makeClient := func(n int) *http.Client {
		t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: n}
		return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &Client{base: base, key: key, http: makeClient(2), control: makeClient(4)}
}
func (c *Client) request(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	// For POST, never allow the standard transport to replay the body.
	if method == http.MethodPost {
		req.GetBody = nil
	}
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	start := time.Now()
	client := c.http
	if method == http.MethodGet {
		client = c.control
	}
	res, err := client.Do(req)
	c.health.observe(time.Since(start), res, err)
	if err != nil && !connected.Load() {
		return nil, fmt.Errorf("%w: %w", ErrNotDispatched, err)
	}
	return res, err
}
func (c *Client) Chat(ctx context.Context, b []byte) (*http.Response, error) {
	return c.request(ctx, http.MethodPost, "/chat/completions", b)
}
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if state, err := c.readObject(ctx, "/models", &list); err != nil {
		return nil, fmt.Errorf("%s: %w", state, err)
	}
	if list.Data == nil {
		return nil, fmt.Errorf("invalid models schema")
	}
	if len(list.Data) > 4096 {
		return nil, fmt.Errorf("too many models")
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(list.Data))
	for _, m := range list.Data {
		if m.ID == "" || len(m.ID) > 512 || strings.TrimSpace(m.ID) != m.ID || strings.ContainsAny(m.ID, "\r\n\x00") || seen[m.ID] {
			return nil, fmt.Errorf("invalid or duplicate model ID")
		}
		seen[m.ID] = true
		ids = append(ids, m.ID)
	}
	return ids, nil
}
