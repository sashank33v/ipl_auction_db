package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

var (
	ErrFranchiseRoom     = errors.New("room not found")
	ErrFranchiseMember   = errors.New("room membership required")
	ErrFranchiseInvalid  = errors.New("invalid franchise selection")
	ErrFranchiseConflict = errors.New("franchise selection conflict; refresh lobby")
)

// ChangeOwnFranchise updates or releases only the authenticated member's
// existing selection. Lock the same room row used by CreateTeam/StartAuction.
// An empty newCode explicitly releases the team. No auction history is changed.
func (s *TeamService) ChangeOwnFranchise(ctx context.Context, roomID, userID, expectedID, expectedCode, newCode string) (*repository.Team, error) {
	if s.txManager == nil {
		return nil, errors.New("transaction manager unavailable")
	}
	newCode = strings.ToUpper(strings.TrimSpace(newCode))
	expectedCode = strings.ToUpper(strings.TrimSpace(expectedCode))
	name, valid := allowedFranchises[newCode]
	if roomID == "" || userID == "" || expectedID == "" || expectedCode == "" || (newCode != "" && !valid) {
		return nil, ErrFranchiseInvalid
	}
	var result *repository.Team
	err := s.txManager.WithinTransaction(ctx, func(tx pgx.Tx) error {
		room, err := repository.NewRoomRepository(tx).GetByIDForUpdate(ctx, roomID)
		if err != nil {
			return err
		}
		if room == nil {
			return ErrFranchiseRoom
		}
		var participantID string
		err = tx.QueryRow(ctx, `SELECT id FROM room_participants WHERE room_id=$1 AND user_id=$2`, roomID, userID).Scan(&participantID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrFranchiseMember
		}
		if err != nil {
			return err
		}
		if room.Status != "WAITING" {
			return fmt.Errorf("%w: team selection is closed", ErrFranchiseConflict)
		}
		repo := repository.NewTeamRepository(tx)
		existing, err := repo.GetByParticipant(ctx, roomID, participantID)
		if err != nil {
			return err
		}
		if existing == nil || existing.ID != expectedID || existing.FranchiseCode != expectedCode {
			return ErrFranchiseConflict
		}
		// Defense in depth: do not release or relabel a team carrying any financial
		// or auction history, even if room state has been corrupted.
		var pristine bool
		err = tx.QueryRow(ctx, `SELECT t.remaining_purse=r.starting_purse AND NOT EXISTS(SELECT 1 FROM squads WHERE team_id=t.id) AND NOT EXISTS(SELECT 1 FROM bids WHERE team_id=t.id) AND NOT EXISTS(SELECT 1 FROM unsold_nominations WHERE team_id=t.id) AND NOT EXISTS(SELECT 1 FROM auctions WHERE current_bidder_team_id=t.id) AND NOT EXISTS(SELECT 1 FROM auctions WHERE room_id=r.id AND status<>'WAITING') FROM teams t JOIN rooms r ON r.id=t.room_id WHERE t.id=$1 AND t.room_id=$2`, existing.ID, roomID).Scan(&pristine)
		if err != nil {
			return err
		}
		if !pristine {
			return fmt.Errorf("%w: team has auction activity", ErrFranchiseConflict)
		}
		if newCode == expectedCode {
			result = existing
			return nil
		}
		if newCode == "" {
			tag, err := tx.Exec(ctx, `DELETE FROM teams WHERE id=$1 AND room_id=$2 AND participant_id=$3`, existing.ID, roomID, participantID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrFranchiseConflict
			}
			return nil
		}
		var occupied bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM teams WHERE room_id=$1 AND franchise_code=$2 AND id<>$3)`, roomID, newCode, existing.ID).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return fmt.Errorf("%w: franchise already occupied", ErrFranchiseConflict)
		}
		tag, err := tx.Exec(ctx, `UPDATE teams SET franchise_code=$4,franchise_name=$5 WHERE id=$1 AND room_id=$2 AND participant_id=$3`, existing.ID, roomID, participantID, newCode, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrFranchiseConflict
		}
		existing.FranchiseCode, existing.FranchiseName = newCode, name
		result = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
