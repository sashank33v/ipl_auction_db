package discord6i

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

func premiumSummaryFields(s State, t Team) []EmbedField4 {
	counts := map[string]int{}
	for _, p := range t.Purchases {
		counts[roleGroup(p.Player.Role)]++
	}

	spent := warSpend5(t)

	return []EmbedField4{
		{"Remaining purse", "**" + money(t.Purse) + "**", true},
		{"Total spent", "**" + money4(spent) + "**", true},
		{"Squad", fmt.Sprintf("**%d/%d**",
			len(t.Purchases), s.MaxSquad), true},
		{"Domestic", fmt.Sprint(len(t.Purchases) - t.Overseas), true},
		{"Overseas", fmt.Sprintf("%d/%d",
			t.Overseas, s.MaxOverseas), true},
		{"Minimum needed", fmt.Sprint(
			max5(0, s.MinSquad-len(t.Purchases))), true},
		{"Role balance", fmt.Sprintf(
			"BAT **%d** · BOWL **%d** · AR **%d** · WK **%d**",
			counts["BAT"], counts["BOWL"],
			counts["AR"], counts["WK"]), false},
	}
}

func premiumPublicTeam(s State, t Team) Panel {
	title := val(t.Name)
	if b, ok := brand(t.Code); ok {
		title = b.Name
	}

	p := panel(
		"team-"+t.ID, "franchises", title+" · War Room",
		"Open the controls for the full interactive squad.",
		"",
	)

	e := &p.Body.Embeds[0]
	e.Fields = premiumSummaryFields(s, t)

	if b, ok := brand(t.Code); ok {
		e.Color = b.Color
	}

	latest := "No confirmed purchases yet."
	if len(t.Purchases) > 0 {
		v := t.Purchases[len(t.Purchases)-1]
		latest = fmt.Sprintf(
			"**%s** · %s\n%s · %s",
			clean(v.Player.Name),
			money(v.Price),
			val(v.Player.Role),
			val(v.Player.Country),
		)
		if v.Player.Overseas {
			latest += " · Overseas"
		}
	}

	e.Fields = append(
		e.Fields, EmbedField4{"Latest purchase", latest, false},
	)

	return p
}

func premiumPage(t Team, action string, values []string) (
	picks []Purchase, filter string, page, pages int, history bool,
) {
	history = action == "history" || action == "historypage"
	filter = "ALL"
	value := ""
	if len(values) > 0 {
		value = values[0]
	}

	if action == "filter" || action == "role" {
		filter = value
	}

	if action == "page" || action == "historypage" {
		parts := strings.Split(value, "/")
		if len(parts) == 2 {
			filter = parts[0]
			if n, err := strconv.Atoi(parts[1]); err == nil && n >= 0 && n < 4 {
				page = n
			}
		}
	}

	switch filter {
	case "ALL", "BAT", "BOWL", "AR", "WK", "IND", "OS":
	default:
		filter = "ALL"
	}

	if history {
		filter = "ALL"
	}

	for _, p := range t.Purchases {
		if signatureFilter(p.Player, filter) {
			picks = append(picks, p)
		}
	}

	pages = max5(1, (len(picks)+warPage5-1)/warPage5)
	page = min5(page, pages-1)

	return
}

func premiumFinance(t Team) string {
	spent := warSpend5(t)
	available := cents4(t.Purse)
	total := spent + available

	var b strings.Builder
	if total > 0 {
		fmt.Fprintf(
			&b, "**%.1f%% of allocated purse spent**\n%s\n",
			100*float64(spent)/float64(total),
			bar4(int(spent), int(total)),
		)
	}

	b.WriteString("\n**Role-wise confirmed purchases**\n")

	for _, r := range []string{"BAT", "BOWL", "AR", "WK"} {
		var amount int64
		count := 0
		for _, p := range t.Purchases {
			if roleGroup(p.Player.Role) == r {
				amount += cents4(p.Price)
				count++
			}
		}

		fmt.Fprintf(
			&b, "%s · %d players · **%s**\n",
			r, count, money4(amount),
		)

		if spent > 0 {
			fmt.Fprintln(&b, bar4(int(amount), int(spent)))
		}
	}

	return b.String()
}

type premiumCanvas struct {
	img                 *image.RGBA
	normal, bold, small font.Face
	accent              color.RGBA
}

func premiumColor(n int) color.RGBA {
	return color.RGBA{
		uint8(n >> 16), uint8(n >> 8), uint8(n), 255,
	}
}

