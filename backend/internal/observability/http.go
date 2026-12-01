package observability

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type capture struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

func (w *capture) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *capture) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == 101) {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *capture) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(p)
}

// Chi's HTTP/1 response wrapper requires ReaderFrom along with Hijacker and
// Flusher. Preserve it so nested middleware cannot silently break upgrades.
type writerOnly struct{ io.Writer }

func (w *capture) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = 200
	}
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, r)
}
func (w *capture) FlushError() error {
	if w.status == 0 {
		w.status = 200
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *capture) Flush() { _ = w.FlushError() }

type hijacker struct{ *capture }

func (w hijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, b, err := w.ResponseWriter.(http.Hijacker).Hijack()
	if err == nil && !w.hijacked {
		w.hijacked = true
		metrics.Lock()
		metrics.wsHijacks++
		metrics.wsActive++
		metrics.Unlock()
	}
	return c, b, err
}

// HTTP accepts the router's registered template resolver. Never supply URL.Path as a label.
// REST response time excludes long-lived WS sessions. Hijack counts transport acquisition,
// not authentication/handshake success or application-level presence.
func HTTP(route func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !enabled.Load() {
				next.ServeHTTP(w, r)
				return
			}
			t := time.Now()
			c := &capture{ResponseWriter: w}
			var wrapped http.ResponseWriter = c
			if _, ok := w.(http.Hijacker); ok {
				wrapped = hijacker{c}
			}
			isWS := strings.HasPrefix(r.URL.Path, "/ws/")
			defer func() {
				if c.hijacked {
					metrics.Lock()
					metrics.wsActive--
					metrics.wsSessions = add(metrics.wsSessions, elapsed(t))
					metrics.Unlock()
					return
				}
				if isWS {
					metrics.Lock()
					metrics.wsRejected++
					metrics.Unlock()
				}
				pattern := "unmatched"
				if route != nil {
					if p := route(r); p != "" && len(p) <= 256 {
						pattern = p
					}
				}
				status := c.status
				if status == 0 {
					status = 200
				}
				recordHTTP(key{methodLabel(r.Method), pattern, statusLabel(status)}, t)
			}()
			next.ServeHTTP(wrapped, r)
		})
	}
}
