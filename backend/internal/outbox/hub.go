package outbox

import (
	"context"
	"errors"
	"sync"
)

// Notice is a wake-up hint, never the authoritative event payload.
type Notice struct{ AuctionID, EventID string }
type Publisher func(context.Context, Notice) error

// Hub is process-local. A full channel already has a wake-up pending, so
// coalescing is safe: subscribers fetch all missing sequences from PostgreSQL.
type Hub struct {
	mu          sync.Mutex
	subscribers map[string]map[chan struct{}]struct{}
}

func NewHub() *Hub { return &Hub{subscribers: make(map[string]map[chan struct{}]struct{})} }

func (h *Hub) Subscribe(auctionID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subscribers[auctionID] == nil {
		h.subscribers[auctionID] = make(map[chan struct{}]struct{})
	}
	h.subscribers[auctionID][ch] = struct{}{}
	h.mu.Unlock()
	// Do not close the channel: a consumer can select on it until its own context ends.
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subscribers[auctionID], ch)
		if len(h.subscribers[auctionID]) == 0 {
			delete(h.subscribers, auctionID)
		}
	}
}

func (h *Hub) Publish(ctx context.Context, notice Notice) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if notice.AuctionID == "" || notice.EventID == "" {
		return errors.New("invalid outbox notice")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for ch := range h.subscribers[notice.AuctionID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return nil
}
