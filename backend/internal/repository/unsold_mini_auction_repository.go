package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Called only within the actor transaction holding the auction row lock.
func settleMiniQueue(ctx context.Context, tx pgx.Tx, id string, round int, player, outcome string) error {
	tag, err := tx.Exec(ctx, `UPDATE unsold_round_queue SET outcome=$4 WHERE auction_id=$1 AND round_number=$2 AND room_player_id=$3 AND revealed_at IS NOT NULL AND outcome IS NULL`, id, round, player, outcome)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("unsold queue settlement conflict")
	}
	return nil
}
func finishMiniAuction(ctx context.Context, tx pgx.Tx, id string, round int) (string, error) {
	tag, err := tx.Exec(ctx, `UPDATE unsold_rounds u SET phase='COMPLETED',completed_at=clock_timestamp() WHERE u.auction_id=$1 AND u.round_number=$2 AND u.phase='RUNNING' AND NOT EXISTS(SELECT 1 FROM unsold_round_queue q WHERE q.auction_id=u.auction_id AND q.round_number=u.round_number AND q.outcome IS NULL)`, id, round)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", errors.New("unsold round has unsettled entries")
	}
	_, err = tx.Exec(ctx, `WITH e AS (INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload)
 SELECT a.room_id,a.id,COALESCE((SELECT MAX(sequence_number) FROM auction_events WHERE auction_id=a.id),0)+1,'UNSOLD_ROUND_COMPLETED',jsonb_build_object('auction_id',a.id,'room_id',a.room_id,'round_number',a.current_round_number,'phase','COMPLETED') FROM auctions a WHERE a.id=$1 RETURNING id,room_id,auction_id,event_type,payload)
 INSERT INTO outbox_events(room_id,auction_id,event_id,event_type,payload,status) SELECT room_id,auction_id,id,event_type,payload,'PENDING' FROM e`, id)
	if err != nil {
		return "", err
	}
	return "UNSOLD_ROUND_COMPLETED", nil
}
