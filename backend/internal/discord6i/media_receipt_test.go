package discord6i

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestP2EmbeddedReceipt(t *testing.T) {
	const ch = "100000000000000004"
	const id = "100000000000000003"
	f := builtin("pbks-badge.png")
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://cdn.discordapp.com/attachments/" + ch + "/" + id + "/" + f.Name + "?ex=1&is=2&hm=3", true},
		{"https://media.discordapp.net/attachments/" + ch + "/" + id + "/" + f.Name, true},
		{"https://cdn.discordapp.com/attachments/100000000000000005/" + id + "/" + f.Name, false},
		{"https://cdn.discordapp.com.evil.example/attachments/" + ch + "/" + id + "/" + f.Name, false},
		{"http://cdn.discordapp.com/attachments/" + ch + "/" + id + "/" + f.Name, false},
		{"https://cdn.discordapp.com/attachments/" + ch + "/123/" + f.Name, false},
		{"https://cdn.discordapp.com/attachments/" + ch + "/" + id + "/different.png", false},
		{"attachment://" + f.Name, false},
	} {
		r := panelReceipt{Embeds: []Embed{{Thumbnail: &Thumbnail{URL: tc.url}}}}
		if mediaReceiptOK([]mediaFile{f}, receiptAttachments(ch, r)) != tc.want {
			t.Errorf("unexpected receipt for %s", tc.url)
		}
	}
}

func TestP2EmbeddedRetention(t *testing.T) {
	const ch = "100000000000000004"
	const mid = "100000000000000001"
	const bot = "100000000000000002"
	const aid = "100000000000000003"
	f := builtin("pbks-badge.png")
	receipt := panelReceipt{ID: mid, Author: Identity{ID: bot, Bot: true}, Embeds: []Embed{{Thumbnail: &Thumbnail{URL: "https://cdn.discordapp.com/attachments/" + ch + "/" + aid + "/" + f.Name}}}}
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == "PATCH" {
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("unexpected upload of retained media")
			}
			var p struct {
				Attachments []struct {
					ID string `json:"id"`
				} `json:"attachments"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil || len(p.Attachments) != 1 || p.Attachments[0].ID != aid {
				t.Errorf("retention request invalid: %v", err)
			}
		}
		_ = json.NewEncoder(w).Encode(receipt)
	}))
	defer s.Close()
	c := NewClient("test")
	c.base = s.URL
	worker := &Worker{Discord: c, Metrics: &Metrics{}, bot: bot}
	p := panel("live", "live-auction", "title", "desc", "attachment://"+f.Name)
	p.Files = []mediaFile{f}
	ok, err := worker.editPanel(context.Background(), ch, mid, p)
	if err != nil || !ok || calls != 2 || worker.Metrics.Media.retained.Load() != 1 {
		t.Fatalf("retention failed %v %v calls=%d", ok, err, calls)
	}
}

func TestP2RejectedRetentionReuploadsOnce(t *testing.T) {
	const ch = "100000000000000004"
	const mid = "100000000000000001"
	const bot = "100000000000000002"
	const aid = "100000000000000003"
	f := builtin("pbks-badge.png")
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(400)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Error(err)
		} else if len(r.MultipartForm.File["files[0]"]) != 1 {
			t.Error("missing reupload")
		}
		_ = json.NewEncoder(w).Encode(panelReceipt{ID: mid, Author: Identity{ID: bot, Bot: true}, Attachments: []discordAttachment{{ID: aid, Filename: f.Name}}})
	}))
	defer s.Close()
	c := NewClient("test")
	c.base = s.URL
	worker := &Worker{Discord: c, Metrics: &Metrics{}, bot: bot}
	p := panel("live", "live-auction", "title", "desc", "attachment://"+f.Name)
	p.Files = []mediaFile{f}
	var receipt panelReceipt
	ok, err := worker.sendPanel(context.Background(), "PATCH", "/channels/"+ch+"/messages/"+mid, p, []discordAttachment{{ID: aid, Filename: f.Name}}, &receipt)
	if !ok || err != nil || calls != 2 {
		t.Fatalf("fresh retry failed %v %v %d", ok, err, calls)
	}
}
