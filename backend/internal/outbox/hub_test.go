package outbox

import (
	"context"
	"sync"
	"testing"
	"time"
)

func receive(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	default:
		t.Fatal("missing wake-up")
	}
}
func empty(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected wake-up")
	default:
	}
}
func TestHubIsolationCoalescingAndUnsubscribe(t *testing.T) {
	h := NewHub()
	a, unsub := h.Subscribe("a")
	b, stopB := h.Subscribe("a")
	defer stopB()
	other, stopOther := h.Subscribe("b")
	defer stopOther()
	n := Notice{"a", "event"}
	for i := 0; i < 100; i++ {
		if err := h.Publish(context.Background(), n); err != nil {
			t.Fatal(err)
		}
	}
	receive(t, a)
	receive(t, b)
	empty(t, a)
	empty(t, b)
	empty(t, other)
	unsub()
	unsub()
	if err := h.Publish(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	empty(t, a)
	receive(t, b)
	if err := h.Publish(context.Background(), Notice{"no-clients", "event"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if h.Publish(ctx, n) == nil {
		t.Fatal("cancelled publication accepted")
	}
	if h.Publish(context.Background(), Notice{}) == nil {
		t.Fatal("invalid notice accepted")
	}
}
func TestHubConcurrent(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, stop := h.Subscribe("a")
				if err := h.Publish(context.Background(), Notice{"a", "event"}); err != nil {
					t.Error(err)
				}
				stop()
			}
		}()
	}
	wg.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subscribers) != 0 {
		t.Fatal("subscription leak")
	}
}
func TestRetryDelay(t *testing.T) {
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second} {
		if got := RetryDelay(i + 1); got != want {
			t.Fatalf("attempt %d: got %v want %v", i+1, got, want)
		}
	}
}

type fakeStore struct{ calls chan struct{} }

func (f fakeStore) ProcessNext(ctx context.Context, p Publisher) (bool, error) {
	select {
	case f.calls <- struct{}{}:
	default:
	}
	return false, nil
}
func TestWorkerStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := fakeStore{make(chan struct{}, 1)}
	done := make(chan struct{})
	go func() { defer close(done); Run(ctx, f, NewHub().Publish) }()
	select {
	case <-f.calls:
	case <-time.After(time.Second):
		t.Fatal("worker did not poll")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
}
