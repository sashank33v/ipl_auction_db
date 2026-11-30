package handlers

import (
	"context"
	"testing"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func TestUnsoldCommandRejectsInvalidPayload(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct{ command, payload string }{
		{repository.NominateUnsold, `{}`},
		{repository.NominateUnsold, `{"room_player_id":"not-uuid"}`},
		{repository.NominateUnsold, `{"room_player_id":"00000000-0000-0000-0000-000000000001","team_id":"spoof"}`},
		{repository.OpenUnsold, `{"team_id":"spoof"}`},
		{repository.LockUnsold, `null`},
		{repository.StartUnsold, `{"team_id":"spoof"}`},
		{repository.LockUnsold, `{} {}`},
	} {
		// nil service proves malformed commands never reach the write path.
		if _, status, _ := executeUnsold(context.Background(), nil, id, "user", tc.command, []byte(tc.payload)); status != 400 {
			t.Errorf("%s %s: status %d, want 400", tc.command, tc.payload, status)
		}
	}
}
