package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

func (h *TeamHandler) ChangeOwnFranchise(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserIDFromContext(r.Context())
	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}
	room := strings.TrimSpace(chi.URLParam(r, "roomID"))
	var req struct {
		ExpectedTeamID        string  `json:"expected_team_id"`
		ExpectedFranchiseCode string  `json:"expected_franchise_code"`
		FranchiseCode         *string `json:"franchise_code"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.FranchiseCode == nil || !bidUUID.MatchString(room) || !bidUUID.MatchString(req.ExpectedTeamID) {
		http.Error(w, "Invalid franchise change request", 400)
		return
	}
	team, err := h.teamService.ChangeOwnFranchise(r.Context(), room, user, req.ExpectedTeamID, req.ExpectedFranchiseCode, *req.FranchiseCode)
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]any{"team": team})
	case errors.Is(err, services.ErrFranchiseRoom), errors.Is(err, services.ErrFranchiseMember):
		http.Error(w, "Room not found", 404)
	case errors.Is(err, services.ErrFranchiseInvalid):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, services.ErrFranchiseConflict):
		http.Error(w, err.Error(), 409)
	default:
		log.Printf("change franchise: %v", err)
		http.Error(w, "Unable to change franchise", 500)
	}
}
