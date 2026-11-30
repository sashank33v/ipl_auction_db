package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func (r *RealtimeRepository) PresenceRoom(
	ctx context.Context, auctionID, userID string,
) (string, error) {
	var roomID string
	var member bool

	err := r.pool.QueryRow(ctx, `
        SELECT a.room_id,
            EXISTS (
                SELECT 1
                FROM room_participants p
                WHERE p.room_id = a.room_id
                AND p.user_id = $2
            )
        FROM auctions a
        WHERE a.id = $1
    `, auctionID, userID).Scan(&roomID, &member)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrRealtimeForbidden
	}
	if err != nil {
		return "", err
	}
	if !member {
		return "", ErrRealtimeForbidden
	}

	return roomID, nil
}
