package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var (
	ErrSkipForbidden = errors.New("room membership required")
	ErrSkipBidLocked = errors.New("cancel your skip before bidding")
)

const (
	skipCast      = "SKIP_VOTE_CAST"
	skipCancelled = "SKIP_VOTE_CANCELLED"
)

type SkipMember struct {
	ParticipantID string `json:"participant_id"`
	TeamID        string `json:"team_id"`
	Username      string `json:"username"`
	Voted         bool   `json:"voted"`
	CancelUsed    bool   `json:"cancel_used"`
	Required      bool   `json:"required"`
}

type SkipVoteState struct {
	RoomPlayerID        string       `json:"room_player_id"`
	RoundNumber         int          `json:"round_number"`
	TotalMembers        int          `json:"total_members"`
	VoteCount           int          `json:"vote_count"`
	RequiredVotes       int          `json:"required_votes"`
	RemainingVotes      int          `json:"remaining_votes"`
	HighestBidderTeamID *string      `json:"highest_bidder_team_id"`
	HighestBid          *string      `json:"highest_bid"`
	Members             []SkipMember `json:"members"`
}

type SkipVoteResult struct {
	Votes   *SkipVoteState `json:"skip_votes"`
	Outcome string         `json:"outcome"`
}

func summarizeSkipVotes(s *SkipVoteState) {
	s.TotalMembers = len(s.Members)
	s.VoteCount = 0
	s.RequiredVotes = 0
	s.RemainingVotes = 0

	for i := range s.Members {
		m := &s.Members[i]

		m.Required = s.HighestBidderTeamID == nil ||
			m.TeamID != *s.HighestBidderTeamID

		if m.Voted {
			s.VoteCount++
		}

		if m.Required {
			s.RequiredVotes++
			if !m.Voted {
				s.RemainingVotes++
			}
		}
	}
}

// A cancellation can be consumed only once per player and round.
// expectedUsed prevents delayed pre-cancellation vote retries
// from accidentally casting a second skip.
func nextSkipEvent(
	m SkipMember, cancel bool, expectedUsed bool,
) (string, error) {
	if cancel {
		if !m.Voted || m.CancelUsed {
			return "", fmt.Errorf(
				"%w: cancellation unavailable",
				ErrControlConflict,
			)
		}
		return skipCancelled, nil
	}

	if m.CancelUsed != expectedUsed {
		return "", fmt.Errorf(
			"%w: stale skip request",
			ErrControlConflict,
		)
	}

	if m.Voted {
		return "", nil
	}

	return skipCast, nil
}

