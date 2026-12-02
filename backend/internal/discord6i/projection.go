package discord6i

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/auction"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"time"
)

func (s Store) projection(ctx context.Context, room string) (State, error) {
	return s.projectionWithHistory5(ctx, room, false)
}
func (s Store) projectionWar5(ctx context.Context, room string) (State, error) {
	return s.projectionWithHistory5(ctx, room, true)
}
func (s Store) projectionWithHistory5(ctx context.Context, room string, history bool) (State, error) {
	v := State{Room: room, Status: "WAITING"}
	tx, e := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return v, e
	}
	defer rollback(tx)
	e = tx.QueryRow(ctx, `SELECT name,status,max_participants,min_squad_size,max_squad_size,max_overseas_players,(SELECT count(*) FROM room_participants WHERE room_id=$1) FROM rooms WHERE id=$1`, room).Scan(&v.Name, &v.RoomStatus, &v.Capacity, &v.MinSquad, &v.MaxSquad, &v.MaxOverseas, &v.Participants)
	if e != nil {
		return v, e
	}
	a, e := repository.NewAuctionRepository(tx).GetByRoom(ctx, room)
	if e != nil {
		return v, e
	}
	if a != nil {
		v.Auction = a.ID
		v.Status = a.Status
		v.Round = a.CurrentRoundNumber
		v.RoundType = a.RoundType
		v.Deadline = a.TimerDeadlineAt
		if a.CurrentBid != nil {
			v.Bid = *a.CurrentBid
		}
		if a.CurrentBidderTeamID != nil {
			v.Leader = *a.CurrentBidderTeamID
		}
		if a.CurrentPlayerID != nil {
			skip, err := repository.GetSkipVoteState(ctx, tx, a)
			if err != nil {
				return v, err
			}
			if skip != nil {
				v.Skip = &SkipState{RequiredVotes: skip.RequiredVotes, RemainingVotes: skip.RemainingVotes, VoteCount: skip.VoteCount}
				for _, m := range skip.Members {
					v.Skip.Members = append(v.Skip.Members, SkipMember{Team: m.TeamID, Voted: m.Voted, Required: m.Required, CancelUsed: m.CancelUsed})
				}
			}
		}
		if a.RoundType == "UNSOLD" {
			r, e := repository.GetUnsoldRoundState(ctx, tx, a.ID, a.CurrentRoundNumber)
			if e != nil {
				return v, e
			}
			if r != nil {
				v.UnsoldPhase = r.Phase
				for _, entry := range r.Queue {
					v.MiniQueue = append(v.MiniQueue, MiniEntry4{ID: entry.RoomPlayerID, Revealed: entry.RevealedAt != nil, Outcome: entry.Outcome})
					if entry.RevealedAt == nil && entry.Outcome == nil {
						v.UnsoldUpcoming = append(v.UnsoldUpcoming, entry.RoomPlayerID)
					}
				}
			}
		}
	}
	rows, e := tx.Query(ctx, `SELECT rp.id::text,p.full_name,p.country,p.role,COALESCE(p.auction_category,''),rp.base_price::text,rp.status,COALESCE(p.profile_image_url,''),p.is_overseas,rp.auction_sequence FROM room_players rp JOIN players p ON p.id=rp.player_id WHERE rp.room_id=$1 ORDER BY rp.auction_sequence NULLS LAST,rp.id`, room)
	if e != nil {
		return v, e
	}
	players := map[string]Player{}
	for rows.Next() {
		var p Player
		if e = rows.Scan(&p.ID, &p.Name, &p.Country, &p.Role, &p.Category, &p.Base, &p.Status, &p.Image, &p.Overseas, &p.Order); e != nil {
			rows.Close()
			return v, e
		}
		players[p.ID] = p
		v.Players = append(v.Players, p)
		if a != nil && a.CurrentPlayerID != nil && *a.CurrentPlayerID == p.ID {
			p2 := p
			v.Current = &p2
			v.Next, v.Increment, e = auction.BidLimits(p.Base, a.CurrentBid)
			if e != nil {
				rows.Close()
				return v, e
			}
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return v, e
	}
	rows, e = tx.Query(ctx, `SELECT t.id::text,t.franchise_code,t.franchise_name,t.remaining_purse::text,p.user_id::text FROM teams t JOIN room_participants p ON p.id=t.participant_id AND p.room_id=t.room_id WHERE t.room_id=$1 ORDER BY t.franchise_code`, room)
	if e != nil {
		return v, e
	}
	teams := map[string]int{}
	for rows.Next() {
		var t Team
		if e = rows.Scan(&t.ID, &t.Code, &t.Name, &t.Purse, &t.User); e != nil {
			rows.Close()
			return v, e
		}
		teams[t.ID] = len(v.Teams)
		v.Teams = append(v.Teams, t)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return v, e
	}
	rows, e = tx.Query(ctx, `SELECT team_id::text,room_player_id::text,purchase_price::text,acquired_at FROM squads WHERE room_id=$1 ORDER BY acquired_at,id`, room)
	if e != nil {
		return v, e
	}
	for rows.Next() {
		var t, p, price string
		var acquired time.Time
		if e = rows.Scan(&t, &p, &price, &acquired); e != nil {
			rows.Close()
			return v, e
		}
		i, ok := teams[t]
		pl, found := players[p]
		if !ok || !found {
			rows.Close()
			return v, fmt.Errorf("invalid squad reference")
		}
		v.Teams[i].Purchases = append(v.Teams[i].Purchases, Purchase{Player: pl, Price: price, AcquiredAt: acquired})
		if pl.Overseas {
			v.Teams[i].Overseas++
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return v, e
	}
	if a != nil {
		rows, e = tx.Query(ctx, `SELECT sequence_number,event_type,payload FROM auction_events WHERE auction_id=$1 AND room_id=$2 ORDER BY sequence_number DESC LIMIT 40`, a.ID, room)
		if e != nil {
			return v, e
		}
		for rows.Next() {
			var ev Event
			if e = rows.Scan(&ev.Seq, &ev.Type, &ev.Payload); e != nil {
				rows.Close()
				return v, e
			}
			v.Events = append(v.Events, ev)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return v, e
		}
		if len(v.Events) > 0 {
			v.Sequence = v.Events[0].Seq
		}
	}
	rows, e = tx.Query(ctx, `SELECT rp.user_id::text,u.username FROM room_participants rp JOIN users u ON u.id=rp.user_id WHERE rp.room_id=$1 ORDER BY u.username,rp.user_id`, room)
	if e != nil {
		return v, e
	}
	for rows.Next() {
		var m Member4
		if e = rows.Scan(&m.User, &m.Name); e != nil {
			rows.Close()
			return v, e
		}
		v.Members4 = append(v.Members4, m)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return v, e
	}
	if a != nil {
		if history {
			if e = loadWarHistory5(ctx, tx, &v); e != nil {
				return v, e
			}
		}
		if e = loadLive4(ctx, tx, &v); e != nil {
			return v, e
		}
	}
	return v, tx.Commit(ctx)
}

// Full committed nomination intervals, never the most recent 40 events.
func loadWarHistory5(ctx context.Context, tx pgx.Tx, s *State) error {
	rows, err := tx.Query(ctx, `WITH ev AS (
 SELECT sequence_number AS seq,event_type AS kind,payload->>'room_player_id' AS player,payload->>'team_id' AS team,
 max(sequence_number) FILTER (WHERE event_type='PLAYER_NOMINATED') OVER (ORDER BY sequence_number) AS nomination
 FROM auction_events WHERE room_id=$1 AND auction_id=$2 AND event_type IN ('PLAYER_NOMINATED','BID_ACCEPTED','PLAYER_SOLD','PLAYER_UNSOLD')
 )
 SELECT DISTINCT ON (sale.player,sale.team) sale.player,sale.team,sale.seq,COALESCE(b.total,0)
 FROM ev sale JOIN ev reveal ON reveal.seq=sale.nomination AND reveal.kind='PLAYER_NOMINATED' AND reveal.player=sale.player
 LEFT JOIN LATERAL (SELECT count(DISTINCT bid.seq) AS total FROM ev bid WHERE bid.kind='BID_ACCEPTED' AND bid.nomination=sale.nomination AND bid.player=sale.player AND bid.seq<sale.seq) b ON true
 WHERE sale.kind='PLAYER_SOLD' AND sale.team IS NOT NULL ORDER BY sale.player,sale.team,sale.seq DESC`, s.Room, s.Auction)
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ team, player string }
	type stat struct {
		seq   int64
		count int
	}
	m := map[key]stat{}
	for rows.Next() {
		var k key
		var v stat
		if err = rows.Scan(&k.player, &k.team, &v.seq, &v.count); err != nil {
			return err
		}
		m[k] = v
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for ti := range s.Teams {
		t := &s.Teams[ti]
		for pi := range t.Purchases {
			p := &t.Purchases[pi]
			if v, ok := m[key{t.ID, p.Player.ID}]; ok {
				p.SaleSequence = v.seq
				n := v.count
				p.AcceptedBids = &n
			}
		}
	}
	return nil
}
