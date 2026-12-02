package discord6i

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errForbidden = errors.New("room membership or host required")
var errQuota = errors.New("both Discord groups are occupied")
var errTerminal = errors.New("room already completed or cancelled")
var errLink = errors.New("Discord account already linked to another Arena account or different identity")

func hash(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func randomState() (string, error) {
	b := make([]byte, 32)
	_, e := rand.Read(b)
	return hex.EncodeToString(b), e
}

type Store struct{ Pool *pgxpool.Pool }

const slotSelect = `SELECT host_id::text,slot,room_id::text,generation::text,guild_id,state,next_room_id::text,category_id,last_error,channels FROM discord6i_slots`

func scanSlot(row pgx.Row) (Slot, error) {
	var s Slot
	var b []byte
	e := row.Scan(&s.Host, &s.Number, &s.Room, &s.Generation, &s.Guild, &s.State, &s.Next, &s.Category, &s.LastError, &b)
	if e == nil {
		e = json.Unmarshal(b, &s.Channels)
	}
	return s, e
}
func (s Store) session(ctx context.Context, h string) (string, error) {
	var u string
	e := s.Pool.QueryRow(ctx, `SELECT user_id::text FROM sessions WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp()`, h).Scan(&u)
	return u, e
}
func (s Store) createState(ctx context.Context, user, session string) (string, error) {
	v, e := randomState()
	if e != nil {
		return "", e
	}
	_, e = s.Pool.Exec(ctx, `INSERT INTO discord6i_oauth(state_hash,user_id,session_hash,expires_at) VALUES($1,$2,$3,now()+interval '5 minutes') ON CONFLICT(session_hash) DO UPDATE SET state_hash=EXCLUDED.state_hash,user_id=EXCLUDED.user_id,expires_at=EXCLUDED.expires_at`, hash(v), user, session)
	return v, e
}
func (s Store) consumeState(ctx context.Context, user, session, state string) error {
	var v string
	return s.Pool.QueryRow(ctx, `DELETE FROM discord6i_oauth WHERE state_hash=$1 AND user_id=$2 AND session_hash=$3 AND expires_at>clock_timestamp() RETURNING user_id::text`, hash(state), user, session).Scan(&v)
}
func (s Store) link(ctx context.Context, user, discord string) error {
	tag, e := s.Pool.Exec(ctx, `INSERT INTO discord6i_links(user_id,discord_id) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET linked_at=now(),active=true WHERE discord6i_links.discord_id=EXCLUDED.discord_id`, user, discord)
	if e != nil {
		return errLink
	}
	if tag.RowsAffected() != 1 {
		return errLink
	}
	return nil
}
func (s Store) linkAllowed(ctx context.Context, user, discord string) (bool, error) {
	var ok bool
	e := s.Pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM discord6i_links WHERE (user_id=$1 AND discord_id<>$2) OR (discord_id=$2 AND user_id<>$1))`, user, discord).Scan(&ok)
	return ok, e
}
func (s Store) unlink(ctx context.Context, user string) error {
	_, e := s.Pool.Exec(ctx, `UPDATE discord6i_links SET active=false WHERE user_id=$1`, user)
	return e
}
func (s Store) enable(ctx context.Context, user, room, guild string) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	// Serialize the two-slot allocation per host, including concurrent requests.
	var owner, status string
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('arena-discord6i-host:'||$1::text,0))`, user); e != nil {
		return e
	}
	e = tx.QueryRow(ctx, `SELECT host_user_id::text,status FROM rooms WHERE id=$1`, room).Scan(&owner, &status)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && owner != user {
		return errForbidden
	}
	if e != nil {
		return e
	}
	if status == "COMPLETED" || status == "CANCELLED" {
		return errTerminal
	}
	var exists bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM discord6i_slots WHERE host_id=$1 AND (room_id=$2 OR next_room_id=$2))`, user, room).Scan(&exists); e != nil {
		return e
	}
	if exists {
		return tx.Commit(ctx)
	}
	// Prefer unused quota, then an archived slot. Never reuse active slots.
	var free int
	e = tx.QueryRow(ctx, `SELECT n FROM generate_series(1,2) n WHERE NOT EXISTS(SELECT 1 FROM discord6i_slots WHERE host_id=$1 AND slot=n) ORDER BY n LIMIT 1`, user).Scan(&free)
	if e == nil {
		_, e = tx.Exec(ctx, `INSERT INTO discord6i_slots(host_id,slot,room_id,guild_id,state) VALUES($1,$2,$3,$4,'PROVISIONING')`, user, free, room, guild)
	} else if errors.Is(e, pgx.ErrNoRows) {
		var n int
		e = tx.QueryRow(ctx, `SELECT slot FROM discord6i_slots WHERE host_id=$1 AND state='ARCHIVED' AND guild_id=$2 AND NOT EXISTS (SELECT 1 FROM discord6i_event_queue q WHERE q.generation=discord6i_slots.generation AND q.delivered_at IS NULL) AND NOT EXISTS (SELECT 1 FROM auction_events e WHERE e.room_id=discord6i_slots.room_id AND e.sequence_number>COALESCE((SELECT c.last_sequence FROM discord6i_event_cursors c WHERE c.generation=discord6i_slots.generation AND c.auction_id=e.auction_id),0)) ORDER BY slot LIMIT 1 FOR UPDATE`, user, guild).Scan(&n)
		if errors.Is(e, pgx.ErrNoRows) {
			return errQuota
		}
		if e == nil {
			_, e = tx.Exec(ctx, `UPDATE discord6i_slots SET state='CLEANING',next_room_id=$3,updated_at=now(),last_error=NULL WHERE host_id=$1 AND slot=$2`, user, n, room)
		}
	}
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func rollback(tx pgx.Tx) {
	ctx, c := context.WithTimeout(context.Background(), time.Second)
	defer c()
	_ = tx.Rollback(ctx)
}

type RoomStatus struct {
	State     string `json:"state"`
	Linked    bool   `json:"linked"`
	Access    bool   `json:"access_granted"`
	URL       string `json:"discord_url,omitempty"`
	SlotsUsed int    `json:"host_slots_used"`
	Notice    string `json:"notice,omitempty"`
}

func (s Store) roomStatus(ctx context.Context, user, room, guild string) (RoomStatus, error) {
	v := RoomStatus{State: "DISABLED"}
	var owner string
	var allowed bool
	e := s.Pool.QueryRow(ctx, `SELECT host_user_id::text,host_user_id=$2 OR EXISTS(SELECT 1 FROM room_participants WHERE room_id=$1 AND user_id=$2) FROM rooms WHERE id=$1`, room, user).Scan(&owner, &allowed)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && !allowed {
		return v, errForbidden
	}
	if e != nil {
		return v, e
	}
	if owner == user {
		if e = s.Pool.QueryRow(ctx, `SELECT count(*) FROM discord6i_slots WHERE host_id=$1`, user).Scan(&v.SlotsUsed); e != nil {
			return v, e
		}
	}
	var blocked bool
	if e = s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM discord6i_blocks WHERE room_id=$1 AND user_id=$2)`, room, user).Scan(&blocked); e != nil {
		return v, e
	}
	var linkedID string
	e = s.Pool.QueryRow(ctx, `SELECT discord_id FROM discord6i_links WHERE user_id=$1 AND active`, user).Scan(&linkedID)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return v, e
	}
	v.Linked = e == nil
	sl, e := scanSlot(s.Pool.QueryRow(ctx, slotSelect+` WHERE guild_id=$2 AND (room_id=$1 OR next_room_id=$1)`, room, guild))
	if errors.Is(e, pgx.ErrNoRows) {
		return v, nil
	}
	if e != nil {
		return v, e
	}
	v.State = sl.State
	if sl.Room != room {
		v.State = "PROVISIONING"
		return v, nil
	}
	if sl.State == "CLEANING" {
		v.State = "RETIRED"
		return v, nil
	}
	if sl.LastError != nil {
		v.Notice = "Discord reconciliation degraded; access may be stale. Contact the room operator."
		return v, nil
	}
	if blocked {
		v.Notice = "Discord access restricted by room host"
		return v, nil
	}
	if v.Linked && (sl.State == "READY" || sl.State == "ARCHIVED") {
		e = s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM discord6i_access WHERE generation=$1 AND discord_id=$2)`, sl.Generation, linkedID).Scan(&v.Access)
		if e != nil {
			return v, e
		}
		if v.Access && snowflake.MatchString(sl.Channels["live-auction"]) {
			v.URL = "https://discord.com/channels/" + sl.Guild + "/" + sl.Channels["live-auction"]
		}
	}
	if v.Linked && !v.Access {
		v.Notice = "Access pending; verify Discord server membership and try again."
	}
	return v, nil
}
func (s Store) slots(ctx context.Context, guild string) ([]Slot, error) {
	rows, e := s.Pool.Query(ctx, slotSelect+` WHERE guild_id=$1 ORDER BY host_id,slot`, guild)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Slot
	for rows.Next() {
		v, e := scanSlot(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s Store) members(ctx context.Context, sl Slot) ([]string, error) {
	rows, e := s.Pool.Query(ctx, `SELECT DISTINCT l.discord_id FROM discord6i_links l JOIN rooms r ON r.id=$1 WHERE l.active AND (l.user_id=r.host_user_id OR EXISTS(SELECT 1 FROM room_participants p WHERE p.room_id=r.id AND p.user_id=l.user_id)) AND NOT EXISTS(SELECT 1 FROM discord6i_blocks b WHERE b.room_id=r.id AND b.user_id=l.user_id) ORDER BY l.discord_id`, sl.Room)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var v string
		if e = rows.Scan(&v); e != nil {
			return nil, e
		}
		ids = append(ids, v)
	}
	return ids, rows.Err()
}
func (s Store) access(ctx context.Context, sl Slot, ids []string) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	var current string
	if e = tx.QueryRow(ctx, `SELECT state FROM discord6i_slots WHERE generation=$1 FOR UPDATE`, sl.Generation).Scan(&current); e != nil {
		return e
	}
	if current == "CLEANING" && len(ids) != 0 {
		return errStaleGeneration
	}
	if _, e = tx.Exec(ctx, `DELETE FROM discord6i_access WHERE generation=$1`, sl.Generation); e != nil {
		return e
	}
	for _, id := range ids {
		if _, e = tx.Exec(ctx, `INSERT INTO discord6i_access(generation,discord_id) VALUES($1,$2)`, sl.Generation, id); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func (s Store) resources(ctx context.Context, sl Slot, cat string, chs map[string]string) error {
	b, e := json.Marshal(chs)
	if e != nil {
		return e
	}
	tag, e := s.Pool.Exec(ctx, `UPDATE discord6i_slots SET category_id=$2,channels=$3::jsonb,updated_at=now() WHERE generation=$1 AND state<>'CLEANING'`, sl.Generation, cat, string(b))
	if e == nil && tag.RowsAffected() != 1 {
		return errStaleGeneration
	}
	return e
}
func (s Store) ready(ctx context.Context, sl Slot, archived bool, summary any) error {
	state := "READY"
	if archived {
		state = "ARCHIVED"
	}
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	tag, e := tx.Exec(ctx, `UPDATE discord6i_slots SET state=$2,last_error=NULL,updated_at=now() WHERE generation=$1 AND state<>'CLEANING'`, sl.Generation, state)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errStaleGeneration
	}
	if archived {
		b, e := json.Marshal(summary)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO discord6i_history(generation,host_id,room_id,guild_id,summary) VALUES($1,$2,$3,$4,$5::jsonb) ON CONFLICT(generation) DO UPDATE SET summary=EXCLUDED.summary`, sl.Generation, sl.Host, sl.Room, sl.Guild, string(b))
		if e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func (s Store) reused(ctx context.Context, sl Slot) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	var state string
	if e = tx.QueryRow(ctx, `SELECT state FROM discord6i_slots WHERE generation=$1 FOR UPDATE`, sl.Generation).Scan(&state); e != nil {
		return e
	}
	if state != "CLEANING" {
		return errStaleGeneration
	}
	for _, q := range []string{`DELETE FROM discord6i_event_batches WHERE generation=$1`, `DELETE FROM discord6i_event_queue WHERE generation=$1`, `DELETE FROM discord6i_event_cursors WHERE generation=$1`, `DELETE FROM discord6i_messages WHERE generation=$1`, `DELETE FROM discord6i_access WHERE generation=$1`} {
		if _, e = tx.Exec(ctx, q, sl.Generation); e != nil {
			return e
		}
	}
	tag, e := tx.Exec(ctx, `UPDATE discord6i_slots SET room_id=next_room_id,next_room_id=NULL,generation=gen_random_uuid(),state='PROVISIONING',category_id=NULL,channels='{}',last_error=NULL,updated_at=now() WHERE generation=$1 AND state='CLEANING'`, sl.Generation)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errStaleGeneration
	}
	return tx.Commit(ctx)
}
func (s Store) err(ctx context.Context, sl Slot, code string) {
	_, _ = s.Pool.Exec(ctx, `UPDATE discord6i_slots SET last_error=$2,updated_at=now() WHERE generation=$1`, sl.Generation, code)
}
func (s Store) message(ctx context.Context, gen, key, ch string) (id, digest string, e error) {
	e = s.Pool.QueryRow(ctx, `SELECT message_id,digest FROM discord6i_messages WHERE generation=$1 AND key=$2 AND channel_id=$3`, gen, key, ch).Scan(&id, &digest)
	if errors.Is(e, pgx.ErrNoRows) {
		e = nil
	}
	return
}
func (s Store) setMessage(ctx context.Context, gen, key, ch, id, digest string) error {
	_, e := s.Pool.Exec(ctx, `INSERT INTO discord6i_messages(generation,key,channel_id,message_id,digest) VALUES($1,$2,$3,$4,$5) ON CONFLICT(generation,key) DO UPDATE SET channel_id=EXCLUDED.channel_id,message_id=EXCLUDED.message_id,digest=EXCLUDED.digest`, gen, key, ch, id, digest)
	return e
}

// Scope moderation to Discord access for a participant in the host's own room.
func (s Store) moderate(ctx context.Context, host, room, user string, block bool) error {
	if host == user {
		return errForbidden
	}
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	var owner string
	e = tx.QueryRow(ctx, `SELECT host_user_id::text FROM rooms WHERE id=$1`, room).Scan(&owner)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && owner != host {
		return errForbidden
	}
	if e != nil {
		return e
	}
	var member bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM room_participants WHERE room_id=$1 AND user_id=$2)`, room, user).Scan(&member); e != nil {
		return e
	}
	if !member {
		return errForbidden
	}
	if block {
		_, e = tx.Exec(ctx, `INSERT INTO discord6i_blocks(room_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, room, user)
	} else {
		_, e = tx.Exec(ctx, `DELETE FROM discord6i_blocks WHERE room_id=$1 AND user_id=$2`, room, user)
	}
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}
