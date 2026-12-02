package discord6i

import (
	"errors"
	"sync/atomic"
	"time"
)

var errStaleGeneration = errors.New("Discord slot generation no longer writable")

func checkCreatedChannel(ch Channel, name string, kind int, parent string, want []Overwrite) error {
	if !snowflake.MatchString(ch.ID) || ch.Name != name || ch.Type != kind || ch.Parent != parent || !equalPermissions(ch.Overwrites, want) {
		return errors.New("Discord channel creation receipt not confirmed")
	}
	return nil
}

// Before destructive retirement, require a fresh listing with the exact same
// managed resource identities and bot-only ACLs. Never delete a replacement.
func checkRetirementLock(all []Channel, sl Slot, old Channel, previous map[string]Channel, guild, bot string) error {
	ids := make(map[string]string, len(previous))
	for name, ch := range previous {
		ids[name] = ch.ID
	}
	sl.Category = &old.ID
	sl.Channels = ids
	cat, children, err := locate(all, sl)
	if err != nil {
		return err
	}
	if cat == nil || cat.ID != old.ID || len(children) != len(previous) {
		return errors.New("retirement resource set changed")
	}
	if !equalPermissions(cat.Overwrites, permissions(guild, bot, cat.Name, nil, true)) {
		return errors.New("retirement category not locked")
	}
	for name, ch := range children {
		if ids[name] != ch.ID || !equalPermissions(ch.Overwrites, permissions(guild, bot, name, nil, true)) {
			return errors.New("retirement child not locked or replaced")
		}
	}
	return nil
}

func observeDuration(last, max *atomic.Uint64, elapsed time.Duration) {
	v := uint64(elapsed.Milliseconds())
	last.Store(v)
	for old := max.Load(); v > old; old = max.Load() {
		if max.CompareAndSwap(old, v) {
			break
		}
	}
}
