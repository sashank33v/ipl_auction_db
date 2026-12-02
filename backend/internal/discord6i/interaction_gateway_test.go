package discord6i

import (
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestP3GatewayProtocol(t *testing.T) {
	for _, resume := range []bool{false, true} {
		s := gatewaySession{Seq: -1}
		if resume {
			s.ID = "fixture-session"
			s.Seq = 20
		}
		metrics := &InteractionMetrics{}
		g := &InteractionGateway{Cfg: Config{BotToken: "fixture"}, Metrics: metrics}
		result := make(chan error, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := websocket.Upgrader{}
			conn, e := u.Upgrade(w, r, nil)
			if e != nil {
				result <- e
				return
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			if e = conn.WriteJSON(map[string]any{"op": 10, "d": map[string]int{"heartbeat_interval": 1000}}); e != nil {
				result <- e
				return
			}
			for {
				var p gatewayPacket
				if e = conn.ReadJSON(&p); e != nil {
					result <- e
					return
				}
				if p.Op == 1 {
					_ = conn.WriteJSON(map[string]any{"op": 11, "d": nil})
					continue
				}
				want := 2
				if resume {
					want = 6
				}
				if p.Op != want {
					t.Errorf("opcode %d want %d", p.Op, want)
				}
				var fields map[string]any
				_ = json.Unmarshal(p.Data, &fields)
				if !resume && fields["intents"] != float64(0) {
					t.Error("privileged intents")
				}
				if resume && fields["session_id"] != "fixture-session" {
					t.Error("session missing")
				}
				event := "READY"
				if resume {
					event = "RESUMED"
				}
				if e = conn.WriteJSON(map[string]any{"op": 0, "t": event, "s": 21, "d": map[string]string{"session_id": "fixture-session", "resume_gateway_url": "wss://gateway.discord.gg"}}); e != nil {
					result <- e
					return
				}
				break
			}
			result <- conn.WriteJSON(map[string]any{"op": 7, "d": nil})
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		e := g.connectAt(ctx, &s, "ws"+strings.TrimPrefix(server.URL, "http"))
		cancel()
		server.Close()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if e == nil || s.Seq != 21 || s.ID != "fixture-session" || metrics.Connections.Load() != 1 {
			t.Fatal("gateway session/reconnect result", e, s.Seq)
		}
	}
	if gatewayURL("wss://evil.example/") != "wss://gateway.discord.gg/?v=10&encoding=json" {
		t.Fatal("untrusted resume URL")
	}
}
