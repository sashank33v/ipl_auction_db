package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrUnsoldNotFound  = errors.New("auction or unsold round not found")
	ErrUnsoldForbidden = errors.New("room membership and required role are necessary")
	ErrUnsoldConflict  = errors.New("unsold nomination is not allowed in the current state")
	ErrUnsoldPlayer    = errors.New("only unsold players from this room may be nominated")
	ErrUnsoldDuplicate = errors.New("player already nominated by this team")
	ErrUnsoldLimit     = errors.New("team has reached six nominations")
)

const (
	OpenUnsold     = "HOST_START_UNSOLD_ROUND"
	NominateUnsold = "UNSOLD_NOMINATE"
	LockUnsold     = "HOST_LOCK_UNSOLD_NOMINATIONS"
)

type UnsoldPoolPlayer struct {
	RoomPlayerID string   `json:"room_player_id"`
	TeamIDs      []string `json:"team_ids"`
}
type UnsoldRoundState struct {
	AuctionID   string             `json:"auction_id"`
	RoundNumber int                `json:"round_number"`
	Phase       string             `json:"phase"`
	OpenedAt    time.Time          `json:"opened_at"`
	LockedAt    *time.Time         `json:"locked_at"`
	Nominations []UnsoldNomination `json:"nominations"`
	Pool        []UnsoldPoolPlayer `json:"pool"`
}

