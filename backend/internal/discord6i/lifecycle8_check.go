package discord6i

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
)

// A single read-only snapshot checks persistent lifecycle and event integrity.
// Live ACLs are independently checked by CheckP7; never infer Discord deletion
// from DB metadata alone.
func (s Store) CheckP8(ctx context.Context, guild string) error {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer rollback(tx)
	checks := []struct{ name, sql string }{
		{"host quota", `SELECT count(*) FROM (SELECT host_id FROM discord6i_slots WHERE guild_id=$1 GROUP BY host_id HAVING count(*)>2) x`},
		{"slot state and freshness", `SELECT count(*) FROM discord6i_slots WHERE guild_id=$1 AND (state NOT IN ('READY','ARCHIVED') OR next_room_id IS NOT NULL OR last_error IS NOT NULL OR updated_at<now()-interval '90 seconds')`},
		{"room ownership and archive", `SELECT count(*) FROM discord6i_slots s LEFT JOIN rooms r ON r.id=s.room_id WHERE s.guild_id=$1 AND (r.id IS NULL OR r.host_user_id<>s.host_id OR (s.state='ARCHIVED')<>(r.status IN ('COMPLETED','CANCELLED')) OR (s.state='ARCHIVED' AND NOT EXISTS (SELECT 1 FROM discord6i_history h WHERE h.generation=s.generation AND h.room_id=s.room_id AND h.host_id=s.host_id AND h.guild_id=s.guild_id)))`},
		{"cross-generation channel identity", `WITH resources AS (SELECT category_id AS id FROM discord6i_slots WHERE guild_id=$1 UNION ALL SELECT c.value FROM discord6i_slots s CROSS JOIN LATERAL jsonb_each_text(s.channels) c WHERE s.guild_id=$1) SELECT count(*) FROM (SELECT id FROM resources GROUP BY id HAVING count(*)>1 OR id IS NULL OR id !~ '^[0-9]{17,20}$') x`},
		{"unauthorized access ledger", `SELECT count(*) FROM discord6i_access a JOIN discord6i_slots s ON s.generation=a.generation LEFT JOIN discord6i_links l ON l.discord_id=a.discord_id AND l.active LEFT JOIN rooms r ON r.id=s.room_id WHERE s.guild_id=$1 AND (l.user_id IS NULL OR r.id IS NULL OR (l.user_id<>r.host_user_id AND NOT EXISTS(SELECT 1 FROM room_participants p WHERE p.room_id=r.id AND p.user_id=l.user_id)) OR EXISTS(SELECT 1 FROM discord6i_blocks b WHERE b.room_id=s.room_id AND b.user_id=l.user_id))`},
		{"mapped event delivery", `SELECT count(*) FROM discord6i_slots s JOIN auction_events e ON e.room_id=s.room_id LEFT JOIN discord6i_event_queue q ON q.generation=s.generation AND q.auction_id=e.auction_id AND q.sequence=e.sequence_number AND q.event_id=e.id WHERE s.guild_id=$1 AND (q.event_id IS NULL OR q.delivered_at IS NULL)`},
		{"delivery receipt", `SELECT count(*) FROM discord6i_event_queue q JOIN discord6i_slots s ON s.generation=q.generation WHERE s.guild_id=$1 AND (q.delivered_at IS NULL OR NOT EXISTS(SELECT 1 FROM discord6i_event_batches b WHERE b.generation=q.generation AND b.auction_id=q.auction_id AND q.sequence BETWEEN b.first_sequence AND b.last_sequence AND b.message_id IS NOT NULL))`},
	}
	var n int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM discord6i_slots WHERE guild_id=$1`, guild).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("P8 requires provisioned slots")
	}
	for _, check := range checks {
		var bad int64
		if err = tx.QueryRow(ctx, check.sql, guild).Scan(&bad); err != nil {
			return fmt.Errorf("%s query: %w", check.name, err)
		}
		if bad != 0 {
			return fmt.Errorf("%s: %d violations", check.name, bad)
		}
		fmt.Printf("P8 %s: PASS\n", check.name)
	}
	return tx.Commit(ctx)
}
