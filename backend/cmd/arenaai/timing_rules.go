package main

import "regexp"

const timerGuidance = "The opening timer is 15 seconds from player reveal. Each server-accepted bid resets it to 7 seconds, which can extend or shorten the remaining window. An early accepted bid does not guarantee a purchase or lock the price; rivals can counter-bid. At settlement, the confirmed highest bidder buys the player; without an accepted bid the player is UNSOLD. Only the host pause/resume control pauses the auction. Smart Skip is a separate early-settlement vote, not a pause or time extension. Decide your maximum affordable bid in advance and check the live screen for the exact countdown and accepted price."
const smartSkipGuidance = "Smart Skip is a vote to settle the current lot early, not a timer pause or a way to gain more time. A skipped owner cannot place new bids until an allowed cancellation; cancellation is limited to once per player per round. An already accepted bid remains binding. All owners must vote if there is no leading team; otherwise all owners except the leading team must vote. When the required votes are received, the lot settles as SOLD to the confirmed leader or UNSOLD if there is no accepted bid. Use the live controls to check current vote state."

var timingQuestionRE = regexp.MustCompile(`(?i)\b(timer|timers|countdown|clock|smart[ -]+skip)\b`)
var skipQuestionRE = regexp.MustCompile(`(?i)\b(smart[ -]+skip)\b`)

func timingRuleAnswer(q string) string {
	q = normalized(q)
	if !timingQuestionRE.MatchString(q) {
		return ""
	}
	// Keep the existing personalized shortlist and planning paths for mixed requests.
	if wantsNames(q) || wantsPlan(q) {
		return ""
	}
	if skipQuestionRE.MatchString(q) {
		return smartSkipGuidance + "\n\n" + timerGuidance
	}
	return timerGuidance
}
