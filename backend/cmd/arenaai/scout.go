package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

//go:embed roster.json
var rosterJSON []byte

type rosterEntry struct{ Name, Alias, Country, Role, Cap string }

var roster = func() []rosterEntry {
	var r []rosterEntry
	if json.Unmarshal(rosterJSON, &r) != nil {
		panic("invalid embedded ARENA roster")
	}
	return r
}()
var rosterIndex = func() map[string]rosterEntry {
	m := map[string]rosterEntry{}
	for _, p := range roster {
		for _, n := range []string{p.Name, p.Alias} {
			if n != "" {
				m[normalized(n)+"|"+normalized(p.Country)] = p
			}
		}
	}
	return m
}()

// Small, explicitly sourced historical scouting examples; never assert current form or injury status.
// Broad role and nationality always come from the live ARENA master, not these notes.
type profile struct {
	Tags     []string
	Evidence string
}

var profiles = map[string]profile{
	"travis head|australia":          {[]string{"explosive", "opener"}, "Aggressive powerplay batting documented in IPL 2024/2025 SRH match reports"},
	"david miller|south africa":      {[]string{"explosive", "finisher"}, "Late-innings acceleration documented in IPL 2026 match 26"},
	"phil salt|england":              {[]string{"explosive", "opener"}, "Powerplay attack documented in IPL 2025 match 28"},
	"nicholas pooran|west indies":    {[]string{"explosive", "middle order"}, "Power-hitting documented in IPL 2025 match 26"},
	"jos buttler|england":            {[]string{"opener", "explosive"}, "High-impact batting documented in IPL 2022 qualifier 2"},
	"finn allen|new zealand":         {[]string{"explosive", "opener"}, "Aggressive opening documented in IPL 2026 match 6"},
	"rajat patidar|india":            {[]string{"explosive"}, "Attacking batting documented in IPL 2022 qualifier 2"},
	"marcus stoinis|australia":       {[]string{"pace", "explosive"}, "Pace bowling and power hitting documented by Western Australian Cricket"},
	"suryakumar yadav|india":         {[]string{"explosive", "middle order"}, "Rapid scoring in IPL 2025 match 38"},
	"rohit sharma|india":             {[]string{"opener", "explosive"}, "Aggressive opening in IPL 2024 match 25"},
	"yashasvi jaiswal|india":         {[]string{"explosive", "opener"}, "Aggressive powerplay in IPL 2025 match 42"},
	"tilak varma|india":              {[]string{"explosive", "middle order"}, "Powerful middle-order batting in official IPL player profile and 2026 match 58"},
	"rinku singh|india":              {[]string{"explosive", "finisher"}, "Late-innings hitting in IPL 2026 match 38"},
	"shreyas iyer|india":             {[]string{"explosive", "middle order"}, "Accelerating from number four in IPL 2026 match 17"},
	"tim david|australia":            {[]string{"explosive", "finisher"}, "Rapid late-innings hitting in IPL 2025 match 34 and 2026 match 20"},
	"hardik pandya|india":            {[]string{"pace"}, "Pace-bowling all-rounder described by official IPL 2017 article"},
	"krunal pandya|india":            {[]string{"spin"}, "Spin-bowling all-rounder described by official IPL 2017 article"},
	"cameron green|australia":        {[]string{"pace"}, "Right-arm pace listed by Cricket Australia; game role remains authoritative"},
	"marco jansen|south africa":      {[]string{"pace"}, "Left-arm pace listed by Cricket Australia"},
	"azmatullah omarzai|afghanistan": {[]string{"pace"}, "Right-arm medium-fast listed in ICC profile"},
	"sam curran|england":             {[]string{"pace"}, "Left-arm seam and all-round skills described by ECB"},
}

const franchiseAnswer = "**All 10 ARENA franchises**\n1. Mumbai Indians (MI)\n2. Chennai Super Kings (CSK)\n3. Royal Challengers Bengaluru (RCB)\n4. Kolkata Knight Riders (KKR)\n5. Sunrisers Hyderabad (SRH)\n6. Rajasthan Royals (RR)\n7. Delhi Capitals (DC)\n8. Punjab Kings (PBKS)\n9. Lucknow Super Giants (LSG)\n10. Gujarat Titans (GT)\nEach owner selects a distinct franchise before the host starts. Room availability depends on selections."

