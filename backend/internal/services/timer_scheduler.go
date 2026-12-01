package services

import (
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"sync"
)

// No unbounded queue: due rooms that cannot be admitted remain
// persisted as due and are reconsidered on the next timer tick.
type timerScheduler struct {
	mu     sync.Mutex
	limit  int
	active map[string]struct{}
	wg     sync.WaitGroup
}

func newTimerScheduler(limit int) *timerScheduler {
	return &timerScheduler{
		limit:  limit,
		active: make(map[string]struct{}),
	}
}

func (s *timerScheduler) submit(id string, job func()) bool {
	s.mu.Lock()

	_, exists := s.active[id]
	if exists || len(s.active) >= s.limit {
		observability.ObserveTimerAdmission(exists, !exists)
		s.mu.Unlock()
		return false
	}

	s.active[id] = struct{}{}
	s.wg.Add(1)
	observability.ObserveTimerAdmission(false, false)

	s.mu.Unlock()

	go func() {
		defer s.wg.Done()

		defer func() {
			s.mu.Lock()
			delete(s.active, id)
			s.mu.Unlock()
		}()

		job()
	}()

	return true
}

func (s *timerScheduler) wait() {
	s.wg.Wait()
}