func premiumFace(data []byte, size float64) font.Face {
	f, err := opentype.Parse(data)
	if err != nil {
		return nil
	}

	face, err := opentype.NewFace(
		f, &opentype.FaceOptions{
			Size: size, DPI: 72, Hinting: font.HintingFull,
		},
	)
	if err != nil {
		return nil
	}
	return face
}

func newPremiumCanvas(w, h int, t Team) *premiumCanvas {
	accent := 0xDAB66E
	if b, ok := brand(t.Code); ok {
		accent = b.Color
	}

	c := &premiumCanvas{
		img:    image.NewRGBA(image.Rect(0, 0, w, h)),
		normal: premiumFace(goregular.TTF, 24),
		bold:   premiumFace(gobold.TTF, 30),
		small:  premiumFace(goregular.TTF, 19),
		accent: premiumColor(accent),
	}

	c.rect(c.img.Bounds(), premiumColor(0x141923))
	return c
}

func (c *premiumCanvas) close() {
	for _, f := range []font.Face{c.normal, c.bold, c.small} {
		if f != nil {
			_ = f.Close()
		}
	}
}

func (c *premiumCanvas) rect(r image.Rectangle, v color.Color) {
	draw.Draw(c.img, r, image.NewUniform(v), image.Point{}, draw.Src)
}

func (c *premiumCanvas) text(
	x, y, width int, s string, f font.Face, v color.Color,
) {
	if f == nil || width <= 0 {
		return
	}

	// Keep names and values inside their own card.
	runes := []rune(clean(s))
	label := string(runes)

	for font.MeasureString(f, label).Ceil() > width && len(runes) > 0 {
		runes = runes[:len(runes)-1]
		label = string(runes) + "…"
	}

	d := font.Drawer{
		Dst:  c.img,
		Src:  image.NewUniform(v),
		Face: f,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(label)
}

func (c *premiumCanvas) circle(
	x, y, r int, col color.Color,
) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				c.img.Set(x+dx, y+dy, col)
			}
		}
	}
}

func (c *premiumCanvas) photo(
	ctx context.Context, m *Media, p Player, r image.Rectangle,
) {
	c.rect(r, premiumColor(0x303846))

	if m != nil && ctx.Err() == nil {
		f := m.player(ctx, p.Image)

		if len(f.Data) > 0 {
			cfg, _, err := image.DecodeConfig(bytes.NewReader(f.Data))

			// Reject oversized decodes before allocating pixels.
			if err == nil && cfg.Width > 0 && cfg.Height > 0 &&
				cfg.Width <= 2048 && cfg.Height <= 2048 {
				src, _, err := image.Decode(bytes.NewReader(f.Data))
				if err == nil {
					w, h := r.Dx(), r.Dy()
					sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
					if sw*h > sh*w {
						h = max5(1, w*sh/sw)
					} else {
						w = max5(1, h*sw/sh)
					}

					dst := image.Rect(
						r.Min.X+(r.Dx()-w)/2,
						r.Min.Y+(r.Dy()-h)/2,
						r.Min.X+(r.Dx()-w)/2+w,
						r.Min.Y+(r.Dy()-h)/2+h,
					)

					xdraw.CatmullRom.Scale(
						c.img, dst, src, src.Bounds(), xdraw.Over, nil,
					)
					return
				}
			}
		}
	}

	// Explicit placeholder, never another player's portrait.
	cx := r.Min.X + r.Dx()/2
	c.circle(cx, r.Min.Y+35, 18, premiumColor(0x8390A3))
	c.circle(cx, r.Min.Y+77, 28, premiumColor(0x8390A3))
	c.text(r.Min.X+12, r.Max.Y-8, r.Dx()-20,
		"No photo", c.small, premiumColor(0xE1E6EF))
}

func (c *premiumCanvas) png(label string) mediaFile {
	var b bytes.Buffer
	if err := png.Encode(&b, c.img); err != nil ||
		b.Len() > maxMediaBytes {
		return mediaFile{}
	}

	return fileMedia(label, ".png", b.Bytes())
}

