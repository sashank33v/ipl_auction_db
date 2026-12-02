package discord6i

import (
	"strconv"
	"testing"
)

func Test6IAutomaticProvisioningPermissions(t *testing.T) {
	const g = "100000000000000001"
	const b = "100000000000000002"
	const u = "100000000000000003"
	parse := func(s string) uint64 {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	effective := func(base uint64, everyone, member Overwrite) uint64 {
		return (((base &^ parse(everyone.Deny)) | parse(everyone.Allow)) &^ parse(member.Deny)) | parse(member.Allow)
	}
	names := []string{"arena-generation", "live-auction", "franchises", "commentary", "auction-chat", "auction-voice"}
	for _, name := range names {
		for _, archived := range []bool{false, true} {
			for _, members := range [][]string{nil, {u}} {
				p := permissions(g, b, name, members, archived)
				if len(p) != 2+len(members) {
					t.Fatalf("%s: invalid overwrites", name)
				}
				if p[0].ID != g || p[0].Type != 0 || parse(p[0].Allow) != 0 || parse(p[0].Deny) != view|connect {
					t.Fatal("outsider ACL changed")
				}
				if p[1].ID != b || p[1].Type != 1 || parse(p[1].Allow) != requiredBot&^manageRoles || parse(p[1].Deny) != 0 {
					t.Fatal("bot ACL not creation-safe")
				}
				if effective(requiredBot, p[0], p[1]) != requiredBot {
					t.Fatalf("%s: required guild permissions lost", name)
				}
				for _, entry := range p {
					if (parse(entry.Allow)|parse(entry.Deny))&^(requiredBot&^manageRoles) != 0 {
						t.Fatal("overwrite outside permitted mask")
					}
					if parse(entry.Allow)&parse(entry.Deny) != 0 {
						t.Fatal("contradictory overwrite")
					}
				}
				if len(members) == 0 {
					continue
				}
				want := view | history
				if !archived && name == "auction-chat" {
					want |= send
				}
				if !archived && name == "auction-voice" {
					want |= connect | speak | voiceActivities
				}
				if effective(0, p[0], p[2]) != want {
					t.Fatalf("%s archived=%t: member permissions incorrect", name, archived)
				}
				if parse(p[2].Deny)&createInvite == 0 {
					t.Fatal("participant can create invites")
				}
			}
		}
	}
}
