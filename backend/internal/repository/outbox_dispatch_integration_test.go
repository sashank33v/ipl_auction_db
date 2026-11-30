package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/outbox"
)

// Run only on a disposable migrated DB with no running backend or pending work.
func TestOutboxDispatchIntegration(t *testing.T) {
	url := os.Getenv("IPL_OUTBOX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set IPL_OUTBOX_TEST_DATABASE_URL to a disposable migrated DB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE status IN ('PENDING','PROCESSING')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("require isolated DB without pending outbox work: count=%d err=%v", count, err)
	}
	var token [6]byte
	if _, err = rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	name := hex.EncodeToString(token[:])
	var user, room, auctionID string
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	row := func(dst *string, q string, args ...any) {
		t.Helper()
		if e := pool.QueryRow(ctx, q, args...).Scan(dst); e != nil {
			t.Fatal(e)
		}
	}
	defer func() {
		clean, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		for _, s := range []struct{ q, id string }{{"DELETE FROM outbox_events WHERE auction_id=$1", auctionID}, {"DELETE FROM auction_events WHERE auction_id=$1", auctionID}, {"DELETE FROM auctions WHERE id=$1", auctionID}, {"DELETE FROM rooms WHERE id=$1", room}, {"DELETE FROM users WHERE id=$1", user}} {
			if s.id != "" {
				if _, e := pool.Exec(clean, s.q, s.id); e != nil {
					t.Errorf("fixture cleanup: %v", e)
				}
			}
		}
	}()
	row(&user, `INSERT INTO users(username,email,password_hash) VALUES($1,$2,'fixture') RETURNING id`, name, name+"@example.invalid")
	row(&room, `INSERT INTO rooms(room_code,host_user_id,name) VALUES(upper($1),$2,'outbox test') RETURNING id`, name, user)
	row(&auctionID, `INSERT INTO auctions(room_id) VALUES($1) RETURNING id`, room)
	insert := func(seq int) string {
		t.Helper()
		var id string
		row(&id, `WITH e AS (INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES($1,$2,$3,'TEST_EVENT','{}'::jsonb) RETURNING *) INSERT INTO outbox_events(room_id,auction_id,event_id,event_type,payload) SELECT room_id,auction_id,id,event_type,payload FROM e RETURNING id`, room, auctionID, seq)
		return id
	}
	repo := NewOutboxDispatchRepository(pool)
	check := func(id, want string, attempts int) {
		t.Helper()
		var got string
		var n int
		var stamp bool
		var reason bool
		if e := pool.QueryRow(ctx, `SELECT status,attempts,published_at IS NOT NULL,last_error IS NOT NULL FROM outbox_events WHERE id=$1`, id).Scan(&got, &n, &stamp, &reason); e != nil {
			t.Fatal(e)
		}
		if got != want || n != attempts || stamp != (want == "PUBLISHED") || reason != (want != "PUBLISHED" && attempts > 0) {
			t.Fatalf("state=%s attempts=%d stamp=%v error=%v want=%s/%d", got, n, stamp, reason, want, attempts)
		}
	}
	run := func(p outbox.Publisher, want bool) {
		t.Helper()
		worked, e := repo.ProcessNext(ctx, p)
		if e != nil || worked != want {
			t.Fatalf("worked=%t want=%t err=%v", worked, want, e)
		}
	}
	fail := func(context.Context, outbox.Notice) error { return errors.New("injected failure") }
	ok := func(_ context.Context, n outbox.Notice) error {
		if n.AuctionID != auctionID || n.EventID == "" {
			t.Errorf("unexpected notice: %+v", n)
		}
		return nil
	}
	due := func(id string) {
		exec(`UPDATE outbox_events SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE id=$1 AND status='PENDING'`, id)
	}
	// Verify no uncommitted outbox row can be claimed.
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, `WITH e AS (INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES($1,$2,1,'TEST_EVENT','{}'::jsonb) RETURNING *) INSERT INTO outbox_events(room_id,auction_id,event_id,event_type,payload) SELECT room_id,auction_id,id,event_type,payload FROM e`, room, auctionID); e != nil {
		t.Fatal(e)
	}
	run(ok, false)
	if e = tx.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	id := insert(1)
	run(fail, true)
	check(id, "PENDING", 1)
	var scheduled bool
	if e = pool.QueryRow(ctx, `SELECT next_attempt_at>clock_timestamp() FROM outbox_events WHERE id=$1`, id).Scan(&scheduled); e != nil || !scheduled {
		t.Fatalf("retry not scheduled: %v", e)
	}
	run(ok, false)
	due(id)
	run(ok, true)
	check(id, "PUBLISHED", 2)
	run(ok, false)
	id2 := insert(2)
	for i := 1; i <= outbox.MaxAttempts; i++ {
		due(id2)
		run(fail, true)
		status := "PENDING"
		if i == outbox.MaxAttempts {
			status = "FAILED"
		}
		check(id2, status, i)
	}
	run(ok, false)
	// An invalid outbox payload cannot be published, even when publisher succeeds.
	id3 := insert(3)
	exec(`UPDATE outbox_events SET payload='{"mismatch":true}'::jsonb WHERE id=$1`, id3)
	run(func(context.Context, outbox.Notice) error { t.Error("mismatched event was published"); return nil }, true)
	check(id3, "PENDING", 1)
	exec(`UPDATE outbox_events SET status='FAILED' WHERE id=$1`, id3)
	// Two workers cannot claim the same row; a locked row is skipped.
	id4 := insert(4)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		worked, e := repo.ProcessNext(ctx, func(c context.Context, n outbox.Notice) error {
			close(entered)
			select {
			case <-release:
				return ok(c, n)
			case <-c.Done():
				return c.Err()
			}
		})
		if e == nil && !worked {
			e = errors.New("first worker did not claim")
		}
		done <- e
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	run(ok, false)
	close(release)
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	check(id4, "PUBLISHED", 1)
	// Cancel after publication but before commit: claim rolls back and can replay.
	id5 := insert(5)
	c, stop := context.WithCancel(ctx)
	defer stop()
	_, e = repo.ProcessNext(c, func(context.Context, outbox.Notice) error { stop(); return nil })
	if !errors.Is(e, context.Canceled) {
		t.Fatalf("expected canceled transaction, got %v", e)
	}
	check(id5, "PENDING", 0)
	run(ok, true)
	check(id5, "PUBLISHED", 1)
}
