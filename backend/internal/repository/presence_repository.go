package repository

import (
	"context"
	"errors"
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"time"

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

// SocketAuthorized checks active session and room membership together.
func (r *RealtimeRepository) SocketAuthorized(
	ctx context.Context,
	auctionID, userID, tokenHash string,
) (bool, error) {
	var allowed bool
	obsStart := time.Now()

	err := r.pool.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM sessions s
            JOIN room_participants p ON p.user_id=s.user_id
            JOIN auctions a ON a.room_id=p.room_id
            WHERE a.id=$1
              AND s.user_id=$2
              AND s.token_hash=$3
              AND s.revoked_at IS NULL
              AND s.expires_at > clock_timestamp()
        )
    `, auctionID, userID, tokenHash).Scan(&allowed)

	observability.ObserveSocketAuth(obsStart, allowed, err != nil)
	return allowed, err
}
