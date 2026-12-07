package discord6i

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var p3Actions = [...]string{"live", "queue", "skip", "own", "compare", "team", "role", "battle", "categories", "records", "category", "spending", "presence", "history", "planner", "squad", "page", "historypage", "filter", "player", "xi_preview", "myteam", "teamcard", "finance", "stadium", "commentary_filter"}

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
	Cfg      Config
	Store    interactionReader
	Metrics  *InteractionMetrics
	http     *http.Client
	sem      chan struct{}
	wg       sync.WaitGroup
	seen     map[string]time.Time
	warMu    sync.Mutex
	war      map[string]warSession5
	warMedia *Media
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
	return g.interactionRaw5(ctx, method, path, "application/json", b)
}
func (g *InteractionGateway) interactionRaw5(ctx context.Context, method, path, contentType string, b []byte) error {
	req, e := http.NewRequestWithContext(ctx, method, "https://discord.com/api/v10"+path, bytes.NewReader(b))
	if e != nil {
		return errors.New("interaction request failed")
	}
	req.Header.Set("Content-Type", contentType)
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
	source := i.Message.ID
	panelKey := controlPanel(act)
	if strings.HasPrefix(act, "team-") {
		act = "teamcard"
	}
	session, token, privateAct, privateOK := g.readWar5(i, time.Now())
	isPrivate := strings.HasPrefix(i.Data.CustomID, "arena3:p5:")
	if isPrivate {
		gen, act, source, panelKey, ok = session.Gen, privateAct, session.Source, session.Panel, privateOK
	} else {
		ok = ok && ((i.Data.ComponentType == 2 && len(i.Data.Values) == 0) || (i.Data.ComponentType == 3 && len(i.Data.Values) == 1))
	}
	title, body := "View unavailable", "This control is stale or you do not have access to this room. Open the current room dashboard."
	allowed := false
	msg := Message{}
	var files []mediaFile
	if ok {
		room, user, err := g.Store.interactionMember(q, gen, i.Guild, i.Channel, source, i.Member.User.ID, panelKey)
		if err == nil && (!isPrivate || (room == session.Room && user == session.User)) {
			var s State
			if h, supports := g.Store.(interface {
				projectionWar5(context.Context, string) (State, error)
			}); supports && (act == "history" || act == "historypage" || act == "player") {
				s, err = h.projectionWar5(q, room)
			} else {
				s, err = g.Store.projection(q, room)
			}
			if err == nil {
				if panelKey == "live" {
					s.Presence = readPresence4(q, g.Cfg, room)
				}
				room2, user2, err := g.Store.interactionMember(q, gen, i.Guild, i.Channel, source, i.Member.User.ID, panelKey)
				if err == nil && room2 == room && user2 == user {
					if panelKey == "teams" ||
						strings.HasPrefix(panelKey, "team-") ||
						act == "myteam" || isPrivate {
						if act == "compare" && !isPrivate {
							title, body = "Franchise comparison · investment ranking", warCompare5(s, user)
							allowed = true
						} else {
							target := ""
							if isPrivate {
								target = session.Team
							} else if act == "team" || act == "teamcard" {
								target = val
							}
							t, found := warTeam5(s, user, target)
							if found {
								if !isPrivate {
									token, _ = g.openWar5(i, gen, room, user, t.ID, time.Now(), panelKey)
								}
								var photo *Player
								values := i.Data.Values
								msg, photo = warView5(s, user, t, token, act, values)
								files = g.warMedia5(q, &msg, t, photo, s, t.User == user, act, values)
								// Recheck source and actor after potentially slow media resolution.
								room3, user3, err := g.Store.interactionMember(q, gen, i.Guild, i.Channel, source, i.Member.User.ID, panelKey)
								allowed = err == nil && room3 == room && user3 == user
							} else if !isPrivate {
								title, body = "Franchise unavailable", "No matching franchise in this room."
								allowed = true
							}
						}
					} else {
						title, body = privateView(s, user, act, val)
						allowed = true
					}

					if allowed && len(msg.Embeds) == 0 && g.warMedia != nil {
						f := signaturePrivateGraphic(q, g.warMedia, s, act, val)
						if len(f.Data) > 0 {
							msg = Message{
								Embeds: []Embed{{
									Title:       cut(title, 250),
									Description: cut(body, 3900),
									Color:       0xDDBE86,
									Image:       &Thumbnail{"attachment://" + f.Name},
									Footer: map[string]string{
										"text": "Arena • private read-only view",
									},
								}},
								Allowed: map[string][]string{"parse": {}},
							}
							files = []mediaFile{f}

							room3, user3, err := g.Store.interactionMember(
								q, gen, i.Guild, i.Channel, source,
								i.Member.User.ID, panelKey,
							)
							allowed = err == nil && room3 == room && user3 == user
						}
					}
				}
			}
		}
	}
	if !allowed {
		g.Metrics.Denied.Add(1)
		msg = Message{}
		files = nil
	}
	if len(msg.Embeds) == 0 {
		msg = Message{Embeds: []Embed{{Title: cut(title, 250), Description: cut(body, 3900), Footer: map[string]string{"text": "Arena • private read-only view"}}}, Allowed: map[string][]string{"parse": {}}}
	}
	send, done := context.WithTimeout(ctx, 5*time.Second)
	defer done()
	if e = g.interactionReply5(send, "/webhooks/"+i.Application+"/"+i.Token+"/messages/@original", msg, files); e != nil {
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

func (g *InteractionGateway) interactionReply5(ctx context.Context, path string, msg Message, files []mediaFile) error {
	if len(files) == 0 {
		return g.interactionHTTP(ctx, "PATCH", path, msg)
	}
	if len(files) > 2 {
		return errors.New("too many private attachments")
	}
	attachments := []attachmentParam{}
	for i, f := range files {
		if !safeMediaName.MatchString(f.Name) || len(f.Data) == 0 || len(f.Data) > maxMediaBytes {
			return errors.New("invalid private attachment")
		}
		attachments = append(attachments, attachmentParam{ID: i, Filename: f.Name})
	}
	payload := struct {
		Message
		Attachments []attachmentParam `json:"attachments"`
	}{msg, attachments}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err = w.WriteField("payload_json", string(raw)); err != nil {
		return err
	}
	for i, f := range files {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[%d]"; filename="%s"`, i, f.Name))
		h.Set("Content-Type", map[string]string{".png": "image/png", ".webp": "image/webp", ".gif": "image/gif", ".jpg": "image/jpeg"}[filepath.Ext(f.Name)])
		part, err := w.CreatePart(h)
		if err != nil {
			return err
		}
		if _, err = part.Write(f.Data); err != nil {
			return err
		}
	}
	if err = w.Close(); err != nil {
		return err
	}
	return g.interactionRaw5(ctx, "PATCH", path, w.FormDataContentType(), buf.Bytes())
}
