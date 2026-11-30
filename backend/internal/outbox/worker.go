package outbox

import (
	"context"
	"log"
	"time"
)

const MaxAttempts = 5

// RetryDelay returns the delay after a failed attempt (1, 2, 4, 8 seconds).
// The fifth failure is terminal; its delay is not used.
func RetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > MaxAttempts {
		attempt = MaxAttempts
	}
	return time.Second * time.Duration(1<<(attempt-1))
}

// Store claims and resolves one committed row atomically. A failed publication
// must persist retry/terminal state, while a database error must roll back.
type Store interface {
	ProcessNext(context.Context, Publisher) (bool, error)
}

// Run drains bounded batches. A DB failure backs off before a new query; it
// cannot be durably counted if the database itself cannot commit.
func Run(ctx context.Context, store Store, publish Publisher) {
	for ctx.Err() == nil {
		delay := 100 * time.Millisecond
		for i := 0; i < 32 && ctx.Err() == nil; i++ {
			step, cancel := context.WithTimeout(ctx, 3*time.Second)
			worked, err := store.ProcessNext(step, publish)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("outbox dispatch transaction failed: %v", err)
				}
				delay = time.Second
				break
			}
			if !worked {
				break
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
