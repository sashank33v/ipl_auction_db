package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"os"
)

// Only opt in when core is inaccessible from the public network and the
// trusted gateway overwrites X-Arena-Client-IP with a single validated address.
// All processes sharing the gateway network namespace are trusted components.
func arenaRateLimitIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || peer.Zone() != "" {
		return "unknown"
	}
	peer = peer.Unmap()
	if os.Getenv("ARENA_TRUST_LOOPBACK_PROXY") == "true" && peer.IsLoopback() {
		values := r.Header.Values("X-Arena-Client-IP")
		if len(values) == 1 {
			addr, err := netip.ParseAddr(values[0])
			if err == nil && addr.Zone() == "" {
				return addr.Unmap().String()
			}
		}
	}
	return peer.String()
}
