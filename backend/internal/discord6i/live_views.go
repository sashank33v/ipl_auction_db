package discord6i

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Member4 struct{ User, Name string }
type Bid4 struct {
	Seq          int64
	Team, Amount string
}
type Battle4 struct {
	Known          bool
	Nomination     int64
	Total, Bidders int
	Recent         []Bid4
}
type Outcome4 struct {
	Seq                       int64
	Kind, Player, Team, Price string
}
type MiniEntry4 struct {
	ID       string
	Revealed bool
	Outcome  *string
}

func cents4(s string) int64 { return priceHundredths(json.RawMessage(fmt.Sprintf("%q", s))) }
func money4(n int64) string { return fmt.Sprintf("₹%d.%02d Cr", n/100, n%100) }
func code4(s State, id string) string {
	for _, t := range s.Teams {
		if t.ID == id {
			return clean(t.Code)
		}
	}
	return "—"
}
func player4(s State, id string) (Player, bool) {
	for _, p := range s.Players {
		if p.ID == id {
			return p, true
		}
	}
	return Player{}, false
}
func categoryLabel4(c string) string {
	if c == "" {
		return "Unclassified"
	}
	return clean(strings.ReplaceAll(c, "_", " "))
}
func categories4(s State) []string {
	m := map[string]bool{}
	for _, p := range s.Players {
		m[p.Category] = true
	}
	for _, t := range s.Teams {
		for _, p := range t.Purchases {
			m[p.Player.Category] = true
		}
	}
	out := []string{}
	for c := range m {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

var categoryToken4 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func categoryID4(c string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(c))) }
func categoryOptions4(s State) []SelectOption {
	out := []SelectOption{}
	for _, c := range categories4(s) {
		if len(out) == 25 {
			break
		}
		out = append(out, SelectOption{cut(categoryLabel4(c), 90), categoryID4(c)})
	}
	return out
}
func queued4(s State) []Player {
	out := []Player{}
	if s.RoundType == "UNSOLD" {
		for _, id := range s.UnsoldUpcoming {
			if p, ok := player4(s, id); ok {
				out = append(out, p)
			}
		}
	} else {
		for _, p := range s.Players {
			if p.Status == "AVAILABLE" && p.Order != nil {
				out = append(out, p)
			}
		}
	}
	return out
}
func queueDescription4(s State, limit int) string {
	q := queued4(s)
	var b strings.Builder
	fmt.Fprintf(&b, "**%s round %d · %d queued**\n", val(s.RoundType), s.Round, len(q))
	for i, p := range q {
		if i == limit {
			break
		}
		fmt.Fprintf(&b, "%d. **%s** · %s · %s\n", i+1, cut(clean(p.Name), 70), clean(p.Role)+" · "+categoryLabel4(p.Category), money(p.Base))
	}
	if len(q) == 0 {
		b.WriteString("No queued players in this round.")
	}
	if len(q) > limit {
		fmt.Fprintf(&b, "… %d more in this round.", len(q)-limit)
	}
	return b.String()
}
func bar4(n, total int) string {
	if total <= 0 {
		return "░░░░░░░░░░"
	}
	k := n * 10 / total
	if k < 0 {
		k = 0
	}
	if k > 10 {
		k = 10
	}
	return strings.Repeat("█", k) + strings.Repeat("░", 10-k)
}

type counts4 struct{ sold, unsold, available, current, other int }

