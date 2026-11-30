package handlers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

type SkipPlayerRequest struct {
	RoomPlayerID       string `json:"room_player_id"`
	RoundNumber        int    `json:"round_number"`
	ExpectedCancelUsed *bool  `json:"expected_cancel_used,omitempty"`
}

func executeSkip(
	ctx context.Context, s *services.AuctionService,
	id, user string, body []byte, cancel bool,
) (*repository.SkipVoteResult, int, string) {
	id = strings.ToLower(id)

	var req SkipPlayerRequest

	if !bidUUID.MatchString(id) ||
		strictJSON(body, &req) != nil ||
		!bidUUID.MatchString(req.RoomPlayerID) ||
		req.RoundNumber < 1 ||
		(!cancel && req.ExpectedCancelUsed == nil) {
		return nil, 400, "Invalid skip request"
	}

	expectedUsed := false
	if req.ExpectedCancelUsed != nil {
		expectedUsed = *req.ExpectedCancelUsed
	}

	result, err := s.VoteSkip(
		ctx, id, user,
		strings.ToLower(req.RoomPlayerID),
		req.RoundNumber,
		cancel, expectedUsed,
	)

	if errors.Is(err, repository.ErrSkipForbidden) {
		return nil, 403, err.Error()
	}

	if errors.Is(err, repository.ErrControlConflict) {
		return nil, 409, err.Error()
	}

	if err != nil {
		status, detail := controlError(err)
		return nil, status, detail
	}

	return result, 200, ""
}

func (h *AuctionHandler) SkipPlayer(
	w http.ResponseWriter, r *http.Request,
) {
	h.handleSkip(w, r, false)
}

func (h *AuctionHandler) CancelSkip(
	w http.ResponseWriter, r *http.Request,
) {
	h.handleSkip(w, r, true)
}

func (h *AuctionHandler) handleSkip(
	w http.ResponseWriter, r *http.Request, cancel bool,
) {
	user, ok := middleware.UserIDFromContext(r.Context())

	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}

	body, err := io.ReadAll(
		http.MaxBytesReader(w, r.Body, 8192))

	if err != nil {
		http.Error(w, "Invalid request body", 400)
		return
	}

	result, status, detail := executeSkip(
		r.Context(), h.auctionService,
		chi.URLParam(r, "auctionID"),
		user, body, cancel,
	)

	if status != 200 {
		http.Error(w, detail, status)
		return
	}

	writeJSON(w, 200, result)
}
