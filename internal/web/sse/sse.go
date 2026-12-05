// Package sse streams bus topics to browsers as Server-Sent Events
// (see docs/adr/0004).
package sse

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Vizz85/home-dashboard/internal/platform/bus"
)

// Handler serves /events.
type Handler struct {
	Bus       *bus.Bus
	Version   string
	Heartbeat time.Duration // default 25s, keeps proxies and browsers from closing the stream
}

// ServeHTTP sends a "hello" event with the server version, then one event
// per published topic. A display that sees a new version reloads itself,
// which picks up new templates after a deploy.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")

	topics, cancel := h.Bus.Subscribe()
	defer cancel()

	hello, _ := json.Marshal(map[string]string{"version": h.Version})
	fmt.Fprintf(w, "retry: 5000\nevent: hello\ndata: %s\n\n", hello)
	flusher.Flush()

	beat := h.Heartbeat
	if beat == 0 {
		beat = 25 * time.Second
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case t, ok := <-topics:
			if !ok {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: {}\n\n", t)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
