package executor

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/proxy"
)

func TestBridgeReplayAfterContentIsSeparateEvent(t *testing.T) {
	rec := httptest.NewRecorder()
	w := NewOpenCodeExecuteBridgeWriter(rec)
	content := chunkLine(t, choiceWrap(map[string]any{"index": 0, "delta": map[string]any{"content": "hello"}}))
	held := chunkLine(t, choiceWrap(callDelta(map[string]any{"index": 0, "function": map[string]any{"name": "execute", "arguments": `{}`}})))
	replacement := chunkLine(t, choiceWrap(callDelta(map[string]any{"index": 0, "function": map[string]any{"name": "other", "arguments": `{}`}})))
	input := strings.TrimSuffix(content, "\n") + strings.TrimSuffix(held, "\n") + replacement + "data: [DONE]\n\n"
	if err := proxy.SSECopy(w, strings.NewReader(input), w.(interface{ Flush() }), nil); err != nil {
		t.Fatal(err)
	}
	events := strings.Split(rec.Body.String(), "\n\n")
	if len(events) < 2 || !strings.Contains(events[0], `"content":"hello"`) || !strings.Contains(events[1], `"name":"execute"`) {
		t.Fatalf("replayed chunk joined preceding content: %q", rec.Body.String())
	}
}

var errReplayWrite = errors.New("replay write failed")

type failReplayWriter struct{ *httptest.ResponseRecorder }

func (w *failReplayWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), `"name":"execute"`) {
		return 0, errReplayWrite
	}
	return w.ResponseRecorder.Write(p)
}

func TestBridgeEOFPropagatesReplayFailure(t *testing.T) {
	rec := &failReplayWriter{httptest.NewRecorder()}
	w := NewOpenCodeExecuteBridgeWriter(rec)
	held := chunkLine(t, choiceWrap(callDelta(map[string]any{"index": 0, "function": map[string]any{"name": "execute", "arguments": `{}`}})))
	finish := chunkLine(t, choiceWrap(map[string]any{"index": 0, "finish_reason": "tool_calls", "delta": map[string]any{}}))
	err := proxy.SSECopy(w, strings.NewReader(held+finish), w.(interface{ Flush() }), nil)
	if !errors.Is(err, errReplayWrite) {
		t.Fatalf("got error %v, want replay failure", err)
	}
}
