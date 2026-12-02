package discord6i

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type p3Transport func(*http.Request) (*http.Response, error)

func (f p3Transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type p3Reader struct {
	checks, reads int
	denyAt        int
	ack           *bool
	t             *testing.T
}

func (r *p3Reader) interactionMember(_ context.Context, gen, guild, ch, msg, user, key string) (string, string, error) {
	r.checks++
	if !*r.ack {
		r.t.Fatal("DB checked before ephemeral acknowledgement")
	}
	if r.checks == r.denyAt {
		return "", "", errors.New("denied")
	}
	return "room", "owner", nil
}
func (r *p3Reader) projection(_ context.Context, room string) (State, error) {
	r.reads++
	return State{Name: "private room"}, nil
}
func p3Interaction() interaction3 {
	i := interaction3{ID: "100000000000000001", Application: "100000000000000002", Token: "opaque.token", Type: 3, Guild: "100000000000000003", Channel: "100000000000000004"}
	i.Member.User = Identity{ID: "100000000000000005"}
	i.Message.ID = "100000000000000006"
	i.Message.Author = Identity{ID: i.Application, Bot: true}
	i.Data.CustomID = controlID(p3gen, "live")
	i.Data.ComponentType = 2
	return i
}
func TestP3InteractionDelivery(t *testing.T) {
	for _, tc := range []struct {
		name              string
		denyAt, ackStatus int
		action            string
		want              bool
		checks            int
	}{{"allow", 0, 204, "live", true, 2}, {"deny", 1, 204, "live", false, 1}, {"revoked", 2, 204, "live", false, 2}, {"mutating action", 0, 204, "bid", false, 0}, {"ack failure", 0, 429, "live", false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			i := p3Interaction()
			i.Data.CustomID = controlID(p3gen, tc.action)
			ack := false
			requests := 0
			reader := &p3Reader{denyAt: tc.denyAt, ack: &ack, t: t}
			metrics := &InteractionMetrics{}
			g := &InteractionGateway{Store: reader, Metrics: metrics, http: &http.Client{Transport: p3Transport(func(r *http.Request) (*http.Response, error) {
				requests++
				raw, _ := io.ReadAll(r.Body)
				status := 200
				if requests == 1 {
					if r.Method != "POST" || !strings.Contains(r.URL.Path, "/callback") {
						t.Fatal("expected callback")
					}
					var v struct {
						Type int
						Data map[string]int
					}
					if json.Unmarshal(raw, &v) != nil || v.Type != 5 || v.Data["flags"] != 64 {
						t.Fatal("not ephemeral")
					}
					d, ok := r.Context().Deadline()
					if !ok || time.Until(d) > 3*time.Second {
						t.Fatal("ack deadline")
					}
					status = tc.ackStatus
					ack = status == 204
				} else {
					if r.Method != "PATCH" || !strings.HasSuffix(r.URL.Path, "/messages/@original") {
						t.Fatal("wrong response route")
					}
					if strings.Contains(string(raw), "private room") != tc.want {
						t.Fatalf("room disclosure: %s", raw)
					}
					if strings.Contains(string(raw), "opaque.token") {
						t.Fatal("token in response")
					}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			})}}
			g.handle(context.Background(), i)
			if reader.checks != tc.checks || (metrics.Completed.Load() == 1) != tc.want {
				t.Fatal("authorization result", reader.checks, metrics.Completed.Load())
			}
			if tc.ackStatus == 429 && requests != 1 {
				t.Fatal("ambiguous callback retried")
			}
			if tc.ackStatus == 204 && requests != 2 {
				t.Fatal("missing reply")
			}
		})
	}
}
func TestP3Envelope(t *testing.T) {
	i := p3Interaction()
	cfg := Config{ClientID: i.Application, GuildID: i.Guild}
	if !interactionEnvelope(i, cfg) {
		t.Fatal("valid envelope")
	}
	wrong := i
	wrong.Guild = "100000000000000009"
	if interactionEnvelope(wrong, cfg) {
		t.Fatal("cross guild")
	}
	wrong = i
	wrong.Token = "../../secret"
	if interactionEnvelope(wrong, cfg) {
		t.Fatal("invalid token")
	}
	wrong = i
	wrong.Message.Author.Bot = false
	if interactionEnvelope(wrong, cfg) {
		t.Fatal("untrusted source")
	}
	wrong = i
	wrong.Member.User.Bot = true
	if interactionEnvelope(wrong, cfg) {
		t.Fatal("bot user")
	}
}
