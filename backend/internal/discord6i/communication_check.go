package discord6i

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
)

// Read-only: no channel mutation, membership moderation, message send or auction action.
func (s Store) CheckP7(ctx context.Context, cfg Config, c *Client) error {
	bot, err := c.CheckGuild(ctx, cfg)
	if err != nil {
		return err
	}
	var guild struct {
		Owner string `json:"owner_id"`
		Roles []struct {
			ID          string `json:"id"`
			Permissions string `json:"permissions"`
		} `json:"roles"`
	}
	if err = c.json(ctx, "GET", "/guilds/"+cfg.GuildID, nil, &guild); err != nil {
		return err
	}
	roles := map[string]uint64{}
	for _, r := range guild.Roles {
		p, e := strconv.ParseUint(r.Permissions, 10, 64)
		if e != nil {
			return errors.New("invalid guild role permissions")
		}
		roles[r.ID] = p
	}
	slots, err := s.slots(ctx, cfg.GuildID)
	if err != nil {
		return err
	}
	if len(slots) == 0 {
		return errors.New("P7 requires provisioned slots")
	}
	checked, normal, bypass := 0, 0, 0
	for _, sl := range slots {
		if sl.State != "READY" && sl.State != "ARCHIVED" {
			return errors.New("slot not ready; allow reconciliation")
		}
		var status string
		if err = s.Pool.QueryRow(ctx, `SELECT status FROM rooms WHERE id=$1`, sl.Room).Scan(&status); err != nil {
			return err
		}
		archived := status == "COMPLETED" || status == "CANCELLED"
		if archived != (sl.State == "ARCHIVED") {
			return errors.New("archive state mismatch")
		}
		desired, e := s.members(ctx, sl)
		if e != nil {
			return e
		}
		eligible := []string{}
		for _, id := range desired {
			if id == bot {
				continue
			}
			if !snowflake.MatchString(id) {
				return errors.New("invalid linked Discord identity")
			}
			var m struct {
				Pending bool     `json:"pending"`
				Roles   []string `json:"roles"`
			}
			e = c.json(ctx, "GET", "/guilds/"+cfg.GuildID+"/members/"+id, nil, &m)
			if statusIs(e, 404) {
				continue
			}
			if e != nil {
				return e
			}
			if m.Pending {
				continue
			}
			eligible = append(eligible, id)
			perms := roles[cfg.GuildID]
			for _, r := range m.Roles {
				p, ok := roles[r]
				if !ok {
					return errors.New("member role missing; retry audit")
				}
				perms |= p
			}
			if id == guild.Owner || perms&(1<<3) != 0 {
				bypass++
				continue
			}
			if perms&elevatedGuild != 0 {
				return errors.New("linked participant has privileged guild roles; remove elevated permissions")
			}
			normal++
		}
		rows, e := s.Pool.Query(ctx, `SELECT discord_id FROM discord6i_access WHERE generation=$1 ORDER BY discord_id`, sl.Generation)
		if e != nil {
			return e
		}
		applied := []string{}
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
			applied = append(applied, id)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		sort.Strings(eligible)
		sort.Strings(applied)
		if !slices.Equal(eligible, applied) {
			return errors.New("desired and applied Discord access differ; allow reconciliation")
		}
		var channels []Channel
		if e = c.json(ctx, "GET", "/guilds/"+cfg.GuildID+"/channels", nil, &channels); e != nil {
			return e
		}
		if e = checkCommunicationACL(channels, sl, cfg.GuildID, bot, eligible, archived); e != nil {
			return fmt.Errorf("slot %d: %w", sl.Number, e)
		}
		checked++
		fmt.Printf("P7 slot=%d state=%s managed channels=5 eligible access=%d ACL=PASS\n", sl.Number, sl.State, len(eligible))
	}
	fmt.Printf("P7 verified slots=%d normal member checks=%d owner/admin bypass checks=%d\n", checked, normal, bypass)
	if bypass > 0 {
		fmt.Println("NOTICE: owner/admin bypass Discord channel restrictions; use ordinary accounts for manual isolation tests.")
	}
	if normal == 0 {
		fmt.Println("NOTICE: no ordinary linked participants available; normal-member live acceptance remains pending.")
	}
	return nil
}
