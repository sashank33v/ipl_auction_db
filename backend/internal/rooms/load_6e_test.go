package rooms

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A blocked room must saturate its bounded queue, reject excess work and leave another room responsive.
func Test6EActorBackpressure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m := NewManager(ctx)
	defer m.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	first := make(chan error, 1)
	go func() {
		first <- m.Do(ctx, "saturated", func(ctx context.Context) error {
			close(entered)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	const burst = 96
	var wg sync.WaitGroup
	var ran atomic.Int32
	results := make(chan error, burst)
	for i := 0; i < burst; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- m.Do(ctx, "saturated", func(context.Context) error { ran.Add(1); return nil })
		}()
	}
	// Busy responses prove at least one command was rejected while the blocker holds the actor.
	select {
	case e := <-results:
		if !errors.Is(e, ErrBusy) {
			t.Fatalf("expected ErrBusy, got %v", e)
		}
	case <-ctx.Done():
		t.Fatal("queue never saturated")
	}
	other := make(chan error, 1)
	go func() { other <- m.Do(ctx, "independent", func(context.Context) error { return nil }) }()
	select {
	case e := <-other:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("independent room blocked")
	}
	unblock()
	if e := <-first; e != nil {
		t.Fatal(e)
	}
	wg.Wait()
	close(results)
	ok, busy := 0, 1
	for e := range results {
		if e == nil {
			ok++
		} else if errors.Is(e, ErrBusy) {
			busy++
		} else {
			t.Fatal(e)
		}
	}
	if ok+busy != burst || int(ran.Load()) != ok || busy < 1 {
		t.Fatalf("accepted=%d rejected=%d executed=%d", ok, busy, ran.Load())
	}
	t.Logf("accepted=%d busy=%d; independent room completed", ok, busy)
}

// Actor-only throughput; this benchmark is not an HTTP or database throughput measurement.
func Benchmark6EActor(b *testing.B) {
	for _, n := range []int{1, 4, 10} {
		b.Run(fmt.Sprintf("rooms_%d", n), func(b *testing.B) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			m := NewManager(ctx)
			defer m.Close()
			keys := make([]string, n)
			for i := range keys {
				keys[i] = fmt.Sprint(i)
			}
			var i atomic.Uint64
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					k := keys[i.Add(1)%uint64(n)]
					for {
						e := m.Do(ctx, k, func(context.Context) error { return nil })
						if e == nil {
							break
						}
						if !errors.Is(e, ErrBusy) {
							b.Error(e)
							return
						}
					}
				}
			})
			b.StopTimer()
		})
	}
}
