package discord6i

import (
	"strconv"
	"testing"
)

func Test6IBotVoiceConnect(t *testing.T) {
	const g = "100000000000000001"
	const b = "100000000000000002"
	const u = "100000000000000003"
	parse := func(v string) uint64 {
		n, e := strconv.ParseUint(v, 10, 64)
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	for _, name := range []string{"arena-category", "live-auction", "franchises", "commentary", "auction-chat", "auction-voice"} {
		for _, archived := range []bool{false, true} {
			p := permissions(g, b, name, []string{u}, archived)
			if len(p) != 3 {
				t.Fatal("unexpected overwrite count")
			}
			if parse(p[0].Deny)&(view|connect) != view|connect {
				t.Fatal("outsider denial weakened")
			}
			effective := ((view | connect | manageChannels | manageRoles) &^ parse(p[0].Deny) &^ parse(p[1].Deny)) | parse(p[1].Allow)
			if effective&(view|connect|manageChannels|manageRoles) != view|connect|manageChannels|manageRoles {
				t.Fatalf("bot locked out: %s", name)
			}
			if parse(p[1].Allow)&(manageRoles|(1<<3)) != 0 {
				t.Fatal("unexpected elevated channel override")
			}
			if (parse(p[2].Allow)&connect != 0) != (!archived && name == "auction-voice") {
				t.Fatal("incorrect member voice access")
			}
		}
	}
}
