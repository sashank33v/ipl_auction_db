package services

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func Test6GTimerScheduler(t *testing.T) {
	scheduler := newTimerScheduler(4)

	gate := make(chan struct{})
	started := make(chan struct{}, 4)

	var completed atomic.Int32

	job := func() {
		started <- struct{}{}
		<-gate
		completed.Add(1)
	}

	for i := 0; i < 4; i++ {
		if !scheduler.submit(fmt.Sprint(i), job) {
			t.Fatal("worker rejected below limit")
		}
	}

	for i := 0; i < 4; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(gate)
			t.Fatal("workers did not execute concurrently")
		}
	}

	if scheduler.submit("0", job) {
		t.Fatal("duplicate room admitted")
	}

	if scheduler.submit("5", job) {
		t.Fatal("worker limit exceeded")
	}

	close(gate)
	scheduler.wait()

	if completed.Load() != 4 {
		t.Fatal("worker completion mismatch")
	}

	if !scheduler.submit("0", func() {}) {
		t.Fatal("completed room could not be rescheduled")
	}

	scheduler.wait()
}
