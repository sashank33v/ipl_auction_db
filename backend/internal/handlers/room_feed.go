package handlers

import (
	"context"
	"errors"
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"log"
	"sync"
	"time"

	"github.com/sashank33v/ipl_auction_db/backend/internal/outbox"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

const feedReplayLimit = 100

type feedPull func(
	context.Context, *int64, bool,
) (*repository.LiveSnapshot, []repository.AuctionEvent, error)

type feedView struct {
	version  uint64
	started  time.Time
	snapshot *repository.LiveSnapshot
	history  []repository.AuctionEvent
	err      error
}

type roomFeed struct {
	ctx    context.Context
	cancel context.CancelFunc
	pull   feedPull

	mu        sync.Mutex
	view      feedView
	changed   chan struct{}
	listeners map[chan struct{}]struct{}

	force chan struct{}
	done  chan struct{}
}

func newRoomFeed(parent context.Context, pull feedPull) *roomFeed {
	ctx, cancel := context.WithCancel(parent)

	return &roomFeed{
		ctx:       ctx,
		cancel:    cancel,
		pull:      pull,
		changed:   make(chan struct{}),
		listeners: make(map[chan struct{}]struct{}),
		force:     make(chan struct{}, 1),
		done:      make(chan struct{}),
	}
}

func signalFeed(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (f *roomFeed) current() (feedView, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.view, f.changed
}

func (f *roomFeed) publish(v feedView) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.view = v

	close(f.changed)
	f.changed = make(chan struct{})

	// Notification channels are bounded. Slow sockets never block
	// the room feed or other subscribers.
	var queued, coalesced uint64
	for ch := range f.listeners {
		select {
		case ch <- struct{}{}:
			queued++
		default:
			coalesced++
		}
	}
	observability.ObserveFeedFanout(queued, coalesced)
}

// Explicit refresh waits for a read that started after the request.
func (f *roomFeed) fresh(ctx context.Context) (_ feedView, obsErr error) {
	obsStart := time.Now()
	defer func() { observability.ObserveFeedFresh(obsStart, obsErr != nil) }()
	requested := time.Now()

	signalFeed(f.force)

	for {
		if err := ctx.Err(); err != nil {
			return feedView{}, err
		}

		v, changed := f.current()

		if v.version != 0 && !v.started.Before(requested) {
			return v, v.err
		}

		select {
		case <-ctx.Done():
			return feedView{}, ctx.Err()
		case <-f.done:
			return feedView{}, context.Canceled
		case <-changed:
		}
	}
}

func nextFeedView(
	previous feedView,
	snapshot *repository.LiveSnapshot,
	events []repository.AuctionEvent,
	started time.Time,
	err error,
) feedView {
	v := feedView{
		version:  previous.version + 1,
		started:  started,
		snapshot: snapshot,
		err:      err,
	}

	if err != nil {
		v.snapshot = nil
		return v
	}

	if snapshot == nil {
		v.err = errors.New("missing room snapshot")
		return v
	}

	if previous.snapshot == nil {
		return v
	}

	oldSeq := previous.snapshot.Sequence
	newSeq := snapshot.Sequence

	if newSeq < oldSeq {
		v.snapshot = nil
		v.err = errors.New("room sequence moved backwards")
		return v
	}

	if newSeq == oldSeq {
		v.history = previous.history
		return v
	}

	if !repository.ContiguousEvents(events, oldSeq, newSeq) {
		// Oversized or incomplete replay: authoritative snapshot.
		return v
	}

	// Never mutate data already published to another goroutine.
	history := append(
		[]repository.AuctionEvent(nil),
		previous.history...,
	)

	history = append(history, events...)

	if len(history) > feedReplayLimit {
		history = append(
			[]repository.AuctionEvent(nil),
			history[len(history)-feedReplayLimit:]...,
		)
	}

	v.history = history

	return v
}

func replayAfter(v feedView, cursor int64) []repository.AuctionEvent {
	if v.snapshot == nil || cursor < 0 {
		return nil
	}

	delta := v.snapshot.Sequence - cursor

	if delta <= 0 || delta > int64(len(v.history)) {
		return nil
	}

	events := v.history[len(v.history)-int(delta):]

	if !repository.ContiguousEvents(
		events, cursor, v.snapshot.Sequence,
	) {
		return nil
	}

	return events
}

func (f *roomFeed) run(hub *outbox.Hub, auctionID string) {
	observability.FeedLifecycle(1)
	defer observability.FeedLifecycle(-1)
	var pulls, snapshots, failures uint64

	defer func() {
		log.Printf(
			"room feed stopped auction=%s pulls=%d snapshots=%d errors=%d",
			auctionID, pulls, snapshots, failures,
		)
		close(f.done)
	}()

	var wake <-chan struct{}

	if hub != nil {
		var unsubscribe func()
		wake, unsubscribe = hub.Subscribe(auctionID)
		defer unsubscribe()
	}

	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()

	var lastFull time.Time

	for {
		force := false

		select {
		case <-f.ctx.Done():
			return
		case <-f.force:
			force = true
		case <-wake:
		case <-poll.C:
		}

		if f.ctx.Err() != nil {
			return
		}

		if time.Since(lastFull) >= 2*time.Second {
			force = true
		}

		previous, _ := f.current()

		var after *int64

		if previous.snapshot != nil {
			seq := previous.snapshot.Sequence
			after = &seq
		}

		started := time.Now()

		query, cancel := context.WithTimeout(
			f.ctx, 3*time.Second,
		)

		pulls++

		snapshot, events, err := f.pull(query, after, force)
		cancel()
		observability.ObserveFeedPull(started, snapshot != nil, err != nil || (force && snapshot == nil))

		if f.ctx.Err() != nil {
			return
		}

		if err == nil && snapshot == nil && !force {
			continue
		}

		next := nextFeedView(
			previous, snapshot, events, started, err,
		)

		if next.err != nil {
			failures++
		} else {
			snapshots++
			lastFull = time.Now()
		}

		f.publish(next)
	}
}

func (h *RealtimeHandler) subscribeRoom(
	auctionID string,
) (*roomFeed, <-chan struct{}, func()) {
	h.feedMu.Lock()

	if h.feeds == nil {
		h.feeds = make(map[string]*roomFeed)
	}

	f := h.feeds[auctionID]

	if f == nil {
		f = newRoomFeed(
			h.ctx,
			func(
				ctx context.Context,
				after *int64,
				force bool,
			) (*repository.LiveSnapshot, []repository.AuctionEvent, error) {
				return h.repo.PullRoom(
					ctx, auctionID, after, force,
				)
			},
		)

		h.feeds[auctionID] = f

		go f.run(h.outboxHub, auctionID)
	}

	ch := make(chan struct{}, 1)

	f.mu.Lock()
	f.listeners[ch] = struct{}{}
	f.mu.Unlock()

	h.feedMu.Unlock()

	signalFeed(f.force)

	var once sync.Once

	release := func() {
		once.Do(func() {
			h.feedMu.Lock()

			f.mu.Lock()
			delete(f.listeners, ch)
			empty := len(f.listeners) == 0
			f.mu.Unlock()

			if empty {
				delete(h.feeds, auctionID)
				f.cancel()
			} else {
				// Refresh remaining clients after disconnect.
				signalFeed(f.force)
			}

			h.feedMu.Unlock()

			if empty {
				<-f.done
			}
		})
	}

	return f, ch, release
}

func (h *RealtimeHandler) snapshotForClient(
	source *repository.LiveSnapshot,
) *repository.LiveSnapshot {
	snapshot := *source

	// Presence is socket-local mutable data. Copy before overlay.
	if source.Participants != nil {
		snapshot.Participants = append(
			make([]repository.RoomParticipant, 0, len(source.Participants)),
			source.Participants...,
		)
	}

	h.applyPresence(snapshot.Participants)

	return &snapshot
}
