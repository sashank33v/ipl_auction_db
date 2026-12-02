package discord6i

import (
	"encoding/json"
	"strconv"
	"strings"
)

type celebrationEvent struct {
	Seq                  int64
	Kind, Category, Team string
	Payload              json.RawMessage
}

func priceHundredths(raw json.RawMessage) int64 {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	if !eventAmount.MatchString(s) {
		return 0
	}
	p := strings.SplitN(s, ".", 2)
	n, _ := strconv.ParseInt(p[0], 10, 64)
	n *= 100
	if len(p) == 2 {
		v, _ := strconv.ParseInt(p[1], 10, 64)
		if len(p[1]) == 1 {
			v *= 10
		}
		n += v
	}
	return n
}

// Classify using committed sequence, not the current dashboard's possibly newer state.
func celebrationKinds(events []celebrationEvent, first, last int64) []string {
	var prevCat string
	var overall int64
	cats := map[string]int64{}
	kinds := []string{}
	seen := map[string]bool{}
	add := func(k string) {
		if !seen[k] {
			kinds = append(kinds, k)
			seen[k] = true
		}
	}
	for _, e := range events {
		if e.Seq > last {
			break
		}
		in := e.Seq >= first
		switch e.Kind {
		case "PLAYER_NOMINATED", "UNSOLD_PLAYER_NOMINATED":
			if e.Category != "" {
				if in && e.Category != prevCat {
					add("category")
				}
				prevCat = e.Category
			}
		case "PLAYER_UNSOLD":
			if in {
				add("unsold")
			}
		case "PLAYER_SOLD":
			var p struct {
				Price json.RawMessage `json:"purchase_price"`
			}
			_ = json.Unmarshal(e.Payload, &p)
			v := priceHundredths(p.Price)
			if in {
				code := "sold"
				if b, ok := brand(e.Team); ok {
					code += "-" + strings.ToLower(b.Code)
				}
				add(code)
				if v > 0 && ((overall > 0 && v > overall) || (e.Category != "" && cats[e.Category] > 0 && v > cats[e.Category])) {
					add("record")
				}
			}
			if v > overall {
				overall = v
			}
			if e.Category != "" && v > cats[e.Category] {
				cats[e.Category] = v
			}
		}
	}
	return kinds
}
