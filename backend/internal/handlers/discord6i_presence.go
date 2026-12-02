package handlers

import (
	"crypto/subtle"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var discord6iRoomUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Discord6IPresence exports only the current registry for one room. Disabled
// unless a dedicated secret is configured; direct loopback calls only.
func (h *RealtimeHandler) Discord6IPresence(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("DISCORD_PRESENCE_SECRET")
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if len(secret) < 32 || e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+secret)) != 1 {
		http.NotFound(w, r)
		return
	}
	room := strings.ToLower(chi.URLParam(r, "roomID"))
	if !discord6iRoomUUID.MatchString(room) {
		http.Error(w, "invalid room", 400)
		return
	}
	out := map[string]string{}
	prefix := room + ":"
	h.mu.Lock()
	for k, c := range h.connections {
		if strings.HasPrefix(k, prefix) && c != nil && c.ctx.Err() == nil && !h.closed {
			out[strings.TrimPrefix(k, prefix)] = "CONNECTED"
		}
	}
	h.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
