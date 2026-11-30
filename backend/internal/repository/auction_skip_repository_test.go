package repository

import (
	"errors"
	"testing"
)

func TestSmartSkipThreshold(t *testing.T) {
	leader := "agent2"

	cases := []struct {
		name      string
		highest   *string
		votes     []bool
		remaining int
	}{
		{"no votes", nil,
			[]bool{false, false, false, false}, 4},
		{"host alone", nil,
			[]bool{true, false, false, false}, 3},
		{"three skip no bid", nil,
			[]bool{true, true, false, true}, 1},
		{"all skip no bid", nil,
			[]bool{true, true, true, true}, 0},
		{"all challengers skip", &leader,
			[]bool{true, true, false, true}, 0},
		{"highest bidder also skips", &leader,
			[]bool{true, true, true, true}, 0},
		{"challenger missing", &leader,
			[]bool{true, false, true, true}, 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &SkipVoteState{
				HighestBidderTeamID: tc.highest,
			}

			for i, id := range []string{
				"host", "agent1", "agent2", "agent3",
			} {
				s.Members = append(s.Members, SkipMember{
					TeamID: id,
					Voted:  tc.votes[i],
				})
			}

			summarizeSkipVotes(s)

			if s.RemainingVotes != tc.remaining {
				t.Fatalf("remaining=%d, want=%d",
					s.RemainingVotes, tc.remaining)
			}
		})
	}
}

func TestSmartSkipCancellation(t *testing.T) {
	m := SkipMember{}

	event, err := nextSkipEvent(m, false, false)
	if err != nil || event != skipCast {
		t.Fatal("first skip failed", event, err)
	}

	m.Voted = true

	event, err = nextSkipEvent(m, false, false)
	if err != nil || event != "" {
		t.Fatal("duplicate skip was not a no-op")
	}

	event, err = nextSkipEvent(m, true, false)
	if err != nil || event != skipCancelled {
		t.Fatal("first cancellation failed")
	}

	m.Voted = false
	m.CancelUsed = true

	_, err = nextSkipEvent(m, false, false)
	if !errors.Is(err, ErrControlConflict) {
		t.Fatal("stale original skip should be rejected")
	}

	event, err = nextSkipEvent(m, false, true)
	if err != nil || event != skipCast {
		t.Fatal("second skip should be accepted")
	}

	m.Voted = true

	_, err = nextSkipEvent(m, true, true)
	if !errors.Is(err, ErrControlConflict) {
		t.Fatal("second cancellation must be rejected")
	}
}
