package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthoritativeTimingRulesNeverCallCloud(t *testing.T) {
	for _, cloudConsent := range []bool{false, true} {
		s := testService()
		cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("Timing question reached cloud")
			w.WriteHeader(500)
		}))
		s.providers = []provider{{"gemini", "test", "key", cloud.URL}, {"groq", "test", "key", cloud.URL}}
		for _, q := range []string{"Explain why managing the auction timer matters in ARENA.", "auction timer", "How does Smart Skip work?"} {
			code, out, _ := request(s, ask{Question: q, Cloud: cloudConsent}, "", s.origin)
			if code != 200 || out.Source != "local" || out.Context != "rules" {
				t.Fatalf("%d %+v", code, out)
			}
			for _, fact := range []string{"15 seconds from player reveal", "7 seconds", "does not guarantee a purchase", "UNSOLD", "not a pause or time extension"} {
				if !strings.Contains(out.Answer, fact) {
					t.Fatalf("missing %q in %q", fact, out.Answer)
				}
			}
		}
		cloud.Close()
	}
}

func TestTimingRuleDoesNotBypassRoomAuthorization(t *testing.T) {
	s := testService()
	code, _, _ := request(s, ask{Question: "auction timer", Room: rid, Cloud: true}, "", s.origin)
	if code != 403 {
		t.Fatal(code)
	}
	if timingRuleAnswer("Explain auction bidding etiquette") != "" {
		t.Fatal("generic advice incorrectly routed")
	}
}
