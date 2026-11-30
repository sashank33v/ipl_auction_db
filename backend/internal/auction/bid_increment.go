package auction

import (
	"fmt"
	"math/big"
	"regexp"
)

var incrementMoney = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,2})?$`)

// BidLimits returns the exact minimum next bid and the increment tier in crores.
// With no accepted bid, the minimum is the base price (opening bid must equal it).
// The tier is based on the current accepted bid, not the proposed next bid.
func BidLimits(basePrice string, currentBid *string) (minimum, increment string, err error) {
	amount := basePrice
	if currentBid != nil {
		amount = *currentBid
	}
	if !incrementMoney.MatchString(amount) {
		return "", "", fmt.Errorf("invalid auction amount")
	}
	value, ok := new(big.Rat).SetString(amount)
	if !ok || value.Sign() <= 0 {
		return "", "", fmt.Errorf("invalid auction amount")
	}
	increment = "0.05"
	if value.Cmp(big.NewRat(5, 1)) >= 0 {
		increment = "0.25"
	} else if value.Cmp(big.NewRat(1, 1)) >= 0 {
		increment = "0.10"
	}
	if currentBid == nil {
		return value.FloatString(2), increment, nil
	}
	step, _ := new(big.Rat).SetString(increment)
	return new(big.Rat).Add(value, step).FloatString(2), increment, nil
}
