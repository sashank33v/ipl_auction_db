package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/auction"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/rooms"
)

type stress6E struct {
	t            *testing.T
	ctx          context.Context
	pool         *pgxpool.Pool
	room, id     string
	users, teams []string
	service      *AuctionService
	bids         *BidWorkflowService
	engine       *AuctionEngineService
}

// Only for an empty, migrated, seeded disposable database; never run against the application DB.
func TestAuctionConcurrency6E(t *testing.T) {
	dsn := os.Getenv("IPL_6E_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set IPL_6E_TEST_DATABASE_URL to an isolated migrated and seeded database")
	}
	if os.Getenv("IPL_6E_ALLOW_FIXTURES") != "1" {
		t.Fatal("explicit IPL_6E_ALLOW_FIXTURES=1 required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(config.ConnConfig.Database, "_test") {
		t.Fatal("database name must end in _test")
	}
	config.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var db string
	var count, existing int
	if err = pool.QueryRow(ctx, `SELECT current_database(), (SELECT count(*) FROM players WHERE is_active AND is_auction_eligible), (SELECT count(*) FROM rooms)`).Scan(&db, &count, &existing); err != nil {
		t.Fatal(err)
	}
	if db != config.ConnConfig.Database || count != 543 || existing != 0 {
		t.Fatalf("require empty rooms and approved pool: db=%s players=%d rooms=%d", db, count, existing)
	}
	repeats := 3
	if raw := os.Getenv("IPL_6E_REPEATS"); raw != "" {
		repeats, err = strconv.Atoi(raw)
		if err != nil || repeats < 1 || repeats > 8 {
			t.Fatal("IPL_6E_REPEATS must be 1..8")
		}
	}
	manager := rooms.NewManager(ctx)
	defer manager.Close()
	// Shared manager and pool, separate auction IDs. No background engine or outbox worker on this database.
	for i := 0; i < repeats; i++ {
		t.Run(fmt.Sprintf("iteration_%d", i+1), func(t *testing.T) {
			for _, n := range []int{4, 10} {
				n := n
				t.Run(fmt.Sprintf("members_%d", n), func(t *testing.T) {
					t.Parallel()
					f := newStress6E(t, ctx, pool, manager, n)
					f.run()
				})
			}
		})
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM rooms`).Scan(&existing); err != nil || existing != 0 {
		t.Fatalf("fixture cleanup: rooms=%d err=%v", existing, err)
	}
}

func newStress6E(t *testing.T, ctx context.Context, pool *pgxpool.Pool, manager *rooms.Manager, n int) *stress6E {
	f := &stress6E{t: t, ctx: ctx, pool: pool}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		if f.room != "" {
			for _, q := range []string{"DELETE FROM unsold_round_queue WHERE room_id=$1", "DELETE FROM unsold_nominations WHERE room_id=$1", "DELETE FROM unsold_rounds WHERE auction_id IN (SELECT id FROM auctions WHERE room_id=$1)", "DELETE FROM outbox_events WHERE room_id=$1", "DELETE FROM auction_events WHERE room_id=$1", "DELETE FROM bids WHERE room_id=$1", "DELETE FROM squads WHERE room_id=$1", "DELETE FROM auctions WHERE room_id=$1", "DELETE FROM teams WHERE room_id=$1", "DELETE FROM room_players WHERE room_id=$1", "DELETE FROM room_participants WHERE room_id=$1", "DELETE FROM rooms WHERE id=$1"} {
				if _, e := pool.Exec(clean, q, f.room); e != nil {
					t.Errorf("fixture cleanup: %v", e)
				}
			}
		}
		for _, u := range f.users {
			if _, e := pool.Exec(clean, "DELETE FROM users WHERE id=$1", u); e != nil {
				t.Errorf("fixture user cleanup: %v", e)
			}
		}
	})
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	prefix := hex.EncodeToString(b[:])
	for i := 0; i < n; i++ {
		var id string
		name := fmt.Sprintf("6e_%s_%d", prefix, i)
		f.scan(`INSERT INTO users(username,email,password_hash) VALUES($1,$2,'fixture-only') RETURNING id`, []any{name, name + "@example.invalid"}, &id)
		f.users = append(f.users, id)
	}
	tm := database.NewTransactionManager(pool)
	rr := repository.NewRoomRepository(pool)
	pr := repository.NewRoomParticipantRepository(pool)
	tr := repository.NewTeamRepository(pool)
	rs := NewRoomService(tm, rr)
	ps := NewRoomParticipantService(tm, pr, rr)
	ts := NewTeamService(tm, tr, rr, pr)
	f.service = NewAuctionService(tm, repository.NewAuctionRepository(pool), rr, ps, ts)
	f.service.SetCommandManager(manager)
	f.bids = NewBidWorkflowService(tm)
	f.bids.SetCommandManager(manager)
	f.engine = NewAuctionEngineService(tm, repository.NewAuctionEngineRepository(pool))
	f.engine.SetCommandManager(manager)
	room := &repository.Room{RoomCode: strings.ToUpper(prefix), HostUserID: f.users[0], Name: "6E disposable fixture", Status: "WAITING", MaxParticipants: n}
	if err := rs.CreateRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	f.room = room.ID
	codes := []string{"CSK", "MI", "RCB", "SRH", "DC", "GT", "KKR", "LSG", "PBKS", "RR"}
	for i, u := range f.users {
		p, err := ps.JoinRoom(ctx, room.RoomCode, u)
		if err != nil {
			t.Fatal(err)
		}
		team := &repository.Team{RoomID: f.room, ParticipantID: p.ID, FranchiseCode: codes[i]}
		if err = ts.CreateTeam(ctx, team); err != nil {
			t.Fatal(err)
		}
		var teamID string
		f.scan(`SELECT id FROM teams WHERE room_id=$1 AND participant_id=$2`, []any{f.room, p.ID}, &teamID)
		f.teams = append(f.teams, teamID)
	}
	if _, err := f.service.CreateAuction(ctx, f.room); err != nil {
		t.Fatal(err)
	}
	a, err := f.service.StartAuction(ctx, f.room, f.users[0])
	if err != nil {
		t.Fatal(err)
	}
	f.id = a.ID
	return f
}
func (f *stress6E) scan(q string, args []any, dst ...any) {
	f.t.Helper()
	if e := f.pool.QueryRow(f.ctx, q, args...).Scan(dst...); e != nil {
		f.t.Fatal(e)
	}
}
func (f *stress6E) exec(q string, args ...any) {
	f.t.Helper()
	if _, e := f.pool.Exec(f.ctx, q, args...); e != nil {
		f.t.Fatal(e)
	}
}
func (f *stress6E) state() *repository.Auction {
	f.t.Helper()
	a, e := repository.NewAuctionRepository(f.pool).GetByID(f.ctx, f.id)
	if e != nil || a == nil {
		f.t.Fatalf("auction state: %v", e)
	}
	return a
}
func (f *stress6E) next() (string, string) {
	f.t.Helper()
	f.exec(`UPDATE auctions SET updated_at=clock_timestamp()-interval '4 seconds' WHERE id=$1`, f.id)
	got, e := f.engine.Advance(f.ctx, f.id)
	if e != nil || got != "PLAYER_NOMINATED" {
		f.t.Fatalf("reveal=%s err=%v", got, e)
	}
	a := f.state()
	if a.CurrentPlayerID == nil || a.TimerStartedAt == nil || a.TimerDeadlineAt == nil || a.TimerDeadlineAt.Sub(*a.TimerStartedAt) != 15*time.Second {
		f.t.Fatal("invalid reveal state")
	}
	var price string
	f.scan(`SELECT base_price::text FROM room_players WHERE id=$1`, []any{*a.CurrentPlayerID}, &price)
	return *a.CurrentPlayerID, price
}
func (f *stress6E) params(p, price string, i int) repository.AcceptBidParams {
	f.t.Helper()
	var id string
	f.scan(`SELECT gen_random_uuid()`, nil, &id)
	return repository.AcceptBidParams{AuctionID: f.id, RoomPlayerID: p, TeamID: f.teams[i], BidAmount: price, RequestID: id, EventPayload: []byte(`{}`)}
}
func (f *stress6E) vote(p string, i int, cancel, used bool) (*repository.SkipVoteResult, error) {
	return f.service.VoteSkip(f.ctx, f.id, f.users[i], p, 1, cancel, used)
}
func (f *stress6E) mustVote(p string, i int, cancel, used bool) *repository.SkipVoteResult {
	f.t.Helper()
	v, e := f.vote(p, i, cancel, used)
	if e != nil || v == nil {
		f.t.Fatalf("skip %d: %v", i, e)
	}
	return v
}
func (f *stress6E) mustBid(b repository.AcceptBidParams) *repository.Bid {
	f.t.Helper()
	v, e := f.bids.AcceptBid(f.ctx, b)
	if e != nil || v == nil {
		f.t.Fatalf("bid: %v", e)
	}
	return v
}
func (f *stress6E) settle(p, status, team, price string) {
	f.t.Helper()
	var got string
	var sold, unsold, purchases int
	f.scan(`SELECT status,(SELECT count(*) FROM auction_events WHERE auction_id=$2 AND event_type='PLAYER_SOLD' AND payload->>'room_player_id'=($1::uuid)::text),(SELECT count(*) FROM auction_events WHERE auction_id=$2 AND event_type='PLAYER_UNSOLD' AND payload->>'room_player_id'=($1::uuid)::text),(SELECT count(*) FROM squads WHERE room_player_id=$1) FROM room_players WHERE id=$1::uuid`, []any{p, f.id}, &got, &sold, &unsold, &purchases)
	if got != status || sold+unsold != 1 || f.state().CurrentPlayerID != nil {
		f.t.Fatalf("settlement %s events=%d/%d purchases=%d", got, sold, unsold, purchases)
	}
	if status == "SOLD" {
		var correct bool
		f.scan(`SELECT EXISTS(SELECT 1 FROM squads WHERE room_player_id=$1 AND team_id=$2 AND purchase_price=$3::numeric)`, []any{p, team, price}, &correct)
		if sold != 1 || purchases != 1 || !correct {
			f.t.Fatal("incorrect sale")
		}
	} else if unsold != 1 || purchases != 0 {
		f.t.Fatal("incorrect unsold")
	}
}
func (f *stress6E) ordered(first func(pgx.Tx) error, second func() error) error {
	f.t.Helper()
	tx, e := f.pool.Begin(f.ctx)
	if e != nil {
		f.t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	if e = first(tx); e != nil {
		f.t.Fatal(e)
	}
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() { close(start); done <- second() }()
	<-start // first transaction already holds the row lock; commit before the competing command can mutate it.
	if e = tx.Commit(f.ctx); e != nil {
		<-done
		f.t.Fatal(e)
	}
	return <-done
}
func (f *stress6E) finishByExpiry(p, team, price string) {
	f.t.Helper()
	f.exec(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-interval '1 second' WHERE id=$1`, f.id)
	var wg sync.WaitGroup
	type result struct {
		s string
		e error
	}
	ch := make(chan result, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s, e := f.engine.Advance(f.ctx, f.id); ch <- result{s, e} }()
	}
	wg.Wait()
	close(ch)
	sold := 0
	for r := range ch {
		if r.e != nil || r.s != "" && r.s != "PLAYER_SOLD" {
			f.t.Fatalf("expiry: %+v", r)
		}
		if r.s == "PLAYER_SOLD" {
			sold++
		}
	}
	if sold != 1 {
		f.t.Fatalf("expiry sold %d times", sold)
	}
	f.settle(p, "SOLD", team, price)
}
func (f *stress6E) run() {
	t := f.t
	// Force both commit orders using real PostgreSQL row locks, not sleeps.
	p, price := f.next()
	b := f.params(p, price, 0)
	e := f.ordered(func(tx pgx.Tx) error {
		_, e := repository.NewAuctionEngineRepository(tx).VoteSkip(f.ctx, f.id, f.users[0], p, 1, false, false)
		return e
	}, func() error { _, e := f.bids.AcceptBid(f.ctx, b); return e })
	if !errors.Is(e, repository.ErrSkipBidLocked) {
		t.Fatalf("skip-first: %v", e)
	}
	f.mustVote(p, 0, true, false)
	if _, e = f.vote(p, 0, false, false); !errors.Is(e, repository.ErrControlConflict) {
		t.Fatalf("stale skip retry: %v", e)
	}
	f.mustBid(b)
	f.mustVote(p, 0, false, true)
	if _, e = f.vote(p, 0, true, true); !errors.Is(e, repository.ErrControlConflict) {
		t.Fatalf("second cancellation: %v", e)
	}
	for i := 1; i < len(f.users); i++ {
		f.mustVote(p, i, false, false)
	}
	f.settle(p, "SOLD", b.TeamID, price)
	t.Log("PASS skip-first, cancellation and stale retry")
	p, price = f.next()
	b = f.params(p, price, 1)
	e = f.ordered(func(tx pgx.Tx) error {
		_, e := repository.NewAuctionWorkflowRepository(tx).AcceptBid(f.ctx, b)
		return e
	}, func() error { _, e := f.vote(p, 1, false, false); return e })
	if e != nil {
		t.Fatalf("bid-first skip: %v", e)
	}
	a := f.state()
	if a.CurrentBidderTeamID == nil || *a.CurrentBidderTeamID != b.TeamID || a.CurrentBid == nil {
		t.Fatal("highest bidder skip cancelled accepted bid")
	}
	for i := range f.users {
		if i != 1 {
			f.mustVote(p, i, false, false)
		}
	}
	f.settle(p, "SOLD", b.TeamID, price)
	t.Log("PASS bid-first highest bidder skip")
	// All but the final participant vote; the final participant races their own opening bid against skip.
	p, price = f.next()
	last := len(f.users) - 1
	for i := 0; i < last; i++ {
		f.mustVote(p, i, false, false)
	}
	b = f.params(p, price, last)
	var bidErr, skipErr error
	var wg sync.WaitGroup
	gate := make(chan struct{})
	wg.Add(2)
	go func() { defer wg.Done(); <-gate; _, bidErr = f.bids.AcceptBid(f.ctx, b) }()
	go func() { defer wg.Done(); <-gate; _, skipErr = f.vote(p, last, false, false) }()
	close(gate)
	wg.Wait()
	if bidErr == nil && errors.Is(skipErr, repository.ErrControlConflict) {
		f.settle(p, "SOLD", b.TeamID, price)
		t.Log("PASS final-vote race: bid won")
	} else if skipErr == nil && bidErr != nil && strings.Contains(bidErr.Error(), "player is not currently in auction") {
		f.settle(p, "UNSOLD", "", "")
		t.Log("PASS final-vote race: skip won")
	} else {
		t.Fatalf("unexpected race: bid=%v skip=%v", bidErr, skipErr)
	}
	// Burst of exact retries via actor and transaction-only service. One accepted durable row.
	p, price = f.next()
	b = f.params(p, price, 2)
	const burst = 24
	type answer struct {
		b   *repository.Bid
		e   error
		lat time.Duration
	}
	replies := make(chan answer, burst)
	gate = make(chan struct{})
	direct := NewBidWorkflowService(database.NewTransactionManager(f.pool))
	for i := 0; i < burst; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			start := time.Now()
			svc := f.bids
			if i%2 == 0 {
				svc = direct
			}
			v, e := svc.AcceptBid(f.ctx, b)
			replies <- answer{v, e, time.Since(start)}
		}()
	}
	close(gate)
	wg.Wait()
	close(replies)
	var acceptedID string
	var max time.Duration
	for r := range replies {
		if r.e != nil || r.b == nil {
			t.Fatalf("duplicate retry: %v", r.e)
		}
		if acceptedID == "" {
			acceptedID = r.b.ID
		}
		if r.b.ID != acceptedID {
			t.Fatal("duplicate accepted IDs")
		}
		if r.lat > max {
			max = r.lat
		}
	}
	var count int
	f.scan(`SELECT count(*) FROM bids WHERE auction_id=$1 AND request_id=$2`, []any{f.id, b.RequestID}, &count)
	if count != 1 {
		t.Fatalf("duplicate rows %d", count)
	}
	wrong := b
	wrong.TeamID = f.teams[3]
	if _, e = f.bids.AcceptBid(f.ctx, wrong); e == nil || !strings.Contains(e.Error(), "request ID already used") {
		t.Fatalf("conflicting replay: %v", e)
	}
	a = f.state()
	next, _, e := auction.BidLimits(price, a.CurrentBid)
	if e != nil {
		t.Fatal(e)
	}
	// Equal higher bids from different challengers. Exactly one may win the increment.
	rivals := []repository.AcceptBidParams{f.params(p, next, 0), f.params(p, next, 1), f.params(p, next, 3)}
	type rivalResult struct {
		p repository.AcceptBidParams
		e error
	}
	results := make(chan rivalResult, len(rivals))
	gate = make(chan struct{})
	for _, v := range rivals {
		v := v
		wg.Add(1)
		go func() { defer wg.Done(); <-gate; _, e := f.bids.AcceptBid(f.ctx, v); results <- rivalResult{v, e} }()
	}
	close(gate)
	wg.Wait()
	close(results)
	winners := 0
	var winning repository.AcceptBidParams
	for r := range results {
		if r.e == nil {
			winning = r.p
			winners++
		} else if !strings.Contains(r.e.Error(), "bid amount is invalid or exceeds purse") {
			t.Fatalf("unexpected rival rejection: %v", r.e)
		}
	}
	if winners != 1 {
		t.Fatalf("equal rival wins=%d", winners)
	}
	f.finishByExpiry(p, winning.TeamID, next)
	if r, e := f.bids.AcceptBid(f.ctx, b); e != nil || r == nil || r.ID != acceptedID {
		t.Fatalf("retry after settlement: %v", e)
	}
	t.Logf("PASS %d duplicate retries, max observed latency=%s, rival bids and expiry", burst, max)
	f.integrity()
}
func (f *stress6E) integrity() {
	f.t.Helper()
	checks := []struct{ name, q string }{
		{"pool", `SELECT count(*)=543 AND count(DISTINCT player_id)=543 AND count(DISTINCT auction_sequence)=543 FROM room_players WHERE room_id=$1`},
		{"purse and squad", `SELECT NOT EXISTS(SELECT 1 FROM teams t JOIN rooms r ON r.id=t.room_id LEFT JOIN LATERAL (SELECT coalesce(sum(s.purchase_price),0) spent,count(*) n,count(*) FILTER(WHERE p.is_overseas) overseas FROM squads s JOIN room_players rp ON rp.id=s.room_player_id JOIN players p ON p.id=rp.player_id WHERE s.team_id=t.id) s ON true WHERE t.room_id=$1 AND (t.remaining_purse<>r.starting_purse-s.spent OR t.remaining_purse<0 OR s.n>r.max_squad_size OR s.overseas>r.max_overseas_players))`},
		{"sold/squad", `SELECT NOT EXISTS(SELECT 1 FROM room_players rp LEFT JOIN squads s ON s.room_player_id=rp.id WHERE rp.room_id=$1 AND ((rp.status='SOLD')<>(s.id IS NOT NULL)))`},
		{"event sequence", `SELECT count(*)=coalesce(max(sequence_number),0) AND count(*)=count(DISTINCT sequence_number) FROM auction_events WHERE room_id=$1`},
		{"bid sequence", `SELECT count(*)=coalesce(max(bid_sequence),0) AND count(*)=count(DISTINCT bid_sequence) AND count(*)=count(DISTINCT request_id) FROM bids WHERE room_id=$1`},
		{"bid event count", `SELECT (SELECT count(*) FROM bids WHERE room_id=$1)=(SELECT count(*) FROM auction_events WHERE room_id=$1 AND event_type='BID_ACCEPTED')`},
		{"event outbox parity", `SELECT NOT EXISTS(SELECT 1 FROM (SELECT * FROM auction_events WHERE room_id=$1) e FULL JOIN (SELECT * FROM outbox_events WHERE room_id=$1) o ON e.id=o.event_id WHERE e.id IS NULL OR o.id IS NULL OR e.auction_id<>o.auction_id OR e.room_id<>o.room_id OR e.event_type<>o.event_type OR e.payload<>o.payload)`},
	}
	for _, c := range checks {
		var ok bool
		f.scan(c.q, []any{f.room}, &ok)
		if !ok {
			f.t.Errorf("integrity failed: %s", c.name)
		}
	}
	f.t.Logf("integrity checks completed: %s", f.id)
}