func premiumSquad(
	ctx context.Context, m *Media, t Team,
	players []Purchase, page, pages int,
) mediaFile {
	if len(players) > warPage5 {
		players = players[:warPage5]
	}

	rows := max5(1, (len(players)+1)/2)

	c := newPremiumCanvas(960, 120+rows*142, t)
	defer c.close()

	white := premiumColor(0xF2F5FA)
	muted := premiumColor(0xAEB9CC)

	c.rect(image.Rect(0, 0, 960, 8), c.accent)
	c.text(24, 49, 900, t.Code+" | SQUAD PREVIEW", c.bold, white)
	c.text(
		24, 82, 900,
		fmt.Sprintf("%d purchased  |  Page %d of %d",
			len(t.Purchases), page, pages),
		c.normal, muted,
	)

	if len(players) == 0 {
		c.text(24, 167, 900, "No purchases yet", c.bold, white)
	}

	for i, p := range players {
		x := 24 + (i%2)*468
		y := 108 + (i/2)*142
		card := image.Rect(x, y, x+444, y+128)

		c.rect(card, premiumColor(0x242C3B))
		c.rect(image.Rect(x, y, x+5, y+128), c.accent)

		c.photo(ctx, m, p.Player,
			image.Rect(x+12, y+10, x+132, y+118))

		c.text(x+146, y+35, 284, p.Player.Name, c.bold, white)

		nationality := p.Player.Country
		if p.Player.Overseas {
			nationality += " | OS"
		}

		c.text(
			x+146, y+65, 284,
			roleGroup(p.Player.Role)+" | "+nationality,
			c.small, muted,
		)

		c.text(
			x+146, y+103, 284,
			val(p.Price)+" Cr", c.bold, white,
		)
	}

	return c.png("squad-preview")
}

func premiumXI(t Team, ids []string) mediaFile {
	if len(ids) > 11 {
		return mediaFile{}
	}

	owned := map[string]Purchase{}
	for _, p := range t.Purchases {
		owned[p.Player.ID] = p
	}

	selected := []Purchase{}
	seen := map[string]bool{}
	os, wk := 0, 0

	for _, id := range ids {
		p, ok := owned[id]
		if !ok || seen[id] || !uuid.MatchString(id) {
			return mediaFile{}
		}
		seen[id] = true
		selected = append(selected, p)

		if p.Player.Overseas {
			os++
		}
		if roleGroup(p.Player.Role) == "WK" {
			wk++
		}
	}

	if os > 4 {
		return mediaFile{}
	}

	c := newPremiumCanvas(960, 690, t)
	defer c.close()

	white := premiumColor(0xF3F7F5)
	c.rect(image.Rect(0, 0, 960, 8), c.accent)
	c.text(24, 49, 900, t.Code+" | PLAYING XI", c.bold, white)

	status := "INCOMPLETE XI"
	if len(selected) == 11 && wk > 0 {
		status = "VALID XI"
	}

	c.text(
		24, 82, 910,
		fmt.Sprintf("%s | %d/11 selected | %d/4 overseas | WK %d",
			status, len(selected), os, wk),
		c.normal, white,
	)

	// Stylized cricket ground. Positions are planning slots,
	// not a claim about actual fielding positions.
	for y := 105; y < 635; y++ {
		for x := 25; x < 935; x++ {
			nx := float64(x-480) / 445
			ny := float64(y-370) / 260
			q := nx*nx + ny*ny
			if q <= 1 {
				col := premiumColor(0x20583D)
				if (x/48)%2 == 0 {
					col = premiumColor(0x276348)
				}
				if q > .97 {
					col = premiumColor(0x8DB6A0)
				}
				c.img.Set(x, y, col)
			}
		}
	}

	c.rect(image.Rect(445, 295, 515, 445), premiumColor(0xB9A47B))
	c.rect(image.Rect(445, 311, 515, 315), white)
	c.rect(image.Rect(445, 425, 515, 429), white)

	slots := [][2]int{
		{480, 160}, {245, 210}, {715, 210},
		{130, 330}, {830, 330}, {310, 345}, {650, 345},
		{215, 485}, {745, 485}, {380, 545}, {580, 545},
	}

	for i, pos := range slots {
		x, y := pos[0], pos[1]
		col := premiumColor(0x3D6856)
		label := fmt.Sprint(i + 1)
		name := "Available"

		if i < len(selected) {
			col = c.accent
			label = roleGroup(selected[i].Player.Role)
			name = selected[i].Player.Name
		}

		c.circle(x, y, 31, white)
		c.circle(x, y, 28, col)
		c.text(x-22, y+7, 50, label, c.small, white)
		c.rect(
			image.Rect(x-90, y+34, x+90, y+62),
			premiumColor(0x142C25),
		)
		c.text(x-84, y+55, 168, name, c.small, white)
	}

	c.text(
		24, 670, 912,
		"Private planning preview | No official squad changes",
		c.small, white,
	)

	return c.png("playing-xi")
}
