package discord6i

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var errAmbiguousEvent = errors.New("ambiguous event POST not found; pending batch retained for operator review")

const captureLimit = 250
const batchLimit = 8

type journalEvent struct {
	seq                                        int64
	id, kind, player, team, category, playerID string
	raw                                        json.RawMessage
}

// Cursor and journal advance atomically from committed rows. No core outbox claim,
// no ACK to Arena, no writes to core state. A gap fails closed.
func (s Store) capture(ctx context.Context, sl Slot) (int, error) {
	tx, e := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return 0, e
	}
	defer rollback(tx)
	var auction string
	e = tx.QueryRow(ctx, `SELECT a.id::text FROM auctions a JOIN discord6i_slots d ON d.room_id=a.room_id WHERE d.generation=$1 AND d.room_id=$2 AND d.state<>'CLEANING'`, sl.Generation, sl.Room).Scan(&auction)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, nil
	}
	if e != nil {
		return 0, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO discord6i_event_cursors(generation,auction_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, sl.Generation, auction); e != nil {
		return 0, e
	}
	var cursor int64
	if e = tx.QueryRow(ctx, `SELECT last_sequence FROM discord6i_event_cursors WHERE generation=$1 AND auction_id=$2 FOR UPDATE`, sl.Generation, auction).Scan(&cursor); e != nil {
		return 0, e
	}
	rows, e := tx.Query(ctx, `SELECT e.sequence_number,e.id::text,e.event_type,e.payload,COALESCE(p.full_name,''),COALESCE(t.franchise_code,''),COALESCE(p.auction_category,''),COALESCE(e.payload->>'room_player_id','') FROM auction_events e LEFT JOIN room_players rp ON rp.room_id=e.room_id AND rp.id::text=e.payload->>'room_player_id' LEFT JOIN players p ON p.id=rp.player_id LEFT JOIN teams t ON t.room_id=e.room_id AND t.id::text=e.payload->>'team_id' WHERE e.auction_id=$1 AND e.room_id=$2 AND e.sequence_number>$3 ORDER BY e.sequence_number LIMIT $4`, auction, sl.Room, cursor, captureLimit)
	if e != nil {
		return 0, e
	}
	var events []journalEvent
	for rows.Next() {
		var v journalEvent
		if e = rows.Scan(&v.seq, &v.id, &v.kind, &v.raw, &v.player, &v.team, &v.category, &v.playerID); e != nil {
			rows.Close()
			return 0, e
		}
		events = append(events, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return 0, e
	}
	if len(events) == 0 {
		return 0, tx.Commit(ctx)
	}
	narrator, e := seedCommentary6(ctx, tx, sl.Room, auction, cursor)
	if e != nil {
		return 0, e
	}
	for _, v := range events {
		if v.seq != cursor+1 {
			return 0, fmt.Errorf("event sequence gap after %d", cursor)
		}
		line, e := narrator.observe(narrationEvent6{seq: v.seq, kind: v.kind, player: v.player, team: v.team, category: v.category, playerID: v.playerID, raw: v.raw}, true)
		if e != nil {
			return 0, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO discord6i_event_queue(generation,auction_id,sequence,event_id,event_type,payload,line) VALUES($1,$2,$3,$4,$5,$6,$7)`, sl.Generation, auction, v.seq, v.id, v.kind, v.raw, line); e != nil {
			return 0, e
		}
		cursor = v.seq
	}
	if _, e = tx.Exec(ctx, `UPDATE discord6i_event_cursors SET last_sequence=$3 WHERE generation=$1 AND auction_id=$2`, sl.Generation, auction, cursor); e != nil {
		return 0, e
	}
	if e = tx.Commit(ctx); e != nil {
		return 0, e
	}
	return len(events), nil
}

type eventBatch struct {
	gen, auction, channel, body string
	first, last                 int64
	attempted                   *time.Time
}

func (b eventBatch) marker() string {
	return fmt.Sprintf("Arena events • %s", hash(fmt.Sprintf("%s:%s:%d:%d", b.gen, b.auction, b.first, b.last))[:32])
}
func (b eventBatch) message() Message {
	title := "Auction commentary"
	if b.first != b.last {
		title = "Auction commentary · catch-up"
	}
	return Message{Embeds: []Embed{{Title: title, Description: b.body, Footer: map[string]string{"text": b.marker()}}}, Allowed: map[string][]string{"parse": {}}, Nonce: hash(b.marker())[:24], Enforce: true}
}

// One immutable pending batch per generation/auction. A backlog above 8 events
// is compacted (e.g. after rate limits/outage); normal delivery is individual.
func (s Store) batch(ctx context.Context, sl Slot, ch string) (*eventBatch, error) {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(tx)
	b := eventBatch{gen: sl.Generation, channel: ch}
	e = tx.QueryRow(ctx, `SELECT auction_id::text,first_sequence,last_sequence,channel_id,body,attempted_at FROM discord6i_event_batches WHERE generation=$1 AND message_id IS NULL ORDER BY first_sequence LIMIT 1`, sl.Generation).Scan(&b.auction, &b.first, &b.last, &b.channel, &b.body, &b.attempted)
	if e == nil {
		if b.channel != ch {
			return nil, errors.New("pending batch channel mismatch; operator reconciliation required")
		}
		return &b, tx.Commit(ctx)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	rows, e := tx.Query(ctx, `SELECT auction_id::text,sequence,line FROM discord6i_event_queue WHERE generation=$1 AND delivered_at IS NULL ORDER BY sequence LIMIT $2`, sl.Generation, batchLimit+1)
	if e != nil {
		return nil, e
	}
	type item struct {
		auction, line string
		seq           int64
	}
	var items []item
	for rows.Next() {
		var i item
		if e = rows.Scan(&i.auction, &i.seq, &i.line); e != nil {
			rows.Close()
			return nil, e
		}
		items = append(items, i)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(items) == 0 {
		return nil, nil
	}
	n := 1
	if len(items) > batchLimit {
		n = batchLimit
	}
	b.auction = items[0].auction
	b.first = items[0].seq
	var lines []string
	for _, i := range items[:n] {
		if i.auction != b.auction {
			return nil, errors.New("unexpected second auction")
		}
		if len(strings.Join(append(lines, i.line), "\n")) > 3500 {
			break
		}
		lines = append(lines, i.line)
		b.last = i.seq
	}
	if len(lines) == 0 {
		return nil, errors.New("event exceeds message budget")
	}
	b.body = strings.Join(lines, "\n")
	if _, e = tx.Exec(ctx, `INSERT INTO discord6i_event_batches(generation,auction_id,first_sequence,last_sequence,channel_id,body) VALUES($1,$2,$3,$4,$5,$6)`, b.gen, b.auction, b.first, b.last, b.channel, b.body); e != nil {
		return nil, e
	}
	return &b, tx.Commit(ctx)
}
func (s Store) markAttempt(ctx context.Context, b *eventBatch) error {
	tag, e := s.Pool.Exec(ctx, `UPDATE discord6i_event_batches SET attempted_at=clock_timestamp() WHERE generation=$1 AND auction_id=$2 AND first_sequence=$3 AND message_id IS NULL`, b.gen, b.auction, b.first)
	if e == nil && tag.RowsAffected() != 1 {
		return errors.New("batch no longer pending")
	}
	return e
}
func (s Store) clearAttempt(ctx context.Context, b *eventBatch) error {
	_, e := s.Pool.Exec(ctx, `UPDATE discord6i_event_batches SET attempted_at=NULL WHERE generation=$1 AND auction_id=$2 AND first_sequence=$3 AND message_id IS NULL`, b.gen, b.auction, b.first)
	return e
}
func (s Store) acknowledge(ctx context.Context, b *eventBatch, id string) error {
	if !snowflake.MatchString(id) {
		return errors.New("invalid event message id")
	}
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	tag, e := tx.Exec(ctx, `UPDATE discord6i_event_batches SET message_id=$4 WHERE generation=$1 AND auction_id=$2 AND first_sequence=$3 AND message_id IS NULL`, b.gen, b.auction, b.first, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errors.New("batch acknowledgement conflict")
	}
	tag, e = tx.Exec(ctx, `UPDATE discord6i_event_queue SET delivered_at=now() WHERE generation=$1 AND auction_id=$2 AND sequence BETWEEN $3 AND $4 AND delivered_at IS NULL`, b.gen, b.auction, b.first, b.last)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != b.last-b.first+1 {
		return errors.New("event acknowledgement count mismatch")
	}
	return tx.Commit(ctx)
}

type historyMessage struct {
	ID     string   `json:"id"`
	Author Identity `json:"author"`
	Embeds []Embed  `json:"embeds"`
}

// Search bot-authored markers before retrying an ambiguous POST. Bounded scan;
// if no marker is found, deliberately fail closed rather than risk duplicates.
func (w *Worker) recoverBatch(ctx context.Context, b *eventBatch) (string, error) {
	before := ""
	for page := 0; page < 20; page++ {
		var recent []historyMessage
		path := channelPath(b.channel) + "/messages?limit=100"
		if before != "" {
			path += "&before=" + before
		}
		if e := w.Discord.json(ctx, "GET", path, nil, &recent); e != nil {
			return "", e
		}
		for _, m := range recent {
			if m.Author.ID == w.bot && snowflake.MatchString(m.ID) && len(m.Embeds) == 1 && m.Embeds[0].Footer["text"] == b.marker() {
				return m.ID, nil
			}
		}
		if len(recent) < 100 {
			break
		}
		before = recent[len(recent)-1].ID
		if !snowflake.MatchString(before) {
			return "", errors.New("invalid history cursor")
		}
	}
	return "", errAmbiguousEvent
}
func (w *Worker) deliverEvents(ctx context.Context, sl Slot, ch string) error {
	if !snowflake.MatchString(ch) {
		return errors.New("invalid commentary channel")
	}
	for i := 0; i < 4; i++ {
		b, e := w.Store.batch(ctx, sl, ch)
		if e != nil {
			return e
		}
		if b == nil {
			return nil
		}
		if b.attempted != nil {
			if time.Since(*b.attempted) < 15*time.Second {
				return nil
			}
			id, e := w.recoverBatch(ctx, b)
			if e != nil {
				return e
			}
			if e = w.Store.acknowledge(ctx, b, id); e != nil {
				return e
			}
			w.Metrics.EventsDelivered.Add(uint64(b.last - b.first + 1))
			continue
		}
		msg, files := w.celebration(ctx, b)
		if e = w.Store.markAttempt(ctx, b); e != nil {
			return e
		}
		var created struct {
			ID string `json:"id"`
		}
		if len(files) > 0 {
			e = w.Discord.mediaMessage(ctx, "POST", channelPath(ch)+"/messages", msg, files, nil, &w.Metrics.Media, &created)
			// Definitive validation rejection only: preserve original text, nonce and marker.
			if statusIs(e, 400) || statusIs(e, 413) {
				w.Metrics.Media.fallback.Add(1)
				e = w.Discord.json(ctx, "POST", channelPath(ch)+"/messages", b.message(), &created)
			}
		} else {
			e = w.Discord.json(ctx, "POST", channelPath(ch)+"/messages", b.message(), &created)
		}
		if e != nil {
			if statusIs(e, 429) || statusIs(e, 400) || statusIs(e, 413) || statusIs(e, 401) || statusIs(e, 403) || statusIs(e, 404) {
				q, c := context.WithTimeout(context.Background(), 2*time.Second)
				defer c()
				if x := w.Store.clearAttempt(q, b); x != nil {
					return x
				}
			}
			return e
		}
		if e = w.Store.acknowledge(ctx, b, created.ID); e != nil {
			return e
		}
		w.Metrics.Messages.Add(1)
		w.Metrics.EventsDelivered.Add(uint64(b.last - b.first + 1))
	}
	return nil
}

// Rebuild from the committed prefix. No previous narration or delivered row is rewritten.
// Streaming avoids storing the history in memory; P9 measures full DB replay cost.
func seedCommentary6(ctx context.Context, tx pgx.Tx, room, auction string, cursor int64) (*commentary6, error) {
	c := newCommentary6()
	if cursor == 0 {
		return c, nil
	}
	rows, err := tx.Query(ctx, `SELECT e.sequence_number,e.event_type,e.payload,COALESCE(p.full_name,''),COALESCE(t.franchise_code,''),COALESCE(p.auction_category,''),COALESCE(e.payload->>'room_player_id','') FROM auction_events e LEFT JOIN room_players rp ON rp.room_id=e.room_id AND rp.id::text=e.payload->>'room_player_id' LEFT JOIN players p ON p.id=rp.player_id LEFT JOIN teams t ON t.room_id=e.room_id AND t.id::text=e.payload->>'team_id' WHERE e.room_id=$1 AND e.auction_id=$2 AND e.sequence_number<=$3 ORDER BY e.sequence_number`, room, auction, cursor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v narrationEvent6
		if err = rows.Scan(&v.seq, &v.kind, &v.raw, &v.player, &v.team, &v.category, &v.playerID); err != nil {
			return nil, err
		}
		if _, err = c.observe(v, false); err != nil {
			return nil, err
		}
	}
	return c, rows.Err()
}
