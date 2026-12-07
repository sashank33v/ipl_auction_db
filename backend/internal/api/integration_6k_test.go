package api

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/handlers"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func Test6KCombinedAPI(t *testing.T) {
	if os.Getenv("IPL_6K_ALLOW_FIXTURES") != "1" {
		t.Skip("isolated 6K fixture required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg, e := pgxpool.ParseConfig(os.Getenv("IPL_6E_TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal("invalid core config")
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 5432 || !strings.HasPrefix(cfg.ConnConfig.Database, "arenaqa_6k_") || !strings.HasSuffix(cfg.ConnConfig.Database, "_test") {
		t.Fatal("unsafe fixture")
	}
	cfg.MaxConns = 5
	cfg.MinConns = 0
	core, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("core pool")
	}
	defer core.Close()
	p, e := database.OpenAnalytics(ctx, core, os.Getenv("IPL_6K_ANALYTICS_DSN"))
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	u := services.NewUserService(repository.NewUserRepository(core))
	s := services.NewSessionService(repository.NewSessionRepository(core))
	auth := handlers.NewAuthHandler(u, s)
	me := handlers.NewMeHandler(u)
	realtime := handlers.NewRealtimeHandler(ctx, repository.NewRealtimeRepository(core), s, nil, nil, "http://localhost:3000")
	defer realtime.Close()
	a := handlers.NewAdminAnalyticsHandler(services.NewAdminAnalyticsService(repository.NewAdminAnalyticsRepository(p), realtime.AnalyticsPresence))
	makeRouter := func(a *handlers.AdminAnalyticsHandler) http.Handler {
		return NewRouter("http://localhost:3000", auth, me, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, s, u, realtime, a)
	}
	router := makeRouter(a)
	req := func(h http.Handler, method, path string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: expected %d got %d", method, path, want, w.Code)
		}
		return w
	}
	var accounts []*http.Cookie
	for _, name := range []string{"6k-admin", "6k-normal"} {
		email := name + "@example.invalid"
		password := "fixture-only-6k-not-a-real-account"
		req(router, "POST", "/auth/register", map[string]string{"username": name, "email": email, "password": password}, nil, 201)
		if name == "6k-admin" {
			tag, err := core.Exec(ctx, "UPDATE public.users SET is_admin=true WHERE username=$1", name)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal("fixture promotion failed")
			}
		}
		w := req(router, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil, 200)
		var c *http.Cookie
		for _, x := range w.Result().Cookies() {
			if x.Name == "ipl_session" {
				c = x
			}
		}
		if c == nil {
			t.Fatal("missing session")
		}
		accounts = append(accounts, c)
	}
	admin, normal := accounts[0], accounts[1]
	for _, path := range []string{"/admin/analytics", "/admin/analytics/app.js", "/admin/analytics/styles.css", "/admin/analytics/live", "/admin/analytics/overview?days=7"} {
		req(router, "GET", path, nil, nil, 401)
		req(router, "GET", path, nil, normal, 403)
		req(router, "GET", path, nil, admin, 200)
	}
	req(router, "POST", "/activity/heartbeat", nil, nil, 401)
	req(router, "POST", "/activity/heartbeat", nil, normal, 204)
	req(router, "GET", "/admin/analytics/overview?days=91", nil, admin, 400)
	req(makeRouter(nil), "GET", "/admin/analytics", nil, admin, 404)
	// Real Discord store fixtures are created by Test6IStoreIntegration, not by this API test.
	w := req(router, "GET", "/admin/analytics/live", nil, admin, 200)
	var live repository.AnalyticsLive
	if json.Unmarshal(w.Body.Bytes(), &live) != nil || live.Discord == nil || live.PoolMax != 2 {
		t.Fatal("live response missing Discord metrics or pool cap")
	}
	var expected repository.AnalyticsDiscord
	e = core.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.discord6i_links WHERE active),(SELECT count(*) FROM public.discord6i_slots WHERE state='READY'),(SELECT count(*) FROM public.discord6i_slots WHERE state='PROVISIONING'),(SELECT count(*) FROM public.discord6i_slots WHERE state='CLEANING'),(SELECT count(*) FROM public.discord6i_slots WHERE state='ARCHIVED'),(SELECT count(*) FROM public.discord6i_history),(SELECT count(*) FROM public.discord6i_event_queue WHERE delivered_at IS NULL)`).Scan(&expected.ActiveLinks, &expected.ReadySlots, &expected.ProvisioningSlots, &expected.CleaningSlots, &expected.ArchivedSlots, &expected.ArchivedGenerations, &expected.PendingCommentary)
	if e != nil || *live.Discord != expected || expected.ReadySlots+expected.ProvisioningSlots+expected.CleaningSlots+expected.ArchivedSlots == 0 {
		t.Fatalf("Discord aggregate mismatch or empty fixture: %+v", expected)
	}
	for _, query := range []string{"SELECT password_hash FROM public.users LIMIT 1", "SELECT token_hash FROM public.sessions LIMIT 1", "SELECT discord_id FROM public.discord6i_links LIMIT 1", "UPDATE public.rooms SET name=name WHERE false", "DELETE FROM public.discord6i_slots WHERE false"} {
		if _, e = p.Exec(ctx, query); e == nil {
			t.Fatal("restricted role unexpectedly allowed forbidden statement")
		}
	}
	// Authorization must change on the very next request, even with an existing cookie.
	if _, e = core.Exec(ctx, "UPDATE public.users SET is_admin=false WHERE username='6k-admin'"); e != nil {
		t.Fatal("fixture demotion")
	}
	req(router, "GET", "/admin/analytics/live", nil, admin, 403)
	req(router, "POST", "/auth/logout", nil, normal, 200)
	req(router, "POST", "/activity/heartbeat", nil, normal, 401)
	t.Log("PASS: actual auth, ordinary user denial, disabled feature, Discord aggregates, restricted role, demotion and logout")
}
