package discord6i

import (
	"encoding/json"
	"fmt"
	"strings"
)

// All narration is derived from the event prefix, never from future/current state.
// Replaying the same committed prefix reconstructs identical narration after restart.
type commentary6 struct {
	counts                   map[string]int
	bids                     int
	bidders                  map[string]bool
	leader, player, category string
	previous, record         int64
	categoryRecords          map[string]int64
	sold, unsold             int
	recentBidTemplates       []int
}

func newCommentary6() *commentary6 {
	return &commentary6{counts: map[string]int{}, bidders: map[string]bool{}, categoryRecords: map[string]int64{}}
}

type narrationEvent6 struct {
	seq                                    int64
	kind, player, team, category, playerID string
	raw                                    json.RawMessage
}
type payload6 struct {
	Player    string          `json:"room_player_id"`
	Amount    json.RawMessage `json:"amount"`
	Price     json.RawMessage `json:"purchase_price"`
	Round     json.RawMessage `json:"round_number"`
	RoundType string          `json:"round_type"`
}

func crore6(v int64) string { return fmt.Sprintf("₹%d.%02d Cr", v/100, v%100) }

// Separate template families use an event-kind ordinal, not amount/name hashes.
// Template skeletons are the normalized signatures: names and prices never
// participate in the repetition check. Even indices are Blaze, odd Analyst.
var bidTemplates6 = []string{
	"%[1]s raises the paddle: %[3]s for %[2]s.",
	"The price for %[2]s now stands at %[3]s, offered by %[1]s.",
	"On the board: %[3]s. %[1]s puts in the latest bid for %[2]s.",
	"%[2]s has a new offer from %[1]s worth %[3]s.",
	"Another call from the auction desk — %[1]s at %[3]s for %[2]s.",
	"The accepted offer for %[2]s is %[3]s; the bidder is %[1]s.",
	"Paddle up! %[1]s bids %[3]s on %[2]s.",
	"At %[3]s, %[1]s holds the latest accepted offer for %[2]s.",
	"Here comes %[1]s: %[2]s, %[3]s.",
	"%[2]s remains on the block with a %[3]s bid from %[1]s.",
	"Mark that one down — %[3]s for %[2]s, courtesy of %[1]s.",
	"The bid ledger moves to %[3]s for %[2]s under %[1]s.",
	"%[1]s makes the next call on %[2]s at %[3]s.",
	"For %[2]s, the latest entry reads %[1]s — %[3]s.",
	"All eyes on the block: %[2]s receives %[3]s from %[1]s.",
	"%[3]s is the latest confirmed bid; %[1]s on %[2]s.",
	"There is the call! %[2]s draws %[3]s from %[1]s.",
	"The desk records %[1]s as bidder for %[2]s at %[3]s.",
	"A fresh entry on the scoreboard — %[1]s, %[3]s, %[2]s.",
	"For this nomination, %[1]s has just offered %[3]s for %[2]s.",
	"The paddle is back up: %[2]s at %[3]s from %[1]s.",
	"Latest accepted price: %[3]s for %[2]s, bid by %[1]s.",
	"Listen to the desk — %[1]s calls %[3]s for %[2]s.",
	"The next ledger entry credits %[1]s with a %[3]s bid for %[2]s.",
}
var saleTemplates6 = []string{"%s joins %s for %s.", "%s is acquired by %s at %s.", "%s goes to %s; the final price is %s.", "%s lands with %s after a confirmed sale of %s.", "%s is now on the %s roster, purchase price %s.", "%s closes the nomination with %s at %s."}
var revealTemplates6 = []string{"%s is on the block.", "The auction desk welcomes %s.", "Next to be offered: %s.", "The next nomination belongs to %s.", "The bidding window opens for %s.", "Attention turns to %s."}
var unsoldTemplates6 = []string{"%s closes without a sale.", "No acquisition was confirmed for %s.", "%s leaves this nomination unsold.", "The desk closes the offer for %s without a buyer."}

// Compare three-word phrases in the fixed part of templates. The 12-bid
// exact signature cooldown spans nominations and is reconstructed on restart.
var bidPhrases6 = func() []map[string]bool {
	out := make([]map[string]bool, len(bidTemplates6))
	for i, template := range bidTemplates6 {
		words := strings.Fields(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r
			}
			return ' '
		}, strings.ToLower(strings.NewReplacer("%[1]s", " ", "%[2]s", " ", "%[3]s", " ").Replace(template))))
		out[i] = map[string]bool{}
		for j := 0; j+2 < len(words); j++ {
			out[i][strings.Join(words[j:j+3], " ")] = true
		}
	}
	return out
}()

func (c *commentary6) chooseBid(n int, seq int64) int {
	count := len(bidTemplates6)
	start := int((seq%int64(count) + int64(n%count)) % int64(count))
	if start < 0 {
		start = 0
	}
	best, score := -1, int(^uint(0)>>1)
	for k := 0; k < count; k++ {
		i := (start + k) % count
		if i%2 != n%2 {
			continue
		}
		used := false
		overlap := 0
		for j, old := range c.recentBidTemplates {
			if i == old {
				used = true
				break
			}
			if j >= len(c.recentBidTemplates)-4 {
				for phrase := range bidPhrases6[i] {
					if bidPhrases6[old][phrase] {
						overlap++
					}
				}
			}
		}
		if !used && overlap < score {
			best, score = i, overlap
		}
	}
	if best < 0 { // Defensive; normal alternating voices always leave unused candidates.
		for i := 0; i < count; i++ {
			used := false
			for _, old := range c.recentBidTemplates {
				if old == i {
					used = true
					break
				}
			}
			if !used {
				best = i
				break
			}
		}
	}
	if best < 0 {
		best = start
	}
	c.recentBidTemplates = append(c.recentBidTemplates, best)
	if len(c.recentBidTemplates) > 12 {
		c.recentBidTemplates = c.recentBidTemplates[1:]
	}
	return best
}

