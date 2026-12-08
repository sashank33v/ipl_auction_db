package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestArenaTrustedProxyIP(t *testing.T) {
	for _, tc := range []struct {
		enabled, peer string
		values        []string
		want          string
	}{
		{"false", "127.0.0.1:1234", []string{"192.0.2.1"}, "127.0.0.1"},
		{"true", "192.0.2.5:1234", []string{"192.0.2.1"}, "192.0.2.5"},
		{"true", "127.0.0.1:1234", []string{"192.0.2.1"}, "192.0.2.1"},
		{"true", "[::1]:1234", []string{"::ffff:192.0.2.1"}, "192.0.2.1"},
		{"true", "127.0.0.1:1234", []string{"192.0.2.1", "192.0.2.2"}, "127.0.0.1"},
		{"true", "127.0.0.1:1234", []string{"192.0.2.1,192.0.2.2"}, "127.0.0.1"},
		{"true", "127.0.0.1:1234", []string{"not-an-ip"}, "127.0.0.1"},
		{"true", "127.0.0.1:1234", []string{"fe80::1%eth0"}, "127.0.0.1"},
	} {
		t.Setenv("ARENA_TRUST_LOOPBACK_PROXY", tc.enabled)
		r := httptest.NewRequest("POST", "/auth/login", nil)
		r.RemoteAddr = tc.peer
		r.Header["X-Arena-Client-Ip"] = tc.values
		r.Header.Set("X-Forwarded-For", "203.0.113.1")
		if got := arenaRateLimitIP(r); got != tc.want {
			t.Fatalf("peer %s got %s want %s", tc.peer, got, tc.want)
		}
	}
}
func TestArenaProxySeparateBuckets(t *testing.T) {
	t.Setenv("ARENA_TRUST_LOOPBACK_PROXY", "true")
	h := AuthRateLimit(1, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for _, tc := range []struct {
		ip   string
		want int
	}{{"192.0.2.1", 200}, {"192.0.2.1", 429}, {"192.0.2.2", 200}} {
		r := httptest.NewRequest("POST", "/auth/login", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Arena-Client-IP", tc.ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("got %d want %d", w.Code, tc.want)
		}
	}
}