// Load within a transaction for a consistent snapshot. The pool is deduplicated
// by player, retaining every nominating team for the subsequent mini-auction.
func GetUnsoldRoundState(ctx context.Context, db DBTX, id string, round int) (*UnsoldRoundState, error) {
	s := &UnsoldRoundState{AuctionID: id, RoundNumber: round, Pool: make([]UnsoldPoolPlayer, 0)}
	err := db.QueryRow(ctx, `SELECT phase,opened_at,locked_at FROM unsold_rounds WHERE auction_id=$1 AND round_number=$2`, id, round).Scan(&s.Phase, &s.OpenedAt, &s.LockedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnsoldNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Nominations, err = NewUnsoldNominationRepository(db).GetByRound(ctx, id, round)
	if err != nil {
		return nil, err
	}
	indexes := make(map[string]int)
	for _, n := range s.Nominations {
		i, exists := indexes[n.RoomPlayerID]
		if !exists {
			i = len(s.Pool)
			indexes[n.RoomPlayerID] = i
			s.Pool = append(s.Pool, UnsoldPoolPlayer{RoomPlayerID: n.RoomPlayerID, TeamIDs: []string{}})
		}
		s.Pool[i].TeamIDs = append(s.Pool[i].TeamIDs, n.TeamID)
	}
	return s, nil
}

// UnsoldCommand is the sole write path for nominations. The auction row lock
// serializes opening, selecting and locking with all other auction commands.
func (r *AuctionEngineRepository) UnsoldCommand(ctx context.Context, id, user, command, player string) (*UnsoldRoundState, error) {
	tx, ok := r.db.(pgx.Tx)
	if !ok {
		return nil, errors.New("unsold command requires transaction")
	}
	var room, host, status, roomStatus, kind string
	var round int
	var idle bool
	err := tx.QueryRow(ctx, `SELECT a.room_id,r.host_user_id,a.status,r.status,a.round_type,a.current_round_number,
        a.current_player_id IS NULL AND a.current_bid IS NULL AND a.current_bidder_team_id IS NULL AND a.timer_started_at IS NULL AND a.timer_deadline_at IS NULL AND a.paused_at IS NULL
        FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=$1 FOR UPDATE OF a`, id).Scan(&room, &host, &status, &roomStatus, &kind, &round, &idle)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnsoldNotFound
	}
	if err != nil {
		return nil, err
	}
	var member string
	err = tx.QueryRow(ctx, `SELECT id FROM room_participants WHERE room_id=$1 AND user_id=$2`, room, user).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnsoldForbidden
	}
	if err != nil {
		return nil, err
	}
	if command != NominateUnsold && host != user {
		return nil, ErrUnsoldForbidden
	}
	if status != "ACTIVE" || roomStatus != "IN_PROGRESS" || !idle {
		return nil, ErrUnsoldConflict
	}
	var event, team string
	switch command {
	case OpenUnsold:
		// 5C supports opening the first round only. Further rounds require 5D.
		if kind != "MAIN" {
			return nil, ErrUnsoldConflict
		}
		var pending, availableUnsold bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM room_players WHERE room_id=$1 AND status NOT IN ('SOLD','UNSOLD')),
            EXISTS(SELECT 1 FROM room_players WHERE room_id=$1 AND status='UNSOLD')`, room).Scan(&pending, &availableUnsold)
		if err != nil {
			return nil, err
		}
		if pending || !availableUnsold {
			return nil, ErrUnsoldConflict
		}
		round++
		_, err = tx.Exec(ctx, `INSERT INTO unsold_rounds(auction_id,round_number,phase) VALUES($1,$2,'NOMINATING')`, id, round)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `UPDATE auctions SET round_type='UNSOLD',current_round_number=$2,last_controlled_by=$3,updated_at=clock_timestamp() WHERE id=$1`, id, round, member)
		if err != nil {
			return nil, err
		}
		event = "UNSOLD_ROUND_OPENED"
	case NominateUnsold, LockUnsold:
		if kind != "UNSOLD" {
			return nil, ErrUnsoldConflict
		}
		var phase string
		err = tx.QueryRow(ctx, `SELECT phase FROM unsold_rounds WHERE auction_id=$1 AND round_number=$2`, id, round).Scan(&phase)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnsoldConflict
		}
		if err != nil {
			return nil, err
		}
		if phase != "NOMINATING" {
			return nil, ErrUnsoldConflict
		}
		if command == LockUnsold {
			_, err = tx.Exec(ctx, `UPDATE unsold_rounds SET phase='LOCKED',locked_at=clock_timestamp() WHERE auction_id=$1 AND round_number=$2`, id, round)
			if err != nil {
				return nil, err
			}
			_, err = tx.Exec(ctx, `UPDATE auctions SET last_controlled_by=$2,updated_at=clock_timestamp() WHERE id=$1`, id, member)
			if err != nil {
				return nil, err
			}
			event = "UNSOLD_NOMINATIONS_LOCKED"
		} else {
			err = tx.QueryRow(ctx, `SELECT id FROM teams WHERE room_id=$1 AND participant_id=$2`, room, member).Scan(&team)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrUnsoldForbidden
			}
			if err != nil {
				return nil, err
			}
			var playerStatus string
			err = tx.QueryRow(ctx, `SELECT status FROM room_players WHERE id=$1 AND room_id=$2 FOR UPDATE`, player, room).Scan(&playerStatus)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrUnsoldPlayer
			}
			if err != nil {
				return nil, err
			}
			if playerStatus != "UNSOLD" {
				return nil, ErrUnsoldPlayer
			}
			var count int
			var duplicate bool
			err = tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(room_player_id=$4),false) FROM unsold_nominations WHERE auction_id=$1 AND round_number=$2 AND team_id=$3`, id, round, team, player).Scan(&count, &duplicate)
			if err != nil {
				return nil, err
			}
			if duplicate {
				return nil, ErrUnsoldDuplicate
			}
			if count >= 6 {
				return nil, ErrUnsoldLimit
			}
			_, err = tx.Exec(ctx, `INSERT INTO unsold_nominations(room_id,auction_id,room_player_id,team_id,round_number) VALUES($1,$2,$3,$4,$5)`, room, id, player, team, round)
			if err != nil {
				return nil, err
			}
			event = "UNSOLD_PLAYER_NOMINATED"
		}
	default:
		return nil, ErrUnsoldConflict
	}
	state, err := GetUnsoldRoundState(ctx, tx, id, round)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"auction_id": id, "room_id": room, "round_number": round, "phase": state.Phase}
	if command == NominateUnsold {
		payload["room_player_id"] = player
		payload["team_id"] = team
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `WITH e AS (INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload)
        SELECT $1,$2,COALESCE(MAX(sequence_number),0)+1,$3,$4 FROM auction_events WHERE auction_id=$2
        RETURNING id,room_id,auction_id,event_type,payload)
        INSERT INTO outbox_events(room_id,auction_id,event_id,event_type,payload,status) SELECT room_id,auction_id,id,event_type,payload,'PENDING' FROM e`, room, id, event, raw)
	if err != nil {
		return nil, err
	}
	return state, nil
}
