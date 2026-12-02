package discord6i

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var eventAmount = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,2})?$`)
var eventKind = regexp.MustCompile(`^[A-Z0-9_]{1,50}$`)

// P1 factual delivery only; P6 replaces this with context-aware narration.
// Never publish arbitrary raw payload or identifiers when metadata is absent.
func eventLine(seq int64, kind string, raw json.RawMessage, player, team string) (string, error) {
	var p struct {
		Amount json.RawMessage `json:"amount"`
		Price  json.RawMessage `json:"purchase_price"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	if !eventKind.MatchString(kind) {
		return "", fmt.Errorf("invalid event type")
	}
	name, code := clean(player), clean(team)
	amount := func(v json.RawMessage) string {
		var s string
		if json.Unmarshal(v, &s) != nil {
			s = string(v)
		}
		if !eventAmount.MatchString(s) {
			return ""
		}
		return "₹" + s + " Cr"
	}
	var text string
	switch kind {
	case "BID_ACCEPTED":
		a := amount(p.Amount)
		if name == "" || code == "" || a == "" {
			return "", fmt.Errorf("unresolved committed bid #%d", seq)
		}
		text = code + " · " + a + " · " + name
	case "PLAYER_SOLD":
		a := amount(p.Price)
		if name == "" || code == "" || a == "" {
			return "", fmt.Errorf("unresolved sale #%d", seq)
		}
		text = "SOLD · " + name + " → " + code + " · " + a
	case "PLAYER_UNSOLD":
		text = "UNSOLD · " + val(name)
	case "PLAYER_NOMINATED":
		text = "Now auctioning · " + val(name)
	default:
		text = strings.ReplaceAll(kind, "_", " ")
	}
	return fmt.Sprintf("#%d · %s", seq, text), nil
}
