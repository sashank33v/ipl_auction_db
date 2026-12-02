package discord6i

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestP2VerifiedMediaReceipt(t *testing.T) {
	f := builtin("player-fallback.png")
	for _, tc := range []struct {
		name         string
		firstStatus  int
		attach       bool
		wantVerified bool
		wantCalls    int
		wantErr      bool
	}{
		{"accepted", 200, true, true, 1, false},
		{"missing attachment", 200, false, false, 1, false},
		{"rejected fallback", 400, false, false, 2, false},
		{"throttle", 429, false, false, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
						t.Error("expected multipart")
					}
					if tc.firstStatus != 200 {
						w.WriteHeader(tc.firstStatus)
						if tc.firstStatus == 429 {
							_, _ = w.Write([]byte(`{"retry_after":1}`))
						}
						return
					}
				} else if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
					t.Error("expected JSON fallback")
				}
				receipt := panelReceipt{ID: "100000000000000001", Author: Identity{ID: "100000000000000002", Bot: true}}
				if tc.attach {
					receipt.Attachments = []discordAttachment{{ID: "100000000000000003", Filename: f.Name}}
				}
				_ = json.NewEncoder(w).Encode(receipt)
			}))
			defer server.Close()
			c := NewClient("test")
			c.base = server.URL
			worker := &Worker{Discord: c, Metrics: &Metrics{}, bot: "100000000000000002"}
			p := panel("live", "live-auction", "title", "desc", "attachment://"+f.Name)
			p.Files = []mediaFile{f}
			var receipt panelReceipt
			verified, e := worker.sendPanel(context.Background(), "PATCH", "/channels/100000000000000004/messages/100000000000000001", p, nil, &receipt)
			if verified != tc.wantVerified || (e != nil) != tc.wantErr || calls != tc.wantCalls {
				t.Fatalf("verified=%v err=%v calls=%d", verified, e, calls)
			}
		})
	}
}
