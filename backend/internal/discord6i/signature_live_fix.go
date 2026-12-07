package discord6i

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func signatureLocalPhoto(raw string) mediaFile {
	root := os.Getenv("DISCORD_PLAYER_ASSET_DIR")

	if root == "" || !filepath.IsAbs(root) ||
		!photoPath.MatchString(raw) {
		return mediaFile{}
	}

	path := filepath.Join(root, filepath.Base(raw))

	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() ||
		info.Size() > maxMediaBytes {
		return mediaFile{}
	}

	f, err := os.Open(path)
	if err != nil {
		return mediaFile{}
	}
	defer f.Close()

	data, err := io.ReadAll(
		io.LimitReader(f, maxMediaBytes+1),
	)
	if err != nil || !validMedia(data, ".webp") {
		return mediaFile{}
	}

	return fileMedia("portrait", ".webp", data)
}

func signatureCompactLive(s State, p *Panel) {
	e := &p.Body.Embeds[0]

	e.Description = fmt.Sprintf(
		"**%s** · %s round %d",
		val(s.Status), val(s.RoundType), s.Round,
	)

	if s.Current != nil {
		e.Description += fmt.Sprintf(
			"\n## %s\n%s · %s · %s",
			clean(s.Current.Name),
			val(s.Current.Role),
			val(s.Current.Country),
			categoryLabel4(s.Current.Category),
		)
	} else {
		e.Description += "\nNo current nomination."
	}

	fields := []EmbedField4{}

	for _, f := range e.Fields {
		switch f.Name {
		case "Current bid",
			"Leading franchise",
			"Next minimum",
			"Base price / increment",
			"Deadline":

			fields = append(fields, f)

		case "Bid battle · newest first":
			f.Inline = true

			if s.Battle.Known {
				f.Value = fmt.Sprintf(
					"%d accepted bids",
					s.Battle.Total,
				)

				if len(s.Battle.Recent) > 0 {
					b := s.Battle.Recent[len(s.Battle.Recent)-1]
					f.Value += "\n" + code4(s, b.Team) +
						" · " + money(b.Amount)
				}
			} else {
				f.Value = "History unavailable"
			}
			fields = append(fields, f)

		case "Overall player pool":
			c := pool4(s, nil)

			f.Value = fmt.Sprintf(
				"**%d/%d settled** · %d sold · %d unsold",
				c.settled(), c.total(),
				c.sold, c.unsold,
			)
			fields = append(fields, f)

		case "Up next · first 3":
			names := []string{}

			for _, player := range sigQueue(s, 3) {
				names = append(names,
					cut(clean(player.Name), 45))
			}

			f.Value = strings.Join(names, " · ")
			if f.Value == "" {
				f.Value = "No queued players."
			}

			fields = append(fields, f)

		case "Arena participants",
			"Last confirmed result",
			"Mini-auction queue":

			fields = append(fields, f)
		}
	}

	e.Fields = fields
}
