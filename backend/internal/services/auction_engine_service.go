package services

import (
	"context"
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/auction"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/rooms"
)

type AuctionEngineService struct {
	txManager *database.TransactionManager
	repo      *repository.AuctionEngineRepository
	actors    *rooms.Manager
}

func NewAuctionEngineService(tm *database.TransactionManager, repo *repository.AuctionEngineRepository) *AuctionEngineService {
	return &AuctionEngineService{txManager: tm, repo: repo}
}

func (s *AuctionEngineService) RecoverOnStartup(ctx context.Context) (int64, error) {
	return s.repo.RecoverOnStartup(ctx)
}

func (s *AuctionEngineService) SetCommandManager(m *rooms.Manager) { s.actors = m }

func (s *AuctionEngineService) Advance(ctx context.Context, id string) (obsTransition string, obsErr error) {
	obsStart := observability.BeginTimer()
	defer func() { observability.EndTimer(obsStart, obsTransition != "", obsErr != nil) }()
	if s.actors == nil {
		return s.advance(ctx, id)
	}
	var transition string
	err := s.actors.Do(ctx, id, func(ctx context.Context) error { var err error; transition, err = s.advance(ctx, id); return err })
	return transition, err
}
func (s *AuctionEngineService) advance(ctx context.Context, id string) (string, error) {
	var transition string
	err := s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		transition, err = repository.NewAuctionEngineRepository(tx).Advance(ctx, id)
		return err
	})
	if err != nil {
		return "", err
	}
	return transition, nil
}

func (s *AuctionEngineService) Run(ctx context.Context) {
	scheduler := newTimerScheduler(4)

	// All admitted timer work completes before engine shutdown.
	defer scheduler.wait()

	var last string

	auction.RunTimer(ctx, 250*time.Millisecond, func(ctx context.Context) {
		queryCtx, cancel := context.WithTimeout(
			ctx, 2*time.Second,
		)

		ids, err := s.repo.DueAuctions(queryCtx)
		cancel()

		if err != nil {
			if ctx.Err() == nil {
				log.Printf("auction engine list: %v", err)
			}
			return
		}

		// Rotate admission order to avoid always prioritizing
		// the same earliest auction when workers are saturated.
		start := 0

		for i, id := range ids {
			if id == last {
				start = (i + 1) % len(ids)
				break
			}
		}

		for i := 0; i < len(ids); i++ {
			if ctx.Err() != nil {
				return
			}

			id := ids[(start+i)%len(ids)]

			accepted := scheduler.submit(id, func() {
				roomCtx, stop := context.WithTimeout(
					ctx, 2*time.Second,
				)

				transition, e := s.Advance(roomCtx, id)
				stop()

				if e != nil {
					if ctx.Err() == nil {
						log.Printf("auction engine %s: %v", id, e)
					}
					return
				}

				if transition != "" {
					log.Printf("auction %s: %s", id, transition)
				}
			})

			if accepted {
				last = id
			}
		}
	})
}

func (s *AuctionService) SetCommandManager(m *rooms.Manager) { s.actors = m }
func (s *AuctionService) ResumeRecoveredAuction(ctx context.Context, id, userID string) error {
	if s.actors == nil {
		return s.resumeRecoveredAuction(ctx, id, userID)
	}
	return s.actors.Do(ctx, strings.ToLower(id), func(ctx context.Context) error { return s.resumeRecoveredAuction(ctx, id, userID) })
}
func (s *AuctionService) resumeRecoveredAuction(ctx context.Context, id, userID string) error {
	return s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
		return repository.NewAuctionEngineRepository(tx).ResumeRecovered(ctx, id, userID)
	})
}
