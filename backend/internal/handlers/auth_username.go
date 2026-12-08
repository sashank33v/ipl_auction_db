package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

// ChangeUsername changes only the current authenticated user's display name.
// The existing database uniqueness constraint handles concurrent name claims.
func (h *AuthHandler) ChangeUsername(w http.ResponseWriter, r *http.Request) {
	a, ok := h.extraPost(w, r)
	if !ok {
		return
	}
	id, session, err := h.currentAuth(r)
	if err != nil {
		authError(w, http.StatusUnauthorized, "Sign in again")
		return
	}
	var req map[string]json.RawMessage
	var username string
	if decodeAuthRequest(w, r, &req) != nil || len(req) != 1 || json.Unmarshal(req["username"], &username) != nil {
		authError(w, http.StatusBadRequest, "Send only a username")
		return
	}
	username = strings.TrimSpace(username)
	if !authUsername(username) || strings.ContainsFunc(username, unicode.IsControl) {
		authError(w, http.StatusBadRequest, "Enter a username of 1–50 characters without control characters")
		return
	}
	var user repository.User
	ctx := r.Context()
	err = authTx(ctx, a.db, func(tx pgx.Tx) error {
		// Use the same user-first lock order as password/session operations.
		var locked string
		if e := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&locked); e != nil {
			return e
		}
		// Recheck and lock the session inside this transaction; revoked or expired sessions cannot write.
		if e := tx.QueryRow(ctx, `SELECT id::text FROM sessions WHERE user_id=$1 AND token_hash=$2 AND revoked_at IS NULL AND expires_at>now() FOR UPDATE`, id, session).Scan(&locked); e != nil {
			return e
		}
		return tx.QueryRow(ctx, `UPDATE users SET username=$2 WHERE id=$1 RETURNING id::text,username,email,is_admin`, id, username).Scan(&user.ID, &user.Username, &user.Email, &user.IsAdmin)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		authError(w, http.StatusUnauthorized, "Sign in again")
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		authError(w, http.StatusConflict, "Username is already taken")
		return
	}
	if err != nil {
		authError(w, http.StatusServiceUnavailable, "Username change unavailable")
		return
	}
	authJSON(w, http.StatusOK, map[string]any{"message": "Username updated successfully.", "user": user})
}
