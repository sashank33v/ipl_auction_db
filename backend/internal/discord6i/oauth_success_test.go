package discord6i

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOAuthLinkedPresentation(t *testing.T) {
	for _, tc := range []struct {
		accept string
		html   bool
	}{{"", false}, {"application/json", false}, {"*/*", false}, {"text/html,application/xhtml+xml,*/*;q=0.8", true}, {"text/html;q=0", false}, {"text/html;q=NaN", false}} {
		r := httptest.NewRequest("GET", "/discord/oauth/callback?code=private-test&state=private-state", nil)
		r.Header.Set("Accept", tc.accept)
		w := httptest.NewRecorder()
		oauthLinked(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Vary") != "Accept" {
			t.Fatalf("bad response for %q", tc.accept)
		}
		if strings.Contains(w.Body.String(), "private-test") || strings.Contains(w.Body.String(), "private-state") {
			t.Fatal("callback data leaked")
		}
		if tc.html {
			if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), "Discord account linked") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Fatal("unsafe or missing HTML")
			}
		} else {
			var v map[string]string
			if json.Unmarshal(w.Body.Bytes(), &v) != nil || v["status"] != "linked" {
				t.Fatal("JSON contract changed")
			}
		}
	}
}
