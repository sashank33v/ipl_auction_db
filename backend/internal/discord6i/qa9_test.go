package discord6i

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A slow request holds the REST serialization gate. Cancelled waiters must
// return before it completes and must never reach the network.
func TestP9CancelledRESTWaiters(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	defer close(release)
	c := NewClient("fake")
	c.base = srv.URL
	first := make(chan error, 1)
	go func() { first <- c.json(context.Background(), "GET", "/first", nil, nil) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first request did not start")
	}
	var wg sync.WaitGroup
	for i := 0; i < 128; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
			defer cancel()
			if err := c.json(ctx, "GET", "/queued", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("cancelled waiter: %v", err)
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled waiters stuck behind request")
	}
	if calls.Load() != 1 {
		t.Fatal("cancelled waiter reached Discord")
	}
}
func TestP9DurationMetrics(t *testing.T) {
	var last, max atomic.Uint64
	for i := 1; i <= 100; i++ {
		observeDuration(&last, &max, time.Duration(i)*time.Millisecond)
	}
	observeDuration(&last, &max, 7*time.Millisecond)
	if last.Load() != 7 || max.Load() != 100 {
		t.Fatal("invalid duration observations")
	}
}
func BenchmarkP9ACL10Members(b *testing.B) {
	members := []string{"100000000000000101", "100000000000000102", "100000000000000103", "100000000000000104", "100000000000000105", "100000000000000106", "100000000000000107", "100000000000000108", "100000000000000109", "100000000000000110"}
	all, sl := p7Channels(members, false)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, members, false); err != nil {
			b.Fatal(err)
		}
	}
}
