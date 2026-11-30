package services

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func (s *AuctionService) VoteSkip(
	ctx context.Context,
	id, user, player string,
	round int,
	cancel, expectedUsed bool,
) (*repository.SkipVoteResult, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager not configured")
	}

	var result *repository.SkipVoteResult

	run := func(ctx context.Context) error {
		return s.txManager.WithinTransaction(
			ctx, func(tx pgx.Tx) error {
				var err error

				result, err = repository.NewAuctionEngineRepository(tx).
					VoteSkip(ctx, id, user, player, round,
						cancel, expectedUsed)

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
