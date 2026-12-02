package discord6i

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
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
	ctx, c := context.WithTimeout(context.Background(), 90*time.Second)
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
	if e = pool.QueryRow(ctx, `SELECT version,dirty FROM schema_migrations`).Scan(&version, &dirty); e != nil || version != 12 || dirty {
		t.Fatal("clean migration version 12 required")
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
	// P3 exact-source authorization against real disposable PostgreSQL fixtures.
	chID, messageID, catID := "100000000000000010", "100000000000000011", "100000000000000012"
	if e = s.resources(ctx, sl, catID, map[string]string{"live-auction": chID}); e != nil {
		t.Fatal(e)
	}
	if e = s.access(ctx, sl, []string{member}); e != nil {
		t.Fatal(e)
	}
	if e = s.setMessage(ctx, sl.Generation, "live", chID, messageID, "fixture"); e != nil {
		t.Fatal(e)
	}
	if e = s.ready(ctx, sl, false, nil); e != nil {
		t.Fatal(e)
	}
	checkMember := func(gen, gid, ch, msg, who, key string, want bool) {
		t.Helper()
		r, u, err := s.interactionMember(ctx, gen, gid, ch, msg, who, key)
		if want {
			if err != nil || r != sl.Room || u != guest {
				t.Fatal("authorized lookup failed", err)
			}
		} else if !errors.Is(err, errForbidden) {
			t.Fatal("forbidden lookup", err)
		}
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", true)
	checkMember(slots[1].Generation, guild, chID, messageID, member, "live", false)
	checkMember(sl.Generation, bot, chID, messageID, member, "live", false)
	checkMember(sl.Generation, guild, catID, messageID, member, "live", false)
	checkMember(sl.Generation, guild, chID, catID, member, "live", false)
	checkMember(sl.Generation, guild, chID, messageID, bot, "live", false)
	checkMember(sl.Generation, guild, chID, messageID, member, "teams", false)
	if e = s.moderate(ctx, hostID, sl.Room, guest, true); e != nil {
		t.Fatal(e)
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", false)
	if e = s.moderate(ctx, hostID, sl.Room, guest, false); e != nil {
		t.Fatal(e)
	}
	if e = s.unlink(ctx, guest); e != nil {
		t.Fatal(e)
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", false)
	if e = s.link(ctx, guest, member); e != nil {
		t.Fatal(e)
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", true)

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
	// P8 stale worker cannot reopen CLEANING or purge a live generation.
	if e = s.access(ctx, cleaning, []string{member}); !errors.Is(e, errStaleGeneration) {
		t.Fatal("stale grant accepted", e)
	}
	if e = s.resources(ctx, cleaning, catID, map[string]string{"live-auction": chID}); !errors.Is(e, errStaleGeneration) {
		t.Fatal("stale resource update accepted", e)
	}
	if e = s.ready(ctx, cleaning, false, nil); !errors.Is(e, errStaleGeneration) {
		t.Fatal("stale ready accepted", e)
	}
	if e = s.reused(ctx, slots[1]); !errors.Is(e, errStaleGeneration) {
		t.Fatal("active generation reused", e)
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", false)
	if e = s.reused(ctx, cleaning); e != nil {
		t.Fatal(e)
	}
	checkMember(sl.Generation, guild, chID, messageID, member, "live", false)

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
	// Synthetic committed event history in this disposable database only.
	var target Slot
	for _, v := range next {
		if v.Room == third {
			target = v
		}
	}
	var auction string
	if e = pool.QueryRow(ctx, `INSERT INTO auctions(room_id) VALUES($1) RETURNING id::text`, target.Room).Scan(&auction); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) SELECT $1,$2,n,'AUCTION_PAUSED','{}'::jsonb FROM generate_series(1,270) n`, target.Room, auction); e != nil {
		t.Fatal(e)
	}
	for _, want := range []int{250, 20, 0} {
		n, e := s.capture(ctx, target)
		if e != nil || n != want {
			t.Fatal("capture", n, want, e)
		}
	}
	var pending int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM discord6i_event_queue WHERE generation=$1`, target.Generation).Scan(&pending); e != nil || pending != 270 {
		t.Fatal("journal count", pending, e)
	}
	b, e := s.batch(ctx, target, guild)
	if e != nil || b == nil || b.first != 1 || b.last != 8 {
		t.Fatal("first batch", b, e)
	}
	if e = s.markAttempt(ctx, b); e != nil {
		t.Fatal(e)
	}
	b2, e := s.batch(ctx, target, guild)
	if e != nil || b2 == nil || b2.attempted == nil || b2.marker() != b.marker() {
		t.Fatal("restart batch mismatch", e)
	}
	if e = s.acknowledge(ctx, b2, member); e != nil {
		t.Fatal(e)
	}
	if e = s.acknowledge(ctx, b2, member); e == nil {
		t.Fatal("duplicate acknowledgement accepted")
	}
	b3, e := s.batch(ctx, target, guild)
	if e != nil || b3 == nil || b3.first != 9 {
		t.Fatal("delivery order", e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES($1,$2,272,'AUCTION_PAUSED','{}')`, target.Room, auction); e != nil {
		t.Fatal(e)
	}
	if _, e = s.capture(ctx, target); e == nil {
		t.Fatal("gap not detected")
	}
	var cursor int64
	if e = pool.QueryRow(ctx, `SELECT last_sequence FROM discord6i_event_cursors WHERE generation=$1`, target.Generation).Scan(&cursor); e != nil || cursor != 270 {
		t.Fatal("gap advanced cursor", cursor, e)
	}

	// P4 fixture: repeat nomination, shortlist, >40 accepted bids, unrelated events.
	// This is intentionally synthetic history in the disposable DB, never in live auction.
	player := target.Room
	bidder := hostID
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES
 ($1,$2,273,'PLAYER_NOMINATED',jsonb_build_object('room_player_id',$3::text,'round_number',1,'round_type','MAIN')),
 ($1,$2,274,'BID_ACCEPTED',jsonb_build_object('room_player_id',$3::text,'team_id',$4::text,'amount','2.00')),
 ($1,$2,275,'PLAYER_UNSOLD',jsonb_build_object('room_player_id',$3::text)),
 ($1,$2,276,'UNSOLD_PLAYER_NOMINATED',jsonb_build_object('room_player_id',$3::text,'round_number',2)),
 ($1,$2,277,'PLAYER_NOMINATED',jsonb_build_object('room_player_id',$3::text,'round_number',2,'round_type','UNSOLD'))`, target.Room, auction, player, bidder); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) SELECT $1,$2,n,'BID_ACCEPTED',jsonb_build_object('room_player_id',$3::text,'team_id',CASE WHEN n%2=0 THEN $4::text ELSE $5::text END,'amount',(2+(n-278)*0.1)::numeric(6,2)::text) FROM generate_series(278,338) n`, target.Room, auction, player, bidder, guest); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) SELECT $1,$2,n,'AUCTION_PAUSED','{}'::jsonb FROM generate_series(339,390) n`, target.Room, auction); e != nil {
		t.Fatal(e)
	}
	tx, e := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		t.Fatal(e)
	}
	defer rollback(tx)
	state := State{Room: target.Room, Auction: auction, Round: 2, RoundType: "UNSOLD", Current: &Player{ID: player}, Sequence: 390}
	if e = loadLive4(ctx, tx, &state); e != nil {
		t.Fatal(e)
	}
	if !state.Battle.Known || state.Battle.Nomination != 277 || state.Battle.Total != 61 || state.Battle.Bidders != 2 || len(state.Battle.Recent) != 15 || state.Battle.Recent[14].Seq != 338 || state.LastOutcome == nil || state.LastOutcome.Seq != 275 {
		t.Fatal("P4 nomination boundary / full count mismatch", state.Battle, state.LastOutcome)
	}
	wrong := State{Room: target.Room, Auction: auction, Round: 1, RoundType: "MAIN", Current: &Player{ID: player}, Sequence: 390}
	if e = loadLive4(ctx, tx, &wrong); e != nil || wrong.Battle.Known {
		t.Fatal("old round history accepted", e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	t.Log("P4 PASS: repeat nomination, 61 accepted bids beyond recent window, 2 bidders, bounded ladder, last outcome, stale round rejected")
	// P6: fresh companion journal in the other disposable fixture room.
	// The explicit empty local test DB guard at the top of this test is mandatory.
	// Seed only the synthetic master player while its permanent dataset lock is disabled
	// inside one transaction; restore the trigger before committing.
	var p6slot Slot
	for _, v := range next {
		if v.Generation != target.Generation {
			p6slot = v
		}
	}
	if p6slot.Room == "" {
		t.Fatal("P6 fixture slot missing")
	}
	var p6auction, master, rp, participant, team string
	tx6, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer rollback(tx6)
	if _, e = tx6.Exec(ctx, `ALTER TABLE players DISABLE TRIGGER protect_master_players_trigger`); e != nil {
		t.Fatal(e)
	}
	if e = tx6.QueryRow(ctx, `INSERT INTO players(full_name,country,role,base_price,auction_category) VALUES('P6 Fixture Player','India','BATTER',2.00,'CAPPED_BATTER') RETURNING id::text`).Scan(&master); e != nil {
		t.Fatal(e)
	}
	if _, e = tx6.Exec(ctx, `ALTER TABLE players ENABLE TRIGGER protect_master_players_trigger`); e != nil {
		t.Fatal(e)
	}
	if e = tx6.QueryRow(ctx, `INSERT INTO room_players(room_id,player_id,base_price) VALUES($1,$2,2.00) RETURNING id::text`, p6slot.Room, master).Scan(&rp); e != nil {
		t.Fatal(e)
	}
	if e = tx6.QueryRow(ctx, `INSERT INTO room_participants(room_id,user_id) VALUES($1,$2) RETURNING id::text`, p6slot.Room, guest).Scan(&participant); e != nil {
		t.Fatal(e)
	}
	if e = tx6.QueryRow(ctx, `INSERT INTO teams(room_id,participant_id,franchise_code,franchise_name) VALUES($1,$2,'MI','Mumbai Indians') RETURNING id::text`, p6slot.Room, participant).Scan(&team); e != nil {
		t.Fatal(e)
	}
	if e = tx6.QueryRow(ctx, `INSERT INTO auctions(room_id) VALUES($1) RETURNING id::text`, p6slot.Room).Scan(&p6auction); e != nil {
		t.Fatal(e)
	}
	if _, e = tx6.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES ($1,$2,1,'PLAYER_NOMINATED',jsonb_build_object('room_player_id',$3::text,'round_type','MAIN','round_number',1)),($1,$2,2,'BID_ACCEPTED',jsonb_build_object('room_player_id',$3::text,'team_id',$4::text,'amount','2.00'))`, p6slot.Room, p6auction, rp, team); e != nil {
		t.Fatal(e)
	}
	if e = tx6.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if n, err := s.capture(ctx, p6slot); err != nil || n != 2 {
		t.Fatal("P6 first capture", n, err)
	}
	var lineBefore string
	if e = pool.QueryRow(ctx, `SELECT line FROM discord6i_event_queue WHERE generation=$1 AND sequence=2`, p6slot.Generation).Scan(&lineBefore); e != nil || !strings.Contains(lineBefore, "P6 Fixture Player") || !strings.Contains(lineBefore, "₹2.00 Cr") || !strings.Contains(lineBefore, "First call of the nomination") {
		t.Fatal("P6 opening bid narration", lineBefore, e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO auction_events(room_id,auction_id,sequence_number,event_type,payload) VALUES ($1,$2,3,'BID_ACCEPTED',jsonb_build_object('room_player_id',$3::text,'team_id',$4::text,'amount','2.10')),($1,$2,4,'PLAYER_SOLD',jsonb_build_object('room_player_id',$3::text,'team_id',$4::text,'purchase_price','2.10'))`, p6slot.Room, p6auction, rp, team); e != nil {
		t.Fatal(e)
	}
	if n, err := s.capture(ctx, p6slot); err != nil || n != 2 {
		t.Fatal("P6 resumed capture", n, err)
	}
	if n, err := s.capture(ctx, p6slot); err != nil || n != 0 {
		t.Fatal("P6 duplicate capture", n, err)
	}
	var lineAfter, sale string
	if e = pool.QueryRow(ctx, `SELECT line FROM discord6i_event_queue WHERE generation=$1 AND sequence=2`, p6slot.Generation).Scan(&lineAfter); e != nil || lineBefore != lineAfter {
		t.Fatal("P6 original journal row changed", e)
	}
	if e = pool.QueryRow(ctx, `SELECT line FROM discord6i_event_queue WHERE generation=$1 AND sequence=4`, p6slot.Generation).Scan(&sale); e != nil || !strings.Contains(sale, "SOLD ·") || !strings.Contains(sale, "₹2.10 Cr") {
		t.Fatal("P6 sale narration", sale, e)
	}
	t.Log("P6 PASS: real fixture metadata, context reconstruction, immutable journal and idempotent capture")

}
