package handlers

import (
	"embed"
	"net/http"
	"time"

	"github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

//go:embed adminui/index.html adminui/app.js adminui/styles.css
var adminAnalyticsUI embed.FS

type AdminAnalyticsHandler struct {
	service *services.AdminAnalyticsService
}

func NewAdminAnalyticsHandler(
	service *services.AdminAnalyticsService,
) *AdminAnalyticsHandler {
	return &AdminAnalyticsHandler{service: service}
}

func analyticsHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (h *AdminAnalyticsHandler) Overview(
	w http.ResponseWriter, r *http.Request,
) {
	analyticsHeaders(w)

	q := r.URL.Query()
	for key, values := range q {
		if (key != "days" && key != "from" && key != "to") ||
			len(values) != 1 {
			http.Error(w, "Invalid analytics filters", 400)
			return
		}
	}

	period, err := services.ParseAnalyticsRange(
		q.Get("days"), q.Get("from"), q.Get("to"), time.Now(),
	)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	result, err := h.service.Overview(r.Context(), period)
	if err != nil {
		http.Error(w, "Analytics temporarily unavailable", 503)
		return
	}

	writeJSON(w, 200, result)
}

func (h *AdminAnalyticsHandler) Live(
	w http.ResponseWriter, r *http.Request,
) {
	analyticsHeaders(w)

	result, err := h.service.Live(r.Context())
	if err != nil {
		http.Error(w, "Live analytics temporarily unavailable", 503)
		return
	}

	writeJSON(w, 200, result)
}

func (h *AdminAnalyticsHandler) Heartbeat(
	w http.ResponseWriter, r *http.Request,
) {
	analyticsHeaders(w)

	user, ok := middleware.UserIDFromContext(r.Context())
	if !ok || user == "" {
		http.Error(w, "Authentication required", 401)
		return
	}

	// Identity is obtained from the authenticated session.
	// No client-supplied user ID or activity count is accepted.
	if err := h.service.Heartbeat(r.Context(), user); err != nil {
		http.Error(w, "Activity tracking unavailable", 503)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func serveAdminAsset(
	w http.ResponseWriter, name, contentType string,
) {
	analyticsHeaders(w)

	body, err := adminAnalyticsUI.ReadFile("adminui/" + name)
	if err != nil {
		http.Error(w, "Admin page unavailable", 500)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'none'; script-src 'self'; style-src 'self'; "+
			"connect-src 'self'; img-src 'self' data:; "+
			"base-uri 'none'; frame-ancestors 'none'; form-action 'none'",
	)

	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func (h *AdminAnalyticsHandler) Page(
	w http.ResponseWriter, r *http.Request,
) {
	serveAdminAsset(w, "index.html", "text/html; charset=utf-8")
}

func (h *AdminAnalyticsHandler) Script(
	w http.ResponseWriter, r *http.Request,
) {
	serveAdminAsset(w, "app.js", "application/javascript; charset=utf-8")
}

func (h *AdminAnalyticsHandler) Styles(
	w http.ResponseWriter, r *http.Request,
) {
	serveAdminAsset(w, "styles.css", "text/css; charset=utf-8")
}
