package discord6i

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
)

const signatureVersion = "signature-v1"

var (
	sigInk   = premiumColor(0xF2F3F5)
	sigMuted = premiumColor(0xA9B0BE)
	sigGold  = premiumColor(0xDDBE86)
	sigBG    = premiumColor(0x202328)
	sigCard  = premiumColor(0x292D34)
	sigLine  = premiumColor(0x41454C)
	sigGreen = premiumColor(0x8BCEB0)
)

type signatureCanvas struct {
	*premiumCanvas
	headline font.Face
}

func newSignature(w, h int, t Team) *signatureCanvas {
	c := &signatureCanvas{
		premiumCanvas: newPremiumCanvas(w, h, t),
		headline:      premiumFace(gobold.TTF, 49),
	}
	c.rect(c.img.Bounds(), sigBG)
	return c
}

func (c *signatureCanvas) finish(name string) mediaFile {
	defer c.close()
	if c.headline != nil {
		defer c.headline.Close()
	}
	return c.png(name)
}

func (c *signatureCanvas) line(x, y, w int) {
	c.rect(image.Rect(x, y, x+w, y+2), sigLine)
}

func (c *signatureCanvas) label(x, y, w int, s string) {
	c.text(x, y, w, strings.ToUpper(s), c.small, sigMuted)
}

func (c *signatureCanvas) top(title, sub string) {
	w := c.img.Bounds().Dx()
	c.rect(image.Rect(0, 0, w, 6), c.accent)
	c.text(24, 42, w-48, "ARENA / "+title, c.bold, sigGold)
	c.text(24, 73, w-48, sub, c.small, sigMuted)
	c.line(24, 91, w-48)
}

