package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"
)

func authOrigin(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Host != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || (u.Scheme == "http" && u.Hostname() == "localhost"))
}
func validGoogleRedirect(raw, origin string) bool {
	u, e := url.Parse(raw)
	o, _ := url.Parse(origin)
	if e != nil || o == nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/auth/google/callback" || u.Host == "" {
		return false
	}
	if o.Scheme == "https" {
		return u.Scheme == "https" && u.Host == o.Host
	}
	return o.Scheme == "http" && o.Hostname() == "localhost" && u.Scheme == "http" && u.Hostname() == "localhost"
}
func authRandom() (string, error) {
	b := make([]byte, 32)
	_, e := rand.Read(b)
	return hex.EncodeToString(b), e
}
func authDigest(v string) string { x := sha256.Sum256([]byte(v)); return hex.EncodeToString(x[:]) }
func authToken(v string) bool {
	if len(v) != 64 {
		return false
	}
	_, e := hex.DecodeString(v)
	return e == nil
}
func authEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func authPKCE(v string) string {
	x := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(x[:])
}
func authEmail(raw string) bool {
	m, e := mail.ParseAddress(raw)
	return e == nil && m.Address == raw && len(raw) <= 254 && !strings.ContainsAny(raw, "\r\n")
}
func authPassword(v string) bool { return len(v) >= 8 && len(v) <= 72 }
func authUsername(v string) bool {
	return strings.TrimSpace(v) == v && v != "" && utf8.RuneCountInString(v) <= 50 && !strings.ContainsAny(v, "\r\n\x00")
}

type googleClaims struct {
	Email    string `json:"email"`
	Verified bool   `json:"email_verified"`
	HD       string `json:"hd"`
	AZP      string `json:"azp"`
}

func googleEmailAuthoritative(c googleClaims) bool {
	return c.Verified && authEmail(c.Email) && (strings.HasSuffix(strings.ToLower(c.Email), "@gmail.com") || c.HD != "")
}
