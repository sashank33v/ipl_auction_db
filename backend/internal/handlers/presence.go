package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func (h *RealtimeHandler) isCurrent(key string, c *liveConnection) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return !h.closed && c != nil &&
		h.connections[key] == c && c.ctx.Err() == nil
}

func (h *RealtimeHandler) hasSession(
	roomID, userID, tokenHash string,
) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	c := h.connections[roomID+":"+userID]

	return !h.closed && c != nil &&
		c.ctx.Err() == nil && c.tokenHash == tokenHash
}

func (h *RealtimeHandler) presenceStatus(roomID, userID string) string {
	if h == nil {
		return "DISCONNECTED"
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	c := h.connections[roomID+":"+userID]

	if !h.closed && c != nil && c.ctx.Err() == nil {
		return "CONNECTED"
	}

	return "DISCONNECTED"
}

func (h *RealtimeHandler) applyPresence(rows []repository.RoomParticipant) {
	if h == nil {
		for i := range rows {
			rows[i].ConnectionStatus = "DISCONNECTED"
		}
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for i := range rows {
		p := &rows[i]
		p.ConnectionStatus = "DISCONNECTED"

		c := h.connections[p.RoomID+":"+p.UserID]

		if !h.closed && c != nil && c.ctx.Err() == nil {
			p.ConnectionStatus = "CONNECTED"
		}
	}
}

// RequirePresence is an admission check, not an auction transaction lock.
// A command admitted before disconnect can still finish normally.
func (h *RealtimeHandler) RequirePresence(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := middleware.UserIDFromContext(r.Context())

		if !ok || userID == "" {
			http.Error(w, "Authentication required", 401)
			return
		}

		auctionID := chi.URLParam(r, "auctionID")
		if !bidUUID.MatchString(auctionID) {
			http.Error(w, "Invalid auction ID", 400)
			return
		}

		cookie, err := r.Cookie("ipl_session")
		if err != nil || cookie.Value == "" {
			http.Error(w, "Authentication required", 401)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		roomID, err := h.repo.PresenceRoom(ctx, auctionID, userID)
		cancel()

		if errors.Is(err, repository.ErrRealtimeForbidden) {
			http.Error(w, "Auction not found or membership required", 403)
			return
		}
		if err != nil {
			http.Error(w, "Presence check unavailable", 503)
			return
		}

		hash := sha256.Sum256([]byte(cookie.Value))

		if !h.hasSession(roomID, userID, hex.EncodeToString(hash[:])) {
			http.Error(w, "Reconnect to the auction before issuing commands", 409)
			return
		}

		next.ServeHTTP(w, r)
	})
}
