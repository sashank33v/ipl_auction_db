package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

const flowCookie = "arena_google_flow"
const pendingCookie = "arena_google_pending"

var errAuthConflict = errors.New("authentication conflict")
var errInvalidCredential = errors.New("invalid credential")

type authExtras struct {
	db                                 *pgxpool.Pool
	origin, clientID, secret, redirect string
	verifier                           *oidc.IDTokenVerifier
	http                               *http.Client
	ready                              bool
	mail                               *authMailer
	jobs                               chan string
}

// ConfigureAuthExtras preserves the old login and makes new features opt-in.
// Missing credentials or unapplied schema never enable an incomplete OAuth flow.
func (h *AuthHandler) ConfigureAuthExtras(ctx context.Context, db *pgxpool.Pool, origin string) {
	a := &authExtras{db: db, origin: origin, http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	h.extras = a
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := db.QueryRow(c, `SELECT to_regclass('arena_auth_google') IS NOT NULL AND to_regclass('arena_auth_flow') IS NOT NULL AND to_regclass('arena_auth_google_pending') IS NOT NULL AND to_regclass('arena_auth_reset') IS NOT NULL`).Scan(&a.ready)
	if err != nil || !a.ready || !authOrigin(origin) {
		a.ready = false
		log.Print("ARENA auth extras disabled: apply auth migration and verify frontend origin")
		return
	}
	a.clientID = os.Getenv("ARENA_GOOGLE_CLIENT_ID")
	a.secret = os.Getenv("ARENA_GOOGLE_CLIENT_SECRET")
	a.redirect = os.Getenv("ARENA_GOOGLE_REDIRECT_URI")
	if a.clientID != "" && a.secret != "" && validGoogleRedirect(a.redirect, origin) {
		keyCtx := oidc.ClientContext(ctx, a.http)
		a.verifier = oidc.NewVerifier("https://accounts.google.com", oidc.NewRemoteKeySet(keyCtx, "https://www.googleapis.com/oauth2/v3/certs"), &oidc.Config{ClientID: a.clientID, SupportedSigningAlgs: []string{"RS256"}})
	} else {
		log.Print("ARENA Google sign-in disabled: configure OAuth client and callback")
	}
	a.mail = loadAuthMailer()
	if a.mail != nil {
		a.jobs = make(chan string, 64)
		go a.mailWorker(ctx)
	} else {
		log.Print("ARENA password email reset disabled: configure TLS SMTP")
	}
}

func authNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}
func authJSON(w http.ResponseWriter, status int, v any) {
	authNoStore(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func authError(w http.ResponseWriter, status int, msg string) {
	authJSON(w, status, map[string]string{"error": msg})
}
func (h *AuthHandler) AuthOptions(w http.ResponseWriter, r *http.Request) {
	a := h.extras
	ready := a != nil && a.ready
	authJSON(w, 200, map[string]bool{"google": ready && a.verifier != nil, "reset": ready && a.mail != nil, "change": ready, "username": ready})
}
func (h *AuthHandler) extraPost(w http.ResponseWriter, r *http.Request) (*authExtras, bool) {
	authNoStore(w)
	a := h.extras
	if a == nil || !a.ready {
		authError(w, 503, "Authentication feature unavailable")
		return nil, false
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != a.origin {
		authError(w, 403, "Untrusted request origin")
		return nil, false
	}
	return a, true
}
func (h *AuthHandler) authCookie(w http.ResponseWriter, r *http.Request, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: h.secureCookies || r.TLS != nil || (h.extras != nil && strings.HasPrefix(h.extras.origin, "https://")), SameSite: http.SameSiteLaxMode, MaxAge: seconds, Expires: time.Now().Add(time.Duration(seconds) * time.Second)})
}
func cookieValue(r *http.Request, name string) string {
	c, e := r.Cookie(name)
	if e != nil {
		return ""
	}
	return c.Value
}
func (h *AuthHandler) currentAuth(r *http.Request) (string, string, error) {
	raw := cookieValue(r, sessionCookieName)
	if !authToken(raw) {
		return "", "", errInvalidCredential
	}
	hash := authDigest(raw)
	s, e := h.sessionService.GetSessionByTokenHash(r.Context(), hash)
	if e != nil || s == nil {
		return "", "", errInvalidCredential
	}
	return s.UserID, hash, nil
}
func authTx(ctx context.Context, db *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, e := db.Begin(ctx)
	if e != nil {
		return e
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tx.Rollback(c)
	}()
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func authSessionTx(ctx context.Context, tx pgx.Tx, user, raw string) error {
	_, e := tx.Exec(ctx, `INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,$2,$3)`, user, authDigest(raw), time.Now().Add(sessionDuration))
	return e
}
func (h *AuthHandler) extraSessionCookie(w http.ResponseWriter, r *http.Request, raw string) {
	h.authCookie(w, r, sessionCookieName, raw, int(sessionDuration.Seconds()))
}

// Hold the user row lock while issuing a password session so a reset cannot
// revoke old sessions and then allow a previously checked old password to log in.
func (a *authExtras) passwordSession(ctx context.Context, user *repository.User, raw string) error {
	return authTx(ctx, a.db, func(tx pgx.Tx) error {
		var hash string
		if e := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 FOR UPDATE`, user.ID).Scan(&hash); e != nil {
			return e
		}
		if !authEqual(hash, user.PasswordHash) {
			return errInvalidCredential
		}
		return authSessionTx(ctx, tx, user.ID, raw)
	})
}
func authSessionValid(ctx context.Context, tx pgx.Tx, user, hash string) bool {
	var ok bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>now())`, user, hash).Scan(&ok)
	return e == nil && ok
}

func (h *AuthHandler) GoogleStart(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	if a.verifier == nil {
		authError(w, 503, "Google sign-in is not configured")
		return
	}
	var req struct {
		Link     bool   `json:"link"`
		Password string `json:"password"`
	}
	if decodeAuthRequest(w, r, &req) != nil {
		authError(w, 400, "Invalid request")
		return
	}
	var linkUser any
	linkHash := ""
	if req.Link {
		id, hash, e := h.currentAuth(r)
		if e != nil {
			authError(w, 401, "Sign in again")
			return
		}
		user, e := h.userService.GetUserByID(r.Context(), id)
		if e != nil || user == nil || len(req.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
			authError(w, 403, "Current password is incorrect")
			return
		}
		linkUser = id
		linkHash = hash
	}
	state, e1 := authRandom()
	browser, e2 := authRandom()
	nonce, e3 := authRandom()
	verifier, e4 := authRandom()
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		authError(w, 503, "Google sign-in unavailable")
		return
	}
	ctx := r.Context()
	if prior := cookieValue(r, pendingCookie); authToken(prior) {
		_, _ = a.db.Exec(ctx, `DELETE FROM arena_auth_google_pending WHERE token_hash=$1`, authDigest(prior))
		h.authCookie(w, r, pendingCookie, "", -1)
	}
	if prior := cookieValue(r, flowCookie); authToken(prior) {
		_, _ = a.db.Exec(ctx, `DELETE FROM arena_auth_flow WHERE browser_hash=$1`, authDigest(prior))
	}
	_, _ = a.db.Exec(ctx, `DELETE FROM arena_auth_flow WHERE expires_at<=now()`)
	_, err := a.db.Exec(ctx, `INSERT INTO arena_auth_flow(state_hash,browser_hash,nonce,verifier,link_user_id,link_session_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+interval '10 minutes')`, authDigest(state), authDigest(browser), nonce, verifier, linkUser, linkHash)
	if err != nil {
		authError(w, 503, "Google sign-in unavailable")
		return
	}
	h.authCookie(w, r, flowCookie, browser, 600)
	v := url.Values{"client_id": {a.clientID}, "redirect_uri": {a.redirect}, "response_type": {"code"}, "scope": {"openid email profile"}, "state": {state}, "nonce": {nonce}, "code_challenge": {authPKCE(verifier)}, "code_challenge_method": {"S256"}, "prompt": {"select_account"}}
	authJSON(w, 200, map[string]string{"authorize_url": "https://accounts.google.com/o/oauth2/v2/auth?" + v.Encode()})
}

func (a *authExtras) googleExchange(ctx context.Context, code, verifier, nonce string) (string, googleClaims, error) {
	var claims googleClaims
	v := url.Values{"grant_type": {"authorization_code"}, "client_id": {a.clientID}, "client_secret": {a.secret}, "redirect_uri": {a.redirect}, "code": {code}, "code_verifier": {verifier}}
	req, e := http.NewRequestWithContext(ctx, "POST", "https://oauth2.googleapis.com/token", strings.NewReader(v.Encode()))
	if e != nil {
		return "", claims, e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := a.http.Do(req)
	if e != nil {
		return "", claims, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", claims, errInvalidCredential
	}
	var token struct {
		ID string `json:"id_token"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&token) != nil || token.ID == "" {
		return "", claims, errInvalidCredential
	}
	id, e := a.verifier.Verify(ctx, token.ID)
	if e != nil {
		return "", claims, e
	}
	if !authEqual(id.Nonce, nonce) || len(id.Subject) < 1 || len(id.Subject) > 255 || id.Claims(&claims) != nil || !claims.Verified || !authEmail(claims.Email) || (claims.AZP != "" && claims.AZP != a.clientID) {
		return "", claims, errInvalidCredential
	}
	return id.Subject, claims, nil
}
func (a *authExtras) googleRedirect(w http.ResponseWriter, r *http.Request, result string) {
	authNoStore(w)
	http.Redirect(w, r, a.origin+"/#arena-google="+result, http.StatusSeeOther)
}
func (h *AuthHandler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	authNoStore(w)
	a := h.extras
	if a == nil || !a.ready || a.verifier == nil {
		authError(w, 503, "Google sign-in unavailable")
		return
	}
	state, code, browser := r.URL.Query().Get("state"), r.URL.Query().Get("code"), cookieValue(r, flowCookie)
	if !authToken(state) || !authToken(browser) {
		a.googleRedirect(w, r, "failed")
		return
	}
	var nonce, verifier, linkHash, linkUser string
	e := a.db.QueryRow(r.Context(), `DELETE FROM arena_auth_flow WHERE state_hash=$1 AND browser_hash=$2 AND expires_at>now() RETURNING nonce,verifier,coalesce(link_user_id::text,''),link_session_hash`, authDigest(state), authDigest(browser)).Scan(&nonce, &verifier, &linkUser, &linkHash)
	if e != nil {
		a.googleRedirect(w, r, "failed")
		return
	}
	h.authCookie(w, r, flowCookie, "", -1)
	if code == "" || len(code) > 4096 {
		a.googleRedirect(w, r, "failed")
		return
	}
	sub, claims, e := a.googleExchange(r.Context(), code, verifier, nonce)
	if e != nil {
		a.googleRedirect(w, r, "failed")
		return
	}
	ctx := r.Context()
	if linkUser != "" {
		user, hash, e := h.currentAuth(r)
		if e != nil || user != linkUser || !authEqual(hash, linkHash) {
			a.googleRedirect(w, r, "failed")
			return
		}
		e = authTx(ctx, a.db, func(tx pgx.Tx) error {
			var email string
			if e := tx.QueryRow(ctx, `SELECT email FROM users WHERE id=$1 FOR UPDATE`, user).Scan(&email); e != nil {
				return e
			}
			if !strings.EqualFold(email, claims.Email) || !authSessionValid(ctx, tx, user, hash) {
				return errAuthConflict
			}
			_, e := tx.Exec(ctx, `INSERT INTO arena_auth_google(subject,user_id) VALUES($1,$2) ON CONFLICT(subject) DO NOTHING`, sub, user)
			if e != nil {
				return e
			}
			var linked string
			if e = tx.QueryRow(ctx, `SELECT user_id::text FROM arena_auth_google WHERE subject=$1`, sub).Scan(&linked); e != nil || linked != user {
				return errAuthConflict
			}
			return nil
		})
		if e != nil {
			a.googleRedirect(w, r, "conflict")
			return
		}
		a.googleRedirect(w, r, "linked")
		return
	}
	raw, e := authRandom()
	if e != nil {
		a.googleRedirect(w, r, "failed")
		return
	}
	// Existing account lookup is exclusively by Google subject, never by email.
	var user string
	e = authTx(ctx, a.db, func(tx pgx.Tx) error {
		if e := tx.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN arena_auth_google g ON g.user_id=u.id WHERE g.subject=$1 FOR UPDATE OF u`, sub).Scan(&user); e != nil {
			return e
		}
		return authSessionTx(ctx, tx, user, raw)
	})
	if e == nil {
		h.extraSessionCookie(w, r, raw)
		a.googleRedirect(w, r, "success")
		return
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		a.googleRedirect(w, r, "failed")
		return
	}
	if !googleEmailAuthoritative(claims) {
		a.googleRedirect(w, r, "verify-email")
		return
	}
	var exists bool
	if e = a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(email)=lower($1))`, claims.Email).Scan(&exists); e != nil {
		a.googleRedirect(w, r, "failed")
		return
	}
	if exists {
		a.googleRedirect(w, r, "existing")
		return
	}
	_, _ = a.db.Exec(ctx, `DELETE FROM arena_auth_google_pending WHERE expires_at<=now()`)
	_, e = a.db.Exec(ctx, `INSERT INTO arena_auth_google_pending(token_hash,subject,email,expires_at) VALUES($1,$2,$3,now()+interval '10 minutes')`, authDigest(raw), sub, claims.Email)
	if e != nil {
		a.googleRedirect(w, r, "failed")
		return
	}
	h.authCookie(w, r, pendingCookie, raw, 600)
	a.googleRedirect(w, r, "username")
}
func (h *AuthHandler) GoogleFinish(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	if a.verifier == nil {
		authError(w, 503, "Google sign-in unavailable")
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if decodeAuthRequest(w, r, &req) != nil || !authUsername(strings.TrimSpace(req.Username)) {
		authError(w, 400, "Enter a username of 1–50 characters")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	pending := cookieValue(r, pendingCookie)
	if !authToken(pending) {
		authError(w, 400, "Google registration expired; start again")
		return
	}
	randomPassword, e := authRandom()
	if e != nil {
		authError(w, 503, "Registration unavailable")
		return
	}
	passwordHash, e := bcrypt.GenerateFromPassword([]byte(randomPassword), bcrypt.DefaultCost)
	if e != nil {
		authError(w, 503, "Registration unavailable")
		return
	}
	session, e := authRandom()
	if e != nil {
		authError(w, 503, "Registration unavailable")
		return
	}
	e = authTx(r.Context(), a.db, func(tx pgx.Tx) error {
		var sub, email, user string
		ctx := r.Context()
		if e := tx.QueryRow(ctx, `DELETE FROM arena_auth_google_pending WHERE token_hash=$1 AND expires_at>now() RETURNING subject,email`, authDigest(pending)).Scan(&sub, &email); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `INSERT INTO users(username,email,password_hash) VALUES($1,$2,$3) RETURNING id::text`, req.Username, email, string(passwordHash)).Scan(&user); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO arena_auth_google(subject,user_id) VALUES($1,$2)`, sub, user); e != nil {
			return e
		}
		return authSessionTx(ctx, tx, user, session)
	})
	if errors.Is(e, pgx.ErrNoRows) {
		authError(w, 400, "Google registration expired; start again")
		return
	}
	if e != nil {
		authError(w, 409, "Username or account unavailable. Try another username or sign in and link Google.")
		return
	}
	h.authCookie(w, r, pendingCookie, "", -1)
	h.extraSessionCookie(w, r, session)
	authJSON(w, 200, map[string]string{"status": "signed-in"})
}
