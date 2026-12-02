package discord6i

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

type API struct {
	Cfg     Config
	Store   Store
	Discord *Client
}

func reply(w http.ResponseWriter, n int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(n)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, n int, msg string) { reply(w, n, map[string]string{"error": msg}) }
func (a API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /discord/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if a.Store.Pool.Ping(ctx) != nil {
			fail(w, 503, "database unavailable")
			return
		}
		reply(w, 200, map[string]string{"status": "healthy"})
	})
	mux.HandleFunc("POST /discord/oauth/start", a.auth(a.start))
	mux.HandleFunc("GET /discord/oauth/callback", a.auth(a.callback))
	mux.HandleFunc("POST /discord/unlink", a.auth(a.unlink))
	mux.HandleFunc("POST /discord/rooms/{room}/enable", a.auth(a.enable))
	mux.HandleFunc("GET /discord/rooms/{room}", a.auth(a.status))
	mux.HandleFunc("POST /discord/rooms/{room}/members/{user}/{action}", a.auth(a.moderate))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
func (a API) auth(fn func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Header.Get("Origin") != a.Cfg.Origin {
			fail(w, 403, "invalid origin")
			return
		}
		c, e := r.Cookie("ipl_session")
		if e != nil || c.Value == "" {
			fail(w, 401, "authentication required")
			return
		}
		h := hash(c.Value)
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		u, e := a.Store.session(ctx, h)
		if e != nil {
			fail(w, 401, "invalid session")
			return
		}
		fn(w, r.WithContext(ctx), u, h)
	}
}
func (a API) start(w http.ResponseWriter, r *http.Request, u, h string) {
	state, e := a.Store.createState(r.Context(), u, h)
	if e != nil {
		fail(w, 503, "link unavailable")
		return
	}
	v := url.Values{"client_id": {a.Cfg.ClientID}, "redirect_uri": {a.Cfg.Redirect}, "response_type": {"code"}, "scope": {"identify guilds.join"}, "state": {state}, "prompt": {"consent"}}
	reply(w, 200, map[string]string{"authorize_url": "https://discord.com/oauth2/authorize?" + v.Encode()})
}
func (a API) callback(w http.ResponseWriter, r *http.Request, u, h string) {
	q := r.URL.Query()
	state, code := q.Get("state"), q.Get("code")
	if len(state) != 64 || code == "" || len(code) > 2048 || a.Store.consumeState(r.Context(), u, h, state) != nil {
		fail(w, 400, "invalid or expired authorization; restart linking")
		return
	}
	token, e := a.Discord.exchange(r.Context(), a.Cfg, code)
	if e != nil {
		fail(w, 502, "Discord authorization failed")
		return
	}
	id, e := a.Discord.identify(r.Context(), token)
	if e != nil || id.Bot || !snowflake.MatchString(id.ID) {
		fail(w, 502, "Discord identity unavailable")
		return
	}
	ok, e := a.Store.linkAllowed(r.Context(), u, id.ID)
	if e != nil || !ok {
		fail(w, 409, "Discord identity conflicts with a reserved account mapping")
		return
	}
	if e = a.Discord.join(r.Context(), a.Cfg.GuildID, id.ID, token); e != nil {
		fail(w, 502, "Discord server join failed")
		return
	}
	if current, e := a.Store.session(r.Context(), h); e != nil || current != u {
		fail(w, 401, "session expired")
		return
	}
	if e = a.Store.link(r.Context(), u, id.ID); e != nil {
		fail(w, 409, "Discord identity could not be linked")
		return
	}
	reply(w, 200, map[string]string{"status": "linked", "next": "Return to your Arena room and check Discord access."})
}
func (a API) unlink(w http.ResponseWriter, r *http.Request, u, h string) {
	if a.Store.unlink(r.Context(), u) != nil {
		fail(w, 503, "unlink unavailable")
		return
	}
	reply(w, 202, map[string]string{"status": "unlinked", "notice": "Discord permission removal is asynchronous and requires Discord connectivity."})
}
func (a API) enable(w http.ResponseWriter, r *http.Request, u, h string) {
	room := r.PathValue("room")
	if !uuid.MatchString(room) {
		fail(w, 400, "invalid room")
		return
	}
	e := a.Store.enable(r.Context(), u, room, a.Cfg.GuildID)
	switch {
	case errors.Is(e, errForbidden):
		fail(w, 403, "host required")
	case errors.Is(e, errQuota):
		fail(w, 409, e.Error())
	case errors.Is(e, errTerminal):
		fail(w, 409, e.Error())
	case e != nil:
		fail(w, 503, "Discord provisioning unavailable")
	default:
		reply(w, 202, map[string]string{"status": "accepted", "room_id": room})
	}
}
func (a API) status(w http.ResponseWriter, r *http.Request, u, h string) {
	room := r.PathValue("room")
	if !uuid.MatchString(room) {
		fail(w, 400, "invalid room")
		return
	}
	v, e := a.Store.roomStatus(r.Context(), u, room, a.Cfg.GuildID)
	if errors.Is(e, errForbidden) {
		fail(w, 403, "room membership required")
		return
	}
	if e != nil {
		fail(w, 503, "Discord status unavailable")
		return
	}
	reply(w, 200, v)
}

func (a API) moderate(w http.ResponseWriter, r *http.Request, u, h string) {
	room, user, action := r.PathValue("room"), r.PathValue("user"), r.PathValue("action")
	if !uuid.MatchString(room) || !uuid.MatchString(user) || (action != "block" && action != "unblock") {
		fail(w, 400, "invalid moderation request")
		return
	}
	e := a.Store.moderate(r.Context(), u, room, user, action == "block")
	if errors.Is(e, errForbidden) {
		fail(w, 403, "host and target room participant required")
		return
	}
	if e != nil {
		fail(w, 503, "moderation unavailable")
		return
	}
	reply(w, 202, map[string]string{"status": "accepted", "notice": "Discord-only access update pending reconciliation"})
}
