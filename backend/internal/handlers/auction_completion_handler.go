package handlers

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/rooms"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

func completionError(err error) (int, string) {
	switch {
	case errors.Is(err, repository.ErrCompletionNotFound):
		return 404, "Auction not found"
	case errors.Is(err, repository.ErrCompletionForbidden):
		return 403, err.Error()
	case errors.Is(err, repository.ErrCompletionConflict):
		return 409, err.Error()
	case errors.Is(err, rooms.ErrBusy), errors.Is(err, rooms.ErrClosed):
		return 503, "Room command queue unavailable"
	default:
		log.Printf("auction completion: %v", err)
		return 500, "Auction completion operation failed"
	}
}
func executeCompletion(ctx context.Context, s *services.AuctionService, id, user string, body []byte) (*repository.AuctionCompletionResult, int, string) {
	id = strings.ToLower(id)
	if !bidUUID.MatchString(id) {
		return nil, 400, "Auction ID must be a UUID"
	}
	if b := strings.TrimSpace(string(body)); b != "" {
		var empty struct{}
		if b == "null" || strictJSON(body, &empty) != nil {
			return nil, 400, "Control payload must be empty"
		}
	}
	result, err := s.CompleteAuction(ctx, id, user)
	if err != nil {
		status, message := completionError(err)
		return nil, status, message
	}
	return result, 200, ""
}
func (h *AuctionHandler) CompleteAuction(w http.ResponseWriter, r *http.Request) {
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
	result, status, message := executeCompletion(r.Context(), h.auctionService, chi.URLParam(r, "auctionID"), user, body)
	if status != 200 {
		http.Error(w, message, status)
		return
	}
	writeJSON(w, 200, result)
}
func (h *AuctionHandler) AuctionResults(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserIDFromContext(r.Context())
	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}
	id := strings.ToLower(chi.URLParam(r, "auctionID"))
	if !bidUUID.MatchString(id) {
		http.Error(w, "Auction ID must be a UUID", 400)
		return
	}
	result, err := h.auctionService.AuctionResults(r.Context(), id, user)
	if err != nil {
		status, message := completionError(err)
		http.Error(w, message, status)
		return
	}
	writeJSON(w, 200, result)
}
