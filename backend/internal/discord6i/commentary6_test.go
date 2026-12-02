package discord6i

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func fixture6(seq int64, kind, player, team, cat, raw string) narrationEvent6 {
	return narrationEvent6{seq: seq, kind: kind, player: player, team: team, category: cat, playerID: player, raw: json.RawMessage(raw)}
}
func TestP6Replay(t *testing.T) {
	var events []narrationEvent6
	push := func(kind, p, team, cat, raw string) {
		events = append(events, fixture6(int64(len(events)+1), kind, p, team, cat, raw))
	}
	for i := 0; i < 543; i++ {
		p := fmt.Sprintf("Player %d", i)
		cat := fmt.Sprintf("Category %d", i/50)
		push("PLAYER_NOMINATED", p, "", cat, `{"round_type":"MAIN"}`)
		bids := 3
		if i == 0 {
			bids = 160
		}
		if i%5 == 4 {
			bids = 0
		}
		for b := 0; b < bids; b++ {
			push("BID_ACCEPTED", p, []string{"MI", "CSK", "RCB", "SRH"}[b%4], cat, fmt.Sprintf(`{"amount":"%d.%02d"}`, 2+b/10, (b%10)*10))
		}
		if bids > 0 {
			b := bids - 1
			push("PLAYER_SOLD", p, []string{"MI", "CSK", "RCB", "SRH"}[b%4], cat, fmt.Sprintf(`{"purchase_price":"%d.%02d"}`, 2+b/10, (b%10)*10))
		} else {
			push("PLAYER_UNSOLD", p, "", cat, `{}`)
		}
	}
	c := newCommentary6()
	var output []string
	seen := []int{}
	blaze, analyst := 0, 0
	for _, e := range events {
		got, err := c.observe(e, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(got, fmt.Sprintf("#%d · ", e.seq)) || len(got) > 420 {
			t.Fatal("bad sequence or length", got)
		}
		if strings.Contains(got, "Blaze —") {
			blaze++
		}
		if strings.Contains(got, "The Analyst —") {
			analyst++
		}
		if e.kind == "BID_ACCEPTED" {
			i := c.recentBidTemplates[len(c.recentBidTemplates)-1]
			for _, old := range seen {
				if old == i {
					t.Fatal("repeated normalized signature within cooldown", i, e.seq)
				}
			}
			seen = append(seen, i)
			if len(seen) > 12 {
				seen = seen[1:]
			}
			var p payload6
			_ = json.Unmarshal(e.raw, &p)
			for _, fact := range []string{e.team, e.player, crore6(priceHundredths(p.Amount))} {
				if !strings.Contains(got, fact) {
					t.Fatal("missing bid fact", fact, got)
				}
			}
		}
		output = append(output, got)
	}
	if c.sold+c.unsold != 543 || blaze == 0 || analyst == 0 {
		t.Fatal("bad replay totals")
	}
	// Reconstruct at capture boundaries, including mid-battle and later categories.
	for _, boundary := range []int{1, 77, 250, 501, len(events) - 10} {
		r := newCommentary6()
		for _, e := range events[:boundary] {
			if _, err := r.observe(e, false); err != nil {
				t.Fatal(err)
			}
		}
		for i, e := range events[boundary:] {
			got, err := r.observe(e, true)
			if err != nil || got != output[boundary+i] {
				t.Fatalf("restart changed line %d: %q %v", e.seq, got, err)
			}
		}
	}
	t.Logf("543 players, %d events, %d Blaze and %d Analyst lines, 12-bid cooldown, 5 restart boundaries", len(events), blaze, analyst)
}
func TestP6Context(t *testing.T) {
	c := newCommentary6()
	call := func(seq int64, kind, p, team, cat, raw string) string {
		t.Helper()
		v, e := c.observe(fixture6(seq, kind, p, team, cat, raw), true)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	call(1, "PLAYER_NOMINATED", "A", "", "BAT", `{}`)
	call(2, "BID_ACCEPTED", "A", "MI", "BAT", `{"amount":2}`)
	v := call(3, "BID_ACCEPTED", "A", "CSK", "BAT", `{"amount":"2.10"}`)
	if !strings.Contains(v, "2 franchises") {
		t.Fatal(v)
	}
	call(4, "PLAYER_SOLD", "A", "CSK", "BAT", `{"purchase_price":"2.10"}`)
	call(5, "UNSOLD_PLAYER_NOMINATED", "B", "", "BOWL", `{}`)
	if c.player != "" {
		t.Fatal("shortlist treated as nomination")
	}
	call(6, "PLAYER_NOMINATED", "A", "", "BAT", `{"round_type":"UNSOLD"}`)
	v = call(7, "BID_ACCEPTED", "A", "MI", "BAT", `{"amount":"2.20"}`)
	if c.bids != 1 || len(c.bidders) != 1 || strings.Contains(v, "2 franchises") {
		t.Fatal(v)
	}
	v = call(8, "PLAYER_SOLD", "A", "MI", "BAT", `{"purchase_price":"2.20"}`)
	if !strings.Contains(v, "New overall sale-price record") {
		t.Fatal(v)
	}
	call(9, "PLAYER_NOMINATED", "C", "", "BOWL", `{}`)
	v = call(10, "PLAYER_SOLD", "C", "MI", "BOWL", `{"purchase_price":"2.20"}`)
	if strings.Contains(v, "record.") {
		t.Fatal("tie treated as record", v)
	}
	v = call(11, "BID_ACCEPTED", "@everyone", "MI", "BOWL", `{"amount":"3.10"}`)
	if strings.Contains(v, "@everyone") {
		t.Fatal("unsafe mention")
	}
	if _, err := c.observe(fixture6(12, "BID_ACCEPTED", "A", "MI", "BAT", `{"amount":"bad"}`), true); err == nil {
		t.Fatal("malformed price accepted")
	}
}
func BenchmarkP6Narration(b *testing.B) {
	c := newCommentary6()
	_, _ = c.observe(fixture6(1, "PLAYER_NOMINATED", "Player", "", "BAT", `{}`), true)
	v := fixture6(2, "BID_ACCEPTED", "Player", "MI", "BAT", `{"amount":"2.10"}`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v.seq = int64(i + 2)
		if _, err := c.observe(v, true); err != nil {
			b.Fatal(err)
		}
	}
}
