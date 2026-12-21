package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"argus-collector/internal/stream"
)

const streamPingInterval = 15 * time.Second

// Stream godoc
// @Summary      Live event stream
// @Description  Server-sent events: probes, docker, alert, log_match, target, host; ping comments every 15s
// @Tags         stream
// @Produce      text/event-stream
// @Success      200  {string} string "SSE stream"
// @Router       /stream [get].
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)

		return
	}

	rc := http.NewResponseController(w)
	err := rc.SetWriteDeadline(time.Time{})
	if err != nil {
		h.log.Warn("stream: cannot clear write deadline", "error", err)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var events <-chan stream.Message
	if h.events != nil {
		subscribed, cancel := h.events.Subscribe()
		events = subscribed
		defer cancel()
	}

	sendHost := func() bool {
		if h.host == nil {
			return true
		}

		payload, marshalErr := json.Marshal(h.host.Snapshot())
		if marshalErr != nil {
			h.log.Error("stream: marshal host snapshot", "error", marshalErr)

			return false
		}

		return writeSSE(w, flusher, "host", payload)
	}

	if !sendHost() {
		return
	}

	hostInterval := time.Duration(h.settings.HostIntervalS) * time.Second
	if hostInterval <= 0 {
		hostInterval = 15 * time.Second
	}

	hostTicker := time.NewTicker(hostInterval)
	defer hostTicker.Stop()

	pingTicker := time.NewTicker(streamPingInterval)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-events:
			if !open {
				return
			}

			if !writeSSE(w, flusher, msg.Event, msg.Data) {
				return
			}
		case <-hostTicker.C:
			if !sendHost() {
				return
			}
		case <-pingTicker.C:
			_, writeErr := io.WriteString(w, ": ping\n\n")
			if writeErr != nil {
				return
			}

			flusher.Flush()
		}
	}
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, event string, payload []byte) bool {
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload)
	if err != nil {
		return false
	}

	flusher.Flush()

	return true
}
