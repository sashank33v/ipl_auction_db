package discord6i

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestP1EventText(t *testing.T) {
	for _, v := range []struct{ kind, raw, want string }{{"BID_ACCEPTED", `{"amount":"2.10"}`, "#41 · CSK · ₹2.10 Cr · Player"}, {"BID_ACCEPTED", `{"amount":2.1}`, "#41 · CSK · ₹2.1 Cr · Player"}, {"PLAYER_SOLD", `{"purchase_price":"3.00"}`, "#41 · SOLD · Player → CSK · ₹3.00 Cr"}, {"SKIP_VOTE_CAST", `{"private":"@everyone"}`, "#41 · SKIP VOTE CAST"}} {
		got, e := eventLine(41, v.kind, json.RawMessage(v.raw), "Player", "CSK")
		if e != nil || got != v.want {
			t.Fatalf("%q %v", got, e)
		}
	}
	if _, e := eventLine(42, "BID_ACCEPTED", json.RawMessage(`{"amount":"bad"}`), "Player", "CSK"); e == nil {
		t.Fatal("malformed bid accepted")
	}
	got, e := eventLine(43, "BID_ACCEPTED", json.RawMessage(`{"amount":"2.00"}`), "@everyone", "CSK")
	if e != nil || strings.Contains(got, "@everyone") {
		t.Fatal("unsafe mention")
	}
}
