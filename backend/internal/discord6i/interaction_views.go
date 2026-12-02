package discord6i

import (
	"fmt"
	"strings"
)

type Component struct {
	Type        int            `json:"type"`
	Style       int            `json:"style,omitempty"`
	Label       string         `json:"label,omitempty"`
	CustomID    string         `json:"custom_id,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
	Components  []Component    `json:"components,omitempty"`
}
type SelectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func controlID(gen, action string) string { return "arena3:" + gen + ":" + action }
func button3(gen, action, label string) Component {
	return Component{Type: 2, Style: 2, Label: label, CustomID: controlID(gen, action)}
}
func addControls(p *Panel, gen string, s State) {
	if !uuid.MatchString(gen) {
		return
	}
	switch p.Key {
	case "live":
		p.Body.Components = []Component{{Type: 1, Components: []Component{button3(gen, "live", "Auction snapshot"), button3(gen, "queue", "Upcoming pool"), button3(gen, "skip", "Smart Skip")}}}
	case "teams":
		p.Body.Components = []Component{{Type: 1, Components: []Component{button3(gen, "own", "My franchise"), button3(gen, "compare", "Compare franchises")}}}
		opts := []SelectOption{}
		for _, t := range s.Teams {
			if uuid.MatchString(t.ID) && len(opts) < 25 {
				opts = append(opts, SelectOption{cut(clean(t.Code)+" · "+clean(t.Name), 90), t.ID})
			}
		}
		if len(opts) > 0 {
			p.Body.Components = append(p.Body.Components, Component{Type: 1, Components: []Component{{Type: 3, CustomID: controlID(gen, "team"), Placeholder: "View a franchise", Options: opts}}})
		}
		p.Body.Components = append(p.Body.Components, Component{Type: 1, Components: []Component{{Type: 3, CustomID: controlID(gen, "role"), Placeholder: "Filter my squad by role", Options: []SelectOption{{"All roles", "ALL"}, {"Batters", "BAT"}, {"Bowlers", "BOWL"}, {"All-rounders", "AR"}, {"Wicketkeepers", "WK"}}}}})
	}
}
func parseControl(id string, values []string) (gen, action, value string, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[0] != "arena3" || !uuid.MatchString(parts[1]) {
		return
	}
	gen, action = parts[1], parts[2]
	switch action {
	case "live", "queue", "skip", "own", "compare":
		ok = len(values) == 0
	case "team":
		if len(values) == 1 && uuid.MatchString(values[0]) {
			value = values[0]
			ok = true
		}
	case "role":
		if len(values) == 1 {
			switch values[0] {
			case "ALL", "BAT", "BOWL", "AR", "WK":
				value = values[0]
				ok = true
			}
		}
	}
	return
}
func controlPanel(action string) string {
	switch action {
	case "live", "queue", "skip":
		return "live"
	case "own", "compare", "team", "role":
		return "teams"
	}
	return ""
}
func roleGroup(role string) string {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "BAT", "BATTER", "BATSMAN", "BATSMEN":
		return "BAT"
	case "BOWL", "BOWLER":
		return "BOWL"
	case "AR", "ALL_ROUNDER", "ALL-ROUNDER", "ALL ROUNDER", "ALLROUNDERS", "ALLROUNDER":
		return "AR"
	case "WK", "WICKETKEEPER", "WICKET_KEEPER", "WICKET-KEEPER", "WICKETKEEPER BATTER", "WICKETKEEPER_BATSMAN", "WICKETKEEPER_BATTER", "WK-BAT":
		return "WK"
	}
	return strings.ToUpper(role)
}
func privateView(s State, user, action, value string) (string, string) {
	switch action {
	case "live":
		return "Auction snapshot", render(s, "")[0].Body.Embeds[0].Description
	case "skip":
		if s.Skip == nil {
			return "Smart Skip", "No active Smart Skip voting state."
		}
		return "Smart Skip · read only", fmt.Sprintf("%d votes · %d required · %d remaining\nVote only on the Arena website.", s.Skip.VoteCount, s.Skip.RequiredVotes, s.Skip.RemainingVotes)
	case "queue":
		var b strings.Builder
		n := 0
		add := func(p Player) {
			if n < 15 {
				n++
				fmt.Fprintf(&b, "%d. %s · %s · %s\n", n, clean(p.Name), clean(p.Role), money(p.Base))
			}
		}
		if s.RoundType == "UNSOLD" {
			for _, id := range s.UnsoldUpcoming {
				for _, p := range s.Players {
					if p.ID == id {
						add(p)
						break
					}
				}
			}
		} else {
			for _, p := range s.Players {
				if p.Status == "AVAILABLE" && p.Order != nil {
					add(p)
				}
			}
		}
		if n == 0 {
			return "Upcoming pool", "No queued players in this round."
		}
		return "Upcoming pool · first 15", b.String()
	case "compare":
		var b strings.Builder
		for _, t := range s.Teams {
			fmt.Fprintf(&b, "**%s** · %s left · %d/%d squad · %d overseas\n", clean(t.Code), money(t.Purse), len(t.Purchases), s.MaxSquad, t.Overseas)
		}
		if b.Len() == 0 {
			return "Franchises", "No franchises selected yet."
		}
		return "Franchise comparison", b.String()
	case "own", "role", "team":
		for _, t := range s.Teams {
			if (action == "team" && t.ID == value) || (action != "team" && t.User == user) {
				var b strings.Builder
				fmt.Fprintf(&b, "**Purse:** %s · **Squad:** %d/%d · **Overseas:** %d/%d\n\n", money(t.Purse), len(t.Purchases), s.MaxSquad, t.Overseas, s.MaxOverseas)
				n := 0
				for _, p := range t.Purchases {
					if action == "role" && value != "ALL" && roleGroup(p.Player.Role) != value {
						continue
					}
					n++
					fmt.Fprintf(&b, "%d. %s · %s · %s%s\n", n, cut(clean(p.Player.Name), 75), clean(p.Player.Role), money(p.Price), map[bool]string{true: " ✈"}[p.Player.Overseas])
				}
				if n == 0 {
					b.WriteString("No matching purchases yet.")
				}
				return clean(t.Code) + " · squad", b.String()
			}
		}
		return "Franchise unavailable", "No matching franchise in this room."
	}
	return "Unavailable", "This control is no longer supported."
}
