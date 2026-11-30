package services

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func (s *AuctionService) UnsoldCommand(ctx context.Context, id, user, command, player string) (*repository.UnsoldRoundState, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager is not configured")
	}
	id = strings.ToLower(id)
	var result *repository.UnsoldRoundState
	run := func(ctx context.Context) error {
		return s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
			var err error
			result, err = repository.NewAuctionEngineRepository(tx).UnsoldCommand(ctx, id, user, command, player)
			return err
		})
	}
	var err error
	if s.actors != nil {
		err = s.actors.Do(ctx, id, run)
	} else {
		err = run(ctx)
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Serialize the read with writes as well: clients receive a coherent phase/pool.
func (s *AuctionService) UnsoldState(ctx context.Context, id, user string, round int) (*repository.UnsoldRoundState, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager is not configured")
	}
	var result *repository.UnsoldRoundState
	err := s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
		var room string
		err := tx.QueryRow(ctx, `SELECT room_id FROM auctions WHERE id=$1 FOR SHARE`, id).Scan(&room)
		if errors.Is(err, pgx.ErrNoRows) {
			return repository.ErrUnsoldNotFound
		}
		if err != nil {
			return err
		}
		var member bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM room_participants WHERE room_id=$1 AND user_id=$2)`, room, user).Scan(&member); err != nil {
			return err
		}
		if !member {
			return repository.ErrUnsoldForbidden
		}
		result, err = repository.GetUnsoldRoundState(ctx, tx, id, round)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
