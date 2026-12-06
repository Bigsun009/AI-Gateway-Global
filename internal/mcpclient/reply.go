package mcpclient

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// readReply consumes one JSON-RPC response, even if an SSE stream remains open.
func readReply(body io.Reader, media string, id int) (json.RawMessage, error) {
	limited := &io.LimitedReader{R: body, N: maxBody + 1}
	switch media {
	case "application/json":
		b, err := io.ReadAll(limited)
		if err != nil {
			return nil, err
		}
		if limited.N == 0 {
			return nil, errors.New("MCP response exceeded size limit")
		}
		raw, err := decodeReply(b, id)
		if err == nil && raw == nil {
			return nil, errors.New("MCP response was a notification")
		}
		return raw, err
	case "text/event-stream":
		return readEventReply(limited, id)
	default:
		return nil, errors.New("unsupported MCP response media type")
	}
}

func readEventReply(limited *io.LimitedReader, id int) (json.RawMessage, error) {
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), maxBody)
	var event bytes.Buffer
	for scanner.Scan() {
		if limited.N == 0 {
			return nil, errors.New("MCP event stream exceeded size limit")
		}
		line := scanner.Bytes()
		if len(line) == 0 && event.Len() != 0 {
			raw, err := decodeReply(event.Bytes(), id)
			if err != nil || raw != nil {
				return raw, err
			}
			event.Reset()
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		if bytes.Equal(field, []byte("data")) {
			value = bytes.TrimPrefix(value, []byte(" "))
			event.Write(value)
			event.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("MCP event stream ended without a reply")
}

func decodeReply(b []byte, id int) (json.RawMessage, error) {
	var msg struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code *int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &msg); err != nil || msg.Version != "2.0" {
		return nil, errors.New("invalid MCP JSON-RPC envelope")
	}
	if len(msg.ID) == 0 && msg.Method != "" && msg.Result == nil && msg.Error == nil {
		return nil, nil
	}
	var replyID int
	if json.Unmarshal(msg.ID, &replyID) != nil || replyID != id || msg.Method != "" ||
		(msg.Error == nil) == (msg.Result == nil) {
		return nil, errors.New("invalid MCP response ID or payload")
	}
	if msg.Error != nil {
		if msg.Error.Code == nil {
			return nil, errors.New("invalid MCP RPC error")
		}
		return nil, fmt.Errorf("RPC error %d", *msg.Error.Code)
	}
	return msg.Result, nil
}
