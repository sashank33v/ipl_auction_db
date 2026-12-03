package discord6i

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func warFixture5() (State, Team) {
	t := Team{ID: p3team, Code: "MI", User: "owner", Purse: "95.00", Overseas: 8}
	for i := 0; i < 25; i++ {
		t.Purchases = append(t.Purchases, Purchase{Player: Player{ID: fmt.Sprintf("12345678-1234-1234-1234-%012d", i), Name: fmt.Sprintf("Player %02d", i), Role: []string{"WICKET_KEEPER", "BATTER", "BOWLER", "ALL_ROUNDER"}[i%4], Country: "India", Overseas: i >= 17}, Price: "1.00", AcquiredAt: time.Unix(1796200000+int64(i), 0)})
	}
	return State{RoomStatus: "IN_PROGRESS", MaxSquad: 25, MinSquad: 18, MaxOverseas: 8, Teams: []Team{t}}, t
}
func TestP5WarRoom(t *testing.T) {
	s, team := warFixture5()
	token := strings.Repeat("a", 32)
	for _, a := range []string{"squad", "history", "planner", "page", "filter", "player", "historypage"} {
		var values []string
		switch a {
		case "page", "historypage":
			values = []string{"ALL/3"}
		case "filter":
			values = []string{"WK"}
		case "player":
			values = []string{team.Purchases[24].Player.ID}
		}
		m, photo := warView5(s, "owner", team, token, a, values)
		if !validPanel(Panel{Body: m}) || len(m.Components) > 5 {
			t.Fatal("invalid panel", a)
		}
		for _, row := range m.Components {
			if len(row.Components) > 5 {
				t.Fatal("row overflow")
			}
			for _, c := range row.Components {
				if len(c.CustomID) > 100 || len(c.Options) > 25 {
					t.Fatal("control overflow")
				}
			}
		}
		b := m.Embeds[0].Description
		switch a {
		case "page", "historypage":
			if !strings.Contains(b, "page 4/4") || !strings.Contains(b, "Player 24") || strings.Contains(b, "Player 23") {
				t.Fatal(b)
			}
		case "filter":
			if strings.Contains(b, "Player 01") || !strings.Contains(b, "Player 00") {
				t.Fatal(b)
			}
		case "player":
			if photo == nil || photo.ID != values[0] {
				t.Fatal("profile")
			}
		case "planner":
			found := false
			for _, row := range m.Components {
				for _, c := range row.Components {
					if strings.HasSuffix(c.CustomID, ":xi_preview") &&
						c.MaxValues == 11 {
						found = true
					}
				}
			}
			if !found {
				t.Fatal("XI max")
			}
		case "history":
			if !strings.Contains(b, "Acquired <t:") {
				t.Fatal("missing history timestamp")
			}
		}
	}
	if !strings.Contains(warSummary5(s, team), "₹25.00 Cr") || !strings.Contains(warSummary5(s, team), "Domestic:** 17") {
		t.Fatal("analytics")
	}
	for _, viewer := range []string{"rival", "owner"} {
		s.RoomStatus = "COMPLETED"
		m, _ := warView5(s, viewer, team, token, "planner", nil)
		if strings.Contains(m.Embeds[0].Description, "Select up to") || len(m.Components) != 1 {
			t.Fatal("archived planner")
		}
	}
	if _, ok := warTeam5(s, "other", ""); ok {
		t.Fatal("no-team view")
	}
	if _, ok := warTeam5(s, "owner", "cross-room"); ok {
		t.Fatal("cross-room team")
	}
}
func TestP5XI(t *testing.T) {
	_, team := warFixture5()
	ids := []string{}
	for i := 0; i < 11; i++ {
		ids = append(ids, team.Purchases[i].Player.ID)
	}
	if b, ok := warXI5(team, ids); !ok || !strings.Contains(b, "VALID XI") {
		t.Fatal(b)
	}
	if _, ok := warXI5(team, ids[:10]); ok {
		t.Fatal("incomplete XI")
	}
	dup := append([]string(nil), ids...)
	dup[1] = dup[0]
	if _, ok := warXI5(team, dup); ok {
		t.Fatal("duplicate")
	}
	wrong := append([]string(nil), ids...)
	wrong[0] = p3team
	if _, ok := warXI5(team, wrong); ok {
		t.Fatal("unowned")
	}
	os := append([]string(nil), ids[:6]...)
	for i := 17; i < 22; i++ {
		os = append(os, team.Purchases[i].Player.ID)
	}
	if b, ok := warXI5(team, os); ok || !strings.Contains(b, "four overseas") {
		t.Fatal(b)
	}
	noKeeper := []string{}
	for _, p := range team.Purchases[:17] {
		if roleGroup(p.Player.Role) != "WK" && len(noKeeper) < 11 {
			noKeeper = append(noKeeper, p.Player.ID)
		}
	}
	if _, ok := warXI5(team, noKeeper); ok {
		t.Fatal("keeper required")
	}
}
func TestP5Session(t *testing.T) {
	g := &InteractionGateway{}
	i := p3Interaction()
	now := time.Now()
	token, ok := g.openWar5(i, p3gen, "room", "owner", p3team, now)
	if !ok {
		t.Fatal("open")
	}
	i.Data.CustomID = "arena3:p5:" + token + ":squad"
	i.Data.ComponentType = 2
	v, _, _, ok := g.readWar5(i, now)
	if !ok || v.Source != i.Message.ID || v.Gen != p3gen {
		t.Fatal("source binding")
	}
	other := i
	other.Member.User.ID = "100000000000000099"
	if _, _, _, ok := g.readWar5(other, now); ok {
		t.Fatal("actor isolation")
	}
	other = i
	other.Channel = "100000000000000099"
	if _, _, _, ok := g.readWar5(other, now); ok {
		t.Fatal("channel isolation")
	}
	if _, _, _, ok := g.readWar5(i, now.Add(warTTL5)); ok {
		t.Fatal("expired")
	}
	i.Data.CustomID = "arena3:p5:" + token + ":bid"
	if _, _, _, ok := g.readWar5(i, now); ok {
		t.Fatal("mutation")
	}
}