func (c counts4) total() int   { return c.sold + c.unsold + c.available + c.current + c.other }
func (c counts4) settled() int { return c.sold + c.unsold }
func (c *counts4) add(status string) {
	switch status {
	case "SOLD":
		c.sold++
	case "UNSOLD":
		c.unsold++
	case "AVAILABLE":
		c.available++
	case "IN_AUCTION":
		c.current++
	default:
		c.other++
	}
}
func pool4(s State, cat *string) counts4 {
	var c counts4
	for _, p := range s.Players {
		if cat == nil || p.Category == *cat {
			c.add(p.Status)
		}
	}
	return c
}
func roundProgress4(s State, cat *string) counts4 {
	if s.RoundType != "UNSOLD" {
		return pool4(s, cat)
	}
	var c counts4
	for _, e := range s.MiniQueue {
		p, ok := player4(s, e.ID)
		if !ok || (cat != nil && p.Category != *cat) {
			continue
		}
		switch {
		case e.Outcome != nil:
			c.add(*e.Outcome)
		case e.Revealed:
			c.add("IN_AUCTION")
		default:
			c.add("AVAILABLE")
		}
	}
	return c
}
func progressLine4(c counts4) string {
	return fmt.Sprintf("%s **%d/%d settled** · %d sold · %d unsold · %d available · %d live", bar4(c.settled(), c.total()), c.settled(), c.total(), c.sold, c.unsold, c.available, c.current)
}
func categoriesDescription4(s State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s round %d** · round-specific queue\n", val(s.RoundType), s.Round)
	for _, cat := range categories4(s) {
		c := roundProgress4(s, &cat)
		if c.total() == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n**%s**\n%s\n", categoryLabel4(cat), progressLine4(c))
	}
	if s.RoundType == "UNSOLD" && len(s.MiniQueue) == 0 {
		b.WriteString("No locked mini-auction queue yet.")
	}
	return b.String()
}
func battleDescription4(s State, limit int) string {
	if s.Current == nil {
		return "No current nomination."
	}
	if !s.Battle.Known {
		return "Nomination event boundary unavailable; bid history not inferred."
	}
	b := strings.Builder{}
	fmt.Fprintf(&b, "**%s** · %d accepted bids · %d bidding franchises\n", clean(s.Current.Name), s.Battle.Total, s.Battle.Bidders)
	if s.Battle.Total == 0 {
		b.WriteString("No accepted bids in this nomination.")
	}
	shown := 0
	for i := len(s.Battle.Recent) - 1; i >= 0 && shown < limit; i-- {
		v := s.Battle.Recent[i]
		fmt.Fprintf(&b, "%s **%s** · %s · #%d\n", map[bool]string{true: "◆", false: "·"}[shown == 0], code4(s, v.Team), money(v.Amount), v.Seq)
		shown++
	}
	if s.Battle.Total > shown {
		fmt.Fprintf(&b, "Latest %d of %d accepted bids.", shown, s.Battle.Total)
	}
	return b.String()
}
func skipDescription4(s State) string {
	if s.Skip == nil {
		return "No active Smart Skip voting state."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**%d votes · %d required · %d remaining**\n", s.Skip.VoteCount, s.Skip.RequiredVotes, s.Skip.RemainingVotes)
	for _, m := range s.Skip.Members {
		state := "waiting"
		if !m.Required {
			state = "not required"
		} else if m.Voted {
			state = "voted"
		}
		if m.CancelUsed {
			state += " · cancel used"
		}
		fmt.Fprintf(&b, "%s · %s\n", code4(s, m.Team), state)
	}
	b.WriteString("Vote only on the Arena website.")
	return b.String()
}
func presenceStatus4(s State, user string) string {
	if s.Presence == nil {
		return "UNKNOWN"
	}
	if s.Presence[user] == "CONNECTED" {
		return "CONNECTED"
	}
	return "DISCONNECTED"
}
func presenceDescription4(s State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%d/%d room participants** · Arena WebSocket presence (not Discord voice/chat)\n", s.Participants, s.Capacity)
	seen := map[string]bool{}
	for _, t := range s.Teams {
		fmt.Fprintf(&b, "%s · %s\n", clean(t.Code), presenceStatus4(s, t.User))
		seen[t.User] = true
	}
	for _, m := range s.Members4 {
		if !seen[m.User] {
			fmt.Fprintf(&b, "%s · no franchise · %s\n", clean(m.Name), presenceStatus4(s, m.User))
		}
	}
	if len(s.Teams) == 0 && len(s.Members4) == 0 {
		b.WriteString("No participants listed yet.")
	}
	return b.String()
}
func readPresence4(ctx context.Context, cfg Config, room string) map[string]string {
	if cfg.PresenceSecret == "" || !uuid.MatchString(room) {
		return nil
	}
	client := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := http.NewRequestWithContext(ctx, "GET", cfg.CoreURL+"/internal/discord6i/presence/"+room, nil)
	if e != nil {
		return nil
	}
	r.Header.Set("Authorization", "Bearer "+cfg.PresenceSecret)
	res, e := client.Do(r)
	if e != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil
	}
	var out map[string]string
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil {
		return nil
	}
	return out
}

type record4 struct {
	p     Purchase
	code  string
	cents int64
}

