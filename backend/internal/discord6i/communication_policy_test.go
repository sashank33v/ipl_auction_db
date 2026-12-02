package discord6i

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const p7Guild = "100000000000000001"
const p7Bot = "100000000000000002"
const p7Member = "100000000000000003"
const p7Other = "100000000000000004"

func p7Channels(members []string, archived bool) ([]Channel, Slot) {
	catID := "100000000000000010"
	sl := Slot{Generation: "test-generation", Category: &catID, Channels: map[string]string{}}
	cat := Channel{ID: catID, Name: categoryName(sl), Type: 4, Overwrites: permissions(p7Guild, p7Bot, categoryName(sl), members, archived)}
	all := []Channel{cat}
	for i, k := range channelKinds {
		id := fmt.Sprintf("1000000000000000%02d", 20+i)
		sl.Channels[k.Name] = id
		all = append(all, Channel{ID: id, Name: k.Name, Type: k.Type, Parent: catID, Overwrites: permissions(p7Guild, p7Bot, k.Name, members, archived)})
	}
	return all, sl
}
func TestP7ACL(t *testing.T) {
	for _, archived := range []bool{false, true} {
		all, sl := p7Channels([]string{p7Member}, archived)
		if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, []string{p7Member}, archived); err != nil {
			t.Fatal(err)
		}
		// Actual ACL still contains a revoked member: fail until reconciled.
		if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, nil, archived); err == nil {
			t.Fatal("stale grant accepted")
		}
		if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, []string{p7Other}, archived); err == nil {
			t.Fatal("cross-room grant accepted")
		}
		all, sl = p7Channels(nil, archived)
		if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, nil, archived); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"extra-role", "duplicate", "chat-drift", "voice-drift", "moved", "missing"} {
		t.Run(kind, func(t *testing.T) {
			all, sl := p7Channels([]string{p7Member}, false)
			switch kind {
			case "extra-role":
				all[4].Overwrites = append(all[4].Overwrites, ow(p7Other, 0, view|send, 0))
			case "duplicate":
				all[4].Overwrites[2] = all[4].Overwrites[1]
			case "chat-drift":
				all[4].Overwrites = permissions(p7Guild, p7Bot, "commentary", []string{p7Member}, false)
			case "voice-drift":
				all[5].Overwrites = permissions(p7Guild, p7Bot, "auction-voice", []string{p7Member}, true)
			case "moved":
				all[5].Parent = p7Other
			case "missing":
				all = all[:5]
			}
			if err := checkCommunicationACL(all, sl, p7Guild, p7Bot, []string{p7Member}, false); err == nil {
				t.Fatal("invalid ACL accepted")
			}
		})
	}
}
func TestP7PermissionReceipt(t *testing.T) {
	want := permissions(p7Guild, p7Bot, "auction-chat", []string{p7Member}, false)
	for _, mode := range []string{"ok", "wrong-id", "wrong-acl", "empty", "http-error"} {
		t.Run(mode, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "PATCH" || r.URL.Path != "/channels/"+p7Other {
					t.Error("incorrect request")
				}
				var body struct {
					Overwrites []Overwrite `json:"permission_overwrites"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || !equalPermissions(body.Overwrites, want) {
					t.Error("incorrect requested ACL")
				}
				got := Channel{ID: p7Other, Overwrites: want}
				switch mode {
				case "wrong-id":
					got.ID = p7Member
				case "wrong-acl":
					got.Overwrites = nil
				case "empty":
					w.WriteHeader(204)
					return
				case "http-error":
					w.WriteHeader(403)
					return
				}
				_ = json.NewEncoder(w).Encode(got)
			}))
			defer s.Close()
			c := NewClient("test")
			c.base = s.URL
			err := c.confirmPermissionPatch(context.Background(), p7Other, want)
			if (err == nil) != (mode == "ok") {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}
