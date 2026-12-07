package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountFranchiseAndFollowup(t *testing.T) {
	s := testService()
	core := fakeCore(t, true, false)
	defer core.Close()
	s.core = core.URL
	for _, v := range []struct {
		q            ask
		cookie, want string
	}{
		{ask{Question: "What is the username of the account logged in this account", Cloud: true}, "session123", "secret-name"},
		{ask{Question: "what all the ipl franchiese are there in these game", Cloud: true}, "", "Gujarat Titans (GT)"},
		{ask{Question: "tell me the names of franchise", Cloud: true}, "", "Royal Challengers Bengaluru (RCB)"},
		{ask{Question: "tell me the names", History: []message{{"user", "which franchises are there in ARENA?"}}, Cloud: true}, "", "Chennai Super Kings (CSK)"},
	} {
		s.cap = &capper{maxMinute: 30, maxDay: 100}
		code, r, _ := request(s, v.q, v.cookie, s.origin)
		if code != 200 || r.Source != "local" || !strings.Contains(r.Answer, v.want) {
			t.Fatalf("%d %+v", code, r)
		}
	}
}
func TestNoActionsEvenWithHostCookie(t *testing.T) {
	s := testService()
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("action must not reach core or cloud") }))
	defer core.Close()
	s.core = core.URL
	s.providers = []provider{{"groq", "test", "key", core.URL}}
	for _, q := range []string{"Pause the auction pool for me", "Start the auction", "Restart my auction", "Increase the player's bid amount", "Create a room", "Delete my room", "Stop auction", "Please place a bid for me", "Can you change my purse?", "Resume the auction"} {
		s.cap = &capper{maxMinute: 30, maxDay: 100}
		code, r, _ := request(s, ask{Question: q, Room: rid, Cloud: true}, "session123", s.origin)
		if code != 200 || !strings.Contains(r.Answer, "read-only") {
			t.Fatalf("%q: %d %+v", q, code, r)
		}
	}
	for _, p := range []string{"/auctions/" + rid + "/pause", "/rooms/" + rid + "/auction/start", "/rooms/", "/auth/logout", "/admin/players/", "/players/?x=y", "/rooms/" + rid + "/teams/../auction"} {
		if allowedCorePath(p) || s.get(context.Background(), "ipl_session=session123", p, &struct{}{}) == nil {
			t.Fatalf("accepted %s", p)
		}
	}
}
func TestShortlistFitAndReserve(t *testing.T) {
	ov := 7
	f := facts{Own: "MI", Count: 17, Overseas: &ov, Purse: "8.00", Complete: true, PoolReady: true, Pool: []scoutPlayer{
		{Name: "Travis Head", Country: "Australia", Role: "batter", Cap: "Capped", Overseas: true, Price: 200, Profile: profiles["travis head|australia"]},
		{Name: "Rajat Patidar", Country: "India", Role: "batter", Cap: "Capped", Price: 200, Profile: profiles["rajat patidar|india"]},
		{Name: "Unknown Style", Country: "India", Role: "batter", Cap: "Capped", Price: 20},
		{Name: "Too Expensive", Country: "India", Role: "batter", Cap: "Capped", Price: 1000, Profile: profile{[]string{"explosive"}, "test"}},
	}}
	q := "I think my batting lineup lacks some explosive and experienced batters so suggest some best batters according to my requirement"
	if !wantsNames(q) {
		t.Fatal("intent not recognized")
	}
	out := shortlist(q, f)
	for _, v := range []string{"Travis Head", "Rajat Patidar", "historical"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(v)) {
			t.Fatal(out)
		}
	}
	for _, v := range []string{"Unknown Style", "Too Expensive"} {
		if strings.Contains(out, v) {
			t.Fatal(out)
		}
	}
	ov = 8
	if strings.Contains(shortlist(q, f), "Travis Head") {
		t.Fatal("overseas cap bypass")
	}
	f.Count = 25
	if !strings.Contains(shortlist(q, f), "full") {
		t.Fatal("full squad bypass")
	}
	f.Count = 17
	f.PoolReady = false
	if strings.Contains(shortlist(q, f), "Rajat Patidar") {
		t.Fatal("phase bypass")
	}
	if r, ok := reserve([]scoutPlayer{{Price: 20, Overseas: true}, {Price: 50}, {Price: 100}}, 2, 0, -1); !ok || r != 150 {
		t.Fatal(r, ok)
	}
}
func TestRoleOnlyAnalysisAndNames(t *testing.T) {
	ov := 7
	f := facts{Own: "MI", Count: 16, Overseas: &ov, Purse: "24.00", Complete: true, PoolReady: true, Owned: []scoutPlayer{{Name: "Travis Head", Role: "batter"}}, Pool: []scoutPlayer{{Name: "Rajat Patidar", Role: "batter", Price: 200}, {Name: "Keeper", Role: "wicketkeeper", Price: 20}}}
	q := "See my current squad, what kind of player am I lacking to make a perfect squad?"
	if wantsNames(q) || !wantsPlan(q) {
		t.Fatal("wrong intent")
	}
	out := plan(q, f)
	if strings.Contains(out, "Travis Head") || strings.Contains(out, "Rajat Patidar") || !strings.Contains(out, "wicketkeeper") || !strings.Contains(out, "24.00") {
		t.Fatal(out)
	}
	follow := resolveQuestion(ask{Question: "tell me the names", History: []message{{"user", q}}})
	if !wantsNames(follow) {
		t.Fatal(follow)
	}
}
func TestPurchasedExclusionFromCore(t *testing.T) {
	s := testService()
	core := fakeCore(t, true, false)
	defer core.Close()
	s.core = core.URL
	f, e := s.context(context.Background(), "ipl_session=session123", rid, "recommend players")
	if e != nil || len(f.Pool) != 1 || f.Pool[0].Name != "Three" || len(f.Owned) != 1 || f.Owned[0].Name != "One" {
		t.Fatalf("%+v %v", f, e)
	}
}
