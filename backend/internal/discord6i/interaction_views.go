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
	MaxValues   int            `json:"max_values,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
	Components  []Component    `json:"components,omitempty"`
}
type SelectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func controlID(gen, action string) string { return "arena3:" + gen + ":" + action }
func button3(gen, action, label string) Component {
	style := 2
	if action == "myteam" || action == "own" {
		style = 1
	}
	return Component{Type: 2, Style: style, Label: label, CustomID: controlID(gen, action)}
}
func addControls(p *Panel, gen string, s State) {
	if !uuid.MatchString(gen) {
		return
	}
	switch p.Key {
	case "live":
		p.Body.Components = []Component{{Type: 1, Components: []Component{button3(gen, "live", "Player & snapshot"), button3(gen, "queue", "Upcoming pool"), button3(gen, "skip", "Smart Skip status"), button3(gen, "myteam", "My War Room")}}, {Type: 1, Components: []Component{button3(gen, "battle", "Bid battle"), button3(gen, "categories", "Category progress"), button3(gen, "records", "Top 10 sales"), button3(gen, "spending", "Spending"), button3(gen, "presence", "Room overview")}}}
		opts := categoryOptions4(s)
		if len(opts) > 0 {
			p.Body.Components = append(p.Body.Components, Component{Type: 1, Components: []Component{{Type: 3, CustomID: controlID(gen, "category"), Placeholder: "Top 5 sales by category", Options: opts}}})
		}
	case "teams":
		p.Body.Components = []Component{{Type: 1, Components: []Component{button3(gen, "own", "My Team Preview"), button3(gen, "compare", "Compare franchises"), button3(gen, "history", "My purchases"), button3(gen, "planner", "Playing XI"), button3(gen, "finance", "Spending Analysis")}}}
		opts := []SelectOption{}
		for _, t := range s.Teams {
			if uuid.MatchString(t.ID) && len(opts) < 25 {
				opts = append(opts, SelectOption{cut(clean(t.Code)+" · "+clean(t.Name), 90), t.ID})
			}
		}
		if len(opts) > 0 {
			p.Body.Components = append(p.Body.Components, Component{Type: 1, Components: []Component{{Type: 3, CustomID: controlID(gen, "team"), Placeholder: "View a franchise", Options: opts}}})
		}
		p.Body.Components = append(p.Body.Components, Component{Type: 1, Components: []Component{{Type: 3, CustomID: controlID(gen, "role"), Placeholder: "Filter my squad by role", Options: []SelectOption{{"All roles", "ALL"}, {"Batters", "BAT"}, {"Bowlers", "BOWL"}, {"All-rounders", "AR"}, {"Wicketkeepers", "WK"}, {"Domestic", "IND"}, {"Overseas", "OS"}}}}})
	case "commentary":
		p.Body.Components = []Component{{
			Type: 1, Components: []Component{{
				Type:        3,
				CustomID:    controlID(gen, "commentary_filter"),
				Placeholder: "Filter recent commentary",
				Options: []SelectOption{
					{"All recent events", "ALL"},
					{"Accepted bids", "BID"},
					{"Sold players", "SOLD"},
					{"Unsold players", "UNSOLD"},
					{"Player reveals", "REVEAL"},
					{"Auction lifecycle", "ROOM"},
					{"Smart Skip", "SKIP"},
				},
			}},
		}}
	default:
		if strings.HasPrefix(p.Key, "team-") &&
			uuid.MatchString(strings.TrimPrefix(p.Key, "team-")) {
			p.Body.Components = []Component{
				{
					Type: 1,
					Components: []Component{
						button3(gen, p.Key, "View Squad & Purchases"),
					},
				},
			}
		}
	}
}
func parseControl(id string, values []string) (gen, action, value string, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[0] != "arena3" || !uuid.MatchString(parts[1]) {
		return
	}
	gen, action = parts[1], parts[2]
	switch action {
	case "live", "queue", "skip", "own", "compare", "battle", "categories", "records", "spending", "presence", "history", "planner", "finance", "myteam":
		ok = len(values) == 0
	case "commentary_filter":
		if len(values) == 1 {
			switch values[0] {
			case "ALL", "BID", "SOLD", "UNSOLD", "REVEAL", "ROOM", "SKIP":
				value = values[0]
				ok = true
			}
		}
	case "category":
		if len(values) == 1 && categoryToken4.MatchString(values[0]) {
			value = values[0]
			ok = true
		}
	case "team":
		if len(values) == 1 && uuid.MatchString(values[0]) {
			value = values[0]
			ok = true
		}
	case "role":
		if len(values) == 1 {
			switch values[0] {
			case "ALL", "BAT", "BOWL", "AR", "WK", "IND", "OS":
				value = values[0]
				ok = true
			}
		}
	}
	if strings.HasPrefix(action, "team-") &&
		uuid.MatchString(strings.TrimPrefix(action, "team-")) &&
		len(values) == 0 {
		value = strings.TrimPrefix(action, "team-")
		ok = true
	}
	return
}
func controlPanel(action string) string {
	if action == "commentary_filter" {
		return "commentary"
	}
	if strings.HasPrefix(action, "team-") &&
		uuid.MatchString(strings.TrimPrefix(action, "team-")) {
		return action
	}
	switch action {
	case "live", "queue", "skip", "battle", "categories", "records", "spending", "presence", "category", "myteam":
		return "live"
	case "own", "compare", "team", "role", "history", "planner", "finance":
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
	case "commentary_filter":
		return "Recent commentary / " + clean(value),
			commentary(signatureEventFilter(s, value)) +
				"\n\nFiltered from the recent committed-event window."
	case "live":
		return "Auction snapshot", liveDescription4(s)
	case "skip":
		return "Smart Skip · read only", skipDescription4(s)
	case "queue":
		return "Upcoming pool · first 15", queueDescription4(s, 15)
	case "battle":
		return "Bid battle · current nomination", battleDescription4(s, 15)
	case "categories":
		return "Category progress", categoriesDescription4(s)
	case "records":
		return "Auction records · top 10 sales", recordsDescription4(s, "", 10)
	case "category":
		for _, c := range categories4(s) {
			if categoryID4(c) == value {
				return "Top 5 · " + clean(c), recordsDescription4(s, c, 5)
			}
		}
		return "Category unavailable", "This category is no longer available in this room."
	case "spending":
		return "Franchise spending leaderboard", spendingDescription4(s)
	case "presence":
		return "Arena participant status", presenceDescription4(s)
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
					if action == "role" && !signatureFilter(p.Player, value) {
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
