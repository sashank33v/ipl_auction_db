package observability

import (
	"io"
	"sync"
	"time"
)

// No auction/user IDs or payloads: these are process-wide diagnostic metrics.
type realtimeKey struct{ name, outcome string }

var realtime = struct {
	sync.Mutex
	h      map[realtimeKey]histogram
	c      map[realtimeKey]uint64
	active int64
}{h: make(map[realtimeKey]histogram), c: make(map[realtimeKey]uint64)}

func rtObserve(name, outcome string, start time.Time) {
	if !enabled.Load() {
		return
	}
	k := realtimeKey{name, outcome}
	realtime.Lock()
	realtime.h[k] = add(realtime.h[k], elapsed(start))
	realtime.Unlock()
}
func ObserveFeedPull(start time.Time, snapshot, failed bool) {
	outcome := "unchanged"
	if snapshot {
		outcome = "snapshot"
	}
	if failed {
		outcome = "error"
	}
	rtObserve("arena_feed_pull_duration_seconds", outcome, start)
}
func ObserveFeedFresh(start time.Time, failed bool) {
	outcome := "ok"
	if failed {
		outcome = "error"
	}
	rtObserve("arena_feed_fresh_duration_seconds", outcome, start)
}
func ObserveSocketAuth(start time.Time, allowed, failed bool) {
	outcome := "denied"
	if allowed {
		outcome = "allowed"
	}
	if failed {
		outcome = "error"
	}
	rtObserve("arena_socket_authorization_duration_seconds", outcome, start)
}

// Coalesced means a wake was already queued, NOT lost events or failed delivery.
func ObserveFeedFanout(queued, coalesced uint64) {
	if !enabled.Load() {
		return
	}
	realtime.Lock()
	realtime.c[realtimeKey{"arena_feed_notifications_total", "queued"}] += queued
	realtime.c[realtimeKey{"arena_feed_notifications_total", "coalesced"}] += coalesced
	realtime.Unlock()
}
func FeedLifecycle(delta int64) {
	if !enabled.Load() {
		return
	}
	realtime.Lock()
	realtime.active += delta
	realtime.Unlock()
}
func ObserveTimerAdmission(duplicate, saturated bool) {
	if !enabled.Load() {
		return
	}
	outcome := "accepted"
	if saturated {
		outcome = "saturated"
	}
	if duplicate {
		outcome = "duplicate"
	}
	realtime.Lock()
	realtime.c[realtimeKey{"arena_timer_admission_total", outcome}]++
	realtime.Unlock()
}
func emitRealtime(w io.Writer) {
	realtime.Lock()
	h := make(map[realtimeKey]histogram, len(realtime.h))
	for k, v := range realtime.h {
		h[k] = v
	}
	c := make(map[realtimeKey]uint64, len(realtime.c))
	for k, v := range realtime.c {
		c[k] = v
	}
	active := realtime.active
	realtime.Unlock()
	typ(w, "arena_feed_active", "gauge")
	num(w, "arena_feed_active", "", float64(active))
	for _, name := range []string{"arena_feed_pull_duration_seconds", "arena_feed_fresh_duration_seconds", "arena_socket_authorization_duration_seconds"} {
		typ(w, name, "histogram")
		for k, v := range h {
			if k.name == name {
				emitHist(w, name, labels("outcome", k.outcome), v)
			}
		}
	}
	for _, name := range []string{"arena_feed_notifications_total", "arena_timer_admission_total"} {
		typ(w, name, "counter")
		for k, v := range c {
			if k.name == name {
				uintMetric(w, name, labels("outcome", k.outcome), v)
			}
		}
	}
}
