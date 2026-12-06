package adapter

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const chunk = "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"
const finish = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
const done = "data: [DONE]\n\n"

func TestSSEContracts(t *testing.T) {
	for _, x := range []struct {
		name, input string
		good        bool
	}{
		{"valid", chunk + finish + done, true}, {"CRLF", strings.ReplaceAll(chunk+finish+done, "\n", "\r\n"), true},
		{"long line", "data: {\"choices\":[{\"delta\":{\"content\":\"" + strings.Repeat("a", 20000) + "\"}}]}\n\n" + finish + done, true},
		{"no done", chunk + finish, false}, {"partial done", chunk + finish + "data: [DONE]\n", false}, {"done only", done, false}, {"no finish", chunk + done, false},
		{"malformed", chunk + "data: {bad}\n\n" + done, false}, {"error event", chunk + "data: {\"error\":{\"message\":\"fail\"}}\n\n", false},
		{"oversize", "data: " + strings.Repeat("a", 1<<20) + "\n\n", false},
	} {
		t.Run(x.name, func(t *testing.T) {
			var out bytes.Buffer
			e := RelaySSE(strings.NewReader(x.input), func(b []byte) error { _, e := out.Write(b); return e })
			if (e == nil) != x.good {
				t.Fatalf("unexpected result %v", e)
			}
			if x.good && out.String() != x.input {
				t.Fatal("stream modified")
			}
			if !x.good && strings.Contains(out.String(), "[DONE]") {
				t.Fatal("false DONE")
			}
		})
	}
}
func TestSSEWriterError(t *testing.T) {
	sentinel := errors.New("write failure")
	if e := RelaySSE(strings.NewReader(chunk+finish+done), func([]byte) error { return sentinel }); !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
}
func TestCompletionContracts(t *testing.T) {
	for _, x := range []struct {
		s    string
		good bool
	}{{`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`, true}, {`{"choices":[{"message":{"content":null,"tool_calls":[{}]},"finish_reason":"tool_calls"}]}`, true}, {`{}`, false}, {`{"choices":[]}`, false}, {`{"choices":[{"message":{"content":"x"}}]}`, false}, {`{"choices":[{"message":{"content":null},"finish_reason":"stop"}]}`, false}, {`{"error":{"message":"x"},"choices":[{"message":{"content":"x"},"finish_reason":"stop"}]}`, false}} {
		if (ValidateCompletion([]byte(x.s)) == nil) != x.good {
			t.Error(x.s)
		}
	}
}

func TestHermesProgressNormalization(t *testing.T) {
	progress := "event: hermes.tool.progress\ndata: {\"tool\":\"terminal\",\"label\":\"private arguments\"}\n\n"
	var out bytes.Buffer
	emit := func(b []byte) error { _, err := out.Write(b); return err }
	if err := RelayHermesSSE(strings.NewReader(chunk+progress+finish+done), emit); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private arguments") || !strings.Contains(out.String(), ": hermes tool progress\n\n") || !strings.HasSuffix(out.String(), done) {
		t.Fatal(out.String())
	}
	if err := RelaySSE(strings.NewReader(chunk+progress+finish+done), emit); err == nil {
		t.Fatal("accepted proprietary event on inference route")
	}
	if err := RelayHermesSSE(strings.NewReader(chunk+"event: hermes.tool.progress\ndata: [DONE]\n\n"+finish+done), emit); err == nil {
		t.Fatal("invalid progress accepted")
	}
}
