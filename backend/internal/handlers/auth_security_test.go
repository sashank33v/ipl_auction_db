package handlers

import (
	"strings"
	"testing"
)

func TestF116SecurityHelpers(t *testing.T) {
	a, e := authRandom()
	if e != nil || !authToken(a) {
		t.Fatal("invalid generated token")
	}
	b, e := authRandom()
	if e != nil || a == b || authDigest(a) == a || authEqual(a, b) {
		t.Fatal("invalid token separation")
	}
	if !authEqual(a, a) || authToken("bad") || len(authDigest(a)) != 64 {
		t.Fatal("invalid token validation")
	}
	if got := authPKCE("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("wrong PKCE %s", got)
	}
	if !authPassword("password1") || authPassword("1234567") || authPassword(strings.Repeat("😀", 19)) {
		t.Fatal("password byte limits")
	}
	if !authUsername("Arena fan") || authUsername(" ") || authUsername("bad\nname") || authUsername(strings.Repeat("x", 51)) {
		t.Fatal("username limits")
	}
	if !authEmail("a@example.com") || authEmail("Name <a@example.com>") || authEmail("a@example.com\r\nBcc: b@example.com") {
		t.Fatal("email validation")
	}
}
func TestF116Redirects(t *testing.T) {
	local := "http://localhost:3000"
	prod := "https://arena.example"
	if !authOrigin(local) || !authOrigin(prod) || !validGoogleRedirect("http://localhost:8888/auth/google/callback", local) || !validGoogleRedirect(prod+"/auth/google/callback", prod) {
		t.Fatal("valid origins rejected")
	}
	for _, v := range []string{"http://arena.example", "https://arena.example/path", "https://user@arena.example", "https://arena.example?q=x"} {
		if authOrigin(v) {
			t.Fatalf("accepted %s", v)
		}
	}
	for _, v := range []string{"https://other.example/auth/google/callback", prod + "/wrong", prod + "/auth/google/callback?x=1", "http://arena.example/auth/google/callback"} {
		if validGoogleRedirect(v, prod) {
			t.Fatalf("accepted %s", v)
		}
	}
}
func TestF116GoogleEmailTrust(t *testing.T) {
	if !googleEmailAuthoritative(googleClaims{Email: "a@gmail.com", Verified: true}) || !googleEmailAuthoritative(googleClaims{Email: "a@example.com", Verified: true, HD: "example.com"}) {
		t.Fatal("valid authoritative email rejected")
	}
	if googleEmailAuthoritative(googleClaims{Email: "a@gmail.com"}) || googleEmailAuthoritative(googleClaims{Email: "a@example.com", Verified: true}) {
		t.Fatal("unverified or third party mail accepted")
	}
}
