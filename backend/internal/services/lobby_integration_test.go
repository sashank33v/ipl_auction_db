package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/auction"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

// Run against a disposable, migrated PostgreSQL database only.
func TestLobbyLifecycleIntegration(t *testing.T) {
	url := os.Getenv("IPL_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set IPL_TEST_DATABASE_URL to a migrated disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var token [6]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	prefix := hex.EncodeToString(token[:])
	var masterCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM players WHERE is_active AND is_auction_eligible`).Scan(&masterCount); err != nil {
		t.Fatal(err)
	}
	if masterCount != auction.FantasyPoolSize {
		t.Fatalf("seed disposable DB with approved 543-player pool; got %d", masterCount)
	}
	var users []string
	var roomID string
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if roomID != "" {
			for _, q := range []string{"DELETE FROM unsold_round_queue WHERE room_id=$1", "DELETE FROM unsold_nominations WHERE room_id=$1", "DELETE FROM unsold_rounds WHERE auction_id IN (SELECT id FROM auctions WHERE room_id=$1)", "DELETE FROM outbox_events WHERE room_id=$1", "DELETE FROM auction_events WHERE room_id=$1", "DELETE FROM bids WHERE room_id=$1", "DELETE FROM squads WHERE room_id=$1", "DELETE FROM auctions WHERE room_id=$1", "DELETE FROM teams WHERE room_id=$1", "DELETE FROM room_players WHERE room_id=$1", "DELETE FROM room_participants WHERE room_id=$1", "DELETE FROM rooms WHERE id=$1"} {
				if _, err := pool.Exec(clean, q, roomID); err != nil {
					t.Errorf("fixture cleanup: %v", err)
				}
			}
		}
		for _, id := range users {
			if _, err := pool.Exec(clean, "DELETE FROM users WHERE id=$1", id); err != nil {
				t.Errorf("fixture cleanup: %v", err)
			}
		}
	}()
	for i := 0; i < 6; i++ {
		name := prefix + string(rune('a'+i))
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO users(username,email,password_hash) VALUES($1,$2,'test-only') RETURNING id`, name, name+"@example.invalid").Scan(&id); err != nil {
			t.Fatal(err)
		}
		users = append(users, id)
	}
	tm := database.NewTransactionManager(pool)
	rr := repository.NewRoomRepository(pool)
	pr := repository.NewRoomParticipantRepository(pool)
	tr := repository.NewTeamRepository(pool)
	ar := repository.NewAuctionRepository(pool)
	rs := NewRoomService(tm, rr)
	ps := NewRoomParticipantService(tm, pr, rr)
	ts := NewTeamService(tm, tr, rr, pr)
	as := NewAuctionService(tm, ar, rr, ps, ts)
	room := &repository.Room{RoomCode: strings.ToUpper(prefix), HostUserID: users[0], Name: "Lobby test", Status: "WAITING", MaxParticipants: 4}
	if err := rs.CreateRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	roomID = room.ID
	if _, err := as.CreateAuction(ctx, roomID); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.JoinRoom(ctx, roomID, users[0]); !errors.Is(err, ErrInvalidRoomCode) {
		t.Fatalf("UUID-only join must fail: %v", err)
	}
	if _, err := ps.JoinRoom(ctx, room.RoomCode, users[0]); err != nil {
		t.Fatal(err)
	}
	// Five simultaneous attempts for three remaining slots: exactly three succeed.
	var wg sync.WaitGroup
	results := make(chan error, 5)
	for _, id := range users[1:] {
		wg.Add(1)
		go func(id string) { defer wg.Done(); _, err := ps.JoinRoom(ctx, room.RoomCode, id); results <- err }(id)
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 3 {
		t.Fatalf("successful concurrent joins = %d; want 3", success)
	}
	members, err := ps.GetRoomParticipants(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 4 {
		t.Fatalf("members=%d; want 4", len(members))
	}
	if _, err := as.StartAuction(ctx, roomID, users[0]); err == nil {
		t.Fatal("auction started before franchise selection")
	}
	codes := []string{"CSK", "MI", "RCB", "SRH"}
	var outsider string
	for i, member := range members {
		team := &repository.Team{RoomID: roomID, ParticipantID: member.ID, FranchiseCode: codes[i]}
		if err := ts.CreateTeam(ctx, team); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range users {
		found := false
		for _, m := range members {
			if m.UserID == id {
				found = true
			}
		}
		if !found {
			outsider = id
			break
		}
	}
	if outsider == "" {
		t.Fatal("missing outsider fixture")
	}
	if visible, err := rs.GetRoomForUser(ctx, roomID, outsider); err != nil || visible != nil {
		t.Fatalf("outsider room read: %v %v", visible, err)
	}
	if _, err := as.StartAuction(ctx, roomID, outsider); err == nil {
		t.Fatal("non-host started auction")
	}
	rps := NewRoomPlayerService(tm, repository.NewRoomPlayerRepository(pool), rr, repository.NewPlayerRepository(pool))
	if _, err := rps.PrepareAuctionQueue(ctx, roomID, outsider, auction.QueueOptions{}); !errors.Is(err, ErrQueueHostOnly) {
		t.Fatalf("outsider queue: %v", err)
	}
	// Exercise automatic generation without requiring a preview request.
	if err := tm.WithinTransaction(ctx, func(tx pgx.Tx) error {
		if _, err := repository.NewRoomRepository(tx).GetByIDForUpdate(ctx, roomID); err != nil {
			return err
		}
		_, err := repository.NewRoomPlayerRepository(tx).EnsureAuctionQueue(ctx, roomID, auction.QueueOptions{}, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	opts, err := auction.ValidateQueueOptions(auction.QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Put uncapped batters first, even before capped categories.
	opts.CategoryOrder[0], opts.CategoryOrder[5] = opts.CategoryOrder[5], opts.CategoryOrder[0]
	opts.ShuffleCategories = []string{"UNCAPPED_BATTER"}
	preview, err := rps.PrepareAuctionQueue(ctx, roomID, users[0], opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview) != auction.FantasyPoolSize {
		t.Fatalf("queue count %d", len(preview))
	}
	if preview[0].AuctionCategory != "UNCAPPED_BATTER" {
		t.Fatalf("custom order first category: %s", preview[0].AuctionCategory)
	}
	seenCategories := map[string]bool{}
	previousCategory := ""
	for i, p := range preview {
		if p.AuctionCategory != previousCategory {
			if seenCategories[p.AuctionCategory] {
				t.Fatal("category split across queue")
			}
			seenCategories[p.AuctionCategory] = true
			previousCategory = p.AuctionCategory
		}
		if p.AuctionSequence == nil || *p.AuctionSequence != i+1 {
			t.Fatalf("sequence at %d: %v", i, p.AuctionSequence)
		}
	}
	started, err := as.StartAuction(ctx, roomID, users[0])
	if err != nil {
		t.Fatal(err)
	}
	after, err := rps.GetPlayersByRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(preview) {
		t.Fatal("queue size changed")
	}
	for i, p := range after {
		if p.ID != preview[i].ID {
			t.Fatalf("prepared order changed at %d", i)
		}
	}
	if _, err := rps.PrepareAuctionQueue(ctx, roomID, users[0], auction.QueueOptions{}); !errors.Is(err, repository.ErrQueueConflict) {
		t.Fatalf("active queue mutation: %v", err)
	}
	if _, err := NewMainNominationWorkflowService(tm).NominatePlayer(ctx, repository.MainNominationParams{AuctionID: started.ID, PlayerID: preview[1].ID, UserID: users[0]}); err == nil || !strings.Contains(err.Error(), "next available queued player") {
		t.Fatalf("out-of-order nomination: %v", err)
	}
	if started.Status != "ACTIVE" {
		t.Fatalf("auction status=%s", started.Status)
	}
	locked, err := rs.GetRoomByID(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if locked.Status != "IN_PROGRESS" {
		t.Fatalf("room status=%s", locked.Status)
	}
	if _, err := ps.JoinRoom(ctx, room.RoomCode, outsider); !errors.Is(err, ErrRoomClosed) {
		t.Fatal("outsider joined locked room")
	}
	if _, err := ps.JoinRoom(ctx, room.RoomCode, users[0]); err != nil {
		t.Fatalf("existing host rejoin: %v", err)
	}
	if _, err := as.StartAuction(ctx, roomID, users[0]); err == nil {
		t.Fatal("auction started twice")
	}

	// Engine tests use DB-controlled time shifts instead of sleeping through timers.
	engine := NewAuctionEngineService(tm, repository.NewAuctionEngineRepository(pool))
	changeTime := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, started.ID); err != nil {
			t.Fatal(err)
		}
	}
	advance := func(want string) {
		t.Helper()
		got, err := engine.Advance(ctx, started.ID)
		if err != nil || got != want {
			t.Fatalf("advance: got %q err=%v want %q", got, err, want)
		}
	}
	read := func() *repository.Auction {
		t.Helper()
		a, err := ar.GetByID(ctx, started.ID)
		if err != nil || a == nil {
			t.Fatalf("read auction: %v", err)
		}
		return a
	}
	checkWindow := func(want time.Duration) {
		t.Helper()
		a := read()
		if a.TimerStartedAt == nil || a.TimerDeadlineAt == nil || a.TimerDeadlineAt.Sub(*a.TimerStartedAt) != want {
			t.Fatalf("wrong deadline: %+v", a)
		}
	}
	changeTime(`UPDATE auctions SET updated_at=clock_timestamp()-INTERVAL '4 seconds' WHERE id=$1`)
	advance("PLAYER_NOMINATED")
	first := read()
	if first.CurrentPlayerID == nil || *first.CurrentPlayerID != preview[0].ID {
		t.Fatal("wrong first nomination")
	}
	checkWindow(15 * time.Second)
	// Normal host pause preserves the current player and remaining clock.
	if _, err := as.SetPaused(ctx, started.ID, outsider, true); !errors.Is(err, repository.ErrControlHostOnly) {
		t.Fatalf("outsider pause: %v", err)
	}
	for _, member := range members {
		if member.UserID != users[0] {
			if _, err := as.SetPaused(ctx, started.ID, member.UserID, true); !errors.Is(err, repository.ErrControlHostOnly) {
				t.Fatalf("member pause: %v", err)
			}
			break
		}
	}
	paused, err := as.SetPaused(ctx, started.ID, users[0], true)
	if err != nil || paused.Status != "PAUSED" || paused.PausedAt == nil || paused.TimerDeadlineAt == nil || paused.CurrentPlayerID == nil || *paused.CurrentPlayerID != preview[0].ID {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	if _, err := as.SetPaused(ctx, started.ID, users[0], true); !errors.Is(err, repository.ErrControlConflict) {
		t.Fatalf("repeated pause: %v", err)
	}
	if _, err := as.SetPaused(ctx, started.ID, outsider, false); !errors.Is(err, repository.ErrControlHostOnly) {
		t.Fatalf("outsider resume: %v", err)
	}
	// Simulate a long pause: move both retained timer timestamps and paused_at
	// back together so the original deadline is now in the past.
	changeTime(`UPDATE auctions SET paused_at=paused_at-INTERVAL '20 seconds',timer_started_at=timer_started_at-INTERVAL '20 seconds',timer_deadline_at=timer_deadline_at-INTERVAL '20 seconds' WHERE id=$1`)
	advance("")
	if a := read(); a.Status != "PAUSED" || a.CurrentPlayerID == nil || *a.CurrentPlayerID != preview[0].ID {
		t.Fatal("engine advanced during pause")
	}
	// Intentional pauses survive a server restart, unlike ACTIVE auctions.
	if _, err := engine.RecoverOnStartup(ctx); err != nil || read().Status != "PAUSED" {
		t.Fatalf("paused restart: %v", err)
	}
	resumed, err := as.SetPaused(ctx, started.ID, users[0], false)
	if err != nil || resumed.Status != "ACTIVE" || resumed.PausedAt != nil || resumed.TimerDeadlineAt == nil || resumed.TimerDeadlineAt.Sub(resumed.UpdatedAt) != paused.TimerDeadlineAt.Sub(*paused.PausedAt) {
		t.Fatalf("resume must preserve remaining time: %+v %v", resumed, err)
	}
	checkWindow(15 * time.Second)
	if _, err := as.SetPaused(ctx, started.ID, users[0], false); !errors.Is(err, repository.ErrControlConflict) {
		t.Fatalf("repeated resume: %v", err)
	}
	advance("")
	changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`)
	if _, err := as.SetPaused(ctx, started.ID, users[0], true); !errors.Is(err, repository.ErrControlConflict) {
		t.Fatalf("expired pause: %v", err)
	}
	advance("PLAYER_UNSOLD")
	advance("") // display interval: no immediate nomination
	changeTime(`UPDATE auctions SET updated_at=clock_timestamp()-INTERVAL '4 seconds' WHERE id=$1`)
	advance("PLAYER_NOMINATED")
	second := read()
	if second.CurrentPlayerID == nil || *second.CurrentPlayerID != preview[1].ID {
		t.Fatal("wrong second nomination")
	}
	teams, err := tr.GetByRoom(ctx, roomID)
	if err != nil || len(teams) != 4 {
		t.Fatalf("teams: %v", err)
	}
	var requestID string
	if err := pool.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	bidParams := repository.AcceptBidParams{AuctionID: started.ID, RoomPlayerID: preview[1].ID, TeamID: teams[0].ID, BidAmount: preview[1].BasePrice, RequestID: requestID, EventPayload: []byte(`{}`)}
	accepted, err := NewBidWorkflowService(tm).AcceptBid(ctx, bidParams)
	if err != nil || accepted == nil || accepted.CreatedAt.IsZero() {
		t.Fatalf("accepted bid timestamp: %+v %v", accepted, err)
	}

	// Snapshot is consistent with the accepted bid and the event watermark.
	realtime := repository.NewRealtimeRepository(pool)
	snap, _, err := realtime.Pull(ctx, started.ID, users[0], nil, true)
	if err != nil || snap == nil || snap.Auction.CurrentBid == nil || snap.CurrentPlayer == nil || len(snap.Teams) != 4 || snap.LastEvent == nil || snap.LastEvent.EventType != "BID_ACCEPTED" {
		t.Fatalf("live snapshot: %+v %v", snap, err)
	}
	if _, _, err := realtime.Pull(ctx, started.ID, outsider, nil, true); !errors.Is(err, repository.ErrRealtimeForbidden) {
		t.Fatalf("outsider snapshot: %v", err)
	}
	firstCursor := snap.Sequence
	same, _, err := realtime.Pull(ctx, started.ID, users[0], &firstCursor, false)
	if err != nil || same != nil {
		t.Fatalf("unchanged cursor: %v %v", same, err)
	}
	// Same request ID for a different team must not be treated as a valid retry.
	wrong := bidParams
	wrong.TeamID = teams[1].ID
	if _, err := NewBidWorkflowService(tm).AcceptBid(ctx, wrong); err == nil {
		t.Fatal("conflicting bid ID accepted")
	}
	if retry, err := NewBidWorkflowService(tm).AcceptBid(ctx, bidParams); err != nil || retry == nil || retry.ID != accepted.ID || !retry.CreatedAt.Equal(accepted.CreatedAt) {
		t.Fatalf("same bid retry: %+v %v", retry, err)
	}
	checkWindow(7 * time.Second)
	// A valid higher bid from another franchise must reset the rolling window.
	changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()+INTERVAL '4 seconds' WHERE id=$1`)
	bidParams.TeamID = teams[1].ID
	if err := pool.QueryRow(ctx, `SELECT gen_random_uuid(), ($1::numeric+0.10)::text`, bidParams.BidAmount).Scan(&bidParams.RequestID, &bidParams.BidAmount); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBidWorkflowService(tm).AcceptBid(ctx, bidParams); err != nil {
		t.Fatal(err)
	}

	checkWindow(7 * time.Second)
	newer, replayed, err := realtime.Pull(ctx, started.ID, users[0], &firstCursor, false)
	if err != nil || newer == nil || len(replayed) != 1 || replayed[0].EventType != "BID_ACCEPTED" || newer.Sequence != firstCursor+1 {
		t.Fatalf("event replay: %+v %v %v", newer, replayed, err)
	}
	advance("")
	// Pause a rolling timer, reject a NEW bid, preserve the accepted bid.
	paused, err = as.SetPaused(ctx, started.ID, users[0], true)
	if err != nil || paused.CurrentBid == nil || paused.CurrentBidderTeamID == nil || *paused.CurrentBidderTeamID != bidParams.TeamID {
		t.Fatalf("pause with accepted bid: %+v %v", paused, err)
	}
	blocked := bidParams
	blocked.TeamID = teams[0].ID
	if err := pool.QueryRow(ctx, `SELECT gen_random_uuid(), ($1::numeric+0.10)::text`, bidParams.BidAmount).Scan(&blocked.RequestID, &blocked.BidAmount); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBidWorkflowService(tm).AcceptBid(ctx, blocked); err == nil || !strings.Contains(err.Error(), "auction is not active") {
		t.Fatalf("bid during pause: %v", err)
	}
	advance("")
	resumed, err = as.SetPaused(ctx, started.ID, users[0], false)
	if err != nil || resumed.CurrentBid == nil || *resumed.CurrentBid != *paused.CurrentBid || resumed.CurrentBidderTeamID == nil || *resumed.CurrentBidderTeamID != *paused.CurrentBidderTeamID || resumed.TimerDeadlineAt == nil || resumed.TimerDeadlineAt.Sub(resumed.UpdatedAt) != paused.TimerDeadlineAt.Sub(*paused.PausedAt) {
		t.Fatalf("rolling resume: %+v %v", resumed, err)
	}
	checkWindow(7 * time.Second)
	var pauseEvents, pauseOutbox int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM auction_events WHERE auction_id=$1 AND event_type IN ('AUCTION_PAUSED','AUCTION_RESUMED')),(SELECT count(*) FROM outbox_events WHERE auction_id=$1 AND event_type IN ('AUCTION_PAUSED','AUCTION_RESUMED'))`, started.ID).Scan(&pauseEvents, &pauseOutbox); err != nil || pauseEvents != 4 || pauseOutbox != 4 {
		t.Fatalf("pause/resume event counts %d/%d: %v", pauseEvents, pauseOutbox, err)
	}
	// A server restart must not settle even an expired timer.
	changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`)
	if _, err := engine.RecoverOnStartup(ctx); err != nil {
		t.Fatal(err)
	}
	if read().Status != "RECOVERING" {
		t.Fatal("startup did not protect auction")
	}
	advance("")
	if err := as.ResumeRecoveredAuction(ctx, started.ID, outsider); !errors.Is(err, repository.ErrRecoveryHostOnly) {
		t.Fatalf("outsider resume: %v", err)
	}
	if err := as.ResumeRecoveredAuction(ctx, started.ID, users[0]); err != nil {
		t.Fatal(err)
	}
	checkWindow(7 * time.Second)
	if a := read(); a.CurrentBid == nil || a.CurrentBidderTeamID == nil || *a.CurrentBidderTeamID != bidParams.TeamID {
		t.Fatal("recovery lost bid")
	}
	changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`)
	if err := pool.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&bidParams.RequestID); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBidWorkflowService(tm).AcceptBid(ctx, bidParams); err == nil || !strings.Contains(err.Error(), "deadline expired") {
		t.Fatalf("late bid: %v", err)
	}
	// Concurrent expiry attempts may settle only once.
	var settlements sync.WaitGroup
	outcomes := make(chan string, 8)
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		settlements.Add(1)
		go func() {
			defer settlements.Done()
			got, err := engine.Advance(ctx, started.ID)
			outcomes <- got
			failures <- err
		}()
	}
	settlements.Wait()
	close(outcomes)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	sold := 0
	for result := range outcomes {
		if result == "PLAYER_SOLD" {
			sold++
		} else if result != "" {
			t.Fatalf("unexpected transition %s", result)
		}
	}
	if sold != 1 {
		t.Fatalf("settlements=%d want 1", sold)
	}
	var purchases int
	var balanceOK bool
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM squads WHERE room_id=$1 AND room_player_id=$2`, roomID, preview[1].ID).Scan(&purchases); err != nil || purchases != 1 {
		t.Fatalf("purchases=%d err=%v", purchases, err)
	}
	if err := pool.QueryRow(ctx, `SELECT remaining_purse=120-$2::numeric FROM teams WHERE id=$1`, bidParams.TeamID, bidParams.BidAmount).Scan(&balanceOK); err != nil || !balanceOK {
		t.Fatalf("purse deduction mismatch: %v", err)
	}
	var events, outbox int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM auction_events WHERE auction_id=$1 AND event_type='PLAYER_SOLD'),(SELECT count(*) FROM outbox_events WHERE auction_id=$1 AND event_type='PLAYER_SOLD')`, started.ID).Scan(&events, &outbox); err != nil || events != 1 || outbox != 1 {
		t.Fatalf("sale event/outbox counts=%d/%d err=%v", events, outbox, err)
	}
	// 5C: only the disposable fixture is fast-forwarded; real main-pool
	// exhaustion is still required by the production command.
	cmd := func(user, action, player string) (*repository.UnsoldRoundState, error) {
		return as.UnsoldCommand(ctx, started.ID, user, action, player)
	}
	if _, err := cmd(users[0], repository.OpenUnsold, ""); !errors.Is(err, repository.ErrUnsoldConflict) {
		t.Fatalf("early open: %v", err)
	}
	if _, err := cmd(outsider, repository.OpenUnsold, ""); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("outsider open: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE room_players SET status='UNSOLD' WHERE room_id=$1 AND status='AVAILABLE'`, roomID); err != nil {
		t.Fatal(err)
	}
	var other string
	for _, m := range members {
		if m.UserID != users[0] {
			other = m.UserID
			break
		}
	}
	if _, err := cmd(other, repository.OpenUnsold, ""); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("non-host open: %v", err)
	}
	opened, err := cmd(users[0], repository.OpenUnsold, "")
	if err != nil || opened.RoundNumber != 2 || opened.Phase != "NOMINATING" || len(opened.Pool) != 0 {
		t.Fatalf("open round: %+v %v", opened, err)
	}
	if _, err := cmd(users[0], repository.OpenUnsold, ""); !errors.Is(err, repository.ErrUnsoldConflict) {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := cmd(users[0], repository.NominateUnsold, preview[1].ID); !errors.Is(err, repository.ErrUnsoldPlayer) {
		t.Fatalf("sold player nomination: %v", err)
	}
	if _, err := cmd(outsider, repository.NominateUnsold, preview[0].ID); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("outsider nomination: %v", err)
	}
	for _, i := range []int{0, 2, 3, 4, 5} {
		if _, err := cmd(users[0], repository.NominateUnsold, preview[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cmd(users[0], repository.NominateUnsold, preview[0].ID); !errors.Is(err, repository.ErrUnsoldDuplicate) {
		t.Fatalf("duplicate nomination: %v", err)
	}
	if _, err := cmd(other, repository.NominateUnsold, preview[0].ID); err != nil {
		t.Fatal(err)
	}
	// Race two different candidates for the sixth and final slot.
	race := make(chan error, 2)
	for _, i := range []int{6, 7} {
		go func(i int) { _, err := cmd(users[0], repository.NominateUnsold, preview[i].ID); race <- err }(i)
	}
	acceptedCount, limitCount := 0, 0
	for i := 0; i < 2; i++ {
		e := <-race
		if e == nil {
			acceptedCount++
		} else if errors.Is(e, repository.ErrUnsoldLimit) {
			limitCount++
		} else {
			t.Fatal(e)
		}
	}
	if acceptedCount != 1 || limitCount != 1 {
		t.Fatalf("nomination race: %d accepted, %d limited", acceptedCount, limitCount)
	}
	if _, err := cmd(other, repository.LockUnsold, ""); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("non-host lock: %v", err)
	}
	lockedRound, err := cmd(users[0], repository.LockUnsold, "")
	if err != nil || lockedRound.Phase != "LOCKED" || len(lockedRound.Nominations) != 7 || len(lockedRound.Pool) != 6 || lockedRound.LockedAt == nil {
		t.Fatalf("lock: %+v %v", lockedRound, err)
	}
	if _, err := cmd(other, repository.NominateUnsold, preview[2].ID); !errors.Is(err, repository.ErrUnsoldConflict) {
		t.Fatalf("nominate after lock: %v", err)
	}
	if _, err := as.UnsoldState(ctx, started.ID, outsider, 2); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("outsider state: %v", err)
	}
	roundSnapshot, _, err := realtime.Pull(ctx, started.ID, other, nil, true)
	if err != nil || roundSnapshot == nil || roundSnapshot.UnsoldRound == nil || roundSnapshot.UnsoldRound.Phase != "LOCKED" || len(roundSnapshot.UnsoldRound.Pool) != 6 {
		t.Fatalf("snapshot: %+v %v", roundSnapshot, err)
	}
	advance("")
	if _, err := engine.RecoverOnStartup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := as.ResumeRecoveredAuction(ctx, started.ID, users[0]); err != nil {
		t.Fatal(err)
	}
	recovered, err := as.UnsoldState(ctx, started.ID, other, 2)
	if err != nil || recovered.Phase != "LOCKED" || len(recovered.Nominations) != 7 {
		t.Fatalf("recovery: %+v %v", recovered, err)
	}
	var nominationEvents, nominationOutbox int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM auction_events WHERE auction_id=$1 AND event_type IN ('UNSOLD_ROUND_OPENED','UNSOLD_PLAYER_NOMINATED','UNSOLD_NOMINATIONS_LOCKED')),(SELECT count(*) FROM outbox_events WHERE auction_id=$1 AND event_type IN ('UNSOLD_ROUND_OPENED','UNSOLD_PLAYER_NOMINATED','UNSOLD_NOMINATIONS_LOCKED'))`, started.ID).Scan(&nominationEvents, &nominationOutbox); err != nil || nominationEvents != 9 || nominationOutbox != 9 {
		t.Fatalf("nomination events %d/%d: %v", nominationEvents, nominationOutbox, err)
	}
	// 5D: deduplicated durable queue, unrestricted bidding, replay-safe settlement.
	if _, err := cmd(other, repository.StartUnsold, ""); !errors.Is(err, repository.ErrUnsoldForbidden) {
		t.Fatalf("non-host start: %v", err)
	}
	running, err := cmd(users[0], repository.StartUnsold, "")
	if err != nil || running.Phase != "RUNNING" || len(running.Queue) != 6 || running.StartedAt == nil {
		t.Fatalf("mini start: %+v %v", running, err)
	}
	if _, err = cmd(users[0], repository.StartUnsold, ""); !errors.Is(err, repository.ErrUnsoldConflict) {
		t.Fatalf("double start: %v", err)
	}
	if _, err = cmd(users[0], repository.OpenUnsold, ""); !errors.Is(err, repository.ErrUnsoldConflict) {
		t.Fatalf("open while running: %v", err)
	}
	// Select a team which did not nominate the first player.
	var nonNominator string
	if err = pool.QueryRow(ctx, `SELECT t.id FROM teams t WHERE t.room_id=$1 AND NOT EXISTS(SELECT 1 FROM unsold_nominations n WHERE n.auction_id=$2 AND n.round_number=2 AND n.room_player_id=$3 AND n.team_id=t.id) ORDER BY t.id LIMIT 1`, roomID, started.ID, running.Queue[0].RoomPlayerID).Scan(&nonNominator); err != nil {
		t.Fatal(err)
	}
	for i, entry := range running.Queue {
		changeTime(`UPDATE auctions SET updated_at=clock_timestamp()-INTERVAL '4 seconds' WHERE id=$1`)
		advance("PLAYER_NOMINATED")
		a := read()
		if a.CurrentPlayerID == nil || *a.CurrentPlayerID != entry.RoomPlayerID {
			t.Fatalf("wrong mini queue item: %+v", a)
		}
		checkWindow(15 * time.Second)
		if i == 0 {
			b := repository.AcceptBidParams{AuctionID: started.ID, RoomPlayerID: entry.RoomPlayerID, TeamID: nonNominator, EventPayload: []byte(`{}`)}
			var balance string
			if err = pool.QueryRow(ctx, `SELECT gen_random_uuid(),p.base_price::text,t.remaining_purse::text FROM room_players p CROSS JOIN teams t WHERE p.id=$1 AND t.id=$2`, entry.RoomPlayerID, nonNominator).Scan(&b.RequestID, &b.BidAmount, &balance); err != nil {
				t.Fatal(err)
			}
			if _, err = NewBidWorkflowService(tm).AcceptBid(ctx, b); err != nil {
				t.Fatalf("non-nominator bid rejected: %v", err)
			}
			checkWindow(7 * time.Second)
			if _, err = as.SetPaused(ctx, started.ID, users[0], true); err != nil {
				t.Fatal(err)
			}
			advance("")
			if _, err = as.SetPaused(ctx, started.ID, users[0], false); err != nil {
				t.Fatal(err)
			}
			if _, err = engine.RecoverOnStartup(ctx); err != nil {
				t.Fatal(err)
			}
			advance("")
			if err = as.ResumeRecoveredAuction(ctx, started.ID, users[0]); err != nil {
				t.Fatal(err)
			}
			if a = read(); a.CurrentBidderTeamID == nil || *a.CurrentBidderTeamID != nonNominator || a.CurrentBid == nil {
				t.Fatal("winning bid lost in recovery")
			}
			checkWindow(7 * time.Second)
			changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`)
			advance("PLAYER_SOLD")
			advance("")
			var valid bool
			if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM squads WHERE room_player_id=$1 AND team_id=$2)=1 AND (SELECT remaining_purse=$3::numeric-$4::numeric FROM teams WHERE id=$2)`, entry.RoomPlayerID, nonNominator, balance, b.BidAmount).Scan(&valid); err != nil || !valid {
				t.Fatalf("mini sale not atomic: %v", err)
			}
		} else {
			changeTime(`UPDATE auctions SET timer_deadline_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`)
			advance("PLAYER_UNSOLD")
			advance("")
		}
	}
	changeTime(`UPDATE auctions SET updated_at=clock_timestamp()-INTERVAL '4 seconds' WHERE id=$1`)
	advance("UNSOLD_ROUND_COMPLETED")
	advance("")
	finished, err := as.UnsoldState(ctx, started.ID, other, 2)
	if err != nil || finished.Phase != "COMPLETED" || finished.CompletedAt == nil || len(finished.Queue) != 6 {
		t.Fatalf("mini finish: %+v %v", finished, err)
	}
	for i, entry := range finished.Queue {
		want := "UNSOLD"
		if i == 0 {
			want = "SOLD"
		}
		if entry.Outcome == nil || *entry.Outcome != want {
			t.Fatalf("queue outcome: %+v", entry)
		}
	}
	next, err := cmd(users[0], repository.OpenUnsold, "")
	if err != nil || next.RoundNumber != 3 || next.Phase != "NOMINATING" {
		t.Fatalf("next round: %+v %v", next, err)
	}
	if _, err = cmd(users[0], repository.NominateUnsold, running.Queue[0].RoomPlayerID); !errors.Is(err, repository.ErrUnsoldPlayer) {
		t.Fatalf("sold renomination: %v", err)
	}
	if _, err = cmd(users[0], repository.NominateUnsold, running.Queue[1].RoomPlayerID); err != nil {
		t.Fatal(err)
	}

}
