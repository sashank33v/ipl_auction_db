package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "ipl_session"
	sessionDuration   = 30 * 24 * time.Hour
)

var dummyPasswordHash = func() []byte {
	hash, err := bcrypt.GenerateFromPassword(
		[]byte("unused-dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return hash
}()

type AuthHandler struct {
	extras         *authExtras
	secureCookies  bool
	userService    *services.UserService
	sessionService *services.SessionService
}

func NewAuthHandler(
	userService *services.UserService,
	sessionService *services.SessionService,
) *AuthHandler {
	return &AuthHandler{
		userService:    userService,
		sessionService: sessionService,
	}
}

func (h *AuthHandler) SetSecureCookies(enabled bool) {
	h.secureCookies = enabled
}

func decodeAuthRequest(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}

	return strictJSON(body, dst)
}

type RegisterRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Message string `json:"message"`
	User    struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Email    string `json:"email"`
		IsAdmin  bool   `json:"is_admin"`
	} `json:"user"`
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest

	if err := decodeAuthRequest(w, r, &req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)

	if req.Username == "" || req.Email == "" || req.Password == "" {
		http.Error(w, "Username, email and password are required", http.StatusBadRequest)
		return
	}

	address, emailErr := mail.ParseAddress(req.Email)
	if emailErr != nil || address.Address != req.Email ||
		len(req.Email) > 254 ||
		utf8.RuneCountInString(req.Username) > 50 {
		http.Error(w, "Invalid username or email", 400)
		return
	}

	if len(req.Password) > 72 {
		http.Error(w, "Password must not exceed 72 bytes", 400)
		return
	}

	if len(req.Password) < 8 {
		http.Error(w, "Password must contain at least 8 characters", http.StatusBadRequest)
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword(
		[]byte(req.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		http.Error(w, "Failed to process password", http.StatusInternalServerError)
		return
	}

	user := &repository.User{
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: string(passwordHash),
	}

	if err := h.userService.CreateUser(r.Context(), user); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			http.Error(w, "Email or username already exists", http.StatusConflict)
			return
		}

		http.Error(w, "Failed to register user", http.StatusInternalServerError)
		return
	}

	writeAuthResponse(w, http.StatusCreated, "User registered successfully", user)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest

	if err := decodeAuthRequest(w, r, &req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	req.Email = strings.TrimSpace(req.Email)

	if req.Email == "" || req.Password == "" {
		http.Error(w, "Email and password are required", http.StatusBadRequest)
		return
	}

	if len(req.Email) > 254 || len(req.Password) > 72 {
		http.Error(w, "Invalid email or password", 401)
		return
	}

	user, err := h.userService.GetUserByEmail(r.Context(), req.Email)
	if err != nil || user == nil {
		_ = bcrypt.CompareHashAndPassword(
			dummyPasswordHash, []byte(req.Password))
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	if err := bcrypt.CompareHashAndPassword(
		[]byte(user.PasswordHash),
		[]byte(req.Password),
	); err != nil {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	rawToken := hex.EncodeToString(tokenBytes)

	tokenHashBytes := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(tokenHashBytes[:])

	expiresAt := time.Now().Add(sessionDuration)

	session := &repository.Session{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	}

	// The user-row lock coordinates legacy login with password changes/reset.
	var sessionErr error
	if h.extras != nil && h.extras.db != nil {
		sessionErr = h.extras.passwordSession(r.Context(), user, rawToken)
	} else {
		sessionErr = h.sessionService.CreateSession(r.Context(), session)
	}
	if errors.Is(sessionErr, errInvalidCredential) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}
	if sessionErr != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookies || r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		Expires:  expiresAt,
		MaxAge:   int(sessionDuration.Seconds()),
	})

	writeAuthResponse(w, http.StatusOK, "Login successful", user)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)

	if err == nil && cookie.Value != "" {
		hash := sha256.Sum256([]byte(cookie.Value))

		if err := h.sessionService.RevokeByTokenHash(
			r.Context(), hex.EncodeToString(hash[:]),
		); err != nil {
			http.Error(w, "Failed to revoke session", 500)
			return
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookies || r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})

	writeMessage(w, 200, "Logged out successfully")
}

func writeAuthResponse(
	w http.ResponseWriter,
	status int,
	message string,
	user *repository.User,
) {
	var response AuthResponse

	response.Message = message
	response.User.ID = user.ID
	response.User.Username = user.Username
	response.User.Email = user.Email
	response.User.IsAdmin = user.IsAdmin

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}

func writeMessage(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"message": message,
	})
}