func (c *commentary6) observe(e narrationEvent6, render bool) (string, error) {
	var p payload6
	if err := json.Unmarshal(e.raw, &p); err != nil {
		return "", err
	}
	// Keep P1 validation as the authority on event shape and safe fallback.
	base := ""
	if render {
		var err error
		base, err = eventLine(e.seq, e.kind, e.raw, e.player, e.team)
		if err != nil {
			return "", err
		}
	}
	n := c.counts[e.kind]
	c.counts[e.kind] = n + 1
	name, team, cat := clean(e.player), clean(e.team), clean(e.category)
	id := e.playerID
	if id == "" {
		id = p.Player
	}
	voice := "The Analyst"
	if n%2 == 0 {
		voice = "Blaze"
	}
	var line string
	switch e.kind {
	case "PLAYER_NOMINATED":
		oldCat := c.category
		c.player = id
		c.bids = 0
		c.bidders = map[string]bool{}
		c.leader = ""
		c.previous = 0
		c.category = cat
		if name != "" {
			line = fmt.Sprintf(revealTemplates6[n%len(revealTemplates6)], name)
			if cat != "" && cat != oldCat {
				line += " Category: " + cat + "."
			}
			if p.RoundType == "UNSOLD" {
				line += " Unsold mini-auction."
			}
		}
	case "BID_ACCEPTED":
		v := priceHundredths(p.Amount)
		template := c.chooseBid(n, e.seq)
		if template%2 == 0 {
			voice = "Blaze"
		} else {
			voice = "The Analyst"
		}
		// Do not carry history from a different nomination or an unidentified player.
		known := id != "" && id == c.player
		if known && v > 0 && team != "" {
			prior, leader, seen := c.previous, c.leader, c.bidders[team]
			c.bids++
			c.bidders[team] = true
			c.previous = v
			c.leader = team
			if name != "" {
				line = fmt.Sprintf(bidTemplates6[template], team, name, crore6(v))
				switch {
				case c.bids == 1:
					if voice == "Blaze" {
						line += " First call of the nomination."
					} else {
						line += " Opening accepted bid."
					}
				case !seen:
					line += fmt.Sprintf(" %d franchises have bid in this nomination.", len(c.bidders))
				case n%8 == 3 && leader != "" && leader != team:
					line += " The lead changes hands from " + leader + "."
				case n%8 == 5 && prior > 0 && v > prior:
					line += " Up " + crore6(v-prior) + " from the previous offer."
				case c.bids%10 == 0:
					line += fmt.Sprintf(" %d accepted bids so far.", c.bids)
				}
			}
		} else if v > 0 && team != "" && name != "" {
			line = fmt.Sprintf(bidTemplates6[template], team, name, crore6(v))
		}
	case "PLAYER_SOLD":
		v := priceHundredths(p.Price)
		c.sold++
		if name != "" && team != "" && v > 0 {
			line = "SOLD · " + fmt.Sprintf(saleTemplates6[n%len(saleTemplates6)], name, team, crore6(v))
			if c.record > 0 && v > c.record {
				line += " New overall sale-price record."
			} else if cat != "" && c.categoryRecords[cat] > 0 && v > c.categoryRecords[cat] {
				line += " New category sale-price record."
			}
			if id != "" && id == c.player && c.bids > 0 && c.sold%4 == 0 {
				line += fmt.Sprintf(" %d accepted bids in this nomination.", c.bids)
			}
		}
		if v > c.record {
			c.record = v
		}
		if cat != "" && v > c.categoryRecords[cat] {
			c.categoryRecords[cat] = v
		}
		c.player = ""
		c.bids = 0
		c.leader = ""
		c.previous = 0
		c.bidders = map[string]bool{}
	case "PLAYER_UNSOLD":
		c.unsold++
		if name != "" {
			line = "UNSOLD · " + fmt.Sprintf(unsoldTemplates6[n%len(unsoldTemplates6)], name)
		}
		c.player = ""
		c.bids = 0
		c.leader = ""
		c.previous = 0
		c.bidders = map[string]bool{}
	case "UNSOLD_PLAYER_NOMINATED":
		if name != "" {
			line = name + " added to the unsold-round shortlist; not yet on the auction block."
		}
	case "AUCTION_PAUSED":
		line = "Auction paused."
	case "AUCTION_RESUMED":
		line = "Auction resumed."
	case "AUCTION_COMPLETED":
		line = "Auction completed. Final results are available in Arena."
	case "SKIP_VOTE_CAST":
		line = "Smart Skip vote recorded."
	case "SKIP_VOTE_CANCELLED":
		line = "Smart Skip vote cancelled."
	}
	if !render {
		return "", nil
	}
	if line == "" {
		return base, nil
	}
	if e.kind == "PLAYER_SOLD" || e.kind == "PLAYER_UNSOLD" {
		if (c.sold+c.unsold)%25 == 0 {
			line += fmt.Sprintf(" Recap: %d sale outcomes, %d unsold outcomes recorded.", c.sold, c.unsold)
		}
	}
	// Limit per-event budget so 8 lines still fit. Keep all facts/amounts visible.
	result := fmt.Sprintf("#%d · %s — %s", e.seq, voice, line)
	if len(result) > 420 || strings.Contains(result, "@everyone") || strings.Contains(result, "@here") {
		return base, nil
	}
	return result, nil
}
