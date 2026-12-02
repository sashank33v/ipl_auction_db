package discord6i

import "testing"

func TestP8RetirementLock(t *testing.T) {
	for _, mode := range []string{"locked", "stale-grant", "changed-id", "new-child", "moved", "duplicate", "category-grant", "missing"} {
		t.Run(mode, func(t *testing.T) {
			all, sl := p7Channels(nil, true)
			old := all[0]
			previous := map[string]Channel{}
			for _, ch := range all[1:] {
				previous[ch.Name] = ch
			}
			switch mode {
			case "stale-grant":
				all[1].Overwrites = permissions(p7Guild, p7Bot, all[1].Name, []string{p7Member}, true)
			case "changed-id":
				all[1].ID = p7Other
			case "new-child":
				all = append(all, Channel{ID: p7Other, Name: "unmanaged", Type: 0, Parent: old.ID})
			case "moved":
				all[1].Parent = p7Other
			case "duplicate":
				all[1].ID = all[2].ID
			case "category-grant":
				all[0].Overwrites = permissions(p7Guild, p7Bot, old.Name, []string{p7Member}, true)
			case "missing":
				all = all[:len(all)-1]
			}
			if e := checkRetirementLock(all, sl, old, previous, p7Guild, p7Bot); (e == nil) != (mode == "locked") {
				t.Fatalf("%s: %v", mode, e)
			}
		})
	}
}
func TestP8CreateReceipt(t *testing.T) {
	all, _ := p7Channels(nil, false)
	ch := all[1]
	want := ch.Overwrites
	for _, mode := range []string{"ok", "id", "name", "parent", "type", "acl"} {
		v := ch
		switch mode {
		case "id":
			v.ID = ""
		case "name":
			v.Name = "other"
		case "parent":
			v.Parent = p7Other
		case "type":
			v.Type = 2
		case "acl":
			v.Overwrites = nil
		}
		if e := checkCreatedChannel(v, ch.Name, ch.Type, ch.Parent, want); (e == nil) != (mode == "ok") {
			t.Fatalf("%s: %v", mode, e)
		}
	}
}