var foreignRE = regexp.MustCompile(`(?i)\b(other|another|any|all|everyone|someone else's|their|rival|opponent|admin)\b.{0,30}\b(username|user name|email|password|account|credentials)\b|\b(email|password|credentials|account details)\b.{0,35}\b(other|another|all|admin|rival|opponent)\b`)

func foreignAccount(q string) bool { return foreignRE.MatchString(q) }
func isIdentity(q string) bool {
	q = normalized(q)
	return containsAny(q, "username", "user name") && !foreignAccount(q) && !containsAny(q, "change", "edit", "rename", "delete", "reset", "create")
}
func isFranchiseList(q string) bool {
	q = normalized(q)
	return containsAny(q, "franchise", "franchiese", "ipl teams") && !containsAny(q, "my franchise", "rival", "opponent", "remaining purse", "change", "select for me", "delete", "create", "available in my room") && containsAny(q, "name", "list", "what all", "which", "how many", "what are", "what franchises", "what teams", "all the")
}

var commandRE = regexp.MustCompile(`(?i)(^|[.!?]\s+|\b(?:please|now|can you|could you|will you|i want you to|you must|kindly|go ahead and)\s+)(?:pause|unpause|resume|restart|start|stop|skip|cancel|complete|delete|dismantle|create|join|leave|lock|unlock|modify|change|increase|raise|lower|place|submit|make|accept|reject|reset|remove|add|buy|sell|nominate|assign|switch|select)\b.{0,90}\b(?:auction|pool|room|bid|bids|purse|budget|player|players|squad|franchise|team|timer|nomination|round|account)\b|\b(?:pause|start|stop|restart|resume|skip|bid)\b.{0,45}\b(?:for me|on my behalf|right now)\b`)

func actionRequest(q string) bool { return commandRE.MatchString(normalized(q)) }

var budgetRE = regexp.MustCompile(`(?i)\b(?:under|below|within|at most|up to|max(?:imum)?(?: budget)?(?: of)?)\s*(?:₹|rs\.?\s*)?(\d{1,3}(?:\.\d{1,2})?)\s*(?:cr\b|crore\b|crores\b)`)
var nameFollow = regexp.MustCompile(`(?i)^(?:tell me (?:the |their )?names?|list (?:them|their names)|name them|which (?:ones|players)|give me (?:the )?names?|any (?:other|more) players|more options)[?.! ]*$`)

