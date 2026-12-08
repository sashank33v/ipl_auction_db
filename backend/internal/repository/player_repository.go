package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type Player struct {
	ID              string `json:"id"`
	FullName        string `json:"full_name"`
	Country         string `json:"country"`
	Role            string `json:"role"`
	IsOverseas      bool   `json:"is_overseas"`
	BasePrice       string `json:"base_price"`
	ProfileImageURL string `json:"profile_image_url"`
	IsActive        bool   `json:"is_active"`
}

type PlayerRepository struct {
	db DBTX
}

func NewPlayerRepository(db DBTX) *PlayerRepository {
	return &PlayerRepository{db: db}
}

func (r *PlayerRepository) GetByID(ctx context.Context, id string) (*Player, error) {
	query := `
		SELECT id, full_name, country, role, is_overseas,
       base_price,
       COALESCE(profile_image_url, '') AS profile_image_url,
       is_active FROM players WHERE id = $1
	`

	player := &Player{}

	err := r.db.QueryRow(ctx, query, id).Scan(
		&player.ID,
		&player.FullName,
		&player.Country,
		&player.Role,
		&player.IsOverseas,
		&player.BasePrice,
		&player.ProfileImageURL,
		&player.IsActive,
	)

	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get player: %w", err)
	}

	return player, nil
}

func (r *PlayerRepository) GetAll(ctx context.Context) ([]Player, error) {
	query := `SELECT id, full_name, country, role, is_overseas, base_price, COALESCE(profile_image_url, '') AS profile_image_url, is_active FROM players ORDER BY full_name COLLATE "en-US-x-icu", id`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to get players: %w", err)
	}
	defer rows.Close()

	players := make([]Player, 0)

	for rows.Next() {
		var player Player

		err := rows.Scan(
			&player.ID,
			&player.FullName,
			&player.Country,
			&player.Role,
			&player.IsOverseas,
			&player.BasePrice,
			&player.ProfileImageURL,
			&player.IsActive,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan player: %w", err)
		}

		players = append(players, player)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate players: %w", err)
	}

	return players, nil
}
