package discord6i

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"io"
	"log"
	"net/http"
	"sync/atomic"
	"time"
)

type Metrics struct {
	Cycles, Failures, Provisioned, Reused, Messages, PermissionWrites atomic.Uint64
	LastSuccess                                                       atomic.Int64
	EventsCaptured, EventsDelivered, EventFailures, EventRateLimits   atomic.Uint64
	EventPending                                                      atomic.Int64
}

func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "arena_discord_cycles_total %d\narena_discord_failures_total %d\narena_discord_provisioned_total %d\narena_discord_reused_total %d\narena_discord_message_writes_total %d\narena_discord_permission_writes_total %d\narena_discord_last_success_unixtime %d\n", m.Cycles.Load(), m.Failures.Load(), m.Provisioned.Load(), m.Reused.Load(), m.Messages.Load(), m.PermissionWrites.Load(), m.LastSuccess.Load())
	fmt.Fprintf(w, "arena_discord_events_captured_total %d\narena_discord_events_delivered_total %d\narena_discord_event_failures_total %d\narena_discord_event_rate_limits_total %d\narena_discord_events_pending %d\n", m.EventsCaptured.Load(), m.EventsDelivered.Load(), m.EventFailures.Load(), m.EventRateLimits.Load(), m.EventPending.Load())
}

type Worker struct {
	Cfg          Config
	Store        Store
	Discord      *Client
	Metrics      *Metrics
	bot          string
	presenceHTTP *http.Client
}

