package repository

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/outbox"
)

type OutboxDispatchRepository struct{ pool *pgxpool.Pool }

func NewOutboxDispatchRepository(pool *pgxpool.Pool) *OutboxDispatchRepository {
	return &OutboxDispatchRepository{pool: pool}
}

// CheckSchema fails startup before serving traffic if migration 000010 is missing.
func (r *OutboxDispatchRepository) CheckSchema(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `SELECT attempts,next_attempt_at,last_error FROM public.outbox_events LIMIT 0`)
	return err
}

// ProcessNext holds a lock only on the claimed outbox row. No auction or room
// row is locked. The publisher must be bounded and must not query this pool.
// If the process crashes before commit, PostgreSQL releases the claim; a wake
// may be repeated. Durable event ID/sequence, not hints, determines delivery.
func (r *OutboxDispatchRepository) ProcessNext(ctx context.Context, publish outbox.Publisher) (bool, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var id string
	var notice outbox.Notice
	var attempts int
	var valid bool
	err = tx.QueryRow(ctx, `SELECT o.id,o.auction_id,o.event_id,o.attempts,
 EXISTS(SELECT 1 FROM auction_events e WHERE e.id=o.event_id AND e.auction_id=o.auction_id
 AND e.room_id=o.room_id AND e.event_type=o.event_type AND e.payload=o.payload)
 FROM outbox_events o WHERE o.status='PENDING' AND o.next_attempt_at<=clock_timestamp()
 ORDER BY o.next_attempt_at,o.created_at,o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).Scan(&id, &notice.AuctionID, &notice.EventID, &attempts, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, tx.Commit(ctx)
	}
	if err != nil {
		return false, fmt.Errorf("claim outbox: %w", err)
	}
	attempts++
	status, reason := "PUBLISHED", ""
	if !valid {
		reason = "event metadata mismatch"
	} else if err = publish(ctx, notice); err != nil {
		reason = "publisher failed"
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if reason != "" {
		status = "PENDING"
		if attempts >= outbox.MaxAttempts {
			status = "FAILED"
		}
	}
	delay := int64(0)
	if status == "PENDING" {
		delay = int64(outbox.RetryDelay(attempts) / time.Second)
	}
	tag, err := tx.Exec(ctx, `UPDATE outbox_events SET status=$2::text,attempts=$3,
 last_error=NULLIF($4,''),next_attempt_at=clock_timestamp()+($5::bigint * interval '1 second'),
 published_at=CASE WHEN $2::text='PUBLISHED' THEN clock_timestamp() ELSE NULL END
 WHERE id=$1 AND status='PENDING'`, id, status, attempts, reason, delay)
	if err != nil {
		return false, fmt.Errorf("resolve outbox: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return false, errors.New("outbox claim lost")
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	if reason != "" {
		log.Printf("outbox event=%s status=%s attempts=%d reason=%s", notice.EventID, status, attempts, reason)
	}
	return true, nil
}
