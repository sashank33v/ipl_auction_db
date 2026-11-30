package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthRateLimit(t *testing.T) {
	handler := AuthRateLimit(2, time.Minute)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

	for i, expected := range []int{200, 200, 429, 200} {
		req := httptest.NewRequest("POST", "/auth/login", nil)
		req.RemoteAddr = "192.0.2.1:5000"

		// Forged headers must not bypass rate limiting.
		req.Header.Set("X-Forwarded-For", "192.0.2.100")

		if i == 3 {
			req.RemoteAddr = "192.0.2.2:5000"
		}

		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != expected {
			t.Fatalf("request %d: got %d want %d", i, rr.Code, expected)
		}

		if expected == 429 && rr.Header().Get("Retry-After") == "" {
			t.Fatal("missing Retry-After")
		}
	}
}