func signatureImage(c *signatureCanvas, f mediaFile,
	r image.Rectangle) bool {

	if len(f.Data) == 0 || len(f.Data) > maxMediaBytes {
		return false
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(f.Data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > 2048 || cfg.Height > 2048 {
		return false
	}

	src, _, err := image.Decode(bytes.NewReader(f.Data))
	if err != nil {
		return false
	}

	w, h := r.Dx(), r.Dy()
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()

	if sw*h > sh*w {
		h = max5(1, w*sh/sw)
	} else {
		w = max5(1, h*sw/sh)
	}

	x := r.Min.X + (r.Dx()-w)/2
	y := r.Min.Y + (r.Dy()-h)/2

	xdraw.CatmullRom.Scale(
		c.img, image.Rect(x, y, x+w, y+h),
		src, src.Bounds(), xdraw.Over, nil,
	)
	return true
}

func sigLogo(c *signatureCanvas, m *Media,
	code string, r image.Rectangle) {

	var f mediaFile
	if m != nil {
		f = m.artwork(code, "logo")
	}
	if len(f.Data) == 0 {
		f = builtin(strings.ToLower(code) + "-badge.png")
	}
	if !signatureImage(c, f, r) {
		c.text(r.Min.X+4, r.Min.Y+r.Dy()/2+8,
			r.Dx()-8, val(code), c.bold, sigMuted)
	}
}

func sigPhoto(ctx context.Context, c *signatureCanvas,
	m *Media, p Player, r image.Rectangle) {

	c.rect(r, premiumColor(0x343D49))
	if ctx.Err() == nil && m != nil {
		if signatureImage(c, m.player(ctx, p.Image), r) {
			return
		}

		if signatureImage(c, m.player(ctx,
			"/assets/players/default-player.webp"), r) {
			return
		}
	}

	if signatureImage(c, builtin("player-fallback.png"), r) {
		return
	}

	// Never substitute a different player's portrait.
	c.text(r.Min.X+6, r.Min.Y+r.Dy()/2,
		r.Dx()-12, "No photo", c.small, sigMuted)
}

func sigMoney(v string) string {
	if v == "" {
		return "Unavailable"
	}
	return val(v) + " Cr"
}

func sigAmount(n int64) string {
	return fmt.Sprintf("%d.%02d Cr", n/100, n%100)
}

func sigBar(c *signatureCanvas, r image.Rectangle,
	value, total int64, accent color.Color) {

	c.rect(r, sigLine)
	if total <= 0 || value <= 0 {
		return
	}

	fraction := float64(value) / float64(total)
	if fraction > 1 {
		fraction = 1
	}

	width := int(float64(r.Dx()) * fraction)
	c.rect(image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y), accent)
}

func sigAccent(code string) color.RGBA {
	if b, ok := brand(code); ok {
		return premiumColor(b.Color)
	}
	return sigGold
}

func sigTeam(s State, id string) Team {
	for _, t := range s.Teams {
		if t.ID == id {
			return t
		}
	}
	return Team{}
}

func sigQueue(s State, limit int) []Player {
	q := queued4(s)
	if len(q) > limit {
		q = q[:limit]
	}
	return q
}

func signatureLive(ctx context.Context, m *Media, s State) mediaFile {
	leader := sigTeam(s, s.Leader)
	c := newSignature(960, 640, leader)

	c.top("LIVE", val(s.Status)+"  /  "+val(s.RoundType)+
		fmt.Sprintf(" round %d", s.Round))

	c.rect(image.Rect(24, 111, 936, 345), sigCard)
	c.rect(image.Rect(580, 124, 582, 331), sigLine)

	if p := s.Current; p != nil {
		sigPhoto(ctx, c, m, *p, image.Rect(39, 132, 218, 324))
		c.label(238, 147, 330, "On the block")
		c.text(238, 195, 324, p.Name, c.bold, sigInk)
		c.text(238, 230, 324, val(p.Country), c.normal, sigMuted)
		c.text(238, 263, 324, val(p.Role), c.normal, sigInk)
		c.text(238, 298, 324, categoryLabel4(p.Category), c.small, sigMuted)

		c.label(605, 151, 300, "Current bid")

		price := sigMoney(s.Bid)
		if s.Bid == "" {
			price = "No accepted bid"
		}

		face := c.headline
		if s.Bid == "" {
			face = c.bold
		}

		c.text(605, 210, 310, price, face, sigGold)
		c.label(605, 248, 300, "Base / next minimum")
		c.text(605, 281, 310,
			sigMoney(p.Base)+" / "+sigMoney(s.Next),
			c.normal, sigInk)

		timer := "Timer not running"
		if s.Status == "ACTIVE" && s.Deadline != nil {
			timer = "Live deadline in native fields"
		}
		c.text(605, 316, 310, timer, c.small, sigMuted)

	} else if o := s.LastOutcome; o != nil {
		if p, ok := player4(s, o.Player); ok {
			sigPhoto(ctx, c, m, p, image.Rect(39, 132, 218, 324))
			c.label(238, 147, 330, "Last confirmed result")
			c.text(238, 195, 324, p.Name, c.bold, sigInk)
			c.text(238, 232, 324, val(p.Role), c.normal, sigMuted)

			outcome := "UNSOLD"
			if o.Kind == "PLAYER_SOLD" {
				outcome = "SOLD"
				c.text(605, 235, 310, sigMoney(o.Price), c.headline, sigGold)
				c.text(605, 278, 310, code4(s, o.Team), c.bold, sigInk)
			} else if o.Kind != "PLAYER_UNSOLD" {
				outcome = val(o.Kind)
			}
			c.text(238, 285, 324, outcome, c.bold, sigGold)
		} else {
			c.text(45, 220, 850, "Last result details unavailable", c.bold, sigInk)
		}
	} else {
		c.text(45, 210, 850, "No current nomination", c.headline, sigInk)
		c.text(45, 260, 850, val(s.Status), c.normal, sigMuted)
	}

	c.rect(image.Rect(24, 358, 936, 429), sigCard)
	if s.Current != nil && leader.Code != "" {
		sigLogo(c, m, leader.Code, image.Rect(39, 367, 94, 419))
		c.label(110, 382, 510, "Highest bidder")
		name := leader.Name
		if name == "" {
			name = leader.Code
		}
		c.text(110, 411, 510, name, c.bold, sigInk)
	} else {
		c.text(44, 403, 560, "No confirmed current leader", c.normal, sigMuted)
	}

	if s.Current != nil && s.Battle.Known {
		c.text(665, 402, 250,
			fmt.Sprintf("%d accepted bids", s.Battle.Total),
			c.normal, sigGreen)
	}

	c.label(24, 463, 600, "Auction progress")
	pool := pool4(s, nil)
	c.text(618, 463, 315,
		fmt.Sprintf("%d / %d settled", pool.settled(), pool.total()),
		c.normal, sigInk)
	sigBar(c, image.Rect(24, 479, 936, 485),
		int64(pool.settled()), int64(pool.total()), sigGold)

	c.label(24, 524, 900, "Next on the floor")

	for i, p := range sigQueue(s, 3) {
		x := 24 + i*308
		c.rect(image.Rect(x, 539, x+296, 617), sigCard)
		sigPhoto(ctx, c, m, p, image.Rect(x+7, 545, x+65, 611))
		c.text(x+76, 567, 210, p.Name, c.normal, sigInk)
		c.text(x+76, 597, 210, roleGroup(p.Role)+" / "+val(p.Country),
			c.small, sigMuted)
	}

	if len(sigQueue(s, 3)) == 0 {
		c.text(24, 577, 900, "No queued players in this round", c.normal, sigMuted)
	}

	return c.finish("signature-live")
}

func signatureTeam(ctx context.Context, m *Media, s State, t Team) mediaFile {
	c := newSignature(960, 460, t)
	c.top("FRANCHISE", val(t.Code)+" / confirmed auction data")

	sigLogo(c, m, t.Code, image.Rect(26, 108, 142, 208))
	name := t.Name
	if b, ok := brand(t.Code); ok {
		name = b.Name
	}
	c.text(158, 144, 765, val(name), c.bold, sigInk)
	c.label(158, 177, 765, "Remaining purse")
	c.text(158, 225, 765, sigMoney(t.Purse), c.headline, sigGold)

	c.line(24, 244, 912)

	c.label(24, 276, 260, "Squad")
	c.text(24, 310, 260, fmt.Sprintf("%d/%d", len(t.Purchases), s.MaxSquad),
		c.bold, sigInk)

	c.label(320, 276, 260, "Overseas")
	c.text(320, 310, 260, fmt.Sprintf("%d/%d", t.Overseas, s.MaxOverseas),
		c.bold, sigInk)

	c.label(625, 276, 280, "Domestic")
	c.text(625, 310, 280, fmt.Sprint(len(t.Purchases)-t.Overseas), c.bold, sigInk)

	sigBar(c, image.Rect(24, 329, 936, 335),
		int64(len(t.Purchases)), int64(s.MaxSquad), c.accent)

	if len(t.Purchases) > 0 {
		p := t.Purchases[len(t.Purchases)-1]
		sigPhoto(ctx, c, m, p.Player,
			image.Rect(24, 350, 115, 445))
		c.label(135, 373, 780, "Latest acquisition")
		c.text(135, 410, 780, p.Player.Name, c.bold, sigInk)
		c.text(135, 440, 780, sigMoney(p.Price), c.normal, sigGold)
	} else {
		c.text(24, 375, 900, "No confirmed acquisitions yet", c.normal, sigMuted)
	}

	return c.finish("signature-franchise")
}

func signatureGrid(m *Media, s State, mode string) mediaFile {
	teams := s.Teams
	if len(teams) > 10 {
		teams = teams[:10]
	}

	title := "FRANCHISE EXCHANGE"
	if mode == "presence" {
		title = "ROOM OVERVIEW"
	} else if mode == "spending" {
		title = "SPENDING"
	}

	rows := max5(1, (len(teams)+1)/2)
	c := newSignature(960, 112+rows*135, Team{})
	c.top(title, fmt.Sprintf("%d franchises / read-only", len(teams)))

	for i, t := range teams {
		x, y := 24+(i%2)*464, 105+(i/2)*135
		c.rect(image.Rect(x, y, x+448, y+120), sigCard)
		c.rect(image.Rect(x, y, x+4, y+120), sigAccent(t.Code))
		sigLogo(c, m, t.Code, image.Rect(x+14, y+13, x+91, y+89))
		c.text(x+105, y+32, 320, val(t.Name), c.normal, sigInk)

		label := sigMoney(t.Purse) + " left"
		if mode == "presence" {
			label = presenceStatus4(s, t.User)
		} else if mode == "spending" {
			label = sigAmount(warSpend5(t)) + " spent"
		}

		c.text(x+105, y+67, 320, label, c.bold, sigGold)
		c.text(x+105, y+94, 320,
			fmt.Sprintf("%d/%d squad / %d overseas",
				len(t.Purchases), s.MaxSquad, t.Overseas),
			c.small, sigMuted)

		sigBar(c, image.Rect(x+14, y+108, x+434, y+112),
			int64(len(t.Purchases)), int64(s.MaxSquad), sigAccent(t.Code))
	}

	if len(teams) == 0 {
		c.text(24, 166, 900, "Waiting for franchises", c.bold, sigMuted)
	}

	return c.finish("signature-franchise-grid")
}

func signatureSquad(ctx context.Context, m *Media, t Team,
	picks []Purchase, page, pages int) mediaFile {

	if len(picks) > warPage5 {
		picks = picks[:warPage5]
	}

	rows := max5(1, (len(picks)+1)/2)
	c := newSignature(960, 110+rows*144, t)

	c.top("SQUAD LOCKER", fmt.Sprintf("%s / %d acquired / page %d of %d",
		t.Code, len(t.Purchases), page, pages))

	for i, p := range picks {
		x, y := 24+(i%2)*464, 105+(i/2)*144
		c.rect(image.Rect(x, y, x+448, y+132), sigCard)
		sigPhoto(ctx, c, m, p.Player, image.Rect(x+10, y+9, x+116, y+123))
		c.text(x+131, y+34, 302, p.Player.Name, c.bold, sigInk)

		nationality := val(p.Player.Country)
		if p.Player.Overseas {
			nationality += " / OS"
		}
		c.text(x+131, y+65, 302,
			roleGroup(p.Player.Role)+" / "+nationality, c.small, sigMuted)
		c.text(x+131, y+107, 302, sigMoney(p.Price), c.bold, sigGold)
	}

	if len(picks) == 0 {
		c.text(24, 169, 900, "No matching purchases", c.bold, sigMuted)
	}

	return c.finish("signature-squad")
}

func signatureXI(ctx context.Context, m *Media, t Team, ids []string) mediaFile {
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

	status := "INCOMPLETE XI"
	if len(selected) == 11 && wk > 0 {
		status = "VALID XI"
	}

	c := newSignature(960, 760, t)
	c.top("TACTICS STUDIO",
		fmt.Sprintf("%s / %d of 11 / overseas %d of 4 / WK %d",
			status, len(selected), os, wk))

	for y := 115; y < 714; y++ {
		for x := 25; x < 935; x++ {
			dx := float64(x-480) / 445
			dy := float64(y-414) / 293
			q := dx*dx + dy*dy
			if q <= 1 {
				col := premiumColor(0x304B3C)
				if (y/34)%2 == 0 {
					col = premiumColor(0x365343)
				}
				if q > .98 {
					col = premiumColor(0x829F8B)
				}
				c.img.Set(x, y, col)
			}
		}
	}

	c.rect(image.Rect(455, 340, 505, 490), premiumColor(0xAA9D73))
	c.rect(image.Rect(455, 350, 505, 353), sigInk)
	c.rect(image.Rect(455, 477, 505, 480), sigInk)

	slots := [][2]int{
		{240, 216}, {480, 185}, {720, 216},
		{145, 370}, {365, 350}, {595, 350}, {815, 370},
		{205, 548}, {390, 585}, {570, 585}, {755, 548},
	}

	for i, pos := range slots {
		x, y := pos[0], pos[1]
		if i < len(selected) {
			p := selected[i].Player
			sigPhoto(ctx, c, m, p, image.Rect(x-40, y-44, x+40, y+45))
			c.rect(image.Rect(x-86, y+48, x+86, y+94),
				premiumColor(0x233B31))
			c.text(x-80, y+69, 160, p.Name, c.small, sigInk)
			role := roleGroup(p.Role)
			if p.Overseas {
				role += " / OS"
			}
			c.text(x-80, y+89, 160, role, c.small, sigMuted)
		} else {
			c.circle(x, y, 34, premiumColor(0x829F8B))
			c.circle(x, y, 32, premiumColor(0x304B3C))
			c.text(x-11, y+7, 32, fmt.Sprint(i+1), c.small, sigMuted)
			c.text(x-45, y+63, 110, "Available", c.small, sigInk)
		}
	}

	c.text(24, 741, 912,
		"Private lineup preview / no auction or squad changes",
		c.small, sigMuted)

	return c.finish("signature-playing-xi")
}

func signatureQueue(ctx context.Context, m *Media, s State) mediaFile {
	players := sigQueue(s, 6)
	rows := max5(1, (len(players)+1)/2)
	c := newSignature(960, 110+rows*140, Team{})
	c.top("UPCOMING POOL", val(s.RoundType)+" / first six nominations")

	for i, p := range players {
		x, y := 24+(i%2)*464, 105+(i/2)*140
		c.rect(image.Rect(x, y, x+448, y+128), sigCard)
		sigPhoto(ctx, c, m, p, image.Rect(x+10, y+9, x+107, y+119))
		c.text(x+119, y+34, 315, p.Name, c.bold, sigInk)
		c.text(x+119, y+66, 315,
			roleGroup(p.Role)+" / "+val(p.Country), c.small, sigMuted)
		c.text(x+119, y+105, 315, sigMoney(p.Base), c.bold, sigGold)
	}

	if len(players) == 0 {
		c.text(24, 165, 912, "No queued players", c.bold, sigMuted)
	}
	return c.finish("signature-queue")
}

func signatureRecords(ctx context.Context, m *Media, s State,
	category *string) mediaFile {

	rs := records4(s, category)
	if len(rs) > 3 {
		rs = rs[:3]
	}

	c := newSignature(960, 390, Team{})
	title := "RECORD BOOK"
	if category != nil {
		title = categoryLabel4(*category)
	}
	c.top(title, "Highest confirmed purchase prices")

	for i, r := range rs {
		x := 24 + i*308
		c.rect(image.Rect(x, 108, x+296, 366), sigCard)
		c.label(x+15, 136, 260, fmt.Sprintf("Rank %02d", i+1))
		sigPhoto(ctx, c, m, r.p.Player,
			image.Rect(x+16, 151, x+162, 284))
		sigLogo(c, m, r.code, image.Rect(x+190, 181, x+269, 255))
		c.text(x+14, 318, 268, r.p.Player.Name, c.normal, sigInk)
		c.text(x+14, 350, 268, sigAmount(r.cents), c.bold, sigGold)
	}

	if len(rs) == 0 {
		c.text(24, 190, 900, "No confirmed purchases yet", c.bold, sigMuted)
	}
	return c.finish("signature-records")
}

func signatureFinance(t Team) mediaFile {
	c := newSignature(960, 470, t)
	c.top("FINANCIAL DESK", val(t.Code)+" / settled purchases")
	spent := warSpend5(t)
	c.label(24, 130, 440, "Remaining allocation")
	c.text(24, 190, 440, sigMoney(t.Purse), c.headline, sigGold)
	c.label(520, 130, 400, "Total spent")
	c.text(520, 190, 400, sigAmount(spent), c.headline, sigInk)

	sigBar(c, image.Rect(24, 211, 936, 218),
		spent, spent+cents4(t.Purse), c.accent)

	for i, role := range []string{"BAT", "WK", "AR", "BOWL"} {
		var amount int64
		for _, p := range t.Purchases {
			if roleGroup(p.Player.Role) == role {
				amount += cents4(p.Price)
			}
		}
		y := 255 + i*52
		c.text(24, y, 300, role, c.normal, sigInk)
		c.text(700, y, 230, sigAmount(amount), c.normal, sigGold)
		sigBar(c, image.Rect(24, y+11, 936, y+17), amount, spent, c.accent)
	}
	return c.finish("signature-finance")
}

func signatureProfile(ctx context.Context, m *Media,
	t Team, p Player) mediaFile {

	c := newSignature(960, 370, t)
	c.top("PLAYER DOSSIER", val(t.Code)+" / confirmed squad")
	sigPhoto(ctx, c, m, p, image.Rect(24, 110, 247, 348))
	sigLogo(c, m, t.Code, image.Rect(821, 115, 930, 218))
	c.text(268, 155, 535, p.Name, c.headline, sigInk)
	c.text(268, 195, 535, val(p.Country)+" / "+val(p.Role), c.normal, sigMuted)
	c.text(268, 231, 535, categoryLabel4(p.Category), c.small, sigMuted)
	c.label(268, 276, 535, "Purchase price")

	for _, v := range t.Purchases {
		if v.Player.ID == p.ID {
			c.text(268, 329, 535, sigMoney(v.Price), c.headline, sigGold)
			break
		}
	}
	return c.finish("signature-player")
}

func signatureCommentary(ctx context.Context, m *Media, s State) mediaFile {
	c := newSignature(960, 300, Team{})
	c.top("BROADCAST", "Committed events / "+val(s.Status))

	if p := s.Current; p != nil {
		sigPhoto(ctx, c, m, *p, image.Rect(24, 110, 185, 275))
		c.label(205, 136, 710, "Current nomination")
		c.text(205, 179, 710, p.Name, c.bold, sigInk)
		c.text(205, 211, 710, val(p.Role)+" / "+val(p.Country), c.normal, sigMuted)
		c.text(205, 252, 710, sigMoney(s.Bid), c.bold, sigGold)
		leader := sigTeam(s, s.Leader)
		if leader.Code != "" {
			sigLogo(c, m, leader.Code, image.Rect(820, 120, 929, 230))
		}
	} else {
		c.text(24, 160, 912, "Auction event desk", c.bold, sigInk)
		line := strings.SplitN(commentary(s), "\n", 2)[0]
		c.text(24, 218, 912, line, c.normal, sigMuted)
	}

	return c.finish("signature-commentary")
}

// Separate cache: do not call nested media loads while holding
// Media.cached's mutex. Every entry is bounded and room-scoped.
type signatureEntry struct {
	f      mediaFile
	expiry time.Time
}

type signatureCache struct {
	mu      sync.Mutex
	entries map[string]signatureEntry
	bytes   int
}

var signatureSlots = make(chan struct{}, 2)

func (m *Media) signatureCached(ctx context.Context, key string,
	makeImage func() mediaFile) mediaFile {

	c := &m.signature
	now := time.Now()

	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]signatureEntry{}
	}

	for k, v := range c.entries {
		if !now.Before(v.expiry) {
			c.bytes -= len(v.f.Data)
			delete(c.entries, k)
		}
	}

	if v, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return v.f
	}
	c.mu.Unlock()

	if ctx.Err() != nil {
		return mediaFile{}
	}

	select {
	case signatureSlots <- struct{}{}:
		defer func() { <-signatureSlots }()
	default:
		return mediaFile{}
	}

	f := makeImage()
	if len(f.Data) == 0 || ctx.Err() != nil {
		return mediaFile{}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if old, ok := c.entries[key]; ok {
		c.bytes -= len(old.f.Data)
		delete(c.entries, key)
	}

	for len(c.entries) >= 32 || c.bytes+len(f.Data) > 16<<20 {
		for k, v := range c.entries {
			c.bytes -= len(v.f.Data)
			delete(c.entries, k)
			break
		}
	}

	c.entries[key] = signatureEntry{f, time.Now().Add(60 * time.Second)}
	c.bytes += len(f.Data)
	return f
}

