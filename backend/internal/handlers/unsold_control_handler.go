package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/rooms"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

func unsoldError(err error) (int, string) {
	switch {
	case errors.Is(err, repository.ErrUnsoldNotFound):
		return 404, repository.ErrUnsoldNotFound.Error()
	case errors.Is(err, repository.ErrUnsoldForbidden):
		return 403, repository.ErrUnsoldForbidden.Error()
	case errors.Is(err, repository.ErrUnsoldPlayer):
		return 400, repository.ErrUnsoldPlayer.Error()
	case errors.Is(err, repository.ErrUnsoldConflict):
		return 409, repository.ErrUnsoldConflict.Error()
	case errors.Is(err, repository.ErrUnsoldDuplicate):
		return 409, repository.ErrUnsoldDuplicate.Error()
	case errors.Is(err, repository.ErrUnsoldLimit):
		return 409, repository.ErrUnsoldLimit.Error()
	case errors.Is(err, rooms.ErrBusy), errors.Is(err, rooms.ErrClosed):
		return 503, "Room command queue unavailable"
	default:
		log.Printf("unsold command: %v", err)
		return 500, "Unsold operation failed"
	}
}

// Shared input validation for HTTP and WebSocket. The server derives team,
// round and role from the authenticated user, never from client-supplied IDs.
func executeUnsold(ctx context.Context, s *services.AuctionService, id, user, command string, payload []byte) (*repository.UnsoldRoundState, int, string) {
	id = strings.ToLower(id)
	if !bidUUID.MatchString(id) {
		return nil, 400, "Auction ID must be a UUID"
	}
	player := ""
	if command == repository.NominateUnsold {
		var req struct {
			RoomPlayerID string `json:"room_player_id"`
		}
		if strictJSON(payload, &req) != nil || !bidUUID.MatchString(req.RoomPlayerID) {
			return nil, 400, "Valid room_player_id is required"
		}
		player = strings.ToLower(req.RoomPlayerID)
	} else if len(strings.TrimSpace(string(payload))) != 0 {
		var empty struct{}
		if strictJSON(payload, &empty) != nil || strings.TrimSpace(string(payload)) == "null" {
			return nil, 400, "Control payload must be empty"
		}
	}
	state, err := s.UnsoldCommand(ctx, id, user, command, player)
	if err != nil {
		status, message := unsoldError(err)
		return nil, status, message
	}
	return state, 200, ""
}
func (h *UnsoldNominationHandler) OpenRound(w http.ResponseWriter, r *http.Request) {
	h.unsoldCommand(w, r, repository.OpenUnsold)
}
func (h *UnsoldNominationHandler) Nominate(w http.ResponseWriter, r *http.Request) {
	h.unsoldCommand(w, r, repository.NominateUnsold)
}
func (h *UnsoldNominationHandler) StartMiniAuction(w http.ResponseWriter, r *http.Request) {
	h.unsoldCommand(w, r, repository.StartUnsold)
}
func (h *UnsoldNominationHandler) LockRound(w http.ResponseWriter, r *http.Request) {
	h.unsoldCommand(w, r, repository.LockUnsold)
}
func (h *UnsoldNominationHandler) unsoldCommand(w http.ResponseWriter, r *http.Request, command string) {
	user, ok := middleware.UserIDFromContext(r.Context())
	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil {
		http.Error(w, "Invalid request body", 400)
		return
	}
	state, status, message := executeUnsold(r.Context(), h.auctionService, chi.URLParam(r, "auctionID"), user, command, json.RawMessage(body))
	if status != 200 {
		http.Error(w, message, status)
		return
	}
	writeJSON(w, 200, state)
}
func (h *UnsoldNominationHandler) RoundState(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserIDFromContext(r.Context())
	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}
	id := strings.ToLower(chi.URLParam(r, "auctionID"))
	round, err := strconv.Atoi(chi.URLParam(r, "roundNumber"))
	if !bidUUID.MatchString(id) || err != nil || round < 2 {
		http.Error(w, "Invalid auction ID or round number", 400)
		return
	}
	state, err := h.auctionService.UnsoldState(r.Context(), id, user, round)
	if err != nil {
		status, message := unsoldError(err)
		http.Error(w, message, status)
		return
	}
	writeJSON(w, 200, state)
}
