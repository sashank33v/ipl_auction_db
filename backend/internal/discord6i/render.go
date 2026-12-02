package discord6i

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

type EmbedAuthor4 struct {
	Name    string `json:"name"`
	IconURL string `json:"icon_url,omitempty"`
}
type EmbedField4 struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}
type Embed struct {
	Fields      []EmbedField4     `json:"fields,omitempty"`
	Author      *EmbedAuthor4     `json:"author,omitempty"`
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
	photo := ""
	if s.Current != nil {
		photo = imageURL(s.Current.Image, origin)
	}
	out := []Panel{livePanel4(s, photo)}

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
	total := utf8.RuneCountInString(e.Title) + utf8.RuneCountInString(e.Description) + utf8.RuneCountInString(e.Footer["text"])
	if e.Author != nil {
		total += utf8.RuneCountInString(e.Author.Name)
		if utf8.RuneCountInString(e.Author.Name) > 256 {
			return false
		}
	}
	if len(e.Fields) > 25 {
		return false
	}
	for _, f := range e.Fields {
		n, v := utf8.RuneCountInString(f.Name), utf8.RuneCountInString(f.Value)
		if n == 0 || n > 256 || v == 0 || v > 1024 {
			return false
		}
		total += n + v
	}
	return total <= 6000 && utf8.RuneCountInString(e.Title) <= 256 && utf8.RuneCountInString(e.Description) <= 4096 && len(p.Body.Allowed["parse"]) == 0
}