func records4(s State, cat *string) []record4 {
	out := []record4{}
	for _, t := range s.Teams {
		for _, p := range t.Purchases {
			if cat != nil && p.Player.Category != *cat {
				continue
			}
			if n := cents4(p.Price); n > 0 {
				out = append(out, record4{p, t.Code, n})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.cents != b.cents {
			return a.cents > b.cents
		}
		if a.p.Player.ID != b.p.Player.ID {
			return a.p.Player.ID < b.p.Player.ID
		}
		return a.code < b.code
	})
	return out
}
func recordsDescription4(s State, cat string, limit int) string {
	var filter *string
	if limit == 5 {
		filter = &cat
	}
	rs := records4(s, filter)
	if len(rs) == 0 {
		return "No confirmed purchases in this view."
	}
	var b strings.Builder
	for i, r := range rs {
		if i == limit {
			break
		}
		fmt.Fprintf(&b, "%d. **%s** · %s · **%s**\n", i+1, cut(clean(r.p.Player.Name), 75), clean(r.code), money4(r.cents))
	}
	return b.String()
}
func spendingDescription4(s State) string {
	type row struct {
		t Team
		n int64
	}
	out := []row{}
	for _, t := range s.Teams {
		var n int64
		for _, p := range t.Purchases {
			n += cents4(p.Price)
		}
		out = append(out, row{t, n})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].t.Code < out[j].t.Code
	})
	var b strings.Builder
	for i, r := range out {
		fmt.Fprintf(&b, "%d. **%s** · spent %s · left %s · %d/%d squad\n", i+1, clean(r.t.Code), money4(r.n), money(r.t.Purse), len(r.t.Purchases), s.MaxSquad)
	}
	if b.Len() == 0 {
		return "No franchises selected yet."
	}
	return b.String()
}
func liveDescription4(s State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**\n%s · %s round %d · #%d\n", clean(s.Name), val(s.Status), val(s.RoundType), s.Round, s.Sequence)
	if s.UnsoldPhase != "" {
		fmt.Fprintf(&b, "Mini-auction: %s\n", clean(s.UnsoldPhase))
	}
	if p := s.Current; p != nil {
		fmt.Fprintf(&b, "\n## %s\n%s · %s · %s%s\n**Base:** %s\n## %s\n**Leading franchise:** %s\n**Next minimum:** %s · step %s\n", clean(p.Name), categoryLabel4(p.Category), clean(p.Role), clean(p.Country), map[bool]string{true: " · ✈ Overseas"}[p.Overseas], money(p.Base), map[bool]string{true: money(s.Bid), false: "No accepted bid"}[s.Bid != ""], code4(s, s.Leader), money(s.Next), money(s.Increment))
		if s.Status == "ACTIVE" && s.Deadline != nil {
			fmt.Fprintf(&b, "**Deadline:** <t:%d:R> · <t:%d:T>\n", s.Deadline.Unix(), s.Deadline.Unix())
		} else {
			fmt.Fprintf(&b, "**Timer:** not running (%s)\n", val(s.Status))
		}
		fmt.Fprintf(&b, "\n**BID BATTLE**\n%s\n", battleDescription4(s, 3))
		c := roundProgress4(s, &p.Category)
		fmt.Fprintf(&b, "**CATEGORY · %s**\n%s\n", categoryLabel4(p.Category), progressLine4(c))
	} else {
		b.WriteString("\n**No current nomination**\n")
	}
	if o := s.LastOutcome; o != nil {
		if p, ok := player4(s, o.Player); ok {
			if o.Kind == "PLAYER_SOLD" {
				fmt.Fprintf(&b, "\n**LAST RESULT** · SOLD · %s → %s · %s\n", clean(p.Name), code4(s, o.Team), money(o.Price))
			} else {
				fmt.Fprintf(&b, "\n**LAST RESULT** · UNSOLD · %s\n", clean(p.Name))
			}
		}
	}
	c := pool4(s, nil)
	fmt.Fprintf(&b, "\n**OVERALL POOL**\n%s\n", progressLine4(c))
	if s.RoundType == "UNSOLD" {
		fmt.Fprintf(&b, "**MINI ROUND**\n%s\n", progressLine4(roundProgress4(s, nil)))
	}
	q := queued4(s)
	fmt.Fprintf(&b, "**UP NEXT** · %d queued\n", len(q))
	for i, p := range q {
		if i == 3 {
			break
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, cut(clean(p.Name), 60))
	}
	if len(q) == 0 {
		b.WriteString("No queued players.\n")
	}
	if s.Skip != nil {
		fmt.Fprintf(&b, "**SMART SKIP** · %d/%d votes · %d remaining\n", s.Skip.VoteCount, s.Skip.RequiredVotes, s.Skip.RemainingVotes)
	}
	rs := records4(s, nil)
	if len(rs) > 0 {
		fmt.Fprintf(&b, "**TOP SALE** · %s · %s · %s\n", cut(clean(rs[0].p.Player.Name), 60), clean(rs[0].code), money4(rs[0].cents))
	}
	connected := 0
	for _, t := range s.Teams {
		if s.Presence[t.User] == "CONNECTED" {
			connected++
		}
	}
	fmt.Fprintf(&b, "**PARTICIPANTS** · %d/%d joined", s.Participants, s.Capacity)
	if s.Presence == nil {
		b.WriteString(" · presence unknown\n")
	} else {
		fmt.Fprintf(&b, " · %d/%d franchises connected\n", connected, len(s.Teams))
	}
	if len(s.Teams) > 0 {
		b.WriteString("\n**SPENDING LEADERS**\n")
		lines := strings.Split(strings.TrimSpace(spendingDescription4(s)), "\n")
		for i, line := range lines {
			if i == 2 {
				break
			}
			fmt.Fprintln(&b, line)
		}
	}
	b.WriteString("\nRead-only · bid and vote on the Arena website. Discord may lag.")
	return b.String()
}

