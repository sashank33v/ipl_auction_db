package discord6i

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const warTTL5 = 10 * time.Minute
const warLimit5 = 1024
const warPage5 = 8

type warSession5 struct {
	Gen, Guild, Channel, Source, Discord, Room, User, Team string
	Panel                                                  string
	Expires                                                time.Time
}

func (g *InteractionGateway) openWar5(i interaction3, gen, room, user, team string, now time.Time, sourceKeys ...string) (string, bool) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", false
	}
	token := hex.EncodeToString(raw[:])
	g.warMu.Lock()
	defer g.warMu.Unlock()
	if g.war == nil {
		g.war = make(map[string]warSession5)
	}
	for k, v := range g.war {
		if !now.Before(v.Expires) {
			delete(g.war, k)
		}
	}
	if len(g.war) >= warLimit5 {
		return "", false
	}
	sourceKey := "teams"
	if len(sourceKeys) > 0 {
		sourceKey = sourceKeys[0]
	}

	g.war[token] = warSession5{
		Gen:     gen,
		Guild:   i.Guild,
		Channel: i.Channel,
		Source:  i.Message.ID,
		Discord: i.Member.User.ID,
		Room:    room,
		User:    user,
		Team:    team,
		Panel:   sourceKey,
		Expires: now.Add(warTTL5),
	}
	return token, true
}

func (g *InteractionGateway) readWar5(i interaction3, now time.Time) (warSession5, string, string, bool) {
	p := strings.Split(i.Data.CustomID, ":")
	if len(p) != 4 || p[0] != "arena3" || p[1] != "p5" || len(p[2]) != 32 {
		return warSession5{}, "", "", false
	}
	if _, err := hex.DecodeString(p[2]); err != nil {
		return warSession5{}, "", "", false
	}
	g.warMu.Lock()
	v, ok := g.war[p[2]]
	g.warMu.Unlock()
	if !ok || !now.Before(v.Expires) || v.Discord != i.Member.User.ID || v.Guild != i.Guild || v.Channel != i.Channel {
		return warSession5{}, "", "", false
	}
	n := len(i.Data.Values)
	switch p[3] {
	case "squad", "history", "planner", "finance", "stadium", "compare":
		ok = i.Data.ComponentType == 2 && n == 0
	case "page", "historypage", "filter", "player":
		ok = i.Data.ComponentType == 3 && n == 1
	case "xi_preview":
		ok = i.Data.ComponentType == 3 && n >= 1 && n <= 11
	default:
		ok = false
	}
	return v, p[2], p[3], ok
}

