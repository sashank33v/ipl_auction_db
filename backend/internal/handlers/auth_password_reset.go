package handlers

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type authMailer struct{ host, port, user, password, from, mode string }

func loadAuthMailer() *authMailer {
	m := &authMailer{os.Getenv("ARENA_SMTP_HOST"), os.Getenv("ARENA_SMTP_PORT"), os.Getenv("ARENA_SMTP_USER"), os.Getenv("ARENA_SMTP_PASSWORD"), os.Getenv("ARENA_SMTP_FROM"), os.Getenv("ARENA_SMTP_TLS")}
	port, e := strconv.Atoi(m.port)
	if e != nil || port < 1 || port > 65535 || m.host == "" || strings.ContainsAny(m.host, "/\r\n \t") || m.user == "" || m.password == "" || !authEmail(m.from) || (m.mode != "starttls" && m.mode != "implicit") {
		return nil
	}
	return m
}

// SMTP is server-only and requires certificate-validated TLS before AUTH or mail.
func (m *authMailer) send(ctx context.Context, to, link string) error {
	if !authEmail(to) || strings.ContainsAny(link, "\r\n") {
		return errInvalidCredential
	}
	d := &net.Dialer{Timeout: 8 * time.Second}
	addr := net.JoinHostPort(m.host, m.port)
	conn, e := d.DialContext(ctx, "tcp", addr)
	if e != nil {
		return e
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	rawConn := conn
	stop := context.AfterFunc(ctx, func() { _ = rawConn.Close() })
	defer stop()
	config := &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}
	if m.mode == "implicit" {
		tc := tls.Client(conn, config)
		if e = tc.HandshakeContext(ctx); e != nil {
			return e
		}
		conn = tc
	}
	c, e := smtp.NewClient(conn, m.host)
	if e != nil {
		return e
	}
	defer c.Close()
	if m.mode == "starttls" {
		ok, _ := c.Extension("STARTTLS")
		if !ok {
			return errors.New("SMTP TLS unavailable")
		}
		if e = c.StartTLS(config); e != nil {
			return e
		}
	}
	if _, ok := c.TLSConnectionState(); !ok {
		return errors.New("SMTP TLS required")
	}
	if e = c.Auth(smtp.PlainAuth("", m.user, m.password, m.host)); e != nil {
		return e
	}
	if e = c.Mail(m.from); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: ARENA password reset\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nA password reset was requested for your ARENA account.\r\n\r\nOpen this link within 15 minutes (one-time use):\r\n%s\r\n\r\nIf you did not request this, ignore this email.\r\n", m.from, to, link)
	if _, e = w.Write([]byte(msg)); e != nil {
		_ = w.Close()
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	return c.Quit()
}
func (a *authExtras) mailWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case email := <-a.jobs:
			c, cancel := context.WithTimeout(ctx, 25*time.Second)
			if e := a.issueReset(c, email); e != nil {
				log.Print("ARENA password reset delivery unavailable")
			}
			cancel()
		}
	}
}
func (a *authExtras) issueReset(ctx context.Context, email string) error {
	raw, e := authRandom()
	if e != nil {
		return e
	}
	var target string
	e = authTx(ctx, a.db, func(tx pgx.Tx) error {
		var id string
		var sent int
		var recent bool
		if e := tx.QueryRow(ctx, `SELECT id::text,email FROM users WHERE lower(email)=lower($1) AND NOT is_admin FOR UPDATE`, email).Scan(&id, &target); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT count(*),coalesce(bool_or(created_at>now()-interval '1 minute'),false) FROM arena_auth_reset WHERE user_id=$1 AND created_at>now()-interval '1 hour'`, id).Scan(&sent, &recent); e != nil {
			return e
		}
		if recent || sent >= 3 {
			return errAuthConflict
		}
		_, e := tx.Exec(ctx, `INSERT INTO arena_auth_reset(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '15 minutes')`, authDigest(raw), id)
		return e
	})
	if errors.Is(e, pgx.ErrNoRows) || errors.Is(e, errAuthConflict) {
		return nil
	}
	if e != nil {
		return e
	}
	// A fragment stays out of the HTTP request URL and reverse-proxy access logs.
	// Older links remain valid until any one reset succeeds; repeated requests don't
	// invalidate another user's existing link (avoid reset-link denial of service).
	_, _ = a.db.Exec(ctx, `DELETE FROM arena_auth_reset WHERE created_at<now()-interval '1 day'`)
	return a.mail.send(ctx, target, a.origin+"/#arena-reset="+raw)
}
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	if a.mail == nil {
		authError(w, 503, "Password email reset is not configured")
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if decodeAuthRequest(w, r, &req) != nil {
		authError(w, 400, "Invalid request")
		return
	}
	email := strings.TrimSpace(req.Email)
	// Same asynchronous, bounded response regardless of whether this account exists.
	if authEmail(email) {
		select {
		case a.jobs <- email:
		default:
			log.Print("ARENA reset queue full")
		}
	}
	authJSON(w, 202, map[string]string{"message": "If an account matches, a reset link will be sent. Check your inbox and spam folder."})
}
func updatePasswordTx(ctx context.Context, tx pgx.Tx, id, hash string) error {
	if _, e := tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, id, hash); e != nil {
		return e
	}
	if _, e := tx.Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, id); e != nil {
		return e
	}
	// Keep used rows for rate limiting; invalidate all issued reset links atomically.
	_, e := tx.Exec(ctx, `UPDATE arena_auth_reset SET used_at=now() WHERE user_id=$1 AND used_at IS NULL`, id)
	return e
}
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	if a.mail == nil {
		authError(w, 503, "Password email reset is not configured")
		return
	}
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if decodeAuthRequest(w, r, &req) != nil || !authToken(req.Token) || !authPassword(req.Password) {
		authError(w, 400, "Invalid reset request or password (8–72 bytes required)")
		return
	}
	ctx := r.Context()
	digest := authDigest(req.Token)
	var id string
	// Avoid expensive hashing for random nonexistent tokens.
	if e := a.db.QueryRow(ctx, `SELECT user_id::text FROM arena_auth_reset WHERE token_hash=$1 AND used_at IS NULL AND expires_at>now()`, digest).Scan(&id); e != nil {
		authError(w, 400, "Reset link invalid or expired")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if e != nil {
		authError(w, 503, "Password reset unavailable")
		return
	}
	e = authTx(ctx, a.db, func(tx pgx.Tx) error {
		var current, owner string
		if e := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1 AND NOT is_admin FOR UPDATE`, id).Scan(&current); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT user_id::text FROM arena_auth_reset WHERE token_hash=$1 AND user_id=$2 AND used_at IS NULL AND expires_at>now() FOR UPDATE`, digest, id).Scan(&owner); e != nil {
			return e
		}
		return updatePasswordTx(ctx, tx, id, string(hash))
	})
	if errors.Is(e, pgx.ErrNoRows) {
		authError(w, 400, "Reset link invalid or expired")
		return
	}
	if e != nil {
		authError(w, 503, "Password reset unavailable")
		return
	}
	h.authCookie(w, r, sessionCookieName, "", -1)
	authJSON(w, 200, map[string]string{"message": "Password updated. Sign in again."})
}
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	var req struct {
		Current  string `json:"current_password"`
		Password string `json:"password"`
	}
	if decodeAuthRequest(w, r, &req) != nil || len(req.Current) < 1 || len(req.Current) > 72 || !authPassword(req.Password) {
		authError(w, 400, "Enter current password and a new password (8–72 bytes)")
		return
	}
	id, session, e := h.currentAuth(r)
	if e != nil {
		authError(w, 401, "Sign in again")
		return
	}
	// Compare outside the user lock, then verify the hash has not changed in the transaction.
	user, e := h.userService.GetUserByID(r.Context(), id)
	if e != nil || user == nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Current)) != nil {
		authError(w, 403, "Current password is incorrect")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if e != nil {
		authError(w, 503, "Password change unavailable")
		return
	}
	ctx := r.Context()
	e = authTx(ctx, a.db, func(tx pgx.Tx) error {
		var current string
		if e := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&current); e != nil {
			return e
		}
		if !authEqual(current, user.PasswordHash) || !authSessionValid(ctx, tx, id, session) {
			return errInvalidCredential
		}
		return updatePasswordTx(ctx, tx, id, string(hash))
	})
	if errors.Is(e, errInvalidCredential) {
		authError(w, 401, "Session or password changed. Sign in again.")
		return
	}
	if e != nil {
		authError(w, 503, "Password change unavailable")
		return
	}
	h.authCookie(w, r, sessionCookieName, "", -1)
	authJSON(w, 200, map[string]string{"message": "Password changed. Sign in again on every device."})
}
