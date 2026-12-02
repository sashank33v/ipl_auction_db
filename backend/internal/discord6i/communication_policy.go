package discord6i

import (
	"context"
	"errors"
	"fmt"
)

// Discord returns the updated channel on Modify Channel. Do not acknowledge a
// permission change if its response is missing or differs from the request.
func (c *Client) confirmPermissionPatch(ctx context.Context, id string, want []Overwrite) error {
	if !snowflake.MatchString(id) {
		return errors.New("invalid channel identity")
	}
	var got Channel
	if err := c.json(ctx, "PATCH", "/channels/"+id, map[string]any{"permission_overwrites": want}, &got); err != nil {
		return err
	}
	if got.ID != id || !equalPermissions(got.Overwrites, want) {
		return errors.New("Discord permission update not confirmed")
	}
	return nil
}

// Check exact ACLs, not merely the presence of an allow bit. Extra role/member
// overrides could otherwise grant access to an unrelated room participant.
func checkCommunicationACL(all []Channel, sl Slot, guild, bot string, members []string, archived bool) error {
	if sl.Category == nil || len(sl.Channels) != len(channelKinds) {
		return errors.New("incomplete managed channel mapping")
	}
	cat, children, err := locate(all, sl)
	if err != nil {
		return err
	}
	if cat == nil || len(children) != len(channelKinds) {
		return errors.New("missing managed category or child")
	}
	if !equalPermissions(cat.Overwrites, permissions(guild, bot, cat.Name, members, archived)) {
		return errors.New("category permission mismatch")
	}
	for _, k := range channelKinds {
		ch, ok := children[k.Name]
		if !ok || sl.Channels[k.Name] != ch.ID || !snowflake.MatchString(ch.ID) {
			return fmt.Errorf("%s identity mismatch", k.Name)
		}
		if !equalPermissions(ch.Overwrites, permissions(guild, bot, k.Name, members, archived)) {
			return fmt.Errorf("%s permission mismatch", k.Name)
		}
	}
	return nil
}