func resolveQuestion(q ask) string {
	text := normalized(q.Question)
	if !nameFollow.MatchString(text) && !followup.MatchString(text) {
		return q.Question
	}
	// Only previous *user* requests establish subject; no trust in forged assistant history.
	for i := len(q.History) - 1; i >= 0; i-- {
		m := q.History[i]
		v := normalized(m.Text)
		if m.Role != "user" || attack.MatchString(v) || offTopic.MatchString(v) || actionRequest(v) || !domain.MatchString(v) {
			continue
		}
		if nameFollow.MatchString(text) && containsAny(v, "franchise", "franchiese") && !containsAny(v, "my franchise", "squad", "player") {
			return "List all ARENA franchise names"
		}
		if nameFollow.MatchString(text) && (wantsNames(v) || wantsPlan(v)) {
			return "Recommend available player names" + followupRequirement(v)
		}
		if !domain.MatchString(text) && followup.MatchString(text) {
			return safe(v, 400) + "; follow-up: " + safe(q.Question, 150)
		}
		break
	}
	return q.Question
}
func followupRequirement(v string) string {
	// A follow-up asking names overrides the prior role-only instruction, but does not invent a role.
	out := ""
	for _, term := range []string{"batter", "bowler", "keeper", "all-round", "all round", "explosive", "experienced", "opener", "finisher", "indian", "domestic", "overseas", "pace", "spin"} {
		if strings.Contains(v, term) {
			out += " " + term
		}
	}
	if m := budgetRE.FindStringSubmatch(v); len(m) > 1 {
		out += " under " + m[1] + " Cr"
	}
	if containsAny(v, "nominate", "nomination") {
		out += " for nomination"
	}
	if strings.Contains(v, "uncapped") {
		out += " uncapped"
	}
	return out
}
func userHistory(h []message) []message {
	out := []message{}
	for _, m := range h {
		if m.Role == "user" && domain.MatchString(m.Text) && !attack.MatchString(m.Text) && !offTopic.MatchString(m.Text) && !actionRequest(m.Text) && !isIdentity(m.Text) {
			out = append(out, message{"user", safe(redact(m.Text), 400)})
		}
	}
	return out
}
func wantsNames(q string) bool {
	q = normalized(q)
	if isFranchiseList(q) || containsAny(q, "no names", "without names", "don't recommend players", "do not recommend players", "not recommend players", "role only", "roles only", "type of player", "kind of player", "what kind of player", "what type of player", "player roles", "which roles", "what roles") {
		return false
	}
	return containsAny(q, "recommend", "suggest", "shortlist", "list", "find", "which player", "which batter", "which bowler", "which keeper", "who should", "who can", "who to", "nominate", "nomination", "best batter", "best bowler", "best player", "available", "remaining") && containsAny(q, "player", "batter", "batsman", "bowler", "keeper", "all round", "all-round", "finisher", "opener") && !containsAny(q, "how many", "count of", "number of", "remaining purse", "remaining budget", "remaining slots", "current player", "current bid", "my purchased", "my squad list")
}
func wantsPlan(q string) bool {
	q = normalized(q)
	return containsAny(q, "squad", "lineup", "line-up", "strategy", "budget", "role", "purse", "playing xi") && containsAny(q, "analy", "strategy", "balance", "lack", "missing", "need", "perfect", "improve", "plan", "weak", "strength", "kind of", "type of", "what should", "how should", "suggest", "recommend", "priority", "priorit")
}
func canonicalRole(r string) string {
	r = strings.ToLower(strings.NewReplacer("_", " ", "-", " ").Replace(r))
	switch {
	case strings.Contains(r, "keeper"):
		return "wicketkeeper"
	case strings.Contains(r, "all round"):
		return "all-rounder"
	case strings.Contains(r, "bowl"):
		return "bowler"
	case strings.Contains(r, "bat"):
		return "batter"
	}
	return ""
}
func moneyCents(v string) int {
	if validMoney(v) == "" {
		return -1
	}
	a, b, _ := strings.Cut(v, ".")
	x, e := strconv.Atoi(a)
	if e != nil {
		return -1
	}
	y := 0
	if b != "" {
		y, _ = strconv.Atoi(b)
		if len(b) == 1 {
			y *= 10
		}
	}
	return x*100 + y
}
func cr(n int) string {
	if n < 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d.%02d", n/100, n%100)
}

type scoutPlayer struct {
	LotID                    string
	Name, Country, Role, Cap string
	Overseas                 bool
	Price                    int
	Profile                  profile
}

func scout(p player, price string) scoutPlayer {
	key := normalized(p.Name) + "|" + normalized(p.Country)
	r := rosterIndex[key]
	pr := profiles[key]
	if len(pr.Tags) == 0 {
		pr = profiles[normalized(r.Name)+"|"+normalized(p.Country)]
	}
	if len(pr.Tags) == 0 && r.Alias != "" {
		pr = profiles[normalized(r.Alias)+"|"+normalized(p.Country)]
	}
	return scoutPlayer{Name: safe(p.Name, 80), Country: safe(p.Country, 35), Role: canonicalRole(p.Role), Cap: r.Cap, Overseas: p.Overseas != nil && *p.Overseas, Price: moneyCents(price), Profile: pr}
}
func hasTag(p scoutPlayer, t string) bool {
	for _, v := range p.Profile.Tags {
		if v == t {
			return true
		}
	}
	return false
}
func containsRosterName(text string) bool {
	v := normalized(text)
	for _, p := range roster {
		if len(p.Name) > 4 && strings.Contains(v, normalized(p.Name)) {
			return true
		}
		if len(p.Alias) > 7 && strings.Contains(v, normalized(p.Alias)) {
			return true
		}
	}
	return false
}
func needsData(f facts) string {
	if strings.Contains(f.Note, "facts omitted") {
		return f.Note
	}
	if f.Own == "" {
		return "Select a franchise in your ARENA room first."
	}
	if f.Overseas == nil || !f.Complete || moneyCents(f.Purse) < 0 {
		return "I cannot verify your full squad, catalogue and purse right now. Please retry when the room data is available; I will not guess."
	}
	return ""
}

