package discord6i

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Deliberately leaves disposable fixtures for auditing. No real Discord calls.
func Test6IStoreIntegration(t *testing.T) {
	dsn := os.Getenv("IPL_6I_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("IPL_6I_ALLOW_FIXTURES") != "1" {
		t.Skip("explicit disposable database required")
	}
	pc, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal("invalid fixture DSN")
	}
	host := pc.ConnConfig.Host
	if !strings.HasSuffix(pc.ConnConfig.Database, "_test") || (host != "localhost" && (net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback())) {
		t.Fatal("refusing nonlocal or non-test database")
	}
	pc.MaxConns = 5
	ctx, c := context.WithTimeout(context.Background(), 30*time.Second)
	defer c()
	pool, e := pgxpool.NewWithConfig(ctx, pc)
	if e != nil {
		t.Fatal("fixture pool unavailable")
	}
	defer pool.Close()
	s := Store{Pool: pool}
	var users, rooms int
	var version int64
	var dirty bool
	if e = pool.QueryRow(ctx, `SELECT version,dirty FROM schema_migrations`).Scan(&version, &dirty); e != nil || version != 11 || dirty {
		t.Fatal("clean migration version 11 required")
	}
	if e = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users),(SELECT count(*) FROM rooms)`).Scan(&users, &rooms); e != nil || users != 0 || rooms != 0 {
		t.Fatal("empty fixture database required")
	}
	createUser := func(name string) string {
		t.Helper()
		var u string
		if e := pool.QueryRow(ctx, `INSERT INTO users(username,email,password_hash) VALUES($1,$2,'disabled-test-account') RETURNING id::text`, name, name+"@example.invalid").Scan(&u); e != nil {
			t.Fatal(e)
		}
		return u
	}
	hostID := createUser("6i-host")
	guest := createUser("6i-guest")
	other := createUser("6i-outsider")
	ids := []string{}
	for _, code := range []string{"6I0000000001", "6I0000000002", "6I0000000003"} {
		var id string
		if e := pool.QueryRow(ctx, `INSERT INTO rooms(room_code,host_user_id,name) VALUES($1,$2,'Discord fixture') RETURNING id::text`, code, hostID).Scan(&id); e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	var wg sync.WaitGroup
	results := make(chan error, 3)
	for _, id := range ids {
		wg.Add(1)
		go func(id string) { defer wg.Done(); results <- s.enable(ctx, hostID, id, guild) }(id)
	}
	wg.Wait()
	close(results)
	ok, quota := 0, 0
	for e := range results {
		if e == nil {
			ok++
		} else if errors.Is(e, errQuota) {
			quota++
		} else {
			t.Fatal(e)
		}
	}
	if ok != 2 || quota != 1 {
		t.Fatal("host quota failed", ok, quota)
	}
	slots, e := s.slots(ctx, guild)
	if e != nil || len(slots) != 2 {
		t.Fatal("slot count")
	}
	sl := slots[0]
	if e = s.enable(ctx, other, sl.Room, guild); !errors.Is(e, errForbidden) {
		t.Fatal("nonhost enable allowed")
	}
	if _, e = s.roomStatus(ctx, other, sl.Room, guild); !errors.Is(e, errForbidden) {
		t.Fatal("cross-room read allowed")
	}
	if _, e = pool.Exec(ctx, `INSERT INTO room_participants(room_id,user_id) VALUES($1,$2)`, sl.Room, guest); e != nil {
		t.Fatal(e)
	}
	if e = s.link(ctx, guest, member); e != nil {
		t.Fatal(e)
	}
	if e = s.link(ctx, other, member); !errors.Is(e, errLink) {
		t.Fatal("identity reused")
	}
	members, e := s.members(ctx, sl)
	if e != nil || len(members) != 1 || members[0] != member {
		t.Fatal("membership resolution")
	}
	if e = s.moderate(ctx, other, sl.Room, guest, true); !errors.Is(e, errForbidden) {
		t.Fatal("outsider moderation allowed")
	}
	if e = s.moderate(ctx, hostID, sl.Room, guest, true); e != nil {
		t.Fatal(e)
	}
	members, e = s.members(ctx, sl)
	if e != nil || len(members) != 0 {
		t.Fatal("block ignored")
	}
	if e = s.moderate(ctx, hostID, sl.Room, guest, false); e != nil {
		t.Fatal(e)
	}
	token, e := s.createState(ctx, guest, "session-hash")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.consumeState(ctx, guest, "other-session", token); e == nil {
		t.Fatal("wrong session accepted")
	}
	if e = s.consumeState(ctx, guest, "session-hash", token); e != nil {
		t.Fatal(e)
	}
	if e = s.consumeState(ctx, guest, "session-hash", token); e == nil {
		t.Fatal("state replay accepted")
	}
	// Simulate already-confirmed archive and cleanup in DB only; no claim about Discord API deletion.
	if _, e = pool.Exec(ctx, `UPDATE rooms SET status='CANCELLED' WHERE id=$1`, sl.Room); e != nil {
		t.Fatal(e)
	}
	if e = s.ready(ctx, sl, true, map[string]string{"test": "archive"}); e != nil {
		t.Fatal(e)
	}
	var third string
	for _, id := range ids {
		if id != slots[0].Room && id != slots[1].Room {
			third = id
		}
	}
	if e = s.enable(ctx, hostID, third, guild); e != nil {
		t.Fatal(e)
	}
	newSlots, e := s.slots(ctx, guild)
	if e != nil {
		t.Fatal(e)
	}
	var cleaning Slot
	for _, v := range newSlots {
		if v.State == "CLEANING" {
			cleaning = v
		}
	}
	if cleaning.Next == nil || *cleaning.Next != third || cleaning.Room != sl.Room {
		t.Fatal("old mapping lost before cleanup")
	}
	if e = s.reused(ctx, cleaning); e != nil {
		t.Fatal(e)
	}
	next, e := s.slots(ctx, guild)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, v := range next {
		if v.Room == third && v.Generation != sl.Generation && v.State == "PROVISIONING" {
			found = true
		}
	}
	if !found || len(next) != 2 {
		t.Fatal("reuse failed")
	}
}
