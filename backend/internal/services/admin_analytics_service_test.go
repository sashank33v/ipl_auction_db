package services

import (
	"testing"
	"time"
)

func TestAdminAnalyticsDateRange(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	r, err := ParseAnalyticsRange("7", "", "", now)
	if err != nil {
		t.Fatal(err)
	}

	if r.StartDate != "2026-11-26" ||
		r.EndDate != "2026-12-02" ||
		r.Until.Sub(r.From) != 7*24*time.Hour {
		t.Fatalf("unexpected period: %+v", r)
	}

	r, err = ParseAnalyticsRange(
		"", "2026-12-02", "2026-12-02", now,
	)
	if err != nil || r.Until.Sub(r.From) != 24*time.Hour {
		t.Fatalf("single day failed: %+v %v", r, err)
	}
}

func TestAdminAnalyticsInvalidRanges(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	cases := [][3]string{
		{"0", "", ""},
		{"91", "", ""},
		{"invalid", "", ""},
		{"", "2026-12-03", "2026-12-03"},
		{"", "2026-12-02", "2026-12-01"},
		{"", "2026-10-01", ""},
		{"7", "2026-12-01", "2026-12-02"},
		{"", "2026-01-01", "2026-12-02"},
	}

	for _, c := range cases {
		if _, err := ParseAnalyticsRange(c[0], c[1], c[2], now); err == nil {
			t.Fatalf("accepted invalid range: %v", c)
		}
	}
}
