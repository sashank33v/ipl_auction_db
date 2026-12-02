package discord6i

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestP1MarkerRecovery(t *testing.T) {
	b := eventBatch{gen: "g", auction: "a", channel: guild, first: 1, last: 2, body: "#1 · A\n#2 · B"}
	if b.message().Nonce == "" || !b.message().Enforce || !validPanel(Panel{Body: b.message()}) {
		t.Fatal("invalid batch")
	}
	if b.marker() == (eventBatch{gen: "other", auction: "a", first: 1, last: 2}).marker() {
		t.Fatal("generation collision")
	}
	for _, found := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("recovery issued mutation")
			}
			who := member
			if found {
				who = bot
			}
			_ = json.NewEncoder(w).Encode([]historyMessage{{ID: guild, Author: Identity{ID: who}, Embeds: b.message().Embeds}})
		}))
		c := NewClient("secret")
		c.base = srv.URL
		worker := Worker{Discord: c, bot: bot}
		id, e := worker.recoverBatch(context.Background(), &b)
		srv.Close()
		if found && (e != nil || id != guild) || !found && e == nil {
			t.Fatal("incorrect recovery", id, e)
		}
	}
}
