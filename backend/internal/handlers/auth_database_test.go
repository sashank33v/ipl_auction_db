package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
	"golang.org/x/crypto/bcrypt"
)

func TestF116DisabledAndOrigin(t *testing.T) {
	h := &AuthHandler{}
	r := httptest.NewRequest("GET", "/auth/options", nil)
	w := httptest.NewRecorder()
	h.AuthOptions(w, r)
	var v map[string]bool
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v["google"] || v["reset"] || v["change"] {
		t.Fatal("unconfigured features enabled")
	}
	h.extras = &authExtras{ready: true, origin: "http://localhost:3000"}
	r = httptest.NewRequest("POST", "/auth/password/change", strings.NewReader(`{}`))
	r.Header.Set("Origin", "https://other.example")
	w = httptest.NewRecorder()
	h.ChangePassword(w, r)
	if w.Code != 403 {
		t.Fatalf("wrong origin status %d", w.Code)
	}
}

// Explicitly opt-in. Refuses every database except the disposable arena_auth_test.
// Creates a randomized isolated schema, not production tables.
func TestF116Database(t *testing.T) {
	dsn := os.Getenv("ARENA_AUTH_TEST_DSN")
	if dsn == "" {
		t.Skip("set ARENA_AUTH_TEST_DSN to disposable arena_auth_test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal("invalid test DSN")
	}
	if cfg.ConnConfig.Database != "arena_auth_test" {
		t.Fatal("refusing non-test database")
	}
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("test connection failed")
	}
	defer admin.Close()
	var dbname string
	if e = admin.QueryRow(ctx, `SELECT current_database()`).Scan(&dbname); e != nil || dbname != "arena_auth_test" {
		t.Fatal("refusing non-test database")
	}
	rnd, e := authRandom()
	if e != nil {
		t.Fatal(e)
	}
	schema := "f116_" + rnd[:16]
	if _, e = admin.Exec(ctx, "CREATE SCHEMA "+schema); e != nil {
		t.Fatal(e)
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, _ = admin.Exec(c, "DROP SCHEMA "+schema+" CASCADE")
	}()
	cfg = cfg.Copy()
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`CREATE TABLE users(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),username text UNIQUE NOT NULL,email text UNIQUE NOT NULL,password_hash text NOT NULL,is_admin boolean NOT NULL DEFAULT false,created_at timestamptz NOT NULL DEFAULT now()); CREATE TABLE sessions(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),user_id uuid REFERENCES users(id),token_hash text UNIQUE NOT NULL,expires_at timestamptz NOT NULL,revoked_at timestamptz,created_at timestamptz NOT NULL DEFAULT now(),last_used_at timestamptz);`)
	migration, e := os.ReadFile(filepath.Join("..", "..", "auth_migrations", "001_f11_6b.sql"))
	if e != nil {
		t.Fatal(e)
	}
	exec(string(migration))
	h := NewAuthHandler(services.NewUserService(repository.NewUserRepository(pool)), services.NewSessionService(repository.NewSessionRepository(pool)))
	h.extras = &authExtras{db: pool, ready: true, origin: "http://localhost:3000", mail: &authMailer{}, verifier: &oidc.IDTokenVerifier{}}
	oldHash, e := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.DefaultCost)
	if e != nil {
		t.Fatal(e)
	}
	var id string
	if e = pool.QueryRow(ctx, `INSERT INTO users(username,email,password_hash) VALUES('old','old@example.test',$1) RETURNING id::text`, string(oldHash)).Scan(&id); e != nil {
		t.Fatal(e)
	}
	raw, _ := authRandom()
	exec(`INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 day')`, id, authDigest(raw))
	tok, _ := authRandom()
	exec(`INSERT INTO arena_auth_reset(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '15 minutes')`, authDigest(tok), id)
	call := func(handler http.HandlerFunc, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, strings.NewReader(string(b))).WithContext(ctx)
		r.Header.Set("Origin", "http://localhost:3000")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	body := map[string]string{"token": tok, "password": "new-password"}
	if w := call(h.ResetPassword, "/auth/password/reset", body, nil); w.Code != 200 {
		t.Fatalf("reset failed %d", w.Code)
	}
	if w := call(h.ResetPassword, "/auth/password/reset", body, nil); w.Code != 400 {
		t.Fatalf("replay accepted %d", w.Code)
	}
	var revoked bool
	if e = pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM sessions WHERE token_hash=$1`, authDigest(raw)).Scan(&revoked); e != nil || !revoked {
		t.Fatal("session not revoked")
	}
	newRaw, _ := authRandom()
	if e = h.extras.passwordSession(ctx, &repository.User{ID: id, PasswordHash: string(oldHash)}, newRaw); !errors.Is(e, errInvalidCredential) {
		t.Fatal("stale password issued a session")
	}
	var newHash string
	if e = pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1`, id).Scan(&newHash); e != nil || bcrypt.CompareHashAndPassword([]byte(newHash), []byte("new-password")) != nil {
		t.Fatal("password not updated")
	}
	if e = h.extras.passwordSession(ctx, &repository.User{ID: id, PasswordHash: newHash}, newRaw); e != nil {
		t.Fatal("new password session failed")
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: newRaw}
	// Username changes use the session identity, preserve account identity and credentials,
	// and must not allow extra fields or duplicate names. Restore the test name for later tests.
	exec(`INSERT INTO users(username,email,password_hash) VALUES('taken','taken@example.test',$1)`, newHash)
	for _, tc := range []struct {
		body map[string]string
		code int
	}{
		{map[string]string{"username": "taken"}, 409},
		{map[string]string{"username": " "}, 400},
		{map[string]string{"username": strings.Repeat("x", 51)}, 400},
		{map[string]string{"username": "bad\nname"}, 400},
		{map[string]string{"username": "new-name", "is_admin": "true"}, 400},
		{map[string]string{"username": "new-name", "user_id": id}, 400},
		{map[string]string{"username": "new-name"}, 200},
	} {
		if w := call(h.ChangeUsername, "/auth/username/change", tc.body, cookie); w.Code != tc.code {
			t.Fatalf("username change status %d, expected %d", w.Code, tc.code)
		}
	}
	var renamed, keptEmail, keptHash string
	var keptAdmin bool
	if e = pool.QueryRow(ctx, `SELECT username,email,password_hash,is_admin FROM users WHERE id=$1`, id).Scan(&renamed, &keptEmail, &keptHash, &keptAdmin); e != nil || renamed != "new-name" || keptEmail != "old@example.test" || keptHash != newHash || keptAdmin {
		t.Fatal("username change altered account identity or credentials")
	}
	if _, e = h.sessionService.GetSessionByTokenHash(ctx, authDigest(newRaw)); e != nil {
		t.Fatal("username change invalidated session")
	}
	exec(`UPDATE users SET is_admin=true WHERE id=$1`, id)
	if w := call(h.ChangeUsername, "/auth/username/change", map[string]string{"username": "old"}, cookie); w.Code != 200 {
		t.Fatalf("admin username change failed %d", w.Code)
	}
	if e = pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE id=$1`, id).Scan(&keptAdmin); e != nil || !keptAdmin {
		t.Fatal("admin permission changed")
	}
	exec(`UPDATE users SET is_admin=false WHERE id=$1`, id)
	if w := call(h.ChangeUsername, "/auth/username/change", map[string]string{"username": "denied"}, &http.Cookie{Name: sessionCookieName, Value: raw}); w.Code != 401 {
		t.Fatal("revoked session could rename")
	}
	if w := call(h.ChangePassword, "/auth/password/change", map[string]string{"current_password": "wrong", "password": "newer-password"}, cookie); w.Code != 403 {
		t.Fatal("wrong current password accepted")
	}
	if w := call(h.ChangePassword, "/auth/password/change", map[string]string{"current_password": "new-password", "password": "newer-password"}, cookie); w.Code != 200 {
		t.Fatalf("password change failed %d", w.Code)
	}
	pending, _ := authRandom()
	exec(`INSERT INTO arena_auth_google_pending(token_hash,subject,email,expires_at) VALUES($1,'test-google-sub','google@gmail.com',now()+interval '10 minutes')`, authDigest(pending))
	pc := &http.Cookie{Name: pendingCookie, Value: pending}
	if w := call(h.GoogleFinish, "/auth/google/finish", map[string]string{"username": "old"}, pc); w.Code != 409 {
		t.Fatal("duplicate username accepted")
	}
	if w := call(h.GoogleFinish, "/auth/google/finish", map[string]string{"username": "new-google"}, pc); w.Code != 200 {
		t.Fatalf("Google finish failed %d", w.Code)
	}
	if w := call(h.GoogleFinish, "/auth/google/finish", map[string]string{"username": "another"}, pc); w.Code != 400 {
		t.Fatal("pending token replay accepted")
	}
	var count int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM arena_auth_google WHERE subject='test-google-sub'`).Scan(&count); e != nil || count != 1 {
		t.Fatal("Google identity mapping failed")
	}
}
