// Package stream holds the in-memory event hub behind GET /v1/api/stream.
// Workers publish short notifications; browsers refetch the REST routes they need.
package stream

import (
	"encoding/json"
	"sync"
)

const clientBuffer = 64

// Message is one SSE event ready to be written to a subscriber.
type Message struct {
	Event string
	Data  []byte
}

// Hub fans published events out to connected SSE clients.
type Hub struct {
	mu      sync.RWMutex
	clients map[chan Message]struct{}
}

// NewHub creates an empty hub.
func NewHub() *Hub {
	return &Hub{clients: make(map[chan Message]struct{})}
}

// Publish marshals data and sends it to every subscriber without blocking.
func (h *Hub) Publish(event string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}

	msg := Message{Event: event, Data: payload}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		select {
		case client <- msg:
		default:
		}
	}
}

// Subscribe registers a client and returns its channel plus an unsubscribe func.
func (h *Hub) Subscribe() (<-chan Message, func()) {
	client := make(chan Message, clientBuffer)

	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.clients, client)
			close(client)
			h.mu.Unlock()
		})
	}

	return client, cancel
}
