package discord6i

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// Bot permissions are guild-level; setting Manage Roles as a channel override
// would require Administrator at channel creation. Avoid that override entirely.
const requiredBot = manageChannels | manageRoles | view | send | history | embed | connect | speak | attach | voiceActivities | createInvite
const elevatedGuild = manageChannels | manageRoles | manageMessages | manageWebhooks | mentionAll | publicThreads | privateThreads | sendThreads | appCommands | createInvite | (1 << 3) | (1 << 1) | (1 << 2) | (1 << 5) | (1 << 24) | (1 << 22) | (1 << 23)

func BotPermissions() string { return strconv.FormatUint(requiredBot, 10) }
func (c *Client) CheckGuild(ctx context.Context, cfg Config) (string, error) {
	id, e := c.bot(ctx)
	if e != nil {
		return "", e
	}
	if !id.Bot || id.ID != cfg.ClientID || !snowflake.MatchString(id.ID) {
		return "", errors.New("bot token and OAuth application mismatch")
	}
	var g struct {
		ID    string `json:"id"`
		Roles []struct {
			ID          string `json:"id"`
			Permissions string `json:"permissions"`
		} `json:"roles"`
	}
	if e = c.json(ctx, "GET", "/guilds/"+cfg.GuildID, nil, &g); e != nil {
		return "", e
	}
	if g.ID != cfg.GuildID {
		return "", errors.New("guild mismatch")
	}
	var m struct {
		Roles []string `json:"roles"`
	}
	if e = c.json(ctx, "GET", "/guilds/"+cfg.GuildID+"/members/"+id.ID, nil, &m); e != nil {
		return "", e
	}
	roles := map[string]bool{g.ID: true}
	for _, r := range m.Roles {
		roles[r] = true
	}
	var perms uint64
	everyone := false
	for _, r := range g.Roles {
		p, e := strconv.ParseUint(r.Permissions, 10, 64)
		if e != nil {
			return "", errors.New("unsupported guild permission flags")
		}
		if roles[r.ID] {
			perms |= p
		}
		if r.ID == g.ID {
			everyone = true
			if p&elevatedGuild != 0 {
				return "", errors.New("restrict @everyone: invites, management, threads, mentions and application commands must be disabled")
			}
		}
	}
	if !everyone {
		return "", errors.New("guild @everyone role not found")
	}
	if perms&(1<<3) != 0 {
		return "", errors.New("remove Administrator from bot role")
	}
	if perms&requiredBot != requiredBot {
		return "", fmt.Errorf("bot missing required guild permissions: %d", requiredBot&^perms)
	}
	var ch []Channel
	if e = c.json(ctx, "GET", "/guilds/"+cfg.GuildID+"/channels", nil, &ch); e != nil {
		return "", e
	}
	return id.ID, nil
}
