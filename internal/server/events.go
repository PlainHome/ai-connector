package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
)

const clientBuffer = 64

// Hub fans the engine's events out to every connected /api/events client. A
// client that cannot keep up is dropped; Publish never blocks.
type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
}

type client struct {
	ch chan []byte
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{clients: map[*client]struct{}{}} }

func (h *Hub) subscribe() *client {
	c := &client{ch: make(chan []byte, clientBuffer)}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (h *Hub) unsubscribe(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.ch)
	}
	h.mu.Unlock()
}

// frame builds one server-sent event with a single data line.
func frame(event string, payload any) []byte {
	b, err := json.Marshal(normalize(payload))
	if err != nil {
		return nil
	}
	return []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
}

// Publish sends an event to every client. It matches engine.Options.Notify.
func (h *Hub) Publish(event string, payload any) {
	f := frame(event, payload)
	if f == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.ch <- f:
		default:
			delete(h.clients, c) // too slow: drop it
			close(c.ch)
		}
	}
}

// clientCount is for tests.
func (h *Hub) clientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// SetHub replaces the server's hub; call before Serve. The engine's Notify is
// usually wired to the same hub's Publish before the server exists.
func (s *Server) SetHub(h *Hub) { s.hub = h }

// Publish forwards to the server's hub.
func (s *Server) Publish(event string, payload any) { s.hub.Publish(event, payload) }

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		s.writeError(w, http.StatusInternalServerError, "error.internal", "")
		return
	}
	s.subscriberJoined()
	defer s.subscriberLeft()
	c := s.hub.subscribe() // before reading the state, so no change is missed
	defer s.hub.unsubscribe(c)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	// write sends one chunk with its own deadline, so a stalled client frees
	// this goroutine (the server has no WriteTimeout).
	write := func(b []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := w.Write(b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	if f := frame("state", s.eng.State()); f != nil && !write(f) {
		return
	}
	t := time.NewTicker(s.pingEvery)
	defer t.Stop()
	for {
		select {
		case f, ok := <-c.ch:
			if !ok {
				return
			}
			if !write(f) {
				return
			}
		case <-t.C:
			if !write([]byte(": ping\n\n")) {
				return
			}
		case <-r.Context().Done():
			return
		case <-s.life.Done():
			return
		case <-s.quitCh:
			return
		}
	}
}

// normalize makes a payload encode as the contract shows it (no null lists).
func normalize(v any) any {
	switch x := v.(type) {
	case api.State:
		return *x.Normalize()
	case *api.State:
		return x.Normalize()
	case api.CheckResult:
		return *x.Normalize()
	case api.ExposeView:
		return *x.Normalize()
	case api.ConnectResult:
		return *x.Normalize()
	case api.BackupsView:
		return *x.Normalize()
	case api.InstallView:
		return *x.Normalize()
	case api.DiscoverResponse:
		return *x.Normalize()
	case api.AssistantsResponse:
		return *x.Normalize()
	case api.PlanResponse:
		return *x.Normalize()
	case api.JournalResponse:
		return *x.Normalize()
	case api.UndoResponse:
		return *x.Normalize()
	case api.Catalog:
		return *x.Normalize()
	case api.PromiseView:
		return *x.Normalize()
	case api.McpView, api.BackupStatus:
		return x
	case api.ConnectEvent:
		return *x.Normalize()
	case *api.ConnectEvent:
		return x.Normalize()
	}
	return v
}
