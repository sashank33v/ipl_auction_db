package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var (
	ErrCompletionNotFound  = errors.New("auction not found")
	ErrCompletionForbidden = errors.New("only the room host can complete the auction")
	ErrCompletionConflict  = errors.New("auction cannot be completed")
)

type AuctionCompletionRepository struct{ db DBTX }

func NewAuctionCompletionRepository(db DBTX) *AuctionCompletionRepository {
	return &AuctionCompletionRepository{db: db}
}

type CompleteAuctionParams struct {
	AuctionID string
	UserID    string
}

// The result is a frozen JSON projection, also persisted as the completion event.
type AuctionCompletionResult = json.RawMessage

func (r *AuctionCompletionRepository) CompleteAuction(ctx context.Context, p CompleteAuctionParams) (*AuctionCompletionResult, error) {
	tx, ok := r.db.(pgx.Tx)
	if !ok {
		return nil, errors.New("auction completion requires a transaction")
	}
	var room, status, kind, roomStatus, host string
	var round, minSize, maxSize, maxOverseas, maxTeams int
	var idle bool
	err := tx.QueryRow(ctx, `SELECT room_id,status,round_type,current_round_number,
 current_player_id IS NULL AND current_bid IS NULL AND current_bidder_team_id IS NULL AND timer_started_at IS NULL AND timer_deadline_at IS NULL AND paused_at IS NULL
 FROM auctions WHERE id=$1 FOR UPDATE`, p.AuctionID).Scan(&room, &status, &kind, &round, &idle)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompletionNotFound
	}
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT status,host_user_id,min_squad_size,max_squad_size,max_overseas_players,max_participants FROM rooms WHERE id=$1 FOR UPDATE`, room).Scan(&roomStatus, &host, &minSize, &maxSize, &maxOverseas, &maxTeams)
	if err != nil {
		return nil, err
	}
	var member string
	err = tx.QueryRow(ctx, `SELECT id FROM room_participants WHERE room_id=$1 AND user_id=$2`, room, p.UserID).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompletionForbidden
	}
	if err != nil {
		return nil, err
	}
	if host != p.UserID {
		return nil, ErrCompletionForbidden
	}
	if status == "COMPLETED" && roomStatus == "COMPLETED" {
		return r.Results(ctx, p.AuctionID, p.UserID)
	}
	conflict := func(reason string) (*AuctionCompletionResult, error) {
		return nil, fmt.Errorf("%w: %s", ErrCompletionConflict, reason)
	}
	if status != "ACTIVE" || roomStatus != "IN_PROGRESS" || !idle {
		return conflict("auction must be active and idle")
	}
	if kind != "MAIN" && kind != "UNSOLD" {
		return conflict("invalid round type")
	}
	var pending, incomplete, roundValid bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM room_players WHERE room_id=$1 AND status NOT IN ('SOLD','UNSOLD')),
 EXISTS(SELECT 1 FROM unsold_rounds WHERE auction_id=$2 AND phase<>'COMPLETED') OR EXISTS(SELECT 1 FROM unsold_round_queue WHERE auction_id=$2 AND outcome IS NULL),
 CASE WHEN $3='MAIN' THEN $4=1 AND NOT EXISTS(SELECT 1 FROM unsold_rounds WHERE auction_id=$2) ELSE EXISTS(SELECT 1 FROM unsold_rounds WHERE auction_id=$2 AND round_number=$4 AND phase='COMPLETED') END`, room, p.AuctionID, kind, round).Scan(&pending, &incomplete, &roundValid)
	if err != nil {
		return nil, err
	}
	if pending || incomplete || !roundValid {
		return conflict("main pool and all opened unsold rounds must finish")
	}
	var members, teams, missing int
	err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM room_participants WHERE room_id=$1),(SELECT count(*) FROM teams WHERE room_id=$1), (SELECT count(*) FROM room_participants m WHERE m.room_id=$1 AND NOT EXISTS(SELECT 1 FROM teams t WHERE t.room_id=m.room_id AND t.participant_id=m.id))`, room).Scan(&members, &teams, &missing)
	if err != nil {
		return nil, err
	}
	if teams < 4 || teams > 10 || teams > maxTeams || members != teams || missing != 0 {
		return conflict("every participant must have exactly one franchise")
	}
	// Hold team and player rows stable until the completion projection is persisted.
	// The auction lock serializes bids, timers, and other room commands.
	rows, err := tx.Query(ctx, `SELECT id FROM teams WHERE room_id=$1 ORDER BY id FOR UPDATE`, room)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT p.id FROM players p JOIN room_players rp ON rp.player_id=p.id WHERE rp.room_id=$1 ORDER BY p.id FOR SHARE OF p`, room)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	// Validate exact numeric purse reconciliation and all squad limits.
	var invalid []string
	err = tx.QueryRow(ctx, `SELECT COALESCE(array_agg(t.franchise_code ORDER BY t.franchise_code),ARRAY[]::varchar[]) FROM teams t JOIN rooms r ON r.id=t.room_id
 CROSS JOIN LATERAL (SELECT count(*) AS n,count(*) FILTER(WHERE p.is_overseas) AS overseas,COALESCE(sum(s.purchase_price),0) AS spent FROM squads s JOIN room_players rp ON rp.id=s.room_player_id AND rp.room_id=s.room_id JOIN players p ON p.id=rp.player_id WHERE s.team_id=t.id AND s.room_id=t.room_id) x
 WHERE t.room_id=$1 AND (x.n<$2 OR x.n>$3 OR x.overseas>$4 OR t.remaining_purse<0 OR t.remaining_purse+x.spent<>r.starting_purse)`, room, minSize, maxSize, maxOverseas).Scan(&invalid)
	if err != nil {
		return nil, err
	}
	if len(invalid) > 0 {
		return conflict(fmt.Sprintf("invalid squad size, overseas limit or purse for %v", invalid))
	}
	var inconsistent bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM room_players rp WHERE rp.room_id=$1 AND ((rp.status='SOLD') <> EXISTS(SELECT 1 FROM squads s WHERE s.room_id=rp.room_id AND s.room_player_id=rp.id)))`, room).Scan(&inconsistent)
	if err != nil {
		return nil, err
	}
	if inconsistent {
		return conflict("sold players and squad assignments disagree")
	}
	tag, err := tx.Exec(ctx, `UPDATE auctions SET status='COMPLETED',completed_at=clock_timestamp(),last_controlled_by=$2,updated_at=clock_timestamp() WHERE id=$1 AND status='ACTIVE'`, p.AuctionID, member)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return conflict("auction changed")
	}
	tag, err = tx.Exec(ctx, `UPDATE rooms SET status='COMPLETED',updated_at=clock_timestamp() WHERE id=$1 AND status='IN_PROGRESS'`, room)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return conflict("room changed")
	}
	// Freeze names, country, roles, prices, photo URLs, and team totals at completion.
	var payload json.RawMessage
	err = tx.QueryRow(ctx, `SELECT jsonb_build_object('auction_id',a.id,'room_id',r.id,'status',a.status,'completed_at',a.completed_at,'starting_purse',r.starting_purse::text,
 'total_players',(SELECT count(*) FROM room_players WHERE room_id=r.id),'sold_count',(SELECT count(*) FROM room_players WHERE room_id=r.id AND status='SOLD'),'unsold_count',(SELECT count(*) FROM room_players WHERE room_id=r.id AND status='UNSOLD'),
 'teams',(SELECT COALESCE(jsonb_agg(jsonb_build_object('team_id',t.id,'franchise_code',t.franchise_code,'franchise_name',t.franchise_name,'remaining_purse',t.remaining_purse::text,'spent',(r.starting_purse-t.remaining_purse)::text,'squad_size',x.n,'overseas_count',x.overseas,'squad',x.squad) ORDER BY t.franchise_code),'[]'::jsonb) FROM teams t CROSS JOIN LATERAL (SELECT count(*) AS n,count(*) FILTER(WHERE p.is_overseas) AS overseas,COALESCE(jsonb_agg(jsonb_build_object('room_player_id',rp.id,'player_id',p.id,'full_name',p.full_name,'country',p.country,'role',p.role,'is_overseas',p.is_overseas,'profile_image_url',COALESCE(p.profile_image_url,''),'base_price',rp.base_price::text,'purchase_price',s.purchase_price::text) ORDER BY p.full_name,p.id),'[]'::jsonb) AS squad FROM squads s JOIN room_players rp ON rp.id=s.room_player_id AND rp.room_id=s.room_id JOIN players p ON p.id=rp.player_id WHERE s.team_id=t.id AND s.room_id=t.room_id) x WHERE t.room_id=r.id),
 'unsold_players',(SELECT COALESCE(jsonb_agg(jsonb_build_object('room_player_id',rp.id,'player_id',p.id,'full_name',p.full_name,'country',p.country,'role',p.role,'is_overseas',p.is_overseas,'base_price',rp.base_price::text,'profile_image_url',COALESCE(p.profile_image_url,'')) ORDER BY p.full_name,p.id),'[]'::jsonb) FROM room_players rp JOIN players p ON p.id=rp.player_id WHERE rp.room_id=r.id AND rp.status='UNSOLD')) FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=$1`, p.AuctionID).Scan(&payload)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `WITH e AS (INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) SELECT $1,$2,COALESCE(MAX(sequence_number),0)+1,'AUCTION_COMPLETED',$3 FROM auction_events WHERE auction_id=$2 RETURNING id,room_id,auction_id,event_type,payload) INSERT INTO outbox_events(room_id,auction_id,event_id,event_type,payload,status) SELECT room_id,auction_id,id,event_type,payload,'PENDING' FROM e`, room, p.AuctionID, payload)
	if err != nil {
		return nil, err
	}
	return &payload, nil
}

// Results authorizes room membership before returning the frozen projection.
func (r *AuctionCompletionRepository) Results(ctx context.Context, id, user string) (*AuctionCompletionResult, error) {
	var status string
	err := r.db.QueryRow(ctx, `SELECT a.status FROM auctions a JOIN room_participants m ON m.room_id=a.room_id AND m.user_id=$2 WHERE a.id=$1`, id, user).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCompletionNotFound
	}
	if err != nil {
		return nil, err
	}
	if status != "COMPLETED" {
		return nil, fmt.Errorf("%w: results not available until completion", ErrCompletionConflict)
	}
	var raw json.RawMessage
	err = r.db.QueryRow(ctx, `SELECT payload FROM auction_events WHERE auction_id=$1 AND event_type='AUCTION_COMPLETED' ORDER BY sequence_number DESC LIMIT 1`, id).Scan(&raw)
	if err != nil {
		return nil, err
	}
	return &raw, nil
}
