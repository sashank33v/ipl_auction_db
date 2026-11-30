package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

type PlayerService struct {
	playerRepo *repository.PlayerRepository
}

func NewPlayerService(playerRepo *repository.PlayerRepository) *PlayerService {
	return &PlayerService{
		playerRepo: playerRepo,
	}
}

func (s *PlayerService) GetPlayerByID(
	ctx context.Context,
	id string,
) (*repository.Player, error) {
	if id == "" {
		return nil, errors.New("player ID is required")
	}

	player, err := s.playerRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get player: %w", err)
	}
	if player == nil {
		return nil, errors.New("player not found")
	}

	return player, nil
}

func (s *PlayerService) GetAllPlayers(
	ctx context.Context,
) ([]repository.Player, error) {
	players, err := s.playerRepo.GetAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("get players: %w", err)
	}

	return players, nil
}
