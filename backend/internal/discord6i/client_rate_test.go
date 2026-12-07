package discord6i

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func Test6IRateHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, header, body string
		min                time.Duration
	}{
		{"header", "75", "not JSON", 75 * time.Second},
		{"fallback", "", "not JSON", 60 * time.Second},
		{"json", "", `{"retry_after":1.25}`, 1250 * time.Millisecond},
		{"max", "75", `{"retry_after":1}`, 75 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				w.WriteHeader(429)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := NewClient("secret")
			c.base = srv.URL
			err := c.json(context.Background(), "GET", "/guilds/123/channels", nil, nil)
			var api *APIError
			if !errors.As(err, &api) || api.Status != 429 || api.Retry < tc.min {
				t.Fatalf("invalid cooldown: %v (%+v)", err, api)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			defer cancel()
			if err = c.json(ctx, "GET", "/guilds/123/channels", nil, nil); err == nil || calls.Load() != 1 {
				t.Fatal("request escaped cooldown")
			}
		})
	}
}
func Test6IRateRemaining(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-After", "2.5")
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c := NewClient("secret")
	c.base = srv.URL
	if e := c.json(context.Background(), "GET", "/guilds/123/channels", nil, nil); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if e := c.json(ctx, "GET", "/guilds/123/channels", nil, nil); e == nil || calls.Load() != 1 {
		t.Fatal("exhausted route was called")
	}
}
