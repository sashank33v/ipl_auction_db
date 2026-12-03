package discord6i

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const guild = "100000000000000001"
const bot = "100000000000000002"
const member = "100000000000000003"

func bits(v string) uint64 { n, _ := strconv.ParseUint(v, 10, 64); return n }
func Test6IPermissions(t *testing.T) {
	for _, k := range channelKinds {
		p := permissions(guild, bot, k.Name, []string{member, member, "bad"}, false)
		if len(p) != 3 || bits(p[0].Deny)&view == 0 || bits(p[2].Allow)&view == 0 || bits(p[2].Deny)&createInvite == 0 {
			t.Fatalf("bad permissions: %s", k.Name)
		}
		if (bits(p[2].Allow)&send != 0) != (k.Name == "auction-chat") {
			t.Fatal("incorrect chat permission")
		}
		if (bits(p[2].Allow)&connect != 0) != (k.Name == "auction-voice") {
			t.Fatal("incorrect voice permission")
		}
		a := permissions(guild, bot, k.Name, []string{member}, true)
		if bits(a[2].Allow)&(send|connect|speak) != 0 {
			t.Fatal("archive permits writing")
		}
		if !equalPermissions(p, []Overwrite{p[2], p[0], p[1]}) {
			t.Fatal("order-dependent equality")
		}
		if len(permissions(guild, bot, k.Name, nil, true)) != 2 {
			t.Fatal("lock did not remove access")
		}
	}
}
func Test6IResourceRecovery(t *testing.T) {
	sl := Slot{Generation: "a", Channels: map[string]string{}}
	cat := Channel{ID: guild, Name: categoryName(sl), Type: 4}
	child := Channel{ID: member, Name: "live-auction", Type: 0, Parent: cat.ID}
	if c, ch, e := locate([]Channel{cat, child}, sl); e != nil || c == nil || ch[child.Name].ID != member {
		t.Fatal("failed recovery", e)
	}
	if _, _, e := locate([]Channel{cat, cat}, sl); e == nil {
		t.Fatal("ambiguous category accepted")
	}
	child.Name = "unrelated"
	if _, _, e := locate([]Channel{cat, child}, sl); e == nil {
		t.Fatal("unowned child accepted")
	}
	sl.Category = &cat.ID
	cat.Name = "renamed"
	if _, _, e := locate([]Channel{cat}, sl); e == nil {
		t.Fatal("renamed category accepted")
	}
}
func Test6IRender(t *testing.T) {
	n := 1
	p := Player{ID: "p", Name: "@everyone **Rohit**", Category: "MARQUEE", Base: "2.00", Status: "IN_AUCTION", Image: "/assets/players/a.png", Order: &n}
	deadline := time.Unix(1796000000, 0)
	team := Team{ID: "t", Code: "MI", User: "u", Purse: "118.00"}
	for i := 0; i < 25; i++ {
		team.Purchases = append(team.Purchases, Purchase{Player: p, Price: "2.00"})
	}
	s := State{Name: "@everyone", RoomStatus: "IN_PROGRESS", Status: "ACTIVE", RoundType: "MAIN", Current: &p, Deadline: &deadline, Players: []Player{p}, Teams: []Team{team}, Events: []Event{{Seq: 2, Type: "PLAYER_SOLD", Payload: json.RawMessage(`{"room_player_id":"p","team_id":"t","purchase_price":"2.00"}`)}}, MaxSquad: 25}
	panels := render(s, "https://arena.example")
	if len(panels) != 4 {
		t.Fatal("missing dashboard")
	}
	for _, v := range panels {
		if !validPanel(v) {
			t.Fatal("embed invalid")
		}
		b, _ := json.Marshal(v.Body)
		if strings.Contains(string(b), "@everyone") || !strings.Contains(string(b), `"parse":[]`) {
			t.Fatal("unsafe mentions")
		}
	}
	if panels[0].Body.Embeds[0].Thumbnail.URL != "https://arena.example/assets/players/a.png" {
		t.Fatal("image incorrect")
	}
	if imageURL("https://other.example/assets/players/a.png", "https://arena.example") != "" {
		t.Fatal("untrusted image")
	}
	if !strings.Contains(panels[3].Body.Embeds[0].Description, "SOLD") {
		t.Fatal("missing commentary")
	}
	if !strings.Contains(
		panels[2].Body.Embeds[0].Fields[2].Value, "25/25",
	) {
		t.Fatal("missing purchase")
	}
}
func Test6IHTTP429(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bot secret" {
			t.Error("wrong auth")
		}
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"retry_after":1.25}`))
	}))
	defer s.Close()
	c := NewClient("secret")
	c.base = s.URL
	e := c.json(context.Background(), "POST", "/channels", map[string]string{"name": "x"}, nil)
	if !statusIs(e, 429) || calls != 1 {
		t.Fatal("mutation retried or rate limit ignored")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if e = c.json(ctx, "GET", "/channels", nil, nil); e == nil || calls != 1 {
		t.Fatal("cooldown not respected")
	}
}
func Test6IConfig(t *testing.T) {
	for k, v := range map[string]string{"DISCORD_DATABASE_URL": "postgres://example", "DISCORD_BOT_TOKEN": "x", "DISCORD_CLIENT_SECRET": "y", "DISCORD_CLIENT_ID": bot, "DISCORD_GUILD_ID": guild, "DISCORD_PUBLIC_ORIGIN": "http://localhost:3000", "DISCORD_REDIRECT_URI": "http://localhost:3000/discord/oauth/callback", "DISCORD_LISTEN": "127.0.0.1:8895", "DISCORD_CORE_URL": "http://127.0.0.1:8888", "DISCORD_PRESENCE_SECRET": "", "DISCORD_IMAGE_ORIGIN": ""} {
		t.Setenv(k, v)
	}
	if _, e := LoadConfig(); e != nil {
		t.Fatal(e)
	}
	t.Setenv("DISCORD_LISTEN", "0.0.0.0:8895")
	if _, e := LoadConfig(); e == nil {
		t.Fatal("public binding accepted")
	}
}
