package discord6i

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
)

// Both the generation and exact persisted source message must still belong to this
// room. Discord channel access alone (including administrator access) is not authority.
// Each check is a single read-only SELECT, with a second check before disclosing data.
func (s Store) interactionMember(ctx context.Context, gen, guild, channel, message, discordID, key string) (room, user string, err error) {
	if !uuid.MatchString(gen) || !snowflake.MatchString(guild) || !snowflake.MatchString(channel) || !snowflake.MatchString(message) || !snowflake.MatchString(discordID) || (key != "live" && key != "teams" && key != "commentary" &&
		!(strings.HasPrefix(key, "team-") &&
			uuid.MatchString(strings.TrimPrefix(key, "team-")))) {
		return "", "", errForbidden
	}
	err = s.Pool.QueryRow(ctx, `SELECT sl.room_id::text,l.user_id::text FROM discord6i_slots sl
 JOIN discord6i_messages m ON m.generation=sl.generation AND m.key=$6 AND m.channel_id=$3 AND m.message_id=$4
 JOIN discord6i_links l ON l.discord_id=$5 AND l.active
 JOIN rooms r ON r.id=sl.room_id
 JOIN discord6i_access a ON a.generation=sl.generation AND a.discord_id=l.discord_id
 WHERE sl.generation=$1 AND sl.guild_id=$2 AND sl.state IN ('READY','ARCHIVED') AND sl.last_error IS NULL
 AND sl.channels->>(CASE WHEN $6='live' THEN 'live-auction' WHEN $6='commentary' THEN 'commentary' ELSE 'franchises' END)=$3
 AND (r.host_user_id=l.user_id OR EXISTS(SELECT 1 FROM room_participants p WHERE p.room_id=r.id AND p.user_id=l.user_id))
 AND NOT EXISTS(SELECT 1 FROM discord6i_blocks b WHERE b.room_id=r.id AND b.user_id=l.user_id)`, gen, guild, channel, message, discordID, key).Scan(&room, &user)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errForbidden
	}
	return
}
