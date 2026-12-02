package discord6i

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var p3Actions = [...]string{"live", "queue", "skip", "own", "compare", "team", "role", "battle", "categories", "records", "category", "spending", "presence"}

type InteractionMetrics struct {
	Action                                                                        [len(p3Actions)]atomic.Uint64
	Ready                                                                         atomic.Bool
	Connections, Received, Deferred, Completed, Denied, Failures, Busy, Duplicate atomic.Uint64
}

func (m *InteractionMetrics) write(w io.Writer) {
	ready := 0
	if m.Ready.Load() {
		ready = 1
	}
	fmt.Fprintf(w, "arena_discord_gateway_ready %d\narena_discord_gateway_connections_total %d\narena_discord_interactions_received_total %d\narena_discord_interactions_deferred_total %d\narena_discord_interactions_completed_total %d\narena_discord_interactions_denied_total %d\narena_discord_interactions_failures_total %d\narena_discord_interactions_busy_total %d\narena_discord_interactions_duplicate_total %d\n", ready, m.Connections.Load(), m.Received.Load(), m.Deferred.Load(), m.Completed.Load(), m.Denied.Load(), m.Failures.Load(), m.Busy.Load(), m.Duplicate.Load())
	for i, action := range p3Actions {
		fmt.Fprintf(w, "arena_discord_interaction_%s_completed_total %d\n", action, m.Action[i].Load())
	}
}

type interaction3 struct {
	ID          string `json:"id"`
	Application string `json:"application_id"`
	Token       string `json:"token"`
	Type        int    `json:"type"`
	Guild       string `json:"guild_id"`
	Channel     string `json:"channel_id"`
	Member      struct {
		User Identity `json:"user"`
	} `json:"member"`
	Message struct {
		ID     string   `json:"id"`
		Author Identity `json:"author"`
	} `json:"message"`
	Data struct {
		CustomID      string   `json:"custom_id"`
		Values        []string `json:"values"`
		ComponentType int      `json:"component_type"`
	} `json:"data"`
}

var interactionToken = regexp.MustCompile(`^[A-Za-z0-9._-]{1,512}$`)

func interactionEnvelope(i interaction3, cfg Config) bool {
	return i.Type == 3 && i.Application == cfg.ClientID && i.Guild == cfg.GuildID && snowflake.MatchString(i.ID) && snowflake.MatchString(i.Channel) && snowflake.MatchString(i.Member.User.ID) && !i.Member.User.Bot && snowflake.MatchString(i.Message.ID) && i.Message.Author.ID == cfg.ClientID && i.Message.Author.Bot && interactionToken.MatchString(i.Token) && strings.HasPrefix(i.Data.CustomID, "arena3:")
}

type interactionReader interface {
	interactionMember(context.Context, string, string, string, string, string, string) (string, string, error)
	projection(context.Context, string) (State, error)
}
type InteractionGateway struct {
	Cfg     Config
	Store   interactionReader
	Metrics *InteractionMetrics
	http    *http.Client
	sem     chan struct{}
	wg      sync.WaitGroup
	seen    map[string]time.Time
}

func (g *InteractionGateway) dispatch(ctx context.Context, i interaction3) {
	g.Metrics.Received.Add(1)
	now := time.Now()
	for k, v := range g.seen {
		if now.Sub(v) > 15*time.Minute {
			delete(g.seen, k)
		}
	}
	if _, ok := g.seen[i.ID]; ok {
		g.Metrics.Duplicate.Add(1)
		return
	}
	if len(g.seen) >= 4096 {
		g.Metrics.Busy.Add(1)
		return
	}
	select {
	case g.sem <- struct{}{}:
	default:
		g.Metrics.Busy.Add(1)
		return
	}
	g.seen[i.ID] = now
	g.wg.Add(1)
	go func() { defer g.wg.Done(); defer func() { <-g.sem }(); g.handle(ctx, i) }()
}

// Interaction webhook requests use a separate bounded path: waiting behind the
// dashboard's serialized bot REST queue could miss the three-second deadline.
// Tokens and URLs are never logged. No ambiguous callback retries.
func (g *InteractionGateway) interactionHTTP(ctx context.Context, method, path string, body any) error {
	b, e := json.Marshal(body)
	if e != nil {
		return errors.New("interaction encode failed")
	}
	req, e := http.NewRequestWithContext(ctx, method, "https://discord.com/api/v10"+path, bytes.NewReader(b))
	if e != nil {
		return errors.New("interaction request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "DiscordBot (https://github.com/sashank33v/ipl_auction_db, 1.0)")
	res, e := g.http.Do(req)
	if e != nil {
		return errors.New("interaction transport failed")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("interaction HTTP %d", res.StatusCode)
	}
	return nil
}
func (g *InteractionGateway) handle(ctx context.Context, i interaction3) {
	ack, cancel := context.WithTimeout(ctx, 2400*time.Millisecond)
	e := g.interactionHTTP(ack, "POST", "/interactions/"+i.ID+"/"+i.Token+"/callback", map[string]any{"type": 5, "data": map[string]int{"flags": 64}})
	cancel()
	if e != nil {
		g.Metrics.Failures.Add(1)
		return
	}
	g.Metrics.Deferred.Add(1)
	q, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	gen, act, val, ok := parseControl(i.Data.CustomID, i.Data.Values)
	title, body := "View unavailable", "This control is stale or you do not have access to this room. Open the current room dashboard."
	allowed := false
	if ok && ((i.Data.ComponentType == 2 && len(i.Data.Values) == 0) || (i.Data.ComponentType == 3 && len(i.Data.Values) == 1)) {
		room, user, e := g.Store.interactionMember(q, gen, i.Guild, i.Channel, i.Message.ID, i.Member.User.ID, controlPanel(act))
		if e == nil {
			s, e := g.Store.projection(q, room)
			if e == nil {
				if controlPanel(act) == "live" {
					s.Presence = readPresence4(q, g.Cfg, room)
				}
				room2, user2, e := g.Store.interactionMember(q, gen, i.Guild, i.Channel, i.Message.ID, i.Member.User.ID, controlPanel(act))
				if e == nil && room2 == room && user2 == user {
					title, body = privateView(s, user, act, val)
					allowed = true
				}
			}
		}
	}
	if !allowed {
		g.Metrics.Denied.Add(1)
	}
	// Fresh context for a generic denial even if the DB deadline elapsed.
	send, done := context.WithTimeout(ctx, 5*time.Second)
	defer done()
	msg := Message{Embeds: []Embed{{Title: cut(title, 250), Description: cut(body, 3900), Footer: map[string]string{"text": "Arena • private read-only view"}}}, Allowed: map[string][]string{"parse": {}}}
	if e = g.interactionHTTP(send, "PATCH", "/webhooks/"+i.Application+"/"+i.Token+"/messages/@original", msg); e != nil {
		g.Metrics.Failures.Add(1)
		return
	}
	if allowed {
		g.Metrics.Completed.Add(1)
		for i, action := range p3Actions {
			if action == act {
				g.Metrics.Action[i].Add(1)
				break
			}
		}
	}
}
