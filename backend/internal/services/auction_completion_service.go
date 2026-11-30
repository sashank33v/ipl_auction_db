package services

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func (s *AuctionService) CompleteAuction(ctx context.Context, id, user string) (*repository.AuctionCompletionResult, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager not configured")
	}
	var result *repository.AuctionCompletionResult
	run := func(ctx context.Context) error {
		return s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
			var err error
			result, err = repository.NewAuctionCompletionRepository(tx).CompleteAuction(ctx, repository.CompleteAuctionParams{AuctionID: id, UserID: user})
			return err
		})
	}
	var err error
	if s.actors != nil {
		err = s.actors.Do(ctx, strings.ToLower(id), run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (s *AuctionService) AuctionResults(ctx context.Context, id, user string) (*repository.AuctionCompletionResult, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager not configured")
	}
	var result *repository.AuctionCompletionResult
	err := s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		result, err = repository.NewAuctionCompletionRepository(tx).Results(ctx, id, user)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
