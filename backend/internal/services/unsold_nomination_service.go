package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

type UnsoldNominationService struct {
	nominationRepo *repository.UnsoldNominationRepository
}

func NewUnsoldNominationService(repo *repository.UnsoldNominationRepository) *UnsoldNominationService {
	return &UnsoldNominationService{nominationRepo: repo}
}

func (s *UnsoldNominationService) GetNominationsByRound(
	ctx context.Context,
	auctionID string,
	roundNumber int,
) ([]repository.UnsoldNomination, error) {
	if auctionID == "" || roundNumber < 1 {
		return nil, errors.New("valid auction ID and round number are required")
	}

	nominations, err := s.nominationRepo.GetByRound(
		ctx,
		auctionID,
		roundNumber,
	)
	if err != nil {
		return nil, fmt.Errorf("get round nominations: %w", err)
	}

	return nominations, nil
}
