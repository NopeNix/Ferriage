package events

import (
	"net/http"
	"strconv"
	"time"
)

// Handler serves GET /events (SSE). Middleware-transparent:
// it flushes per event and never hijacks. A closed request
// context ends the loop without an error.
func (b *Bus) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, `{"error":"streaming unsupported"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		fl.Flush()

		// Last-Event-ID is accepted (EventSource semantics)
		// but replays nothing: revs are in-memory so a
		// reconnect is always a full resync client-side.
		// A malformed anchor is treated as a fresh connect.
		if id := r.Header.Get("Last-Event-ID"); id != "" {
			_, _ = strconv.ParseUint(id, 10, 64)
		}

		ch, unsub := b.Subscribe()
		defer unsub()

		// Heartbeat comment keeps BFF/proxy/LB idle
		// timeouts from reaping the stream.
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()

		for {
			select {
			case e, ok := <-ch:
				if !ok {
					return
				}
				chunk, err := Marshal(e)
				if err != nil {
					return
				}
				if _, err := w.Write(chunk); err != nil {
					return
				}
				fl.Flush()
			case <-r.Context().Done():
				return
			case <-heartbeat.C:
				if _, err := w.Write([]byte(": ping\n\n")); err != nil {
					return
				}
				fl.Flush()
			}
		}
	})
}
