package discord6i

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type APIError struct {
	Status int
	Retry  time.Duration
}

func (e *APIError) Error() string  { return fmt.Sprintf("discord HTTP %d", e.Status) }
func statusIs(e error, n int) bool { var v *APIError; return errors.As(e, &v) && v.Status == n }

// Serialize all requests for this process; conservative cap plus global 429 cooldown.
// Never automatically retry a mutation with ambiguous completion.
type Client struct {
	base, token string
	http        *http.Client
	gateOnce    sync.Once
	gate        chan struct{}
	next        time.Time
	blocked     map[string]time.Time
	failures    map[string]int
}

func NewClient(token string) *Client {
	return &Client{base: "https://discord.com/api/v10", token: token, http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) call(ctx context.Context, method, path, auth, typ string, body []byte, out any) error {
	c.gateOnce.Do(func() { c.gate = make(chan struct{}, 1) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case c.gate <- struct{}{}:
	}
	defer func() { <-c.gate }()
	if err := ctx.Err(); err != nil {
		return err
	}
	route := method + " " + strings.SplitN(path, "?", 2)[0]
	if c.blocked == nil {
		c.blocked = make(map[string]time.Time)
		c.failures = make(map[string]int)
	}
	until := c.next
	if t := c.blocked[route]; t.After(until) {
		until = t
	}
	if d := time.Until(until); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	c.next = time.Now().Add(220 * time.Millisecond)
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if e != nil {
		return e
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	req.Header.Set("User-Agent", "DiscordBot (https://github.com/sashank33v/ipl_auction_db, 1.0)")
	res, e := c.http.Do(req)
	if e != nil {
		return errors.New("discord transport failed")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if e != nil {
		return errors.New("discord response read failed")
	}
	if res.StatusCode == 429 {
		var v struct {
			Retry float64 `json:"retry_after"`
		}
		_ = json.Unmarshal(raw, &v)
		now := time.Now()
		d := rateSeconds(v.Retry)
		for _, candidate := range []time.Duration{retryHeader(res.Header.Get("Retry-After"), now), retryHeader(res.Header.Get("X-RateLimit-Reset-After"), now)} {
			if candidate > d {
				d = candidate
			}
		}
		if d == 0 {
			// A missing/non-JSON retry hint must not cause rapid retries.
			n := c.failures[route]
			if n > 4 {
				n = 4
			}
			d = 60 * time.Second * time.Duration(1<<n)
		}
		if d < time.Second {
			d = time.Second
		}
		c.failures[route]++
		// Conservative process-wide cooldown on 429; never retry mutations here.
		c.next = now.Add(d + 250*time.Millisecond)
		c.blocked[route] = c.next
		scope := res.Header.Get("X-RateLimit-Scope")
		switch scope {
		case "global", "user", "shared":
		default:
			scope = "unknown"
		}
		log.Printf("discord6i rate limited: %s HTTP=429 scope=%s retry_after=%s", route, scope, d)
		return &APIError{429, d}
	}
	if res.Header.Get("X-RateLimit-Remaining") == "0" {
		now := time.Now()
		d := retryHeader(res.Header.Get("X-RateLimit-Reset-After"), now)
		if d > 0 {
			c.blocked[route] = now.Add(d + 250*time.Millisecond)
		}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		delete(c.failures, route)
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var detail struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(raw, &detail)
		log.Printf("discord6i API failure: %s HTTP=%d code=%d", route, res.StatusCode, detail.Code)
		return &APIError{Status: res.StatusCode}
	}
	if out != nil && len(raw) > 0 {
		if e = json.Unmarshal(raw, out); e != nil {
			return errors.New("discord malformed response")
		}
	}
	return nil
}

// Discord durations are seconds (possibly fractional); Retry-After may also be an HTTP date.
func rateSeconds(n float64) time.Duration {
	if math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 || n >= float64(math.MaxInt64)/float64(time.Second) {
		return 0
	}
	return time.Duration(n * float64(time.Second))
}
func retryHeader(s string, now time.Time) time.Duration {
	if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return rateSeconds(n)
	}
	if t, err := http.ParseTime(s); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}
func (c *Client) json(ctx context.Context, method, path string, v, out any) error {
	var b []byte
	if v != nil {
		var e error
		b, e = json.Marshal(v)
		if e != nil {
			return e
		}
	}
	return c.call(ctx, method, path, "Bot "+c.token, "application/json", b, out)
}

type Identity struct {
	ID  string `json:"id"`
	Bot bool   `json:"bot"`
}

func (c *Client) bot(ctx context.Context) (Identity, error) {
	var v Identity
	e := c.json(ctx, "GET", "/users/@me", nil, &v)
	return v, e
}
func (c *Client) exchange(ctx context.Context, cfg Config, code string) (string, error) {
	v := url.Values{"client_id": {cfg.ClientID}, "client_secret": {cfg.ClientSecret}, "grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {cfg.Redirect}}
	var t struct {
		Token string `json:"access_token"`
	}
	e := c.call(ctx, "POST", "/oauth2/token", "", "application/x-www-form-urlencoded", []byte(v.Encode()), &t)
	if e == nil && t.Token == "" {
		e = errors.New("no OAuth access token")
	}
	return t.Token, e
}
func (c *Client) identify(ctx context.Context, token string) (Identity, error) {
	var v Identity
	e := c.call(ctx, "GET", "/users/@me", "Bearer "+token, "", nil, &v)
	return v, e
}
func (c *Client) join(ctx context.Context, guild, user, token string) error {
	return c.json(ctx, "PUT", "/guilds/"+guild+"/members/"+user, map[string]string{"access_token": token}, nil)
}