func (w *Worker) Run(ctx context.Context) error {
	// One worker per guild per database, never block the auction server.
	// Use a dedicated connection for the session advisory lock. If lost, exit.
	conn, e := w.Store.Pool.Acquire(ctx)
	if e != nil {
		return e
	}
	defer conn.Release()
	var locked bool
	e = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, "arena-discord6i:"+w.Cfg.GuildID).Scan(&locked)
	if e != nil || !locked {
		return errors.New("Discord worker lock unavailable")
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = conn.Exec(c, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, "arena-discord6i:"+w.Cfg.GuildID)
	}()
	w.presenceHTTP = &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Initial Discord outage is not a reason to terminate the web API or core.
	for ctx.Err() == nil {
		var one int
		if e = conn.QueryRow(ctx, "SELECT 1").Scan(&one); e != nil {
			return errors.New("Discord worker lock connection lost")
		}
		w.captureEvents(ctx)
		if w.bot == "" {
			id, e := w.Discord.CheckGuild(ctx, w.Cfg)
			if e != nil {
				w.Metrics.Failures.Add(1)
				log.Printf("discord6i preflight failed (%T)", e)
				if !sleep(ctx, 10*time.Second) {
					break
				}
				continue
			}
			w.bot = id
		}
		w.cycle(ctx)
		if !sleep(ctx, 5*time.Second) {
			break
		}
	}
	return nil
}
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
func (w *Worker) cycle(ctx context.Context) {
	w.Metrics.Cycles.Add(1)
	q, c := context.WithTimeout(ctx, 3*time.Second)
	slots, e := w.Store.slots(q, w.Cfg.GuildID)
	c()
	if e != nil {
		w.Metrics.Failures.Add(1)
		return
	}

	for _, sl := range slots {
		if ctx.Err() != nil {
			return
		}
		q, c := context.WithTimeout(ctx, 55*time.Second)
		e = w.reconcile(q, sl)
		if e != nil {
			w.Metrics.Failures.Add(1)
			errCtx, errCancel := context.WithTimeout(ctx, 2*time.Second)
			w.Store.err(errCtx, sl, "RECONCILE_FAILED")
			errCancel()
			log.Printf("discord6i reconcile failed slot=%d (%T)", sl.Number, e)
		} else {
			w.Metrics.LastSuccess.Store(time.Now().Unix())
		}
		c()
	}
	q, c = context.WithTimeout(ctx, 2*time.Second)
	defer c()
	_, _ = w.Store.Pool.Exec(q, `DELETE FROM discord6i_oauth WHERE expires_at<=now()`)
}
func (w *Worker) channels(ctx context.Context) ([]Channel, error) {
	var ch []Channel
	e := w.Discord.json(ctx, "GET", "/guilds/"+w.Cfg.GuildID+"/channels", nil, &ch)
	return ch, e
}
func channelPath(id string) string { return "/channels/" + id }
func (w *Worker) create(ctx context.Context, name string, kind int, parent string) (Channel, error) {
	v := map[string]any{"name": name, "type": kind, "permission_overwrites": permissions(w.Cfg.GuildID, w.bot, name, nil, false)}
	if parent != "" {
		v["parent_id"] = parent
	}
	var ch Channel
	e := w.Discord.json(ctx, "POST", "/guilds/"+w.Cfg.GuildID+"/channels", v, &ch)
	if e == nil && !snowflake.MatchString(ch.ID) {
		e = errors.New("invalid Discord channel identity")
	}
	return ch, e
}
func (w *Worker) patchPerms(ctx context.Context, ch Channel, members []string, archived bool) error {
	want := permissions(w.Cfg.GuildID, w.bot, ch.Name, members, archived)
	if equalPermissions(ch.Overwrites, want) {
		return nil
	}
	e := w.Discord.json(ctx, "PATCH", channelPath(ch.ID), map[string]any{"permission_overwrites": want}, nil)
	if e == nil {
		w.Metrics.PermissionWrites.Add(1)
	}
	return e
}
func (w *Worker) delete(ctx context.Context, id string) error {
	if !snowflake.MatchString(id) {
		return errors.New("invalid channel id")
	}
	e := w.Discord.json(ctx, "DELETE", channelPath(id), nil, nil)
	if statusIs(e, 404) {
		return nil
	}
	return e
}
func (w *Worker) retire(ctx context.Context, sl Slot, cat *Channel, children map[string]Channel) error {
	// Lock every child before removal; failure prevents reuse. Never delete unrelated channels.
	if cat != nil {
		for _, k := range channelKinds {
			if c, ok := children[k.Name]; ok {
				if e := w.patchPerms(ctx, c, nil, true); e != nil {
					return e
				}
			}
		}
		if e := w.patchPerms(ctx, *cat, nil, true); e != nil {
			return e
		}
		for _, k := range channelKinds {
			if c, ok := children[k.Name]; ok {
				if e := w.delete(ctx, c.ID); e != nil {
					return e
				}
			}
		}
		if e := w.delete(ctx, cat.ID); e != nil {
			return e
		}
	}
	// Re-list: only advance generation after old resources are confirmed absent.
	all, e := w.channels(ctx)
	if e != nil {
		return e
	}
	cat, children, e = locate(all, sl)
	if e != nil {
		return e
	}
	if cat != nil || len(children) > 0 {
		return errors.New("old channels still present")
	}
	return nil
}
func (w *Worker) reconcile(ctx context.Context, sl Slot) error {
	all, e := w.channels(ctx)
	if e != nil {
		return e
	}
	cat, children, e := locate(all, sl)
	if e != nil {
		return e
	}
	if sl.State == "CLEANING" {
		if e = w.retire(ctx, sl, cat, children); e != nil {
			return e
		}
		if e = w.Store.reused(ctx, sl); e == nil {
			w.Metrics.Reused.Add(1)
		}
		return e
	}
	state, e := w.Store.projection(ctx, sl.Room)
	if errors.Is(e, pgx.ErrNoRows) {
		if e = w.retire(ctx, sl, cat, children); e != nil {
			return e
		}
		if e = w.Store.access(ctx, sl, nil); e != nil {
			return e
		}
		return w.Store.ready(ctx, sl, true, map[string]string{"status": "room deleted"})
	}
	if e != nil {
		return e
	}
	archived := state.RoomStatus == "COMPLETED" || state.RoomStatus == "CANCELLED"
	if cat == nil {
		v, e := w.create(ctx, cut(clean(state.Name), 45)+" · "+categoryName(sl), 4, "")
		if e != nil {
			return e
		}
		cat = &v
		children = map[string]Channel{}
	}
	ids := map[string]string{}
	for _, k := range channelKinds {
		ch, ok := children[k.Name]
		if !ok {
			ch, e = w.create(ctx, k.Name, k.Type, cat.ID)
			if e != nil {
				return e
			}
			children[k.Name] = ch
		}
		ids[k.Name] = ch.ID
	}
	if e = w.Store.resources(ctx, sl, cat.ID, ids); e != nil {
		return e
	}
	// Reconcile exact permission set. Account linking alone grants nothing.
	wanted, e := w.Store.members(ctx, sl)
	if e != nil {
		return e
	}
	members := make([]string, 0, len(wanted))
	for _, id := range wanted {
		if id == w.bot {
			continue
		}
		var member struct {
			Pending bool `json:"pending"`
		}
		e = w.Discord.json(ctx, "GET", "/guilds/"+w.Cfg.GuildID+"/members/"+id, nil, &member)
		if statusIs(e, 404) {
			continue
		}
		if e != nil {
			return e
		}
		if !member.Pending {
			members = append(members, id)
		}
	}
	// If membership/permissions changed, revoke stale access everywhere before granting any new access.
	changed := !equalPermissions(cat.Overwrites, permissions(w.Cfg.GuildID, w.bot, cat.Name, members, archived))
	for _, k := range channelKinds {
		ch := children[k.Name]
		changed = changed || !equalPermissions(ch.Overwrites, permissions(w.Cfg.GuildID, w.bot, ch.Name, members, archived))
	}
	if changed {
		if e = w.Store.access(ctx, sl, nil); e != nil {
			return e
		}
		for _, k := range channelKinds {
			if e = w.patchPerms(ctx, children[k.Name], nil, true); e != nil {
				return e
			}
		}
		if e = w.patchPerms(ctx, *cat, nil, true); e != nil {
			return e
		} // refresh after lock to avoid comparing stale permissions
		all, e = w.channels(ctx)
		if e != nil {
			return e
		}
		cat, children, e = locate(all, Slot{Generation: sl.Generation, Category: &cat.ID, Channels: ids})
		if e != nil || cat == nil || len(children) != len(channelKinds) {
			return errors.New("managed channels disappeared")
		}
		latest, e := w.Store.members(ctx, sl)
		if e != nil {
			return e
		}
		allowed := map[string]bool{}
		for _, id := range latest {
			allowed[id] = true
		}
		filtered := members[:0]
		for _, id := range members {
			if allowed[id] {
				filtered = append(filtered, id)
			}
		}
		members = filtered
		if e = w.patchPerms(ctx, *cat, members, archived); e != nil {
			return e
		}
		for _, k := range channelKinds {
			if e = w.patchPerms(ctx, children[k.Name], members, archived); e != nil {
				return e
			}
		}
	}
	if e = w.Store.access(ctx, sl, members); e != nil {
		return e
	}
	state.Presence = w.presence(ctx, sl.Room)
	panels := render(state, w.Cfg.ImageOrigin)
	for _, p := range panels {
		if e = w.upsert(ctx, sl, ids[p.Channel], p); e != nil {
			return e
		}
	}
	if e = w.Store.ready(ctx, sl, archived, panels); e != nil {
		return e
	}
	if sl.State == "PROVISIONING" {
		w.Metrics.Provisioned.Add(1)
	}
	// Dashboard remains healthy even if append-only feed is throttled.
	if e = w.deliverEvents(ctx, sl, ids["commentary"]); e != nil {
		if statusIs(e, 429) {
			w.Metrics.EventRateLimits.Add(1)
		} else {
			w.Metrics.EventFailures.Add(1)
		}
		if errors.Is(e, errAmbiguousEvent) {
			log.Printf("discord6i event delivery blocked slot=%d: %s", sl.Number, e)
		} else {
			log.Printf("discord6i event delivery deferred slot=%d (%T)", sl.Number, e)
		}
	}
	return nil
}
func (w *Worker) presence(ctx context.Context, room string) map[string]string {
	out := map[string]string{}
	if w.Cfg.PresenceSecret == "" || w.presenceHTTP == nil {
		return nil
	}
	r, e := http.NewRequestWithContext(ctx, "GET", w.Cfg.CoreURL+"/internal/discord6i/presence/"+room, nil)
	if e != nil {
		return nil
	}
	r.Header.Set("Authorization", "Bearer "+w.Cfg.PresenceSecret)
	res, e := w.presenceHTTP.Do(r)
	if e != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); e != nil {
		return nil
	}
	return out
}
func (w *Worker) upsert(ctx context.Context, sl Slot, ch string, p Panel) error {
	if !validPanel(p) || !snowflake.MatchString(ch) {
		return errors.New("invalid dashboard")
	}
	raw, e := json.Marshal(p.Body)
	if e != nil {
		return e
	}
	digest := hash(string(raw))
	id, old, e := w.Store.message(ctx, sl.Generation, p.Key, ch)
	if e != nil {
		return e
	}
	if id != "" && old == digest {
		return nil
	}
	if id != "" {
		e = w.Discord.json(ctx, "PATCH", channelPath(ch)+"/messages/"+id, p.Body, nil)
		if e == nil {
			w.Metrics.Messages.Add(1)
			return w.Store.setMessage(ctx, sl.Generation, p.Key, ch, id, digest)
		}
		if !statusIs(e, 404) {
			return e
		}
	}
	// Recover from an ambiguous POST or lost database acknowledgement using a bot-authored footer marker.
	var recent []struct {
		ID     string   `json:"id"`
		Author Identity `json:"author"`
		Embeds []Embed  `json:"embeds"`
	}
	e = w.Discord.json(ctx, "GET", channelPath(ch)+"/messages?limit=50", nil, &recent)
	if e != nil {
		return e
	}
	marker := p.Body.Embeds[0].Footer["text"]
	for _, m := range recent {
		if m.Author.ID == w.bot && len(m.Embeds) == 1 && m.Embeds[0].Footer["text"] == marker && snowflake.MatchString(m.ID) {
			if e = w.Discord.json(ctx, "PATCH", channelPath(ch)+"/messages/"+m.ID, p.Body, nil); e != nil {
				return e
			}
			w.Metrics.Messages.Add(1)
			return w.Store.setMessage(ctx, sl.Generation, p.Key, ch, m.ID, digest)
		}
	}
	p.Body.Nonce = hash(sl.Generation + ":" + p.Key)[:24]
	p.Body.Enforce = true
	var created struct {
		ID string `json:"id"`
	}
	e = w.Discord.json(ctx, "POST", channelPath(ch)+"/messages", p.Body, &created)
	if e != nil {
		return e
	}
	if !snowflake.MatchString(created.ID) {
		return errors.New("invalid message response")
	}
	w.Metrics.Messages.Add(1)
	return w.Store.setMessage(ctx, sl.Generation, p.Key, ch, created.ID, digest)
}

func (w *Worker) captureEvents(ctx context.Context) {
	q, c := context.WithTimeout(ctx, 3*time.Second)
	slots, e := w.Store.slots(q, w.Cfg.GuildID)
	c()
	if e != nil {
		w.Metrics.EventFailures.Add(1)
		return
	}
	for _, sl := range slots {
		if sl.State == "CLEANING" {
			continue
		}
		q, c = context.WithTimeout(ctx, 5*time.Second)
		n, e := w.Store.capture(q, sl)
		c()
		if e != nil {
			w.Metrics.EventFailures.Add(1)
			log.Printf("discord6i event capture failed slot=%d (%T)", sl.Number, e)
		} else {
			w.Metrics.EventsCaptured.Add(uint64(n))
		}
	}
	q, c = context.WithTimeout(ctx, 2*time.Second)
	defer c()
	var pending int64
	if e = w.Store.Pool.QueryRow(q, `SELECT count(*) FROM discord6i_event_queue q JOIN discord6i_slots s ON s.generation=q.generation WHERE s.guild_id=$1 AND q.delivered_at IS NULL`, w.Cfg.GuildID).Scan(&pending); e == nil {
		w.Metrics.EventPending.Store(pending)
	}
}
