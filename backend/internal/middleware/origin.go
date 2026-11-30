package middleware

import (
	"net/http"
	"strings"
)

func WriteOrigin(frontendURL string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			origins := r.Header.Values("Origin")

			allowed := len(origins) == 1 &&
				frontendURL != "" &&
				origins[0] == frontendURL

			nonBrowser := len(origins) == 0 &&
				!strings.EqualFold(
					r.Header.Get("Sec-Fetch-Site"), "cross-site")

			if !allowed && !nonBrowser {
				http.Error(w, "Untrusted request origin", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