// Reconstruct current voting state from committed event history.
func GetSkipVoteState(
	ctx context.Context, db DBTX, a *Auction,
) (*SkipVoteState, error) {
	if a.CurrentPlayerID == nil {
		return nil, nil
	}

	if (a.CurrentBid == nil) != (a.CurrentBidderTeamID == nil) {
		return nil, errors.New("inconsistent highest bid")
	}

	s := &SkipVoteState{
		RoomPlayerID:        *a.CurrentPlayerID,
		RoundNumber:         a.CurrentRoundNumber,
		HighestBidderTeamID: a.CurrentBidderTeamID,
		HighestBid:          a.CurrentBid,
		Members:             []SkipMember{},
	}

	rows, err := db.Query(ctx, `
        SELECT p.id::text, t.id::text, u.username,
               COALESCE(v.last_type='SKIP_VOTE_CAST',false),
               COALESCE(v.cancel_used,false)
        FROM room_participants p
        JOIN users u ON u.id=p.user_id
        LEFT JOIN teams t
          ON t.participant_id=p.id AND t.room_id=p.room_id
        LEFT JOIN LATERAL (
            SELECT
                (array_agg(
                    e.event_type ORDER BY e.sequence_number DESC
                ))[1] AS last_type,
                bool_or(
                    e.event_type='SKIP_VOTE_CANCELLED'
                ) AS cancel_used
            FROM auction_events e
            WHERE e.auction_id=$1
              AND e.payload->>'room_player_id'=$2::text
              AND e.payload->>'round_number'=($3::integer)::text
              AND e.payload->>'participant_id'=p.id::text
              AND e.event_type IN (
                  'SKIP_VOTE_CAST',
                  'SKIP_VOTE_CANCELLED'
              )
        ) v ON true
        WHERE p.room_id=$4
        ORDER BY p.joined_at,p.id
    `, a.ID, *a.CurrentPlayerID,
		a.CurrentRoundNumber, a.RoomID)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bidderFound := a.CurrentBidderTeamID == nil

	for rows.Next() {
		var m SkipMember
		var team *string

		if err := rows.Scan(
			&m.ParticipantID, &team,
			&m.Username, &m.Voted, &m.CancelUsed,
		); err != nil {
			return nil, err
		}

		if team == nil {
			return nil, errors.New("participant has no franchise")
		}

		m.TeamID = *team

		if a.CurrentBidderTeamID != nil &&
			m.TeamID == *a.CurrentBidderTeamID {
			bidderFound = true
		}

		s.Members = append(s.Members, m)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if !bidderFound {
		return nil, errors.New("highest bidder missing from room")
	}

	summarizeSkipVotes(s)
	return s, nil
}

func appendSkipEvent(
	ctx context.Context, tx pgx.Tx,
	a *Auction, m SkipMember, event string,
) error {
	payload, err := json.Marshal(map[string]any{
		"auction_id":     a.ID,
		"room_id":        a.RoomID,
		"room_player_id": a.CurrentPlayerID,
		"round_number":   a.CurrentRoundNumber,
		"round_type":     a.RoundType,
		"participant_id": m.ParticipantID,
		"team_id":        m.TeamID,
		"username":       m.Username,
		"voted":          m.Voted,
		"cancel_used":    m.CancelUsed,
	})

	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
        WITH e AS (
            INSERT INTO auction_events(
                room_id,auction_id,sequence_number,
                event_type,payload
            )
            SELECT a.room_id,a.id,
                COALESCE((
                    SELECT MAX(sequence_number)
                    FROM auction_events
                    WHERE auction_id=a.id
                ),0)+1,$2,$3
            FROM auctions a WHERE a.id=$1
            RETURNING id,room_id,auction_id,event_type,payload
        )
        INSERT INTO outbox_events(
            room_id,auction_id,event_id,event_type,payload,status
        )
        SELECT room_id,auction_id,id,event_type,payload,'PENDING'
        FROM e
    `, a.ID, event, payload)

	return err
}

// Shared early settlement path. The caller owns the auction lock.
func settleSmartSkip(
	ctx context.Context, tx pgx.Tx,
	a *Auction, s *SkipVoteState,
) (string, error) {
	if s == nil || a.CurrentPlayerID == nil ||
		a.Status != "ACTIVE" ||
		s.TotalMembers < 4 || s.TotalMembers > 10 {
		return "", ErrControlConflict
	}

	if s.RemainingVotes != 0 {
		return "IN_AUCTION", nil
	}

	outcome := "UNSOLD"
	payload := map[string]any{
		"auction_id":     a.ID,
		"room_id":        a.RoomID,
		"room_player_id": a.CurrentPlayerID,
		"round_number":   a.CurrentRoundNumber,
		"round_type":     a.RoundType,
		"status":         outcome,
		"reason":         "smart_skip",
	}

	if a.CurrentBid != nil {
		outcome = "SOLD"
		payload["status"] = outcome
		payload["team_id"] = a.CurrentBidderTeamID
		payload["purchase_price"] = a.CurrentBid
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	if outcome == "SOLD" {
		_, err = NewAuctionSaleRepository(tx).CompleteSale(
			ctx, CompleteSaleParams{
				AuctionID:    a.ID,
				EventPayload: raw,
				skipVote:     true,
			})
	} else {
		_, err = NewAuctionUnsoldRepository(tx).MarkUnsold(
			ctx, MarkUnsoldParams{
				AuctionID:    a.ID,
				EventPayload: raw,
				skipVote:     true,
			})
	}

	if err != nil {
		return "", err
	}

	if a.RoundType == "UNSOLD" {
		err = settleMiniQueue(
			ctx, tx, a.ID, a.CurrentRoundNumber,
			*a.CurrentPlayerID, outcome,
		)
		if err != nil {
			return "", err
		}
	}

	return outcome, nil
}

func (r *AuctionEngineRepository) VoteSkip(
	ctx context.Context,
	id, user, player string, round int,
	cancel, expectedUsed bool,
) (*SkipVoteResult, error) {
	tx, ok := r.db.(pgx.Tx)
	if !ok {
		return nil, errors.New("skip requires transaction")
	}

	var roomStatus string

	err := tx.QueryRow(ctx, `
        SELECT r.status
        FROM auctions a
        JOIN rooms r ON r.id=a.room_id
        WHERE a.id=$1
        FOR UPDATE OF a
    `, id).Scan(&roomStatus)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrControlNotFound
	}
	if err != nil {
		return nil, err
	}

	a, err := NewAuctionRepository(tx).GetByID(ctx, id)

	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrControlNotFound
	}

	var participant string

	err = tx.QueryRow(ctx, `
        SELECT id FROM room_participants
        WHERE room_id=$1 AND user_id=$2
    `, a.RoomID, user).Scan(&participant)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSkipForbidden
	}
	if err != nil {
		return nil, err
	}

	if a.Status != "ACTIVE" ||
		roomStatus != "IN_PROGRESS" ||
		a.CurrentPlayerID == nil ||
		*a.CurrentPlayerID != player ||
		a.CurrentRoundNumber != round ||
		a.PausedAt != nil ||
		a.TimerStartedAt == nil ||
		a.TimerDeadlineAt == nil ||
		(a.RoundType != "MAIN" && a.RoundType != "UNSOLD") {
		return nil, ErrControlConflict
	}

	s, err := GetSkipVoteState(ctx, tx, a)
	if err != nil {
		return nil, err
	}

	// Check deadline after acquiring the lock and loading votes.
	var eligible bool

	err = tx.QueryRow(ctx, `
        SELECT
            COALESCE(
                a.timer_deadline_at > clock_timestamp(),false
            )
            AND EXISTS (
                SELECT 1 FROM room_players p
                WHERE p.id=a.current_player_id
                  AND p.room_id=a.room_id
                  AND p.status='IN_AUCTION'
            )
            AND (
                a.round_type='MAIN'
                OR EXISTS (
                    SELECT 1 FROM unsold_rounds u
                    WHERE u.auction_id=a.id
                      AND u.round_number=a.current_round_number
                      AND u.phase='RUNNING'
                )
            )
        FROM auctions a WHERE a.id=$1
    `, id).Scan(&eligible)

	if err != nil {
		return nil, err
	}
	if !eligible {
		return nil, ErrControlConflict
	}

	found := false

	for i := range s.Members {
		m := &s.Members[i]

		if m.ParticipantID != participant {
			continue
		}

		found = true

		event, err := nextSkipEvent(*m, cancel, expectedUsed)
		if err != nil {
			return nil, err
		}

		if event == "" {
			break
		}

		if cancel {
			m.Voted = false
			m.CancelUsed = true
		} else {
			m.Voted = true
		}

		if err := appendSkipEvent(
			ctx, tx, a, *m, event,
		); err != nil {
			return nil, err
		}

		break
	}

	if !found {
		return nil, ErrSkipForbidden
	}

	summarizeSkipVotes(s)

	if cancel {
		return &SkipVoteResult{
			Votes:   s,
			Outcome: "IN_AUCTION",
		}, nil
	}

	outcome, err := settleSmartSkip(ctx, tx, a, s)

	if err != nil {
		return nil, err
	}

	return &SkipVoteResult{
		Votes:   s,
		Outcome: outcome,
	}, nil
}

// A new bid by a skipped member is forbidden, not an automatic cancel.
// Called inside the same locked bid transaction.
func checkSkipBidLock(
	ctx context.Context, tx pgx.Tx, id, teamID string,
) error {
	var locked bool

	err := tx.QueryRow(ctx, `
        SELECT COALESCE((
            SELECT e.event_type='SKIP_VOTE_CAST'
            FROM auction_events e
            JOIN auctions a ON a.id=e.auction_id
            WHERE a.id=$1
              AND e.payload->>'team_id'=$2::text
              AND e.payload->>'room_player_id'=a.current_player_id::text
              AND e.payload->>'round_number'=a.current_round_number::text
              AND e.event_type IN (
                  'SKIP_VOTE_CAST','SKIP_VOTE_CANCELLED'
              )
            ORDER BY e.sequence_number DESC
            LIMIT 1
        ),false)
    `, id, teamID).Scan(&locked)

	if err != nil {
		return err
	}
	if locked {
		return ErrSkipBidLocked
	}

	return nil
}

// A new highest bidder can change the required voting threshold.
func afterAcceptedBid(
	ctx context.Context, tx pgx.Tx, id string,
) error {
	a, err := NewAuctionRepository(tx).GetByID(ctx, id)
	if err != nil {
		return err
	}

	if a == nil || a.CurrentPlayerID == nil {
		return ErrControlConflict
	}

	s, err := GetSkipVoteState(ctx, tx, a)
	if err != nil {
		return err
	}

	_, err = settleSmartSkip(ctx, tx, a, s)
	return err
}
