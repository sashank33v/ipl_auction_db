package handlers_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Run only on an isolated local server with disposable DB and four distinct test accounts.
// Creates a new room; leaves it paused, or reports its ID for manual cleanup.
func TestLiveConcurrency6E(t *testing.T) {
	base := strings.TrimRight(os.Getenv("IPL_6E_LIVE_BASE"), "/")
	if base == "" {
		t.Skip("set IPL_6E_LIVE_BASE for disposable live smoke")
	}
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "http" || u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("require local HTTP base URL")
	}
	if os.Getenv("IPL_6E_ALLOW_FIXTURES") != "1" {
		t.Fatal("explicit IPL_6E_ALLOW_FIXTURES=1 required")
	}
	dir := os.Getenv("IPL_6E_LIVE_COOKIE_DIR")
	if dir == "" {
		t.Fatal("set IPL_6E_LIVE_COOKIE_DIR to cookie jars from the disposable server")
	}
	names := []string{"host", "agent1", "agent2", "agent3"}
	cookies := make([]string, 4)
	seen := map[string]bool{}
	for i, n := range names {
		raw, e := os.ReadFile(filepath.Join(dir, n+".cookie"))
		if e != nil {
			t.Fatal(e)
		}
		for _, l := range strings.Split(string(raw), "\n") {
			fields := strings.Split(strings.TrimSuffix(l, "\r"), "\t")
			if len(fields) == 7 && fields[5] == "ipl_session" {
				cookies[i] = fields[6]
			}
		}
		if cookies[i] == "" || seen[cookies[i]] {
			t.Fatal("missing or duplicate participant cookie")
		}
		seen[cookies[i]] = true
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	request := func(i int, method, path string, body any) (int, []byte, error) {
		var data []byte
		if body != nil {
			var e error
			data, e = json.Marshal(body)
			if e != nil {
				return 0, nil, e
			}
		}
		r, e := http.NewRequest(method, base+path, bytes.NewReader(data))
		if e != nil {
			return 0, nil, e
		}
		r.AddCookie(&http.Cookie{Name: "ipl_session", Value: cookies[i]})
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		resp, e := client.Do(r)
		if e != nil {
			return 0, nil, e
		}
		defer resp.Body.Close()
		data, e = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return resp.StatusCode, data, e
	}
	must := func(i int, method, path string, body any, want int, dst any) {
		t.Helper()
		status, data, e := request(i, method, path, body)
		if e != nil || status != want {
			t.Fatalf("%s %s %s: status=%d want=%d err=%v body=%.300s", names[i], method, path, status, want, e, data)
		}
		if dst != nil {
			if e = json.Unmarshal(data, dst); e != nil {
				t.Fatal(e)
			}
		}
	}
	var room struct {
		Room struct {
			ID   string `json:"id"`
			Code string `json:"room_code"`
		} `json:"room"`
	}
	must(0, "POST", "/rooms/", map[string]any{"name": fmt.Sprintf("6E live %d", time.Now().UnixNano()), "max_participants": 4}, 201, &room)
	rid := room.Room.ID
	t.Logf("disposable room=%s", rid)
	for i, code := range []string{"CSK", "MI", "RCB", "SRH"} {
		must(i, "POST", "/rooms/join", map[string]string{"room_code": room.Room.Code}, 200, nil)
		must(i, "POST", "/teams/", map[string]string{"room_id": rid, "franchise_code": code}, 201, nil)
	}
	var a struct {
		ID string `json:"id"`
	}
	must(0, "POST", "/rooms/"+rid+"/auction", nil, 201, &a)
	aid := a.ID
	if aid == "" {
		t.Fatal("missing auction ID")
	}
	t.Logf("disposable auction=%s", aid)
	path := "/auctions/" + aid
	type snapshot struct {
		Sequence int64 `json:"sequence"`
		Auction  struct {
			Status  string  `json:"status"`
			Current *string `json:"current_player_id"`
			Bid     *string `json:"current_bid"`
		} `json:"auction"`
		CurrentRoomPlayer *struct {
			ID    string `json:"id"`
			Price string `json:"base_price"`
		} `json:"current_room_player"`
		Participants []struct {
			Status string `json:"connection_status"`
		} `json:"participants"`
	}
	type envelope struct {
		Type     string          `json:"type"`
		Room     string          `json:"room_id"`
		Auction  string          `json:"auction_id"`
		Event    string          `json:"event_id"`
		Sequence *int64          `json:"sequence"`
		Payload  json.RawMessage `json:"payload"`
	}
	type observer struct {
		conn      *websocket.Conn
		mu        sync.Mutex
		last      int64
		first     bool
		snap      snapshot
		events    map[string]bool
		bidEvents int
		results   int
		errs      []string
		done      chan struct{}
	}
	wsURL := "ws://" + u.Host + "/ws/auctions/" + aid
	connect := func(i int) *observer {
		t.Helper()
		h := http.Header{}
		h.Set("Cookie", "ipl_session="+cookies[i])
		d := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		c, resp, e := d.Dial(wsURL, h)
		if e != nil {
			if resp != nil {
				resp.Body.Close()
			}
			t.Fatalf("WS %s: %v", names[i], e)
		}
		o := &observer{conn: c, events: map[string]bool{}, done: make(chan struct{})}
		go func() {
			defer close(o.done)
			for {
				var m envelope
				if e := c.ReadJSON(&m); e != nil {
					return
				}
				o.mu.Lock()
				if m.Room != rid || m.Auction != aid {
					o.errs = append(o.errs, "cross-room envelope")
				}
				if !o.first && m.Type != "AUCTION_STATE" {
					o.errs = append(o.errs, "first message not snapshot")
				}
				o.first = true
				if m.Sequence != nil {
					if *m.Sequence < o.last {
						o.errs = append(o.errs, "sequence regression")
					}
					o.last = *m.Sequence
				}
				if m.Event != "" {
					if o.events[m.Event] {
						o.errs = append(o.errs, "duplicate durable event")
					}
					o.events[m.Event] = true
					if m.Type == "BID_ACCEPTED" {
						o.bidEvents++
					}
				}
				if m.Type == "BID_RESULT" {
					o.results++
				}
				if m.Type == "AUCTION_STATE" {
					var s snapshot
					if e := json.Unmarshal(m.Payload, &s); e != nil {
						o.errs = append(o.errs, e.Error())
					} else {
						o.snap = s
						if m.Sequence == nil || s.Sequence != *m.Sequence {
							o.errs = append(o.errs, "snapshot sequence mismatch")
						}
					}
				}
				o.mu.Unlock()
			}
		}()
		return o
	}
	wait := func(label string, o *observer, ok func(*observer) bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			o.mu.Lock()
			good := ok(o)
			errs := append([]string(nil), o.errs...)
			o.mu.Unlock()
			if len(errs) > 0 {
				t.Fatalf("%s: %v", label, errs)
			}
			if good {
				return
			}
			select {
			case <-o.done:
				t.Fatalf("%s: socket closed", label)
			case <-ctx.Done():
				t.Fatalf("timeout: %s", label)
			case <-tick.C:
			}
		}
	}
	obs := make([]*observer, 4)
	started := false
	defer func() {
		if started && obs[0] != nil {
			status, _, e := request(0, "POST", path+"/pause", nil)
			t.Logf("cleanup pause status=%d err=%v; room=%s auction=%s", status, e, rid, aid)
			if e != nil || status != 200 {
				t.Errorf("could not pause disposable auction; stop test server and inspect auction %s", aid)
			}
		}
		for _, o := range obs {
			if o != nil {
				o.conn.Close()
				<-o.done
			}
		}
	}()
	for i := range obs {
		obs[i] = connect(i)
		wait("initial snapshot", obs[i], func(o *observer) bool { return o.first })
	}
	started = true
	must(0, "POST", "/rooms/"+rid+"/auction/start", nil, 200, nil)
	wait("first reveal", obs[0], func(o *observer) bool { return o.snap.CurrentRoomPlayer != nil && o.snap.Auction.Status == "ACTIVE" })
	obs[0].mu.Lock()
	player := obs[0].snap.CurrentRoomPlayer.ID
	price := obs[0].snap.CurrentRoomPlayer.Price
	obs[0].mu.Unlock()
	var raw [16]byte
	if _, e = rand.Read(raw[:]); e != nil {
		t.Fatal(e)
	}
	raw[6] = (raw[6] & 15) | 64
	raw[8] = (raw[8] & 63) | 128
	h := hex.EncodeToString(raw[:])
	reqID := h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
	payload := map[string]string{"room_player_id": player, "bid_amount": price, "request_id": reqID}
	// One WebSocket command and 16 concurrent REST copies using the same authenticated session and request ID.
	if e = obs[0].conn.WriteJSON(map[string]any{"type": "BID_PLACE", "payload": payload}); e != nil {
		t.Fatal(e)
	}
	const n = 16
	type result struct {
		status int
		data   []byte
		err    error
		lat    time.Duration
	}
	ch := make(chan result, n)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for j := 0; j < n; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			start := time.Now()
			s, d, e := request(0, "POST", path+"/bids", payload)
			ch <- result{s, d, e, time.Since(start)}
		}()
	}
	close(gate)
	wg.Wait()
	close(ch)
	var ids string
	var lat []time.Duration
	for r := range ch {
		if r.err != nil || r.status != 200 {
			t.Fatalf("REST retry status=%d err=%v body=%.300s", r.status, r.err, r.data)
		}
		var b struct {
			ID string `json:"id"`
		}
		if e = json.Unmarshal(r.data, &b); e != nil || b.ID == "" {
			t.Fatalf("invalid bid response: %v", e)
		}
		if ids == "" {
			ids = b.ID
		}
		if b.ID != ids {
			t.Fatal("duplicate bid IDs")
		}
		lat = append(lat, r.lat)
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	t.Logf("REST retries=%d p50=%s p95=%s max=%s", n, lat[(n-1)/2], lat[(95*n+99)/100-1], lat[n-1])
	for i, o := range obs {
		wait("bid event and snapshot", o, func(o *observer) bool { return o.bidEvents == 1 && o.snap.Auction.Bid != nil })
		if i == 0 {
			wait("WS bid result", o, func(o *observer) bool { return o.results == 1 })
		}
	}
	// Freeze time before reconnect checks. All four observer connections must stay authenticated.
	must(0, "POST", path+"/pause", nil, 200, nil)
	started = false
	wait("paused snapshot", obs[0], func(o *observer) bool { return o.snap.Auction.Status == "PAUSED" })
	old := obs[1]
	fresh := connect(1)
	obs[1] = fresh
	wait("reconnect snapshot", fresh, func(o *observer) bool { return o.snap.Auction.Status == "PAUSED" && o.snap.Auction.Bid != nil })
	select {
	case <-old.done:
	case <-time.After(5 * time.Second):
		old.conn.Close()
		t.Fatal("replaced socket did not close")
	}
	old.conn.Close()
	fresh.conn.Close()
	<-fresh.done
	// Wait until a REST mutation is rejected by presence (409); invalid payload alone would be 400.
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, _, e := request(1, "POST", path+"/bids", map[string]string{})
		if e != nil {
			t.Fatal(e)
		}
		if status == 409 {
			break
		}
		if status != 400 || time.Now().After(deadline) {
			t.Fatalf("offline REST gate: %d", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Log("PASS mixed REST/WS idempotency, broadcast, snapshot sequence, replacement and offline admission; fixture paused")
}