// One existing message and one classic embed: preserve P3 source binding, P2
// attachment receipts and P1 journal markers. Use actual native inline fields.
func livePanel4(s State, photo string) Panel {
	var hero strings.Builder
	fmt.Fprintf(&hero, "**%s** · %s\n%s round %d · committed #%d\n", clean(s.Name), val(s.Status), val(s.RoundType), s.Round, s.Sequence)
	if s.UnsoldPhase != "" {
		fmt.Fprintf(&hero, "Mini-auction: %s\n", clean(s.UnsoldPhase))
	}
	if p := s.Current; p != nil {
		fmt.Fprintf(&hero, "\n## %s\n%s · %s · %s%s\n", clean(p.Name), categoryLabel4(p.Category), clean(p.Role), clean(p.Country), map[bool]string{true: " · ✈ Overseas"}[p.Overseas])
	} else {
		hero.WriteString("\n**No current nomination**\n")
	}
	hero.WriteString("Read-only · bid/vote on the Arena website. Discord may lag.")
	p := panel("live", "live-auction", "ARENA / LIVE • Broadcast desk", hero.String(), photo)
	e := &p.Body.Embeds[0]
	add := func(name, value string, inline bool) {
		if strings.TrimSpace(value) == "" {
			value = "—"
		}
		e.Fields = append(e.Fields, EmbedField4{Name: cut(name, 250), Value: cut(value, 1000), Inline: inline})
	}
	if s.Current != nil {
		bid := money(s.Bid)
		if s.Bid == "" {
			bid = "No accepted bid"
		}
		add("Current bid", "**"+bid+"**", true)
		add("Leading franchise", "**"+code4(s, s.Leader)+"**", true)
		add("Next minimum", money(s.Next), true)
		add("Base price / increment", money(s.Current.Base)+" / "+money(s.Increment), true)
		timer := "Not running · " + val(s.Status)
		if s.Status == "ACTIVE" && s.Deadline != nil {
			timer = fmt.Sprintf("<t:%d:R> · <t:%d:T>", s.Deadline.Unix(), s.Deadline.Unix())
		}
		add("Deadline", timer, true)
		add("Bid battle · newest first", battleDescription4(s, 3), false)
		add("Category · "+categoryLabel4(s.Current.Category), progressLine4(roundProgress4(s, &s.Current.Category)), false)
	}
	if o := s.LastOutcome; o != nil {
		if pl, ok := player4(s, o.Player); ok {
			v := "UNSOLD · " + clean(pl.Name)
			if o.Kind == "PLAYER_SOLD" {
				v = "SOLD · " + clean(pl.Name) + " → " + code4(s, o.Team) + " · " + money(o.Price)
			}
			add("Last confirmed result", v, false)
		}
	}
	add("Overall player pool", progressLine4(pool4(s, nil)), false)
	if s.RoundType == "UNSOLD" {
		add("Mini-auction queue", progressLine4(roundProgress4(s, nil)), false)
	}
	add("Up next · first 3", queueDescription4(s, 3), false)
	if s.Skip != nil {
		add("Smart Skip · read only", fmt.Sprintf("%d votes / %d required · %d remaining", s.Skip.VoteCount, s.Skip.RequiredVotes, s.Skip.RemainingVotes), false)
	}
	rs := records4(s, nil)
	if len(rs) > 0 {
		r := rs[0]
		add("Highest confirmed sale", clean(r.p.Player.Name)+" · "+clean(r.code)+" · "+money4(r.cents), false)
	}
	n := 0
	for _, t := range s.Teams {
		if presenceStatus4(s, t.User) == "CONNECTED" {
			n++
		}
	}
	v := fmt.Sprintf("%d/%d joined", s.Participants, s.Capacity)
	if s.Presence == nil {
		v += " · presence unknown"
	} else {
		v += fmt.Sprintf(" · %d/%d franchises connected", n, len(s.Teams))
	}
	add("Arena participants", v, false)
	if len(s.Teams) > 0 {
		lines := strings.Split(strings.TrimSpace(spendingDescription4(s)), "\n")
		if len(lines) > 2 {
			lines = lines[:2]
		}
		add("Spending leaders", strings.Join(lines, "\n"), false)
	}
	signatureCompactLive(s, &p)
	return p
}
