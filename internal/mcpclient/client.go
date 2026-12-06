// Package mcpclient implements owner-initiated MCP sessions.
package mcpclient

import (
	"aigateway/internal/release"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	protocol     = "2025-11-25"
	maxPages     = 8
	maxTools     = 256
	maxBody      = 1 << 20
	MaxArguments = 64 << 10
)

const sessionTimeout = 20 * time.Second

// exchange sends a JSON-RPC message. ID zero identifies a notification.
type exchange func(context.Context, []byte, int, string) (json.RawMessage, error)

type client struct {
	exchange exchange
	version  string
	nextID   int
}

type tool struct {
	Name string `json:"name"`
}

func validateArguments(name string, args json.RawMessage) error {
	if name == "" {
		return nil
	}
	var object map[string]json.RawMessage
	if len(args) > MaxArguments || json.Unmarshal(args, &object) != nil || object == nil {
		return errors.New("MCP tool arguments must be a JSON object of at most 64 KiB")
	}
	return nil
}

func (c *client) run(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, bool, error) {
	if err := c.initialize(ctx); err != nil {
		return nil, false, err
	}

	list, names, err := c.list(ctx)
	if err != nil {
		return nil, false, err
	}
	if name == "" {
		raw, err := json.Marshal(struct {
			Tools []json.RawMessage `json:"tools"`
		}{list})
		return raw, false, err
	}

	if !names[name] {
		return nil, false, errors.New("MCP tool was not advertised by the server")
	}
	raw, err := c.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return nil, false, err
	}
	var result struct {
		Content           []json.RawMessage          `json:"content"`
		StructuredContent map[string]json.RawMessage `json:"structuredContent"`
		IsError           bool                       `json:"isError"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || (result.Content == nil && result.StructuredContent == nil) {
		return nil, false, errors.New("invalid MCP tool result")
	}
	return raw, result.IsError, nil
}

func (c *client) initialize(ctx context.Context) error {
	raw, err := c.rpc(ctx, "initialize", map[string]any{
		"protocolVersion": protocol,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "AI Gateway", "version": release.Version},
	})
	if err != nil {
		return err
	}
	var info struct {
		Version      string `json:"protocolVersion"`
		Capabilities struct {
			Tools map[string]json.RawMessage `json:"tools"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(raw, &info) != nil || info.Capabilities.Tools == nil {
		return errors.New("MCP server did not advertise tool support")
	}
	switch info.Version {
	case protocol, "2025-06-18", "2025-03-26":
		c.version = info.Version
	default:
		return errors.New("unsupported MCP protocol version")
	}
	_, err = c.exchange(ctx, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), 0, c.version)
	if err != nil {
		return fmt.Errorf("MCP initialized notification: %w", err)
	}
	return nil
}

func (c *client) list(ctx context.Context) ([]json.RawMessage, map[string]bool, error) {
	list := make([]json.RawMessage, 0)
	names := make(map[string]bool)
	cursors := make(map[string]bool)
	cursor := ""
	total := 0
	for range maxPages {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.rpc(ctx, "tools/list", params)
		if err != nil {
			return nil, nil, err
		}
		total += len(raw)
		var page struct {
			Tools []json.RawMessage `json:"tools"`
			Next  string            `json:"nextCursor"`
		}
		if json.Unmarshal(raw, &page) != nil || page.Tools == nil {
			return nil, nil, errors.New("invalid MCP tool list")
		}
		if len(list)+len(page.Tools) > maxTools || total > maxBody {
			return nil, nil, errors.New("MCP tool catalog exceeds limit")
		}
		for _, rawTool := range page.Tools {
			var t tool
			if json.Unmarshal(rawTool, &t) != nil || t.Name == "" || names[t.Name] {
				return nil, nil, errors.New("invalid or duplicate MCP tool name")
			}
			names[t.Name] = true
		}
		list = append(list, page.Tools...)
		if page.Next == "" {
			return list, names, nil
		}
		if cursors[page.Next] {
			return nil, nil, errors.New("repeated MCP tool cursor")
		}
		cursors[page.Next] = true
		cursor = page.Next
	}
	return nil, nil, errors.New("MCP tool catalog exceeded page limit")
}

func (c *client) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.nextID++
	id := c.nextID
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	raw, err := c.exchange(ctx, b, id, c.version)
	if err != nil {
		return nil, fmt.Errorf("MCP %s: %w", method, err)
	}
	return raw, nil
}
