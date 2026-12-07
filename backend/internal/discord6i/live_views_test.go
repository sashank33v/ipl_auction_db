package discord6i

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestP4LiveStatusAndRound(t *testing.T) {
	n := 1
	deadline := time.Unix(1796000000, 0)
	sold := "SOLD"
	unsold := "UNSOLD"
	p := Player{ID: "now", Name: "Akeal Hosein", Role: "BOWLER", Country: "West Indies", Category: "CAPPED_BOWLER", Base: "2.00", Overseas: true, Status: "IN_AUCTION"}
	s := State{Name: "Test room", Status: "ACTIVE", RoomStatus: "IN_PROGRESS", RoundType: "UNSOLD", Round: 2, Current: &p, Deadline: &deadline, Bid: "2.10", Next: "2.20", Increment: "0.10", Leader: "a", Players: []Player{p, {ID: "m", Name: "Main only", Status: "AVAILABLE", Order: &n, Category: p.Category}, {ID: "u", Name: "Mini only", Status: "UNSOLD", Category: p.Category}, {ID: "s", Name: "Sold", Status: "SOLD", Category: p.Category}, {ID: "z", Name: "Mini failed", Status: "UNSOLD", Category: p.Category}}, UnsoldUpcoming: []string{"u"}, MiniQueue: []MiniEntry4{{ID: "now", Revealed: true}, {ID: "u"}, {ID: "s", Revealed: true, Outcome: &sold}, {ID: "z", Revealed: true, Outcome: &unsold}}, Teams: []Team{{ID: "a", Code: "MI", User: "u"}}, Skip: &SkipState{VoteCount: 1, RequiredVotes: 3, RemainingVotes: 2, Members: []SkipMember{{Team: "a", Voted: true, Required: true}}}, Battle: Battle4{Known: true, Total: 61, Bidders: 4, Recent: []Bid4{{Seq: 81, Team: "a", Amount: "2.10"}}}}
	body := liveDescription4(s)
	for _, v := range []string{"Akeal Hosein", "Overseas", "₹2.10 Cr", "₹2.20 Cr", "<t:1796000000:R>", "61 accepted bids", "MINI ROUND", "2/4 settled", "Mini only", "presence unknown", "SMART SKIP"} {
		if !strings.Contains(body, v) {
			t.Fatalf("missing %q: %s", v, body)
		}
	}
	if strings.Contains(body, "Main only") {
		t.Fatal("main queue mixed with mini round")
	}
	pub := livePanel4(s, "")
	if !validPanel(pub) {
		t.Fatal("invalid public embed")
	}
	fields := map[string]EmbedField4{}
	for _, f := range pub.Body.Embeds[0].Fields {
		fields[f.Name] = f
	}
	if fields["Current bid"].Value != "**₹2.10 Cr**" || !fields["Next minimum"].Inline || !strings.Contains(fields["Deadline"].Value, "<t:1796000000:R>") {
		t.Fatal("public hero field mismatch")
	}
	for _, status := range []string{"PAUSED", "RECOVERING", "COMPLETED", "WAITING"} {
		s.Status = status
		if strings.Contains(liveDescription4(s), "<t:") {
			t.Fatal("fake timer in", status)
		}
	}
	s.Status = "ACTIVE"
	s.Bid = ""
	s.Leader = ""
	s.Battle = Battle4{Known: true}
	if !strings.Contains(liveDescription4(s), "No accepted bid") {
		t.Fatal("reveal state")
	}
	s.Current = nil
	s.LastOutcome = &Outcome4{Kind: "PLAYER_SOLD", Player: "s", Team: "a", Price: "2.00"}
	if !strings.Contains(liveDescription4(s), "SOLD · Sold") {
		t.Fatal("settlement missing")
	}
	s.LastOutcome = &Outcome4{Kind: "PLAYER_UNSOLD", Player: "z"}
	if !strings.Contains(liveDescription4(s), "UNSOLD · Mini failed") {
		t.Fatal("unsold missing")
	}
	s.Presence = nil
	if !strings.Contains(presenceDescription4(s), "UNKNOWN") {
		t.Fatal("unknown fabricated")
	}
	s.Presence = map[string]string{}
	if !strings.Contains(presenceDescription4(s), "DISCONNECTED") {
		t.Fatal("known disconnect")
	}
	s.Presence["u"] = "CONNECTED"
	if !strings.Contains(presenceDescription4(s), "MI · CONNECTED") {
		t.Fatal("connected")
	}
}
func TestP4RecordsAndControls(t *testing.T) {
	n := 1
	s := State{MaxSquad: 25, RoundType: "MAIN", Players: []Player{{ID: "a", Category: "CAPPED_BOWLER", Status: "AVAILABLE", Order: &n}, {ID: "b", Category: "UNCAPPED_BOWLER"}}}
	for i := 0; i < 10; i++ {
		t0 := Team{ID: fmt.Sprint(i), Code: fmt.Sprintf("T%d", i), Purse: "110.00"}
		for j := 0; j < 25; j++ {
			cat := "CAPPED_BOWLER"
			if j%2 == 0 {
				cat = "UNCAPPED_BOWLER"
			}
			t0.Purchases = append(t0.Purchases, Purchase{Player: Player{ID: fmt.Sprintf("%02d-%02d", i, j), Name: fmt.Sprintf("Player %d/%d", i, j), Category: cat}, Price: fmt.Sprintf("%d.10", j+1)})
		}
		s.Teams = append(s.Teams, t0)
	}
	rs := records4(s, nil)
	if len(rs) != 250 || rs[0].cents != 2510 || rs[0].p.Player.ID != "00-24" {
		t.Fatal("price order or deterministic tie")
	}
	for _, r := range records4(s, &s.Players[0].Category) {
		if r.p.Player.Category != "CAPPED_BOWLER" {
			t.Fatal("exact category not enforced")
		}
	}
	if strings.Count(recordsDescription4(s, "", 10), " Cr") != 10 || strings.Count(recordsDescription4(s, "CAPPED_BOWLER", 5), " Cr") != 5 {
		t.Fatal("record limits")
	}
	if !strings.Contains(spendingDescription4(s), "₹327.50 Cr") {
		t.Fatal("decimal sum")
	}
	p := render(s, "")[0]
	addControls(&p, p3gen, s)
	if len(p.Body.Components) != 3 {
		t.Fatal("live controls missing")
	}
	count := 0
	for _, row := range p.Body.Components {
		if len(row.Components) > 5 {
			t.Fatal("action row limit")
		}
		for _, c := range row.Components {
			count++
			var values []string
			if len(c.Options) > 0 {
				values = []string{c.Options[0].Value}
			}
			g, a, v, ok := parseControl(c.CustomID, values)
			if !ok || g != p3gen || controlPanel(a) != "live" {
				t.Fatal("source binding")
			}
			_, body := privateView(s, "owner", a, v)
			if len([]rune(body)) > 3900 {
				t.Fatal("private body too long")
			}
		}
	}
	if count != 10 {
		t.Fatal("expected ten live controls")
	}

	expected := []string{
		"live", "queue", "skip", "myteam",
		"battle", "categories", "records",
		"spending", "presence", "category",
	}

	for _, action := range expected {
		found := false

		for _, row := range p.Body.Components {
			for _, c := range row.Components {
				if c.CustomID == controlID(p3gen, action) {
					found = true
				}
			}
		}

		if !found {
			t.Fatalf("missing required control: %s", action)
		}
	}
	for _, a := range []string{"bid", "vote", "resume", "sell", "start", "pause"} {
		if _, _, _, ok := parseControl(controlID(p3gen, a), nil); ok {
			t.Fatal("write action accepted")
		}
	}
	_, b := privateView(s, "owner", "category", strings.Repeat("a", 64))
	if !strings.Contains(b, "no longer available") {
		t.Fatal("unknown category")
	}
	for _, p := range render(s, "") {
		if !validPanel(p) {
			t.Fatal("panel bounds")
		}
		raw, _ := json.Marshal(p.Body)
		if !strings.Contains(string(raw), `"parse":[]`) {
			t.Fatal("mentions enabled")
		}
	}
}
func TestP4LeaderCrestReceipt(t *testing.T) {
	ch := "100000000000000004"
	id := "100000000000000003"
	name := "mi-logo-abc.png"
	r := panelReceipt{Embeds: []Embed{{Author: &EmbedAuthor4{Name: "MI leads", IconURL: "https://cdn.discordapp.com/attachments/" + ch + "/" + id + "/" + name + "?x=1"}}}}
	got := receiptAttachments(ch, r)
	if len(got) != 1 || got[0].Filename != name || got[0].ID != id {
		t.Fatal("crest receipt")
	}
	if len(receiptAttachments("100000000000000005", r)) != 0 {
		t.Fatal("cross-channel receipt")
	}
}
