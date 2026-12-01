package handlers

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func Test6GReplay(t *testing.T) {
	prev := feedView{
		snapshot: &repository.LiveSnapshot{Sequence: 0},
	}

	events := make([]repository.AuctionEvent, 100)

	for i := range events {
		events[i].SequenceNumber = int64(i + 1)
	}

	v := nextFeedView(
		prev,
		&repository.LiveSnapshot{Sequence: 100},
		events, time.Now(), nil,
	)

	next := nextFeedView(
		v,
		&repository.LiveSnapshot{Sequence: 102},
		[]repository.AuctionEvent{
			{SequenceNumber: 101},
			{SequenceNumber: 102},
		},
		time.Now(), nil,
	)

	if len(next.history) != 100 {
		t.Fatal("replay buffer exceeded limit")
	}

	if next.history[0].SequenceNumber != 3 {
		t.Fatal("incorrect replay eviction")
	}

	if len(replayAfter(next, 99)) != 3 {
		t.Fatal("missing contiguous replay")
	}

	if replayAfter(next, 0) != nil {
		t.Fatal("oversized replay must use snapshot")
	}

	if len(v.history) != 100 || v.history[0].SequenceNumber != 1 {
		t.Fatal("published history was mutated")
	}

	gap := nextFeedView(
		next,
		&repository.LiveSnapshot{Sequence: 105},
		[]repository.AuctionEvent{
			{SequenceNumber: 105},
		},
		time.Now(), nil,
	)

	if len(gap.history) != 0 {
		t.Fatal("gap must fall back to snapshot")
	}

	backwards := nextFeedView(
		next,
		&repository.LiveSnapshot{Sequence: 101},
		nil, time.Now(), nil,
	)

	if backwards.err == nil {
		t.Fatal("backwards sequence accepted")
	}
}

func Test6GFeedFreshAndSlowListener(t *testing.T) {
	var reads atomic.Int64

	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Second,
	)
	defer cancel()

	f := newRoomFeed(
		ctx,
		func(
			ctx context.Context,
			after *int64,
			force bool,
		) (*repository.LiveSnapshot, []repository.AuctionEvent, error) {
			seq := reads.Add(1)

			return &repository.LiveSnapshot{
				Sequence: seq,
			}, nil, nil
		},
	)

	slow := make(chan struct{}, 1)
	slow <- struct{}{}

	f.listeners[slow] = struct{}{}

	go f.run(nil, "test-room")

	defer func() {
		f.cancel()
		<-f.done
	}()

	first, err := f.fresh(ctx)

	if err != nil {
		t.Fatal(err)
	}

	second, err := f.fresh(ctx)

	if err != nil {
		t.Fatal(err)
	}

	if second.version <= first.version {
		t.Fatal("refresh reused old view")
	}

	if second.snapshot.Sequence <= first.snapshot.Sequence {
		t.Fatal("fresh read did not advance")
	}

	if len(slow) != 1 {
		t.Fatal("notification queue not bounded")
	}
}

func Test6GPresenceSnapshotIsolation(t *testing.T) {
	source := &repository.LiveSnapshot{
		Participants: []repository.RoomParticipant{
			{ConnectionStatus: "CONNECTED"},
		},
	}

	var h *RealtimeHandler

	result := h.snapshotForClient(source)

	if result.Participants[0].ConnectionStatus != "DISCONNECTED" {
		t.Fatal("presence overlay failed")
	}

	if source.Participants[0].ConnectionStatus != "CONNECTED" {
		t.Fatal("shared snapshot mutated")
	}
}
