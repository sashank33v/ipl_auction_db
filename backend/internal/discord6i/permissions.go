package discord6i

import (
	"errors"
	"sort"
	"strconv"
	"strings"
)

const (
	view            uint64 = 1 << 10
	send            uint64 = 1 << 11
	history         uint64 = 1 << 16
	connect         uint64 = 1 << 20
	speak           uint64 = 1 << 21
	embed           uint64 = 1 << 14
	manageChannels  uint64 = 1 << 4
	manageRoles     uint64 = 1 << 28
	createInvite    uint64 = 1
	attach          uint64 = 1 << 15
	mentionAll      uint64 = 1 << 17
	manageMessages  uint64 = 1 << 13
	manageWebhooks  uint64 = 1 << 29
	publicThreads   uint64 = 1 << 35
	privateThreads  uint64 = 1 << 36
	sendThreads     uint64 = 1 << 38
	appCommands     uint64 = 1 << 31
	voiceActivities uint64 = 1 << 25
)

type Overwrite struct {
	ID    string `json:"id"`
	Type  int    `json:"type"`
	Allow string `json:"allow"`
	Deny  string `json:"deny"`
}

func ow(id string, kind int, a, d uint64) Overwrite {
	return Overwrite{id, kind, strconv.FormatUint(a, 10), strconv.FormatUint(d, 10)}
}

type Channel struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Type       int         `json:"type"`
	Parent     string      `json:"parent_id"`
	Overwrites []Overwrite `json:"permission_overwrites"`
}

var channelKinds = []struct {
	Name string
	Type int
}{{"live-auction", 0}, {"franchises", 0}, {"commentary", 0}, {"auction-chat", 0}, {"auction-voice", 2}}

func permissions(guild, bot, name string, members []string, archived bool) []Overwrite {
	// Only use overwrites the bot can set without Administrator. Guild preflight
	// requires ordinary roles to be restricted. Restore every required operational
	// permission explicitly at both category and child level, including Connect.
	// Manage Roles is inherited from the guild: Discord disallows assigning it
	// in creation overwrites for a non-administrator bot.
	blocked := createInvite
	a := view | history
	d := blocked | send | connect | speak | attach | voiceActivities
	if !archived && name == "auction-chat" {
		a |= send
		d &^= send
	}
	if !archived && name == "auction-voice" {
		a |= connect | speak | voiceActivities
		d &^= connect | speak | voiceActivities
	}
	out := []Overwrite{ow(guild, 0, 0, view|connect), ow(bot, 1, requiredBot&^manageRoles, 0)}
	ids := append([]string(nil), members...)
	sort.Strings(ids)
	for i, id := range ids {
		if id == bot || !snowflake.MatchString(id) || (i > 0 && ids[i-1] == id) {
			continue
		}
		out = append(out, ow(id, 1, a, d))
	}
	return out
}
func equalPermissions(a, b []Overwrite) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]Overwrite{}
	for _, v := range a {
		if _, duplicate := m[v.ID]; duplicate {
			return false
		}
		m[v.ID] = v
	}
	for _, v := range b {
		if expected, ok := m[v.ID]; !ok || expected != v {
			return false
		}
		delete(m, v.ID)
	}
	return true
}

func categoryName(sl Slot) string { return "arena-" + sl.Generation }
func locate(ch []Channel, sl Slot) (*Channel, map[string]Channel, error) {
	var cat *Channel
	seen := map[string]bool{}
	for _, v := range ch {
		if !snowflake.MatchString(v.ID) || seen[v.ID] {
			return nil, nil, errors.New("invalid or duplicate channel identity")
		}
		seen[v.ID] = true
		if v.Name == categoryName(sl) || strings.HasSuffix(v.Name, " · "+categoryName(sl)) {
			if v.Type != 4 || cat != nil {
				return nil, nil, errors.New("ambiguous category")
			}
			x := v
			cat = &x
		}
	}
	if sl.Category != nil && cat != nil && cat.ID != *sl.Category {
		return nil, nil, errors.New("managed category identity changed")
	}
	if sl.Category != nil && cat == nil {
		for _, v := range ch {
			if v.ID == *sl.Category || v.Parent == *sl.Category {
				return nil, nil, errors.New("category renamed or orphaned")
			}
		}
	}
	byName := map[string]Channel{}
	if cat == nil {
		for _, id := range sl.Channels {
			for _, v := range ch {
				if v.ID == id {
					return nil, nil, errors.New("managed child moved")
				}
			}
		}
		return nil, byName, nil
	}
	for _, v := range ch {
		if v.Parent != cat.ID {
			continue
		}
		ok := false
		for _, k := range channelKinds {
			if v.Name == k.Name && v.Type == k.Type {
				ok = true
				break
			}
		}
		if !ok {
			return nil, nil, errors.New("unexpected child in managed category")
		}
		if _, dup := byName[v.Name]; dup {
			return nil, nil, errors.New("duplicate managed child")
		}
		if id := sl.Channels[v.Name]; id != "" && id != v.ID {
			return nil, nil, errors.New("managed child identity changed")
		}
		byName[v.Name] = v
	}
	for name, id := range sl.Channels {
		if _, ok := byName[name]; !ok {
			for _, v := range ch {
				if v.ID == id {
					return nil, nil, errors.New("managed child moved or renamed")
				}
			}
		}
	}
	return cat, byName, nil
}
