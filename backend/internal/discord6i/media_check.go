package discord6i

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Explicit diagnostic only: no Discord writes, no auction mutations, no credentials printed.
func (s Store) CheckP2(ctx context.Context, cfg Config, c *Client) error {
	if e := s.CheckP1(ctx, cfg.GuildID); e != nil {
		return e
	}
	stats := &mediaStats{}
	m := newMedia(cfg.CoreURL, os.Getenv("DISCORD_BRAND_ASSET_DIR"), stats)
	rows, e := s.Pool.Query(ctx, `SELECT COALESCE(profile_image_url,'') FROM players WHERE is_auction_eligible ORDER BY id`)
	if e != nil {
		return e
	}
	var urls []string
	for rows.Next() {
		var u string
		if e = rows.Scan(&u); e != nil {
			rows.Close()
			return e
		}
		urls = append(urls, u)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	ok, missing, other := 0, 0, 0
	resolved := map[string]bool{}
	for _, u := range urls {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !photoPath.MatchString(u) {
			if u == "" {
				missing++
			} else {
				other++
			}
			continue
		}
		v, seen := resolved[u]
		if !seen {
			v = len(m.player(ctx, u).Data) > 0
			resolved[u] = v
		}
		if v {
			ok++
		} else {
			missing++
		}
	}
	fmt.Printf("Eligible players=%d local photos readable=%d missing/unreadable=%d nonlocal reference=%d\n", len(urls), ok, missing, other)
	if len(urls) == 0 || missing != 0 || other != 0 {
		return errors.New("eligible player photo references are not all readable")
	}
	logos, stadiums := 0, 0
	for code := range franchiseBrands {
		if len(m.artwork(code, "logo").Data) > 0 {
			logos++
		}
		if len(m.artwork(code, "stadium").Data) > 0 {
			stadiums++
		}
	}
	fmt.Printf("Franchise identities=%d authorised local logo overrides=%d stadium overrides=%d (jerseys disabled)\n", len(franchiseBrands), logos, stadiums)
	if logos != len(franchiseBrands) || stadiums != len(franchiseBrands) {
		return errors.New("all ten reviewed logo and stadium overrides required for P3 visual smoke")
	}
	bot, e := c.bot(ctx)
	if e != nil {
		return e
	}
	if !bot.Bot || bot.ID != cfg.ClientID {
		return errors.New("unexpected bot identity")
	}
	slots, e := s.slots(ctx, cfg.GuildID)
	if e != nil {
		return e
	}
	checked, attached := 0, 0
	for _, sl := range slots {
		if sl.State != "READY" && sl.State != "ARCHIVED" {
			continue
		}
		state, e := s.projection(ctx, sl.Room)
		if e != nil {
			return e
		}
		panels := m.decorate(ctx, state, render(state, cfg.ImageOrigin))
		for _, p := range panels {
			if len(p.Files) == 0 {
				continue
			}
			ch := sl.Channels[p.Channel]
			id, _, e := s.message(ctx, sl.Generation, p.Key, ch)
			if e != nil {
				return e
			}
			if !snowflake.MatchString(id) || !snowflake.MatchString(ch) {
				return errors.New("media panel mapping missing; allow companion to reconcile")
			}
			var v panelReceipt
			if e = c.json(ctx, "GET", channelPath(ch)+"/messages/"+id, nil, &v); e != nil {
				return e
			}
			if v.ID != id || v.Author.ID != bot.ID || len(v.Embeds) != 1 || v.Embeds[0].Footer["text"] != p.Body.Embeds[0].Footer["text"] {
				return errors.New("unexpected media panel identity")
			}
			got := receiptAttachments(ch, v)
			for _, a := range got {
				if strings.Contains(a.Filename, "-jersey-") || strings.Contains(a.Filename, "-banner-") {
					return errors.New("legacy jersey or composite banner still attached; allow reconciliation")
				}
			}
			if !mediaReceiptOK(p.Files, got) {
				return fmt.Errorf("media attachment missing on %s panel: expected=%d explicit=%d embeds=%d recognised=%d; inspect companion logs", strings.SplitN(p.Key, "-", 2)[0], len(p.Files), len(v.Attachments), len(v.Embeds), len(got))
			}
			attached += len(p.Files)
			checked++
		}
	}
	fmt.Printf("Verified Discord media panels=%d attachments=%d\n", checked, attached)
	if checked == 0 {
		return errors.New("no active media panels to verify")
	}
	return nil
}
