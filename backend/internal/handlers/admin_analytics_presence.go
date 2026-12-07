package handlers

import (
	"strings"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

// Read existing connection registry without modifying it.
// Do not perform network or database operations under the lock.
func (h *RealtimeHandler) AnalyticsPresence() repository.AnalyticsPresence {
	result := repository.AnalyticsPresence{
		UserIDs: make([]string, 0),
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return result
	}

	users := map[string]struct{}{}
	rooms := map[string]struct{}{}

	for key, conn := range h.connections {
		if conn == nil || conn.ctx.Err() != nil {
			continue
		}

		room, user, ok := strings.Cut(key, ":")
		if !ok || room == "" || user == "" {
			continue
		}

		rooms[room] = struct{}{}
		users[user] = struct{}{}
		result.Connections++
	}

	for user := range users {
		result.UserIDs = append(result.UserIDs, user)
	}

	result.Rooms = int64(len(rooms))
	return result
}
