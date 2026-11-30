package middleware

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type rateEntry struct {
	count   int
	expires time.Time
}

func AuthRateLimit(limit int, window time.Duration) func(http.Handler) http.Handler {
	var mu sync.Mutex
	entries := make(map[string]rateEntry)
	var nextCleanup time.Time

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Do not trust client-supplied forwarding headers.
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = "unknown"
			}

			now := time.Now()

			mu.Lock()

			if !now.Before(nextCleanup) {
				for key, entry := range entries {
					if !now.Before(entry.expires) {
						delete(entries, key)
					}
				}
				nextCleanup = now.Add(window)
			}

			entry, exists := entries[ip]

			if !exists && len(entries) >= 4096 {
				mu.Unlock()
				w.Header().Set("Retry-After",
					strconv.Itoa(int(math.Ceil(window.Seconds()))))
				http.Error(w, "Too many requests", 429)
				return
			}

			if !exists || !now.Before(entry.expires) {
				entry = rateEntry{expires: now.Add(window)}
			}

			if entry.count >= limit {
				retry := int(math.Ceil(entry.expires.Sub(now).Seconds()))
				mu.Unlock()
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				http.Error(w, "Too many requests", 429)
				return
			}

			entry.count++
			entries[ip] = entry
			mu.Unlock()

			next.ServeHTTP(w, r)
		})
	}
}