func warTeam5(s State, user, team string) (Team, bool) {
	for _, t := range s.Teams {
		if (team == "" && t.User == user) || (team != "" && t.ID == team) {
			return t, true
		}
	}
	return Team{}, false
}
func warButton5(token, action, label string) Component {
	style := 2
	if action == "squad" {
		style = 1
	}
	return Component{Type: 2, Style: style, Label: label,
		CustomID: "arena3:p5:" + token + ":" + action}
}
func warSelect5(token, action, label string, opts []SelectOption) Component {
	return Component{Type: 1, Components: []Component{{Type: 3, CustomID: "arena3:p5:" + token + ":" + action, Placeholder: label, Options: opts}}}
}
func max5(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func min5(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func warSpend5(t Team) int64 {
	var n int64
	for _, p := range t.Purchases {
		n += cents4(p.Price)
	}
	return n
}
func warSummary5(s State, t Team) string {
	counts := map[string]int{}
	for _, p := range t.Purchases {
		counts[roleGroup(p.Player.Role)]++
	}
	return fmt.Sprintf("**Purse:** %s left · **Spent:** %s\n**Squad:** %d/%d · minimum %d · need %d · slots %d\n**Domestic:** %d · **Overseas:** %d/%d · slots %d\n**Role balance:** BAT %d · BOWL %d · AR %d · WK %d", money(t.Purse), money4(warSpend5(t)), len(t.Purchases), s.MaxSquad, s.MinSquad, max5(0, s.MinSquad-len(t.Purchases)), max5(0, s.MaxSquad-len(t.Purchases)), len(t.Purchases)-t.Overseas, t.Overseas, s.MaxOverseas, max5(0, s.MaxOverseas-t.Overseas), counts["BAT"], counts["BOWL"], counts["AR"], counts["WK"])
}
func warCompare5(s State, user string) string {
	teams := append([]Team(nil), s.Teams...)
	sort.SliceStable(teams, func(i, j int) bool {
		a, b := warSpend5(teams[i]), warSpend5(teams[j])
		if a == b {
			return teams[i].Code < teams[j].Code
		}
		return a > b
	})
	if len(teams) == 0 {
		return "No franchises selected yet."
	}
	var b strings.Builder
	for i, t := range teams {
		own := ""
		if t.User == user {
			own = " · Your franchise"
		}
		fmt.Fprintf(&b, "**%d. %s%s** · spent %s · %s left\n%d/%d squad · %d overseas · %d domestic\n", i+1, clean(t.Code), own, money4(warSpend5(t)), money(t.Purse), len(t.Purchases), s.MaxSquad, t.Overseas, len(t.Purchases)-t.Overseas)
	}
	return b.String()
}
func warFrozen5(s State) bool {
	return s.RoomStatus == "COMPLETED" || s.RoomStatus == "CANCELLED" || s.Status == "COMPLETED"
}
func warXI5(t Team, ids []string) (string, bool) {
	if len(ids) == 0 || len(ids) > 11 {
		return "Choose between 1 and 11 owned players.", false
	}
	owned := map[string]Purchase{}
	for _, p := range t.Purchases {
		owned[p.Player.ID] = p
	}
	seen := map[string]bool{}
	roles := map[string]int{}
	overseas := 0
	var b strings.Builder
	for i, id := range ids {
		p, ok := owned[id]
		if !uuid.MatchString(id) || !ok || seen[id] {
			return "Invalid selection: only unique players from your purchased squad are allowed.", false
		}
		seen[id] = true
		roles[roleGroup(p.Player.Role)]++
		if p.Player.Overseas {
			overseas++
		}
		fmt.Fprintf(&b, "%d. %s · %s\n", i+1, cut(clean(p.Player.Name), 75), clean(p.Player.Role))
	}
	if overseas > 4 {
		return "Invalid selection: maximum four overseas players.", false
	}
	valid := len(ids) == 11 && roles["WK"] > 0
	status := "INCOMPLETE — select 11 players including a wicketkeeper."
	if valid {
		status = "VALID XI — planning only."
	}
	return fmt.Sprintf("**%s**\n%d/11 players · %d/4 overseas · %d wicketkeepers\nBAT %d · BOWL %d · AR %d · WK %d\n\n%s\nNo squad or auction changes saved.", status, len(ids), overseas, roles["WK"], roles["BAT"], roles["BOWL"], roles["AR"], roles["WK"], b.String()), valid
}

// Only private responses use these controls; public controls remain generation-bound.
func warView5(s State, user string, t Team, token, action string, values []string) (Message, *Player) {
	own := t.User == user
	title := clean(t.Code) + " · Franchise War Room"
	if own {
		title += " · Your franchise"
	}
	e := Embed{Title: title, Description: "Read-only franchise dashboard.", Fields: premiumSummaryFields(s, t), Footer: map[string]string{"text": "Arena • private view • controls expire after 10 minutes"}}
	if b, ok := brand(t.Code); ok {
		e.Color = b.Color
		e.Description += "\n" + b.Slogan + " · " + b.Home
	}
	msg := Message{Allowed: map[string][]string{"parse": {}}}
	var photo *Player
	if token != "" {
		squadLabel := "Team Preview"
		historyLabel := "Purchases"
		if own {
			squadLabel = "My Team Preview"
			historyLabel = "My Purchases"
		}

		buttons := []Component{
			warButton5(token, "squad", squadLabel),
			warButton5(token, "history", historyLabel),
			warButton5(token, "finance", "Spending Analysis"),
			warButton5(token, "compare", "Compare Franchises"),
			warButton5(token, "stadium", "Home Stadium"),
		}

		if own && !warFrozen5(s) {
			buttons = append(
				buttons,
				warButton5(token, "planner", "Playing XI"),
			)
		}

		for len(buttons) > 0 {
			n := min5(5, len(buttons))
			msg.Components = append(
				msg.Components,
				Component{Type: 1, Components: buttons[:n]},
			)
			buttons = buttons[n:]
		}
	}
	value := ""
	if len(values) > 0 {
		value = values[0]
	}
	switch action {
	case "finance":
		e.Title = clean(t.Code) + " · Spending analysis"
		e.Description = premiumFinance(t)

	case "compare":
		e.Title = "Franchise comparison"
		e.Fields = nil
		e.Description = warCompare5(s, user)

	case "stadium":
		e.Title = clean(t.Code) + " · Home stadium"
		e.Fields = nil
		e.Description = "Franchise home-ground artwork."
		if b, ok := brand(t.Code); ok {
			e.Description = b.Name + " · " + b.Home + "\n" + b.Slogan
		}

	case "planner":
		if !own || warFrozen5(s) {
			e.Description = "Playing XI planning is unavailable for this view."
			break
		}
		opts := []SelectOption{}
		for _, p := range t.Purchases {
			if uuid.MatchString(p.Player.ID) && len(opts) < 25 {
				opts = append(opts, SelectOption{cut(clean(p.Player.Name)+" · "+roleGroup(p.Player.Role)+map[bool]string{true: " · OS"}[p.Player.Overseas], 95), p.Player.ID})
			}
		}
		e.Description += "\n\n**Personal Playing XI**\nSelect up to 11 owned players, max 4 overseas. A valid XI requires a wicketkeeper. Preview only; nothing is saved."
		if len(opts) > 0 && token != "" {
			row := warSelect5(token, "xi_preview", "Choose your Playing XI", opts)
			row.Components[0].MaxValues = min5(11, len(opts))
			msg.Components = append(msg.Components, row)
		} else {
			e.Description += "\nNo selectable players yet."
		}
	case "xi_preview":
		if !own || warFrozen5(s) {
			e.Description = "Playing XI planning is unavailable for this view."
			break
		}
		body, _ := warXI5(t, values)
		e.Description += "\n\n" + body
	case "player":
		e.Fields = nil
		e.Description = "Player unavailable in this franchise."
		for _, p := range t.Purchases {
			if p.Player.ID == value && uuid.MatchString(value) {
				pl := p.Player
				photo = &pl
				e.Title = cut(clean(t.Code)+" · "+clean(pl.Name), 250)
				e.Description = fmt.Sprintf("**Role:** %s\n**Country:** %s · %s\n**Category:** %s\n**Base:** %s\n**Purchase:** %s\n**Status:** %s", val(pl.Role), val(pl.Country), map[bool]string{true: "Overseas", false: "Domestic"}[pl.Overseas], val(pl.Category), money(pl.Base), money(p.Price), val(pl.Status))
				if p.AcceptedBids != nil {
					e.Description += fmt.Sprintf("\n**Accepted bids:** %d · Sale event #%d", *p.AcceptedBids, p.SaleSequence)
				} else {
					e.Description += "\n**Accepted bids:** unavailable"
				}
				if !p.AcquiredAt.IsZero() {
					e.Description += fmt.Sprintf("\n**Acquired:** <t:%d:F>", p.AcquiredAt.Unix())
				}
				break
			}
		}
	default:
		picks, filter, page, pages, history :=
			premiumPage(t, action, values)

		heading := "Squad · " + filter
		if history {
			heading = "Purchase history · acquisition order"
		}
		e.Description += fmt.Sprintf("\n\n**%s · page %d/%d · %d players**\n", heading, page+1, pages, len(picks))
		start := page * warPage5
		end := min5(start+warPage5, len(picks))
		for j := start; j < end; j++ {
			p := picks[j]
			e.Description += fmt.Sprintf("%d. **%s** · %s · %s · %s%s\n", j+1, cut(clean(p.Player.Name), 70), cut(val(p.Player.Role), 35), cut(val(p.Player.Country), 40), money(p.Price), map[bool]string{true: " · OS"}[p.Player.Overseas])
			if history && !p.AcquiredAt.IsZero() {
				e.Description += fmt.Sprintf("   Acquired <t:%d:f>", p.AcquiredAt.Unix())
				if p.AcceptedBids != nil {
					e.Description += fmt.Sprintf(" · %d accepted bids · #%d", *p.AcceptedBids, p.SaleSequence)
				} else {
					e.Description += " · bid history unavailable"
				}
				e.Description += "\n"
			}
		}
		if len(picks) == 0 {
			e.Description += "No matching purchases yet."
		}
		if token != "" {
			if !history {
				msg.Components = append(msg.Components, warSelect5(token, "filter", "Filter squad by role", []SelectOption{{"All roles", "ALL"}, {"Batters", "BAT"}, {"Bowlers", "BOWL"}, {"All-rounders", "AR"}, {"Wicketkeepers", "WK"}, {"Domestic", "IND"}, {"Overseas", "OS"}}))
			}
			if pages > 1 {
				opts := []SelectOption{}
				for j := 0; j < pages && j < 4; j++ {
					opts = append(opts, SelectOption{fmt.Sprintf("Page %d", j+1), fmt.Sprintf("%s/%d", filter, j)})
				}
				a := "page"
				if history {
					a = "historypage"
				}
				msg.Components = append(msg.Components, warSelect5(token, a, "Choose page", opts))
			}
			opts := []SelectOption{}
			for _, p := range picks {
				if uuid.MatchString(p.Player.ID) && len(opts) < 25 {
					opts = append(opts, SelectOption{cut(clean(p.Player.Name)+" · "+roleGroup(p.Player.Role), 95), p.Player.ID})
				}
			}
			if len(opts) > 0 {
				msg.Components = append(msg.Components, warSelect5(token, "player", "Purchased player profile", opts))
			}
		}
	}
	e.Title = cut(e.Title, 250)
	e.Description = cut(e.Description, 3900)
	msg.Embeds = []Embed{e}
	return msg, photo
}

func (g *InteractionGateway) warMedia5(
	ctx context.Context,
	msg *Message,
	t Team,
	photo *Player,
	s State,
	own bool,
	action string,
	values []string,
) []mediaFile {
	if g.warMedia == nil || len(msg.Embeds) == 0 {
		return nil
	}

	e := &msg.Embeds[0]
	files := []mediaFile{}

	if photo != nil {
		f := g.warMedia.player(ctx, photo.Image)
		if len(f.Data) == 0 {
			f = g.warMedia.player(
				ctx, "/assets/players/default-player.webp",
			)
		}
		if len(f.Data) > 0 {
			files = append(files, f)
			e.Thumbnail = &Thumbnail{"attachment://" + f.Name}
		}
		if f := signatureProfile(ctx, g.warMedia, t, *photo); len(f.Data) > 0 && len(files) < 2 {
			files = append(files, f)
			e.Image = &Thumbnail{"attachment://" + f.Name}
		}
		return files
	}

	logo := g.warMedia.artwork(t.Code, "logo")
	if len(logo.Data) == 0 {
		logo = builtin(strings.ToLower(t.Code) + "-badge.png")
	}
	if len(logo.Data) > 0 {
		files = append(files, logo)
		e.Thumbnail = &Thumbnail{"attachment://" + logo.Name}
	}

	// Bound additional photo loading for an interactive request.
	mediaCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	var graphic mediaFile

	switch action {
	case "stadium":
		graphic = g.warMedia.artwork(t.Code, "stadium")
		if len(graphic.Data) == 0 {
			e.Description += "\nStadium artwork unavailable."
		}

	case "finance":
		graphic = signatureFinance(t)
	case "compare":
		graphic = signatureGrid(g.warMedia, s, "teams")
	case "player":
		// Invalid player selections remain text-only.

	case "planner", "xi_preview":
		if own && !warFrozen5(s) {
			ids := values
			if action == "planner" {
				ids = nil
			}
			graphic = signatureXI(mediaCtx, g.warMedia, t, ids)
		}

	default:
		picks, _, page, pages, _ := premiumPage(t, action, values)
		first := page * warPage5
		last := min5(first+warPage5, len(picks))

		graphic = signatureSquad(
			mediaCtx, g.warMedia, t,
			picks[first:last], page+1, pages,
		)
	}

	if len(graphic.Data) > 0 {
		files = append(files, graphic)
		e.Image = &Thumbnail{"attachment://" + graphic.Name}
	}

	return files
}
