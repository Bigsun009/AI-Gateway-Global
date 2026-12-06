package adapter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ValidateCompletion checks the minimum OpenAI-compatible response envelope.
// This is not a full provider-specific schema validator.
func ValidateCompletion(b []byte) error {
	var v struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message json.RawMessage `json:"message"`
			Finish  string          `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &v) != nil || (len(v.Error) > 0 && string(v.Error) != "null") || len(v.Choices) == 0 {
		return errors.New("invalid completion envelope")
	}
	for _, c := range v.Choices {
		var m struct {
			Content   json.RawMessage   `json:"content"`
			ToolCalls []json.RawMessage `json:"tool_calls"`
			Reasoning json.RawMessage   `json:"reasoning_content"`
		}
		if json.Unmarshal(c.Message, &m) != nil || c.Finish == "" || ((len(m.Content) == 0 || string(m.Content) == "null") && len(m.ToolCalls) == 0 && (len(m.Reasoning) == 0 || string(m.Reasoning) == "null")) {
			return errors.New("missing completion message or finish reason")
		}
	}
	return nil
}

// RelaySSE relays complete bounded events, preserving original bytes. Success
// requires an explicit [DONE] marker. A truncated event is never forwarded.
// HTTP transport owns connection abortion and completion state.
func RelaySSE(r io.Reader, emit func([]byte) error) error {
	return relaySSE(r, emit, false, nil)
}

// Hermes sends proprietary tool-progress events alongside OpenAI chunks.
// Translate only the documented event to a keepalive without tool arguments.
func RelayHermesSSE(r io.Reader, emit func([]byte) error) error {
	return relaySSE(r, emit, true, nil)
}

// RelayCommittedSSE invokes commit exactly once after validating DONE and
// before emitting that terminal marker. Earlier deltas are provisional.
func RelayCommittedSSE(r io.Reader, emit func([]byte) error, hermes bool, commit func() error) error {
	return relaySSE(r, emit, hermes, commit)
}
func relaySSE(r io.Reader, emit func([]byte) error, hermes bool, commit func() error) error {
	const maxEvent = 1 << 20
	br := bufio.NewReaderSize(r, 8192)
	var event, data bytes.Buffer
	var eventType string
	total := 0
	seenChoice, finished := false, false
	for {
		line, err := br.ReadSlice('\n')
		total += len(line)
		if total > MaxResponse || event.Len()+len(line) > maxEvent {
			return errors.New("stream limit exceeded")
		}
		event.Write(line)
		if errors.Is(err, bufio.ErrBufferFull) {
			// A long line is read in fragments; collect it separately below.
			for errors.Is(err, bufio.ErrBufferFull) {
				fragment, e := br.ReadSlice('\n')
				total += len(fragment)
				if total > MaxResponse || event.Len()+len(fragment) > maxEvent {
					return errors.New("stream limit exceeded")
				}
				event.Write(fragment)
				err = e
			}
		}
		if err != nil {
			return fmt.Errorf("stream ended before DONE: %w", err)
		}
		// Reconstruct the last complete line, even when it spanned buffers.
		raw := event.Bytes()
		prev := bytes.LastIndexByte(raw[:len(raw)-1], '\n')
		line = raw[prev+1:]
		text := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		if text != "" {
			if strings.HasPrefix(text, "event:") {
				eventType = strings.TrimSpace(strings.TrimPrefix(text, "event:"))
			}
			if text == "data" || strings.HasPrefix(text, "data:") {
				value := strings.TrimPrefix(text, "data")
				value = strings.TrimPrefix(value, ":")
				value = strings.TrimPrefix(value, " ")
				if data.Len() > 0 {
					data.WriteByte('\n')
				}
				data.WriteString(value)
			}
			continue
		}
		payload := bytes.TrimSpace(data.Bytes())
		done := bytes.Equal(payload, []byte("[DONE]"))
		if eventType != "" && eventType != "message" {
			if !hermes || eventType != "hermes.tool.progress" {
				return errors.New("unsupported SSE event type")
			}
			var progress struct {
				Tool string `json:"tool"`
			}
			if json.Unmarshal(payload, &progress) != nil || strings.TrimSpace(progress.Tool) == "" {
				return errors.New("invalid Hermes progress event")
			}
			if err = emit([]byte(": hermes tool progress\n\n")); err != nil {
				return err
			}
			event.Reset()
			data.Reset()
			eventType = ""
			continue
		}
		if len(payload) > 0 && !done {
			var chunk struct {
				Error   json.RawMessage `json:"error"`
				Choices []struct {
					Delta  json.RawMessage `json:"delta"`
					Finish string          `json:"finish_reason"`
				} `json:"choices"`
			}
			if json.Unmarshal(payload, &chunk) != nil || (len(chunk.Error) > 0 && string(chunk.Error) != "null") || chunk.Choices == nil {
				return errors.New("invalid SSE completion chunk")
			}
			for _, c := range chunk.Choices {
				if len(c.Delta) == 0 || c.Delta[0] != '{' {
					return errors.New("missing SSE delta object")
				}
				seenChoice = true
				if c.Finish != "" {
					finished = true
				}
			}
		}
		if done && (!seenChoice || !finished) {
			return errors.New("DONE without a completed choice")
		}
		if done && commit != nil {
			if err = commit(); err != nil {
				return err
			}
		}
		if err = emit(event.Bytes()); err != nil {
			return err
		}
		if done {
			return nil
		}
		event.Reset()
		data.Reset()
		eventType = ""
	}
}
