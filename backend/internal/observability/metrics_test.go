package observability

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func reset() {
	realtime.Lock()
	realtime.h = make(map[realtimeKey]histogram)
	realtime.c = make(map[realtimeKey]uint64)
	realtime.active = 0
	realtime.Unlock()
	metrics = registry{http: make(map[key]histogram), actor: make(map[string]histogram), timer: make(map[string]histogram)}
}
func TestHistogram(t *testing.T) {
	h := add(add(histogram{}, .004), .2)
	if h.n != 2 || h.counts[0] != 0 || h.counts[1] != 1 || h.counts[8] != 2 {
		t.Fatalf("bad histogram: %+v", h)
	}
}
func scrape(t *testing.T) string {
	t.Helper()
	w := httptest.NewRecorder()
	serveMetrics(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	return w.Body.String()
}
func TestRESTBoundedLabelsAndDisabled(t *testing.T) {
	reset()
	enabled.Store(true)
	defer enabled.Store(false)
	h := HTTP(func(*http.Request) string { return "/auctions/{id}/bids" })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(409); _, _ = w.Write([]byte("conflict")) }))
	for i := 0; i < 20; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", fmt.Sprintf("/auctions/private-id-%d/bids?secret=ABC", i), nil))
		if w.Code != 409 || w.Body.String() != "conflict" {
			t.Fatal("response changed")
		}
	}
	out := scrape(t)
	if !strings.Contains(out, `arena_http_request_duration_seconds_count{method="POST",route="/auctions/{id}/bids",status="409"} 20`) || strings.Contains(out, "private-id") || strings.Contains(out, "secret") {
		t.Fatal("unexpected series or sensitive values")
	}
	enabled.Store(false)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/auctions/last/bids", nil))
	if !strings.Contains(scrape(t), `arena_http_request_duration_seconds_count{method="POST",route="/auctions/{id}/bids",status="409"} 20`) {
		t.Fatal("disabled recording")
	}
}
func TestHijackPreservedAndExcludedFromREST(t *testing.T) {
	reset()
	enabled.Store(true)
	defer enabled.Store(false)
	done := make(chan struct{})
	h := HTTP(func(*http.Request) string { return "/ws/auctions/{id}" })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("lost hijack")
			return
		}
		c, b, e := hj.Hijack()
		if e != nil {
			t.Error(e)
			return
		}
		defer c.Close()
		b.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		b.Flush()
		if !strings.Contains(scrape(t), "arena_ws_active 1\n") {
			t.Error("active gauge not set")
		}
	}))
	s := httptest.NewServer(h)
	defer s.Close()
	c, e := net.Dial("tcp", s.Listener.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprint(c, "GET /ws/auctions/private HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	line, e := bufio.NewReader(c).ReadString('\n')
	if e != nil || !strings.Contains(line, "101") {
		t.Fatal(line, e)
	}
	<-done
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		o := scrape(t)
		if strings.Contains(o, "arena_ws_active 0\n") && strings.Contains(o, "arena_ws_hijacks_total 1\n") {
			if strings.Contains(o, `route="/ws/auctions/{id}"`) {
				t.Fatal("session counted as REST")
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("session did not close")
}
func TestConcurrentActorTimerScrape(t *testing.T) {
	reset()
	enabled.Store(true)
	defer enabled.Store(false)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				a := BeginActor()
				EndActor(a, j%2 == 0, j%2 == 0)
				b := BeginTimer()
				EndTimer(b, true, false)
				ObserveFeedPull(time.Now(), true, false)
				ObserveFeedFresh(time.Now(), false)
				ObserveSocketAuth(time.Now(), true, false)
				ObserveFeedFanout(2, 1)
				ObserveTimerAdmission(false, false)
				w := httptest.NewRecorder()
				serveMetrics(w, httptest.NewRequest("GET", "/metrics", nil))
				if w.Code != 200 {
					t.Error(w.Code)
				}
			}
		}()
	}
	wg.Wait()
	o := scrape(t)
	for _, want := range []string{"arena_actor_commands_inflight 0\n", "arena_timer_advances_inflight 0\n", "arena_feed_notifications_total{outcome=\"coalesced\"} 200", "arena_feed_pull_duration_seconds_count{outcome=\"snapshot\"} 200", "arena_socket_authorization_duration_seconds_count{outcome=\"allowed\"} 200", "arena_timer_admission_total{outcome=\"accepted\"} 200"} {
		if !strings.Contains(o, want) {
			t.Error(want)
		}
	}
}
func TestLoopbackAndCollection(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := strings.Split(l.Addr().String(), ":")[1]
	l.Close()
	t.Setenv("ARENA_REQUEST_LOG", "")
	t.Setenv("ARENA_OBSERVABILITY", "1")
	t.Setenv("ARENA_METRICS_PORT", port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start(ctx, func(context.Context) ([]sample, error) { return []sample{{"arena_test_gauge", 42, "gauge"}}, nil })
	defer enabled.Store(false)
	cl := http.Client{Timeout: time.Second}
	until := time.Now().Add(2 * time.Second)
	for time.Now().Before(until) {
		r, e := cl.Get("http://127.0.0.1:" + port + "/metrics")
		if e == nil {
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if strings.Contains(string(b), "arena_test_gauge 42\n") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("collection missing")
}
