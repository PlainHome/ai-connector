package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A small MCP server over streamable HTTP. sse: answers come as an event
// stream with a progress notification before the real answer. stateful: the
// server hands out a session id on initialize and then refuses any request that
// lacks it, and refuses tools/list until the "initialized" notification came.
type mcpFake struct {
	sse, stateful bool
	mu            sync.Mutex
	methods       []string
}

const mcpSession = "sess-0001"

func (m *mcpFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer good-token-for-test" {
		w.WriteHeader(401)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var req struct {
		ID     any    `json:"id"`
		Method string `json:"method"`
	}
	_ = json.Unmarshal(b, &req)
	m.mu.Lock()
	m.methods = append(m.methods, req.Method)
	initialized := false
	for _, x := range m.methods {
		if x == "notifications/initialized" {
			initialized = true
		}
	}
	m.mu.Unlock()
	if m.stateful && req.Method != "initialize" {
		if r.Header.Get("Mcp-Session-Id") != mcpSession {
			w.WriteHeader(400)
			return
		}
	}
	if req.Method == "notifications/initialized" {
		w.WriteHeader(202)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "fake", "version": "1"}}
		if m.stateful {
			w.Header().Set("Mcp-Session-Id", mcpSession)
		}
	case "tools/list":
		if m.stateful && !initialized {
			w.WriteHeader(400)
			return
		}
		result = map[string]any{"tools": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}, map[string]any{"name": "c"}}}
	default:
		w.WriteHeader(400)
		return
	}
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	if !m.sse {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(msg)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	note := `{"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":1}}`
	_, _ = io.WriteString(w, "event: message\ndata: "+note+"\n\nevent: message\ndata: "+string(msg)+"\n\n")
}

func runVerify(t *testing.T, m *mcpFake) (int, error) {
	t.Helper()
	srv := httptest.NewServer(m)
	defer srv.Close()
	c, _ := newRecordingClient(newRig(t).e)
	return verifyMCP(context.Background(), c, srv.URL, "good-token-for-test")
}

// Guard: a plain JSON answer and a single-event stream keep working.
func TestAuditVerifyMCPPlainAnswers(t *testing.T) {
	if n, err := runVerify(t, &mcpFake{}); err != nil || n != 3 {
		t.Fatalf("plain JSON: %d %v", n, err)
	}
}

func TestAuditVerifyMCPUnauthorizedStillSaysSo(t *testing.T) {
	srv := httptest.NewServer(&mcpFake{})
	defer srv.Close()
	c, _ := newRecordingClient(newRig(t).e)
	_, err := verifyMCP(context.Background(), c, srv.URL, "another-token-for-test")
	if verifyKey(err) != keyVerifyUnauthorized {
		t.Fatalf("got %v", err)
	}
}

// MED-06 part 2: an event stream with another event (a notification) before the
// answer is read event by event; the answer is the one with a result.
func TestAuditVerifyMCPStreamWithNotificationBeforeResult(t *testing.T) {
	if n, err := runVerify(t, &mcpFake{sse: true}); err != nil || n != 3 {
		t.Fatalf("event stream with a leading notification: %d %v", n, err)
	}
}

func TestAuditRPCMessagePicksTheEventWithTheResult(t *testing.T) {
	body := "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n" +
		"event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"tools\":[{}]}}\n\n"
	m, err := rpcMessage("text/event-stream", []byte(body))
	if err != nil || m["result"] == nil {
		t.Fatalf("%v %v", m, err)
	}
}

// Guard: one event whose JSON is spread over several data lines is still one message.
func TestAuditRPCMessageMultiLineData(t *testing.T) {
	one := "data: {\"jsonrpc\":\"2.0\",\n" + "data: \"id\":2,\"result\":{}}\n\n"
	if m, err := rpcMessage("text/event-stream", []byte(one)); err != nil || m["result"] == nil {
		t.Fatalf("multi-line data: %v %v", m, err)
	}
}

// MED-06 part 1: a server that gives a session id and wants the "initialized"
// notification: the session id comes back on every later request, and the
// notification is sent before tools/list.
func TestAuditVerifyMCPKeepsTheSession(t *testing.T) {
	m := &mcpFake{stateful: true}
	n, err := runVerify(t, m)
	if err != nil || n != 3 {
		t.Fatalf("stateful server: %d %v (requests: %s)", n, err, strings.Join(m.methods, ", "))
	}
}
