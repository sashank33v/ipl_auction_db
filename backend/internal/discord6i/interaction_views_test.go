package discord6i

import (
	"encoding/json"
	"strings"
	"testing"
)

const p3gen = "12345678-1234-1234-1234-123456789abc"
const p3team = "12345678-1234-1234-1234-123456789abd"

func TestP3Controls(t *testing.T) {
	s := State{Teams: []Team{{ID: p3team, Code: "MI", Name: "Mumbai Indians", User: "owner", Purchases: []Purchase{{Player: Player{Name: "Bowler", Role: "BOWLER"}, Price: "2.00"}, {Player: Player{Name: "Keeper", Role: "WICKET_KEEPER"}, Price: "1.00"}}}}, MaxSquad: 25, MaxOverseas: 8}
	panels := render(s, "")
	for i := range panels {
		addControls(&panels[i], p3gen, s)
	}
	if len(panels[0].Body.Components) != 1 || len(panels[1].Body.Components) != 3 || len(panels[2].Body.Components) != 0 {
		t.Fatal("controls not scoped")
	}
	for _, p := range panels {
		for _, r := range p.Body.Components {
			for _, c := range r.Components {
				if len(c.CustomID) > 100 || len(c.Options) > 25 {
					t.Fatal("component bounds")
				}
				var values []string
				if len(c.Options) > 0 {
					values = []string{c.Options[0].Value}
				}
				gen, act, _, ok := parseControl(c.CustomID, values)
				if !ok || gen != p3gen || controlPanel(act) != p.Key {
					t.Fatal("control roundtrip")
				}
			}
		}
	}
	for _, id := range []string{"bid", "start", "pause", "resume", "sell", "vote", "xi", "unknown"} {
		if _, _, _, ok := parseControl(controlID(p3gen, id), nil); ok {
			t.Fatal("mutation accepted")
		}
	}
	if _, _, _, ok := parseControl(controlID(p3gen, "team"), []string{"bad"}); ok {
		t.Fatal("invalid team")
	}
	if _, _, _, ok := parseControl(controlID(p3gen, "role"), []string{"WK", "BAT"}); ok {
		t.Fatal("multiple values")
	}
	_, body := privateView(s, "owner", "role", "WK")
	if !strings.Contains(body, "Keeper") || strings.Contains(body, "Bowler") {
		t.Fatal("role filter")
	}
	_, body = privateView(s, "other", "own", "")
	if strings.Contains(body, "Keeper") {
		t.Fatal("other team leaked")
	}
	_, body = privateView(s, "owner", "team", "12345678-1234-1234-1234-123456789abe")
	if strings.Contains(body, "Keeper") {
		t.Fatal("unavailable team leaked")
	}
	b, _ := json.Marshal(panels[0].Body)
	if !strings.Contains(string(b), "custom_id") {
		t.Fatal("missing components")
	}
}
func TestP3RoundQueue(t *testing.T) {
	n := 1
	s := State{RoundType: "UNSOLD", UnsoldUpcoming: []string{"u"}, Players: []Player{{ID: "m", Name: "Main", Order: &n, Status: "AVAILABLE"}, {ID: "u", Name: "Unsold", Status: "UNSOLD"}}}
	_, b := privateView(s, "u", "queue", "")
	if !strings.Contains(b, "Unsold") || strings.Contains(b, "Main") {
		t.Fatal("wrong round queue")
	}
}
