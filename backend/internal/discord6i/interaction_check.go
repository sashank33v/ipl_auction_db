package discord6i

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"reflect"
	"strings"
)

// Read-only check of native component metadata, source binding and active identity.
func (s Store) CheckP3(ctx context.Context, cfg Config, c *Client) error {
	if e := s.CheckP1(ctx, cfg.GuildID); e != nil {
		return e
	}
	slots, e := s.slots(ctx, cfg.GuildID)
	if e != nil {
		return e
	}
	panels, members := 0, 0
	for _, sl := range slots {
		if sl.State != "READY" && sl.State != "ARCHIVED" {
			continue
		}
		state, e := s.projection(ctx, sl.Room)
		if e != nil {
			return e
		}
		for _, p := range render(state, cfg.ImageOrigin) {
			addControls(&p, sl.Generation, state)
			if len(p.Body.Components) == 0 {
				continue
			}
			ch := sl.Channels[p.Channel]
			id, _, e := s.message(ctx, sl.Generation, p.Key, ch)
			if e != nil || !snowflake.MatchString(id) || !snowflake.MatchString(ch) {
				return errors.New("P3 source panel unavailable")
			}
			var got struct {
				ID         string      `json:"id"`
				Author     Identity    `json:"author"`
				Components []Component `json:"components"`
				Embeds     []Embed     `json:"embeds"`
			}
			if e = c.json(ctx, "GET", channelPath(ch)+"/messages/"+id, nil, &got); e != nil {
				return e
			}
			// Discord may materialize the default max_values=1 on string selects.
			for ri := range got.Components {
				for ci := range got.Components[ri].Components {
					c := &got.Components[ri].Components[ci]
					if c.Type == 3 && c.MaxValues == 1 {
						c.MaxValues = 0
					}
				}
			}
			if got.ID != id || got.Author.ID != cfg.ClientID || !got.Author.Bot || !reflect.DeepEqual(got.Components, p.Body.Components) {
				return errors.New("P3 native controls missing or outdated; allow reconciliation")
			}
			if p.Key == "live" {
				if len(got.Embeds) != 1 || got.Embeds[0].Title != p.Body.Embeds[0].Title || got.Embeds[0].Footer["text"] != "Arena • live" {
					return errors.New("P4 live layout missing; allow reconciliation")
				}
				fields := map[string]bool{}
				for _, f := range got.Embeds[0].Fields {
					fields[f.Name] = strings.TrimSpace(f.Value) != ""
				}
				for _, name := range []string{"Overall player pool", "Up next · first 3", "Arena participants"} {
					if !fields[name] {
						return fmt.Errorf("P4 live field missing: %s", name)
					}
				}
				if state.Current != nil {
					for _, name := range []string{"Current bid", "Leading franchise", "Next minimum", "Deadline", "Bid battle · newest first"} {
						if !fields[name] {
							return fmt.Errorf("P4 nomination field missing: %s", name)
						}
					}
				}
			}
			panels++
			var who string
			e = s.Pool.QueryRow(ctx, `SELECT discord_id FROM discord6i_access WHERE generation=$1 ORDER BY discord_id LIMIT 1`, sl.Generation).Scan(&who)
			if e == nil {
				room, user, e := s.interactionMember(ctx, sl.Generation, cfg.GuildID, ch, id, who, p.Key)
				if e != nil || room != sl.Room || !uuid.MatchString(user) {
					return errors.New("P3 linked identity check failed")
				}
				if _, _, e = s.interactionMember(ctx, "00000000-0000-0000-0000-000000000000", cfg.GuildID, ch, id, who, p.Key); !errors.Is(e, errForbidden) {
					return errors.New("P3 stale generation not rejected")
				}
				if _, _, e = s.interactionMember(ctx, sl.Generation, cfg.GuildID, ch, id, cfg.ClientID, p.Key); !errors.Is(e, errForbidden) {
					return errors.New("P3 unlinked bot identity not rejected")
				}
				members++
			} else if !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
		}
	}
	if panels == 0 || members == 0 {
		return errors.New("P3 requires an active linked participant and dashboard")
	}
	fmt.Printf("P3 native control panels=%d; source/identity checks=%d; stale/unlinked denied\n", panels, members)
	return nil
}
