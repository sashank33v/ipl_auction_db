package handlers

import (
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

type PlayerHandler struct {
	playerService *services.PlayerService
}

func NewPlayerHandler(playerService *services.PlayerService) *PlayerHandler {
	return &PlayerHandler{
		playerService: playerService,
	}
}

func (h *PlayerHandler) GetPlayerByID(
	w http.ResponseWriter,
	r *http.Request,
) {
	playerID := strings.TrimSpace(chi.URLParam(r, "id"))

	if playerID == "" {
		http.Error(w, "Player ID is required", http.StatusBadRequest)
		return
	}

	player, err := h.playerService.GetPlayerByID(r.Context(), playerID)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			http.Error(w, "Player not found", http.StatusNotFound)
			return
		}

		http.Error(w, "Failed to retrieve player", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"player": player,
	})
}

func (h *PlayerHandler) GetAllPlayers(
	w http.ResponseWriter,
	r *http.Request,
) {
	players, err := h.playerService.GetAllPlayers(r.Context())
	if err != nil {
		log.Printf("GetAllPlayers failed: %+v", err)
		http.Error(w, "Failed to retrieve players", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"count":   len(players),
		"players": players,
	})
}
