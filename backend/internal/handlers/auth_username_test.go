package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsernameChangeAccess(t *testing.T) {
	h := &AuthHandler{}
	call := func(origin string) int {
		r := httptest.NewRequest("POST", "/auth/username/change", strings.NewReader(`{"username":"new-name"}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ChangeUsername(w, r)
		return w.Code
	}
	if got := call("http://localhost:3000"); got != 503 {
		t.Fatalf("disabled status %d", got)
	}
	h.extras = &authExtras{ready: true, origin: "http://localhost:3000"}
	if got := call("https://other.example"); got != 403 {
		t.Fatalf("cross-origin status %d", got)
	}
	if got := call("http://localhost:3000"); got != 401 {
		t.Fatalf("guest status %d", got)
	}
}
