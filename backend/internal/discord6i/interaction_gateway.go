package discord6i

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gorilla/websocket"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type gatewayPacket struct {
	Op    int             `json:"op"`
	Data  json.RawMessage `json:"d"`
	Seq   *int64          `json:"s"`
	Event string          `json:"t"`
}
type gatewaySession struct {
	ID, Resume string
	Seq        int64
}

func (g *InteractionGateway) Run(ctx context.Context) {
	g.http = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	g.sem = make(chan struct{}, 8)
	g.seen = make(map[string]time.Time)
	defer g.wg.Wait()
	s := gatewaySession{Seq: -1}
	delay := 5 * time.Second
	for ctx.Err() == nil {
		before := g.Metrics.Connections.Load()
		err := g.connect(ctx, &s)
		g.Metrics.Ready.Store(false)
		if ctx.Err() != nil {
			return
		}
		var ce *websocket.CloseError
		if errors.As(err, &ce) {
			if ce.Code == 4007 || ce.Code == 4009 {
				s = gatewaySession{Seq: -1}
			}
			switch ce.Code {
			case 4004, 4010, 4011, 4012, 4013, 4014:
				log.Printf("discord6i interaction gateway disabled: close code %d; dashboard worker remains active", ce.Code)
				<-ctx.Done()
				return
			}
		}
		log.Print("discord6i interaction gateway disconnected; reconnect scheduled")
		if g.Metrics.Connections.Load() > before {
			delay = 5 * time.Second
		}
		if !sleep(ctx, delay+time.Duration(rand.Intn(1000))*time.Millisecond) {
			return
		}
		if delay < 180*time.Second {
			delay *= 2
			if delay > 180*time.Second {
				delay = 180 * time.Second
			}
		}
	}
}
func gatewayURL(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "wss" || u.User != nil || u.Port() != "" || u.Fragment != "" || !(u.Hostname() == "gateway.discord.gg" || strings.HasSuffix(u.Hostname(), ".discord.gg")) {
		return "wss://gateway.discord.gg/?v=10&encoding=json"
	}
	u.RawQuery = "v=10&encoding=json"
	return u.String()
}
func (g *InteractionGateway) connect(ctx context.Context, s *gatewaySession) error {
	return g.connectAt(ctx, s, gatewayURL(s.Resume))
}

// Explicit endpoint only for the isolated gateway protocol fixture; production calls connect.
func (g *InteractionGateway) connectAt(ctx context.Context, s *gatewaySession, endpoint string) error {
	d := *websocket.DefaultDialer
	d.HandshakeTimeout = 10 * time.Second
	conn, res, e := d.DialContext(ctx, endpoint, nil)
	if e != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		return e
	}
	defer conn.Close()
	conn.SetReadLimit(8 << 20)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-done:
		}
	}()
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var hello gatewayPacket
	if e = conn.ReadJSON(&hello); e != nil || hello.Op != 10 {
		return errors.New("gateway hello unavailable")
	}
	var h struct {
		Interval int64 `json:"heartbeat_interval"`
	}
	if json.Unmarshal(hello.Data, &h) != nil || h.Interval < 1000 || h.Interval > 120000 {
		return errors.New("invalid heartbeat interval")
	}
	interval := time.Duration(h.Interval) * time.Millisecond
	_ = conn.SetReadDeadline(time.Time{})
	var mu sync.Mutex
	send := func(op int, data any) error {
		mu.Lock()
		defer mu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(map[string]any{"op": op, "d": data})
	}
	var seq atomic.Int64
	seq.Store(s.Seq)
	var awaiting atomic.Bool
	beat := func() error {
		var v any
		if n := seq.Load(); n >= 0 {
			v = n
		}
		awaiting.Store(true)
		return send(1, v)
	}
	hbDone := make(chan struct{})
	stopHB := make(chan struct{})
	go func() {
		defer close(hbDone)
		timer := time.NewTimer(time.Duration(rand.Int63n(int64(interval))))
		defer timer.Stop()
		for {
			select {
			case <-stopHB:
				return
			case <-timer.C:
				if awaiting.Load() || beat() != nil {
					conn.Close()
					return
				}
				timer.Reset(interval)
			}
		}
	}()
	defer func() { close(stopHB); conn.Close(); <-hbDone }()
	if s.ID != "" && s.Seq >= 0 {
		e = send(6, map[string]any{"token": g.Cfg.BotToken, "session_id": s.ID, "seq": s.Seq})
	} else {
		e = send(2, map[string]any{"token": g.Cfg.BotToken, "intents": 0, "properties": map[string]string{"os": "linux", "browser": "arena", "device": "arena"}})
	}
	if e != nil {
		return e
	}
	for ctx.Err() == nil {
		var p gatewayPacket
		if e = conn.ReadJSON(&p); e != nil {
			return e
		}
		if p.Seq != nil {
			s.Seq = *p.Seq
			seq.Store(*p.Seq)
		}
		switch p.Op {
		case 0:
			switch p.Event {
			case "READY":
				var v struct {
					ID     string `json:"session_id"`
					Resume string `json:"resume_gateway_url"`
				}
				if json.Unmarshal(p.Data, &v) != nil || v.ID == "" {
					return errors.New("invalid ready")
				}
				s.ID = v.ID
				s.Resume = v.Resume
				g.Metrics.Ready.Store(true)
				g.Metrics.Connections.Add(1)
				log.Print("discord6i interaction gateway READY")
			case "RESUMED":
				g.Metrics.Ready.Store(true)
				g.Metrics.Connections.Add(1)
				log.Print("discord6i interaction gateway RESUMED")
			case "INTERACTION_CREATE":
				var i interaction3
				if json.Unmarshal(p.Data, &i) == nil && interactionEnvelope(i, g.Cfg) {
					g.dispatch(ctx, i)
				}
			}
		case 1:
			if beat() != nil {
				return errors.New("heartbeat send failed")
			}
		case 11:
			awaiting.Store(false)
		case 7:
			return errors.New("gateway reconnect")
		case 9:
			var resume bool
			_ = json.Unmarshal(p.Data, &resume)
			if !resume {
				*s = gatewaySession{Seq: -1}
			}
			return errors.New("gateway invalid session")
		}
	}
	return ctx.Err()
}