func signatureKey(s State, p Panel, t Team) string {
	var v any
	switch p.Key {
	case "live":
		counts := pool4(s, nil)
		var outcomePlayer Player
		if s.LastOutcome != nil {
			outcomePlayer, _ = player4(s, s.LastOutcome.Player)
		}
		v = []any{s.Status, s.RoundType, s.Round, s.Current, s.Bid, s.Next,
			s.Leader, sigTeam(s, s.Leader).Name, code4(s, s.Leader),
			s.Deadline, s.LastOutcome, outcomePlayer,
			s.Battle.Known, s.Battle.Total, sigQueue(s, 3),
			counts.settled(), counts.total()}
	case "teams":
		summaries := []any{}
		for _, team := range s.Teams {
			summaries = append(summaries, []any{
				team.Code, team.Name, team.Purse, len(team.Purchases),
				team.Overseas, s.MaxSquad,
			})
		}
		v = summaries
	case "commentary":
		v = []any{s.Status, s.Current, s.Bid, s.Leader,
			code4(s, s.Leader), commentary(s)}
	default:
		v = []any{t, s.MaxSquad, s.MaxOverseas}
	}

	raw, _ := json.Marshal([]any{signatureVersion, s.Room, p.Key, v})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (m *Media) signatureDecorate(ctx context.Context,
	s State, panels []Panel) []Panel {

	q, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	for i := range panels {
		p := &panels[i]

		if p.Key == "commentary" || len(p.Body.Embeds) != 1 || len(p.Files) >= 4 {
			continue
		}

		var t Team
		if strings.HasPrefix(p.Key, "team-") {
			t = sigTeam(s, strings.TrimPrefix(p.Key, "team-"))
		}

		key := signatureKey(s, *p, t)
		f := m.signatureCached(q, key, func() mediaFile {
			switch p.Key {
			case "live":
				return signatureLive(q, m, s)
			case "teams":
				return signatureGrid(m, s, "teams")
			case "commentary":
				return signatureCommentary(q, m, s)
			default:
				if t.ID != "" {
					return signatureTeam(q, m, s, t)
				}
			}
			return mediaFile{}
		})

		if len(f.Data) > 0 {
			p.Files = append(p.Files, f)
			p.Body.Embeds[0].Image = &Thumbnail{"attachment://" + f.Name}
		}
	}
	return panels
}

func signaturePrivateGraphic(ctx context.Context, m *Media,
	s State, action, value string) mediaFile {

	q, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	switch action {
	case "live", "battle":
		return signatureLive(q, m, s)
	case "queue":
		return signatureQueue(q, m, s)
	case "records":
		return signatureRecords(q, m, s, nil)
	case "category":
		for _, cat := range categories4(s) {
			if categoryID4(cat) == value {
				return signatureRecords(q, m, s, &cat)
			}
		}
	case "presence":
		return signatureGrid(m, s, "presence")
	case "spending":
		return signatureGrid(m, s, "spending")
	case "compare":
		return signatureGrid(m, s, "teams")
	}
	return mediaFile{}
}

func signatureFilter(p Player, filter string) bool {
	switch filter {
	case "ALL":
		return true
	case "IND":
		return !p.Overseas
	case "OS":
		return p.Overseas
	default:
		return roleGroup(p.Role) == filter
	}
}

func signatureEventFilter(s State, filter string) State {
	filtered := s
	filtered.Events = nil

	for _, e := range s.Events {
		match := false
		switch filter {
		case "ALL":
			match = true
		case "BID":
			match = e.Type == "BID_ACCEPTED"
		case "SOLD":
			match = e.Type == "PLAYER_SOLD"
		case "UNSOLD":
			match = e.Type == "PLAYER_UNSOLD"
		case "REVEAL":
			match = e.Type == "PLAYER_NOMINATED"
		case "ROOM":
			match = e.Type == "AUCTION_PAUSED" ||
				e.Type == "AUCTION_RESUMED" ||
				e.Type == "AUCTION_COMPLETED"
		case "SKIP":
			match = e.Type == "SKIP_VOTE_CAST" ||
				e.Type == "SKIP_VOTE_CANCELLED"
		}
		if match {
			filtered.Events = append(filtered.Events, e)
		}
	}
	return filtered
}