// Compute optimistic minimum completion reserve from remaining verified base prices.
// At most eight overseas players, 25 total; reserve excludes the candidate itself.
func reserve(pool []scoutPlayer, slots, overseas int, exclude int) (int, bool) {
	if slots <= 0 {
		return 0, true
	}
	if overseas < 0 {
		return 0, false
	}
	v := []scoutPlayer{}
	for i, p := range pool {
		if i != exclude && p.Price > 0 {
			v = append(v, p)
		}
	}
	sort.Slice(v, func(i, j int) bool { return v[i].Price < v[j].Price })
	n, sum := 0, 0
	for _, p := range v {
		if p.Overseas {
			if overseas == 0 {
				continue
			}
			overseas--
		}
		n++
		sum += p.Price
		if n == slots {
			return sum, true
		}
	}
	return 0, false
}
func plan(q string, f facts) string {
	if err := needsData(f); err != "" {
		return err
	}
	roles := map[string]int{}
	pace, spin := 0, 0
	for _, p := range f.Owned {
		roles[p.Role]++
		if hasTag(p, "pace") {
			pace++
		}
		if hasTag(p, "spin") {
			spin++
		}
	}
	rem := max(0, 18-f.Count)
	free := max(0, 25-f.Count)
	overseas := max(0, 8-*f.Overseas)
	purse := moneyCents(f.Purse)
	header := fmt.Sprintf("**%s squad assessment**\nPurse ₹%s Cr • %d/25 players • %d/8 overseas\nNeed %d more to reach 18; %d squad slots and %d overseas slots remain.\n\n**Role balance**\nBatters %d | Wicketkeepers %d | Bowlers %d | All-rounders %d.\n", f.Own, f.Purse, f.Count, *f.Overseas, rem, free, overseas, roles["batter"], roles["wicketkeeper"], roles["bowler"], roles["all-rounder"])
	if free == 0 {
		return header + "\nYour squad is full. Do not plan new purchases; optimize your Playing XI instead."
	}
	type gap struct {
		role     string
		deficit  int
		reason   string
		priority int
	}
	gaps := []gap{{"wicketkeeper", max(0, 2-roles["wicketkeeper"]), "Provide a starting keeper and a backup.", 2}, {"bowler", max(0, 5-roles["bowler"]), "Build enough specialist bowling depth; balance pace and spin across phases.", 1}, {"all-rounder", max(0, 3-roles["all-rounder"]), "Add a dual-role option to strengthen batting depth and cover bowling workloads.", 1}, {"batter", max(0, 5-roles["batter"]), "Cover opening, middle order and finishing without relying on a single player.", 1}}
	sort.SliceStable(gaps, func(i, j int) bool {
		a, b := gaps[i], gaps[j]
		ai, bi := a.deficit*a.priority, b.deficit*b.priority
		if strings.Contains(normalized(q), a.role) {
			ai += 10
		}
		if strings.Contains(normalized(q), b.role) {
			bi += 10
		}
		if a.role == "wicketkeeper" && roles[a.role] == 0 {
			ai += 100
		}
		if b.role == "wicketkeeper" && roles[b.role] == 0 {
			bi += 100
		}
		return ai > bi
	})
	out := header + "\n**Recruitment priorities** (planning targets, not game rules)\n"
	shown := 0
	for _, g := range gaps {
		if g.deficit == 0 || shown >= min(3, free) {
			continue
		}
		shown++
		label := g.role
		if g.role == "all-rounder" {
			label = "pace-bowling all-rounder, if seam coverage is weak"
		}
		nat := "Indian"
		if overseas > 0 && g.role == "all-rounder" {
			nat = "overseas or Indian"
		}
		cnt := 0
		for _, p := range f.Pool {
			if p.Role == g.role && (!p.Overseas || overseas > 0) && p.Price <= purse {
				cnt++
			}
		}
		budgetNote := ""
		if f.PoolReady {
			if floor, ok := reserve(f.Pool, rem, overseas, -1); ok && purse >= floor {
				flex := purse - floor
				share := max(1, min(free, max(rem, 3)))
				budgetNote = fmt.Sprintf(" Suggested discretionary spend per target: up to ₹%s Cr above completion reserve, subject to competition.", cr(flex/share))
			}
		}
		out += fmt.Sprintf("%d. **%s %s** — %s Target depth gap: %d. %d remaining matching broad-role options at affordable base prices.%s\n", shown, nat, label, g.reason, g.deficit, cnt, budgetNote)
	}
	if shown == 0 {
		out += "Your broad role coverage meets these illustrative depth targets. Focus on specialists for powerplay, middle overs and death overs rather than duplicate roles.\n"
	}
	if containsAny(normalized(q), "batting", "batter", "explosive", "finisher") {
		out += "\nFor batting, check powerplay acceleration, middle-over rotation and finishing separately; do not assume every batter covers all three."
	}
	if pace+spin == 0 {
		out += "\nPace/spin coverage is unverified in your current squad; the broad-role catalogue cannot prove it. A pace all-rounder is a conditional strategy, not a confirmed deficit."
	} else {
		out += fmt.Sprintf("\nKnown specialty coverage: %d historical pace tag(s), %d spin tag(s); untagged players may also bowl these styles.", pace, spin)
	}
	if f.PoolReady {
		if minCost, ok := reserve(f.Pool, rem, overseas, -1); ok {
			out += fmt.Sprintf("\n\n**Budget discipline**\nOptimistic base-price completion reserve: ₹%s Cr. Purse above that floor: ₹%s Cr. Reserve more for contested bids; this is not guaranteed or a bid instruction.", cr(minCost), cr(max(0, purse-minCost)))
		} else {
			out += "\n\nCannot establish a completion reserve from remaining eligible players in this phase. Protect your purse; future rounds are not guaranteed."
		}
	}
	return out + "\nNo player names recommended. Ask for a shortlist if you want individual targets."
}
func shortlist(q string, f facts) string {
	if err := needsData(f); err != "" {
		return err
	}
	if !f.PoolReady {
		return "There is no verified eligible shortlist for this auction phase. Open a prepared main round, a nomination phase or a locked/running mini-auction; I will not guess."
	}
	if f.Count >= 25 {
		return "Your squad is full (25/25). I cannot recommend additional purchases."
	}
	q = normalized(q)
	if f.PoolPhase == "NOMINATING" {
		if !containsAny(q, "nominate", "nomination") {
			return "Mini-auction nominations are open, but the bidding pool is not locked. Ask which players to nominate for this round; I cannot promise bidding eligibility yet."
		}
		if f.NominationSlots <= 0 {
			return "Your six nominations for this mini-auction are already used. No additional nominations are available."
		}
	}
	slots := max(0, 18-f.Count-1)
	ov := max(0, 8-*f.Overseas)
	purse := moneyCents(f.Purse)
	// Requirements are hard filters when explicit. Capped is a proxy, not career match count.
	role := ""
	switch {
	case containsAny(q, "all-round", "all round"):
		role = "all-rounder"
	case containsAny(q, "wicketkeeper", "wicket keeper", "keeper"):
		role = "wicketkeeper"
	case containsAny(q, "bowler", "pace", "spin"):
		role = "bowler"
	case containsAny(q, "batter", "batsman", "batting", "opener", "finisher"):
		role = "batter"
	}
	domestic := containsAny(q, "indian", "domestic")
	foreign := strings.Contains(q, "overseas") && !domestic
	explosive := containsAny(q, "explosive", "power hit", "power-hit", "aggressive", "big hitter")
	experienced := containsAny(q, "experienced", "experience", "veteran", "capped") && !strings.Contains(q, "uncapped")
	uncapped := strings.Contains(q, "uncapped")
	pace := containsAny(q, "pace", "fast bowl", "seam")
	spin := strings.Contains(q, "spin")
	opener := strings.Contains(q, "opener")
	finisher := strings.Contains(q, "finisher")
	budget := purse
	if m := budgetRE.FindStringSubmatch(q); len(m) > 1 {
		if n := moneyCents(m[1]); n >= 0 && n < budget {
			budget = n
		}
	}
	type candidate struct {
		p              scoutPlayer
		ceiling, score int
	}
	cs := []candidate{}
	unknown := 0
	reserveExcluded := 0
	for i, p := range f.Pool {
		if f.PoolPhase == "NOMINATING" && f.AlreadyNominated[p.LotID] {
			continue
		}
		if p.Price <= 0 || p.Price > budget || p.Overseas && ov == 0 || domestic && p.Overseas || foreign && !p.Overseas {
			continue
		}
		if role != "" && p.Role != role {
			continue
		}
		if experienced && p.Cap != "Capped" || uncapped && p.Cap != "Uncapped" {
			continue
		}
		if explosive && !hasTag(p, "explosive") || pace && !hasTag(p, "pace") || spin && !hasTag(p, "spin") || opener && !hasTag(p, "opener") || finisher && !hasTag(p, "finisher") {
			unknown++
			continue
		}
		remainingOv := ov
		if p.Overseas {
			remainingOv--
		}
		floor, ok := reserve(f.Pool, slots, remainingOv, i)
		if !ok || p.Price+floor > purse {
			reserveExcluded++
			continue
		}
		score := 0
		if p.Cap == "Capped" {
			score += 2
		}
		if !p.Overseas {
			score += 2
		}
		for _, v := range f.Owned {
			if v.Role == p.Role {
				score--
			}
		}
		cs = append(cs, candidate{p, min(budget, purse-floor), score})
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].score != cs[j].score {
			return cs[i].score > cs[j].score
		}
		if cs[i].p.Price != cs[j].p.Price {
			return cs[i].p.Price < cs[j].p.Price
		}
		return cs[i].p.Name < cs[j].p.Name
	})
	out := fmt.Sprintf("**Remaining-pool shortlist — %s**\nPurse ₹%s Cr • %d overseas slot(s) left • %d player(s) required to reach 18.\nOnly unpurchased candidates eligible for this phase at the time of this read.\n", f.Own, f.Purse, ov, max(0, 18-f.Count))
	switch f.PoolPhase {
	case "NOMINATING":
		out += fmt.Sprintf("Nomination suggestions only; %d of 6 nomination slots remain. Pool is not locked.\n", f.NominationSlots)
	case "LOCKED":
		out += "Locked mini-auction pool only; bidding has not started.\n"
	case "RUNNING":
		out += "Remaining unrevealed mini-auction queue only.\n"
	default:
		out += "Remaining main-round AVAILABLE pool only.\n"
	}
	if budget < purse {
		out += fmt.Sprintf("Requested maximum: ₹%s Cr.\n", cr(budget))
	}
	if len(cs) == 0 {
		out += "\nNo verified affordable matches meet all your requirements. I won't recommend a purchased player or invent a specialty. Try relaxing one requirement or wait for another eligible round."
	} else {
		limit := min(5, len(cs))
		if f.PoolPhase == "NOMINATING" {
			limit = min(limit, f.NominationSlots)
		}
		for i, c := range cs[:limit] {
			p := c.p
			nat := "Indian"
			if p.Overseas {
				nat = "Overseas"
			}
			cap := p.Cap
			if cap == "" {
				cap = "cap status unknown"
			}
			out += fmt.Sprintf("\n%d. **%s** — %s · %s · %s\nBase ₹%s Cr; completion-reserve ceiling ₹%s Cr (optimistic upper bound, not suggested bid).", i+1, p.Name, nat, p.Role, cap, cr(p.Price), cr(c.ceiling))
			if p.Profile.Evidence != "" {
				out += "\nHistorical fit: " + p.Profile.Evidence + "."
			}
		}
		out += fmt.Sprintf("\n\n%d verified match(es). Prioritized role fit, domestic flexibility, cap status and base price; not a current-form ranking.", len(cs))
	}
	if reserveExcluded > 0 {
		out += fmt.Sprintf("\n%d matching candidate(s) excluded because the verified phase pool could not establish an affordable minimum-squad completion reserve. Future rounds or contested prices are not guaranteed.", reserveExcluded)
	}
	if unknown > 0 {
		out += fmt.Sprintf("\n%d otherwise eligible options lacked evidence for your requested style and were excluded.", unknown)
	}
	return out + "\nCapped indicates international experience, not exact career length. Style coverage is limited to sourced historical notes. Recheck availability and the live bid before acting."
}
