package discord6i

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

type Embed struct {
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Thumbnail   *Thumbnail        `json:"thumbnail,omitempty"`
	Image       *Thumbnail        `json:"image,omitempty"`
	Color       int               `json:"color,omitempty"`
	Footer      map[string]string `json:"footer"`
}
type Thumbnail struct {
	URL string `json:"url"`
}
type Message struct {
	Content    string              `json:"content"`
	Components []Component         `json:"components,omitempty"`
	Embeds     []Embed             `json:"embeds"`
	Allowed    map[string][]string `json:"allowed_mentions"`
	Nonce      string              `json:"nonce,omitempty"`
	Enforce    bool                `json:"enforce_nonce,omitempty"`
}
type Panel struct {
	Key, Channel string
	Body         Message
	Files        []mediaFile `json:"-"`
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
func clean(s string) string {
	s = strings.NewReplacer("\n", " ", "\r", " ", "@", "＠", "`", "'", "<", "‹", ">", "›", "*", "∗", "_", "﹏", "~", "∼", "|", "¦", "[", "(", "]", ")", "\\", "/").Replace(s)
	return cut(s, 150)
}
func val(s string) string {
	if s == "" {
		return "—"
	}
	return clean(s)
}
func imageURL(raw, origin string) string {
	if raw == "" || origin == "" {
		return ""
	}
	base, e := url.Parse(origin)
	if e != nil {
		return ""
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil {
		return ""
	}
	if !u.IsAbs() {
		if !strings.HasPrefix(u.Path, "/assets/players/") || strings.HasPrefix(raw, "//") {
			return ""
		}
		u = base.ResolveReference(u)
	}
	if u.Scheme != "https" || u.Host != base.Host || !strings.HasPrefix(u.Path, "/assets/players/") {
		return ""
	}
	return u.String()
}
func panel(key, ch, title, desc, photo string) Panel {
	e := Embed{Title: cut(title, 250), Description: cut(desc, 3900), Footer: map[string]string{"text": "Arena • " + key}}
	if photo != "" {
		e.Thumbnail = &Thumbnail{photo}
	}
	return Panel{Key: key, Channel: ch, Body: Message{Content: "", Embeds: []Embed{e}, Allowed: map[string][]string{"parse": {}}}}
}
func render(s State, origin string) []Panel {
	name := clean(s.Name)
	live := fmt.Sprintf("**Room:** %s · %s\n**Auction:** %s · %s round %d\n**Participants:** %d/%d\n**Committed sequence:** %d\n", name, clean(s.RoomStatus), clean(s.Status), val(s.RoundType), s.Round, s.Participants, s.Capacity, s.Sequence)
	if s.UnsoldPhase != "" {
		live += "**Unsold phase:** " + clean(s.UnsoldPhase) + "\n"
	}
	photo := ""
	leader := "—"
	for _, t := range s.Teams {
		if t.ID == s.Leader {
			leader = clean(t.Code)
		}
	}
	if p := s.Current; p != nil {
		live += fmt.Sprintf("\n**Current player:** %s\n%s · %s · %s\n**Base:** ₹%s Cr · **Current bid:** %s\n**Leader:** %s · **Next minimum:** ₹%s Cr · **Increment:** ₹%s Cr\n", clean(p.Name), clean(p.Role), clean(p.Country), clean(p.Category), val(p.Base), money(s.Bid), leader, val(s.Next), val(s.Increment))
		photo = imageURL(p.Image, origin)
		if s.Status == "ACTIVE" && s.Deadline != nil {
			live += fmt.Sprintf("**Deadline:** <t:%d:R> (<t:%d:T>)\n", s.Deadline.Unix(), s.Deadline.Unix())
		}
		if s.Skip != nil {
			live += fmt.Sprintf("**Smart Skip:** %d votes · %d required · %d remaining\n", s.Skip.VoteCount, s.Skip.RequiredVotes, s.Skip.RemainingVotes)
			for _, m := range s.Skip.Members {
				code := ""
				for _, t := range s.Teams {
					if t.ID == m.Team {
						code = clean(t.Code)
						break
					}
				}
				if code == "" {
					continue
				}
				state := "waiting"
				if !m.Required {
					state = "leader / not required"
				} else if m.Voted {
					state = "skipped"
				}
				if m.CancelUsed {
					state += " · cancel used"
				}
				live += fmt.Sprintf("%s: %s\n", code, state)
			}
		}
	}
	counts := map[string]int{}
	category := map[string]int{}
	totalCat := 0
	var upcoming []string
	for _, p := range s.Players {
		counts[p.Status]++
		if s.Current != nil && p.Category == s.Current.Category {
			category[p.Status]++
			totalCat++
		}
		if p.Status == "AVAILABLE" && p.Order != nil && len(upcoming) < 5 {
			upcoming = append(upcoming, clean(p.Name))
		}
	}
	live += fmt.Sprintf("\n**Pool:** %d players · %d sold · %d unsold · %d available\n", len(s.Players), counts["SOLD"], counts["UNSOLD"], counts["AVAILABLE"])
	if totalCat > 0 {
		live += fmt.Sprintf("**Current category:** %d/%d settled\n", category["SOLD"]+category["UNSOLD"], totalCat)
	}
	if s.RoundType == "UNSOLD" && len(s.UnsoldUpcoming) > 0 {
		var names []string
		for _, id := range s.UnsoldUpcoming {
			for _, p := range s.Players {
				if p.ID == id {
					names = append(names, clean(p.Name))
					break
				}
			}
			if len(names) >= 5 {
				break
			}
		}
		if len(names) > 0 {
			live += "**Upcoming mini-auction queue:** " + strings.Join(names, ", ") + "\n"
		}
	}
	if s.RoundType != "UNSOLD" && len(upcoming) > 0 {
		live += "**Upcoming main queue:** " + strings.Join(upcoming, ", ") + "\n"
	}
	live += "\nRead-only companion · bid on the Arena website. Updates may lag the live auction."
	out := []Panel{panel("live", "live-auction", "🏏 Live auction", live, photo)}
	roster := "**Franchise overview**\n"
	for _, t := range s.Teams {
		presence := s.Presence[t.User]
		if presence == "" {
			presence = "UNKNOWN"
			if s.Presence != nil {
				presence = "DISCONNECTED"
			}
		}
		roster += fmt.Sprintf("%s — ₹%s Cr · %d/%d players · %d overseas · %s\n", clean(t.Code), val(t.Purse), len(t.Purchases), s.MaxSquad, t.Overseas, clean(presence))
	}
	if len(s.Teams) == 0 {
		roster += "No franchises yet."
	}
	out = append(out, panel("teams", "franchises", "Franchises", roster, ""))
	for _, t := range s.Teams {
		body := fmt.Sprintf("**Remaining purse:** ₹%s Cr\n**Squad:** %d/%d (minimum %d) · Domestic %d · Overseas %d/%d\n\n", val(t.Purse), len(t.Purchases), s.MaxSquad, s.MinSquad, len(t.Purchases)-t.Overseas, t.Overseas, s.MaxOverseas)
		for i, p := range t.Purchases {
			body += fmt.Sprintf("%d. %s — ₹%s Cr%s\n", i+1, cut(clean(p.Player.Name), 85), val(p.Price), map[bool]string{true: " ✈", false: ""}[p.Player.Overseas])
		}
		out = append(out, panel("team-"+t.ID, "franchises", clean(t.Code)+" · purchases", body, ""))
	}
	out = append(out, panel("commentary", "commentary", "Auction commentary", commentary(s), ""))
	return out
}
func money(v string) string {
	if v == "" {
		return "—"
	}
	return "₹" + clean(v) + " Cr"
}
func commentary(s State) string {
	players := map[string]string{}
	teams := map[string]string{}
	for _, p := range s.Players {
		players[p.ID] = clean(p.Name)
	}
	for _, t := range s.Teams {
		teams[t.ID] = clean(t.Code)
	}
	var lines []string
	for _, e := range s.Events {
		var p struct {
			Player string `json:"room_player_id"`
			Team   string `json:"team_id"`
			Amount string `json:"amount"`
			Price  string `json:"purchase_price"`
		}
		if json.Unmarshal(e.Payload, &p) != nil {
			continue
		}
		pn, tn := players[p.Player], teams[p.Team]
		line := ""
		switch e.Type {
		case "PLAYER_NOMINATED":
			if pn != "" {
				line = "Now auctioning: " + pn
			}
		case "BID_ACCEPTED":
			if pn != "" && tn != "" && p.Amount != "" {
				line = tn + " leads for " + pn + " at " + money(p.Amount)
			}
		case "PLAYER_SOLD":
			if pn != "" && tn != "" && p.Price != "" {
				line = "SOLD · " + pn + " → " + tn + " for " + money(p.Price)
			}
		case "PLAYER_UNSOLD":
			if pn != "" {
				line = "UNSOLD · " + pn
			}
		case "AUCTION_PAUSED":
			line = "Auction paused"
		case "AUCTION_RESUMED":
			line = "Auction resumed"
		case "AUCTION_COMPLETED":
			line = "Auction completed · final squads are frozen"
		case "SKIP_VOTE_CAST":
			line = "Smart Skip vote recorded"
		case "SKIP_VOTE_CANCELLED":
			line = "Smart Skip vote cancelled"
		}
		if line != "" {
			lines = append(lines, fmt.Sprintf("#%d · %s", e.Seq, line))
		}
		if len(lines) == 8 {
			break
		}
	}
	if len(lines) == 0 {
		return "No supported committed events yet."
	}
	return strings.Join(lines, "\n") + "\n\nLatest committed events · newest first."
}
func validPanel(p Panel) bool {
	if len(p.Body.Embeds) != 1 {
		return false
	}
	e := p.Body.Embeds[0]
	return utf8.RuneCountInString(e.Title) <= 256 && utf8.RuneCountInString(e.Description) <= 4096 && len(p.Body.Allowed["parse"]) == 0
}
