// Package observability provides opt-in, low-cardinality, process-local telemetry.
// It is not a source of auction state and must never participate in decisions.
package observability

import (
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var enabled atomic.Bool
var buckets = [...]float64{.001, .005, .01, .025, .05, .075, .1, .15, .25, .5, 1, 2.5, 5, 10, 30}

type histogram struct {
	n      uint64
	sum    float64
	counts [len(buckets)]uint64
}
type key struct{ method, route, status string }
type registry struct {
	sync.Mutex
	http                               map[key]histogram
	actor                              map[string]histogram
	timer                              map[string]histogram
	wsSessions                         histogram
	wsHijacks, wsRejected              uint64
	wsActive, actorActive, timerActive int64
}

var metrics = registry{http: make(map[key]histogram), actor: make(map[string]histogram), timer: make(map[string]histogram)}

func add(h histogram, seconds float64) histogram {
	h.n++
	h.sum += seconds
	for i, b := range buckets {
		if seconds <= b {
			h.counts[i]++
		}
	}
	return h
}
func elapsed(t time.Time) float64 { return time.Since(t).Seconds() }
func begin(kind string) time.Time {
	if !enabled.Load() {
		return time.Time{}
	}
	metrics.Lock()
	switch kind {
	case "actor":
		metrics.actorActive++
	case "timer":
		metrics.timerActive++
	}
	metrics.Unlock()
	return time.Now()
}

// BeginActor records an in-flight command call, including time waiting on its actor.
func BeginActor() time.Time { return begin("actor") }
func EndActor(t time.Time, busy, failed bool) {
	if t.IsZero() {
		return
	}
	outcome := "ok"
	if failed {
		outcome = "error"
	}
	if busy {
		outcome = "busy"
	}
	metrics.Lock()
	metrics.actorActive--
	metrics.actor[outcome] = add(metrics.actor[outcome], elapsed(t))
	metrics.Unlock()
}
func BeginTimer() time.Time { return begin("timer") }

// EndTimer measures an Advance invocation, not scheduler deadline lateness.
func EndTimer(t time.Time, transition, failed bool) {
	if t.IsZero() {
		return
	}
	outcome := "noop"
	if transition {
		outcome = "transition"
	}
	if failed {
		outcome = "error"
	}
	metrics.Lock()
	metrics.timerActive--
	metrics.timer[outcome] = add(metrics.timer[outcome], elapsed(t))
	metrics.Unlock()
}

func methodLabel(m string) string {
	switch m {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return m
	}
	return "OTHER"
}
func statusLabel(n int) string {
	if n < 100 || n > 599 {
		return "other"
	}
	return strconv.Itoa(n)
}
func recordHTTP(k key, t time.Time) {
	d := elapsed(t)
	metrics.Lock()
	metrics.http[k] = add(metrics.http[k], d)
	metrics.Unlock()
	enqueueLog(k, d)
}
func esc(s string) string { return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s) }
func labels(parts ...string) string {
	var a []string
	for i := 0; i < len(parts); i += 2 {
		a = append(a, parts[i]+`="`+esc(parts[i+1])+`"`)
	}
	return strings.Join(a, ",")
}
func withLabel(base, extra string) string {
	if base == "" {
		return "{" + extra + "}"
	}
	return "{" + base + "," + extra + "}"
}
func braces(l string) string {
	if l == "" {
		return ""
	}
	return "{" + l + "}"
}
func num(w io.Writer, name, l string, v float64) {
	fmt.Fprintf(w, "%s%s %s\n", name, braces(l), strconv.FormatFloat(v, 'g', -1, 64))
}
func uintMetric(w io.Writer, name, l string, v uint64) {
	fmt.Fprintf(w, "%s%s %d\n", name, braces(l), v)
}
func typ(w io.Writer, name, kind string) { fmt.Fprintf(w, "# TYPE %s %s\n", name, kind) }
func emitHist(w io.Writer, name, l string, h histogram) {
	for i, b := range buckets {
		fmt.Fprintf(w, "%s_bucket%s %d\n", name, withLabel(l, labels("le", strconv.FormatFloat(b, 'g', -1, 64))), h.counts[i])
	}
	fmt.Fprintf(w, "%s_bucket%s %d\n", name, withLabel(l, labels("le", "+Inf")), h.n)
	uintMetric(w, name+"_count", l, h.n)
	num(w, name+"_sum", l, h.sum)
}

type sample struct {
	Name  string
	Value float64
	Kind  string
}
type collector func(context.Context) ([]sample, error)
type collection struct {
	values  []sample
	success bool
	at      time.Time
}

var collected atomic.Pointer[collection]

func serveMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", 405)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	// Copy under the mutex; slow scrape clients never hold the recorder lock.
	metrics.Lock()
	h := make(map[key]histogram, len(metrics.http))
	for k, v := range metrics.http {
		h[k] = v
	}
	copyHist := func(src map[string]histogram) map[string]histogram {
		dst := make(map[string]histogram, len(src))
		for k, v := range src {
			dst[k] = v
		}
		return dst
	}
	a, t := copyHist(metrics.actor), copyHist(metrics.timer)
	active, hi, rejected, ws, aa, ta := metrics.wsActive, metrics.wsHijacks, metrics.wsRejected, metrics.wsSessions, metrics.actorActive, metrics.timerActive
	metrics.Unlock()
	typ(w, "arena_http_request_duration_seconds", "histogram")
	keys := make([]key, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		return a.method+a.route+a.status < b.method+b.route+b.status
	})
	for _, k := range keys {
		emitHist(w, "arena_http_request_duration_seconds", labels("method", k.method, "route", k.route, "status", k.status), h[k])
	}
	for _, v := range []struct {
		name   string
		values map[string]histogram
	}{{"arena_actor_command_duration_seconds", a}, {"arena_timer_advance_duration_seconds", t}} {
		if len(v.values) == 0 {
			continue
		}
		typ(w, v.name, "histogram")
		for k, h := range v.values {
			emitHist(w, v.name, labels("outcome", k), h)
		}
	}
	typ(w, "arena_ws_session_duration_seconds", "histogram")
	emitHist(w, "arena_ws_session_duration_seconds", "", ws)
	for _, v := range []struct {
		n string
		v uint64
	}{{"arena_ws_hijacks_total", hi}, {"arena_ws_non_hijacked_requests_total", rejected}, {"arena_log_dropped_total", logDropped.Load()}} {
		typ(w, v.n, "counter")
		uintMetric(w, v.n, "", v.v)
	}
	emitRealtime(w)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	for _, v := range []sample{{"arena_ws_active", float64(active), "gauge"}, {"arena_actor_commands_inflight", float64(aa), "gauge"}, {"arena_timer_advances_inflight", float64(ta), "gauge"}, {"arena_go_goroutines", float64(runtime.NumGoroutine()), "gauge"}, {"arena_go_heap_alloc_bytes", float64(mem.HeapAlloc), "gauge"}, {"arena_go_sys_bytes", float64(mem.Sys), "gauge"}, {"arena_go_gc_cycles_total", float64(mem.NumGC), "counter"}, {"arena_go_gc_pause_seconds_total", float64(mem.PauseTotalNs) / 1e9, "counter"}} {
		typ(w, v.Name, v.Kind)
		num(w, v.Name, "", v.Value)
	}
	for _, v := range processSamples() {
		typ(w, v.Name, v.Kind)
		num(w, v.Name, "", v.Value)
	}
	if c := collected.Load(); c != nil {
		ok := 0.
		if c.success {
			ok = 1
		}
		typ(w, "arena_db_collection_success", "gauge")
		num(w, "arena_db_collection_success", "", ok)
		if !c.at.IsZero() {
			typ(w, "arena_db_last_success_unixtime", "gauge")
			num(w, "arena_db_last_success_unixtime", "", float64(c.at.Unix()))
		}
		for _, v := range c.values {
			if !math.IsNaN(v.Value) && !math.IsInf(v.Value, 0) {
				typ(w, v.Name, v.Kind)
				num(w, v.Name, "", v.Value)
			}
		}
	}
}

// start binds an independent loopback listener. Failure is visible but does not stop auctions.
func start(ctx context.Context, collect collector) {
	if os.Getenv("ARENA_OBSERVABILITY") != "1" {
		return
	}
	port := os.Getenv("ARENA_METRICS_PORT")
	if port == "" {
		port = "9464"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1024 || n > 65535 {
		log.Print("6H: invalid metrics port; telemetry disabled")
		return
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		log.Print("6H: metrics listener unavailable; telemetry disabled")
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", serveMetrics)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	startLogs(ctx)
	enabled.Store(true)
	log.Printf("6H: metrics http://127.0.0.1:%s/metrics", port)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Print("6H: metrics server stopped unexpectedly")
		}
	}()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if collect != nil {
		go func() {
			tick := time.NewTicker(15 * time.Second)
			defer tick.Stop()
			for {
				if ctx.Err() != nil {
					return
				}
				c, cancel := context.WithTimeout(ctx, 2*time.Second)
				v, err := collect(c)
				cancel()
				if err == nil {
					collected.Store(&collection{v, true, time.Now()})
				} else {
					last := collected.Load()
					var at time.Time
					if last != nil {
						at = last.at
					}
					collected.Store(&collection{nil, false, at})
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
}
