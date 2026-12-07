package api

import (
	"net/http/httptest"
	"testing"

	"github.com/sashank33v/ipl_auction_db/backend/internal/handlers"
)

func TestAdminAnalyticsUnauthenticatedRoutes(t *testing.T) {
	router := NewRouter(
		"http://localhost:3000",
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		&handlers.AdminAnalyticsHandler{},
	)

	cases := [][2]string{
		{"GET", "/admin/analytics"},
		{"GET", "/admin/analytics/overview"},
		{"GET", "/admin/analytics/live"},
		{"GET", "/admin/analytics/app.js"},
		{"GET", "/admin/analytics/styles.css"},
		{"POST", "/activity/heartbeat"},
	}

	for _, c := range cases {
		request := httptest.NewRequest(c[0], c[1], nil)
		response := httptest.NewRecorder()

		router.ServeHTTP(response, request)

		if response.Code != 401 {
			t.Fatalf("%s %s: expected 401, got %d",
				c[0], c[1], response.Code)
		}
	}
}
