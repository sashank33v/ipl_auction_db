package discord6i

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
)

// Only actual reveals establish a bidding interval. UNSOLD_PLAYER_NOMINATED
// is a shortlist event, not the start of a mini-auction bidding interval.
func loadLive4(ctx context.Context, tx pgx.Tx, s *State) error {
	var seq int64
	var player, team, outcome, price string
	err := tx.QueryRow(ctx, `SELECT sequence_number,event_type,COALESCE(payload->>'room_player_id',''),COALESCE(payload->>'team_id',''),COALESCE(payload->>'purchase_price','') FROM auction_events WHERE room_id=$1 AND auction_id=$2 AND event_type IN ('PLAYER_SOLD','PLAYER_UNSOLD') ORDER BY sequence_number DESC LIMIT 1`, s.Room, s.Auction).Scan(&seq, &outcome, &player, &team, &price)
	if err == nil {
		s.LastOutcome = &Outcome4{Seq: seq, Kind: outcome, Player: player, Team: team, Price: price}
	} else if err != pgx.ErrNoRows {
		return err
	}
	if s.Current == nil {
		return nil
	}
	var round, kind string
	err = tx.QueryRow(ctx, `SELECT sequence_number,COALESCE(payload->>'room_player_id',''),COALESCE(payload->>'round_number',''),COALESCE(payload->>'round_type','') FROM auction_events WHERE room_id=$1 AND auction_id=$2 AND event_type='PLAYER_NOMINATED' ORDER BY sequence_number DESC LIMIT 1`, s.Room, s.Auction).Scan(&seq, &player, &round, &kind)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if player != s.Current.ID || round != fmt.Sprint(s.Round) || kind != s.RoundType {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT sequence_number,COALESCE(payload->>'team_id',''),COALESCE(payload->>'amount','') FROM auction_events WHERE room_id=$1 AND auction_id=$2 AND event_type='BID_ACCEPTED' AND sequence_number>$3 AND sequence_number<=$4 AND payload->>'room_player_id'=$5 ORDER BY sequence_number`, s.Room, s.Auction, seq, s.Sequence, s.Current.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.Battle = Battle4{Known: true, Nomination: seq}
	seen := map[string]bool{}
	for rows.Next() {
		var b Bid4
		if err = rows.Scan(&b.Seq, &b.Team, &b.Amount); err != nil {
			return err
		}
		if b.Team == "" || cents4(b.Amount) <= 0 {
			return fmt.Errorf("invalid committed bid")
		}
		s.Battle.Total++
		seen[b.Team] = true
		s.Battle.Recent = append(s.Battle.Recent, b)
		if len(s.Battle.Recent) > 15 {
			s.Battle.Recent = s.Battle.Recent[1:]
		}
	}
	s.Battle.Bidders = len(seen)
	return rows.Err()
}
