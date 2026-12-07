package main

import (
	"context"
	"fmt"
	"time"
)

type miniRound struct {
	Auction string `json:"auction_id"`
	Number  int    `json:"round_number"`
	Phase   string `json:"phase"`
	Pool    []struct {
		Lot string `json:"room_player_id"`
	} `json:"pool"`
	Nominations []struct {
		Lot  string `json:"room_player_id"`
		Team string `json:"team_id"`
	} `json:"nominations"`
	Queue []struct {
		Lot      string  `json:"room_player_id"`
		Position int     `json:"position"`
		Revealed *string `json:"revealed_at"`
		Outcome  *string `json:"outcome"`
	} `json:"queue"`
}

func activePhase(status string) bool {
	return status == "ACTIVE" || status == "PAUSED" || status == "RECOVERING"
}
func staleFacts(status string) facts {
	return facts{AsOf: time.Now().UTC().Format(time.RFC3339), Status: safe(status, 30), Note: "Auction changed while reading; live facts omitted. Ask again or check the live screen."}
}
func (s *service) readMini(ctx context.Context, cookie string, a auction) (miniRound, error) {
	var m miniRound
	if !uuidRE.MatchString(a.ID) || a.RoundNumber < 2 || a.RoundNumber > 999999999 {
		return m, errUnavailable
	}
	e := s.get(ctx, cookie, fmt.Sprintf("/auctions/%s/unsold/rounds/%d/state", a.ID, a.RoundNumber), &m)
	if e != nil {
		return m, e
	}
	if m.Auction != a.ID || m.Number != a.RoundNumber {
		return m, errUnavailable
	}
	return m, nil
}

// A nil eligibility set means there is no eligible bidding or nomination phase.
// Nomination eligibility is handled from UNSOLD status separately from locked/running queue membership.
func miniEligibility(m miniRound, ownID, status string) (map[string]bool, string, int, map[string]bool) {
	eligible := map[string]bool{}
	own := map[string]bool{}
	switch m.Phase {
	case "NOMINATING":
		if status != "ACTIVE" || ownID == "" {
			return nil, m.Phase, 0, own
		}
		for _, n := range m.Nominations {
			if n.Team == ownID {
				own[n.Lot] = true
			}
		}
		return eligible, m.Phase, max(0, 6-len(own)), own
	case "LOCKED":
		for _, p := range m.Pool {
			eligible[p.Lot] = true
		}
	case "RUNNING":
		for _, p := range m.Queue {
			if p.Revealed == nil && p.Outcome == nil && p.Position > 0 {
				eligible[p.Lot] = true
			}
		}
	default:
		return nil, m.Phase, 0, own
	}
	return eligible, m.Phase, 0, own
}
