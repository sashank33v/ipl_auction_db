package discord6i

import (
	"net/url"
	"strings"
)

func panelChannel(path string) string {
	p := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(p) < 3 || p[0] != "channels" || p[2] != "messages" || !snowflake.MatchString(p[1]) {
		return ""
	}
	return p[1]
}

// Embedded uploads can be omitted from message.attachments by Discord. The
// resolved embed URL is additional evidence; only accept canonical HTTPS CDN
// paths in this exact channel. Never accept arbitrary external image URLs.
// Caller verifies the message identity and bot ownership before using this.
func embeddedMediaAttachment(ch, raw string) (discordAttachment, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Host != "cdn.discordapp.com" && u.Host != "media.discordapp.net") || !snowflake.MatchString(ch) {
		return discordAttachment{}, false
	}
	p := strings.Split(u.EscapedPath(), "/")
	if len(p) != 5 || p[0] != "" || p[1] != "attachments" || p[2] != ch || !snowflake.MatchString(p[3]) || !safeMediaName.MatchString(p[4]) {
		return discordAttachment{}, false
	}
	return discordAttachment{ID: p[3], Filename: p[4]}, true
}

func receiptAttachments(ch string, r panelReceipt) []discordAttachment {
	got := append([]discordAttachment(nil), r.Attachments...)
	seen := make(map[string]bool)
	for _, a := range got {
		seen[a.ID+":"+a.Filename] = true
	}
	for _, e := range r.Embeds {
		images := []*Thumbnail{e.Thumbnail, e.Image}
		if e.Author != nil {
			images = append(images, &Thumbnail{URL: e.Author.IconURL})
		}
		for _, image := range images {
			if image == nil {
				continue
			}
			a, ok := embeddedMediaAttachment(ch, image.URL)
			key := a.ID + ":" + a.Filename
			if ok && !seen[key] {
				got = append(got, a)
				seen[key] = true
			}
		}
	}
	return got
}
