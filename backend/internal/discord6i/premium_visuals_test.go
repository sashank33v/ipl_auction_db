package discord6i

import (
	"bytes"
	"context"
	"image/png"
	"strings"
	"testing"
	"time"
)

func TestPremiumPublicCards(t *testing.T) {
	s, team := warFixture5()
	p := premiumPublicTeam(s, team)

	if !validPanel(p) {
		t.Fatal("invalid compact card")
	}

	if len(p.Body.Embeds[0].Fields) != 8 {
		t.Fatal("missing franchise metrics")
	}

	if strings.Contains(p.Body.Embeds[0].Description, "Player 00") {
		t.Fatal("public card contains full squad dump")
	}

	addControls(&p, p3gen, s)

	if len(p.Body.Components) != 1 {
		t.Fatal("team card missing native controls")
	}

	c := p.Body.Components[0].Components[0]
	gen, action, value, ok := parseControl(c.CustomID, nil)

	if !ok || gen != p3gen || value != team.ID ||
		controlPanel(action) != p.Key {
		t.Fatal("team source binding")
	}

	if _, _, _, ok := parseControl(c.CustomID, []string{"forged"}); ok {
		t.Fatal("forged values accepted")
	}
}

func TestPremiumPrivateViews(t *testing.T) {
	s, team := warFixture5()
	token := strings.Repeat("a", 32)

	for _, action := range []string{
		"own", "myteam", "teamcard", "finance", "stadium",
		"compare", "history", "planner",
	} {
		m, _ := warView5(s, "owner", team, token, action, nil)

		if !validPanel(Panel{Body: m}) || len(m.Components) > 5 {
			t.Fatal("invalid private view", action)
		}

		for _, r := range m.Components {
			if len(r.Components) > 5 {
				t.Fatal("component row overflow")
			}
		}
	}
}

func TestPremiumGraphics(t *testing.T) {
	_, team := warFixture5()

	pics := premiumSquad(
		context.Background(), nil, team, team.Purchases[:8], 1, 4,
	)

	if len(pics.Data) == 0 || len(pics.Data) > maxMediaBytes {
		t.Fatal("invalid squad graphic")
	}

	cfg, err := png.DecodeConfig(bytes.NewReader(pics.Data))
	if err != nil || cfg.Width != 960 || cfg.Height != 688 {
		t.Fatal("squad graphic size", cfg, err)
	}

	ids := []string{}
	for _, p := range team.Purchases[:11] {
		ids = append(ids, p.Player.ID)
	}

	xi := premiumXI(team, ids)

	if len(xi.Data) == 0 || len(xi.Data) > maxMediaBytes {
		t.Fatal("invalid XI graphic")
	}

	if len(premiumXI(team, []string{"unowned"}).Data) != 0 {
		t.Fatal("unowned player graphic")
	}

	if len(premiumXI(team, []string{ids[0], ids[0]}).Data) != 0 {
		t.Fatal("duplicate player graphic")
	}

	if len(premiumXI(team, nil).Data) == 0 {
		t.Fatal("empty planning pitch missing")
	}
}

func TestPremiumPrivateSource(t *testing.T) {
	g := &InteractionGateway{}
	i := p3Interaction()
	now := time.Now()
	key := "team-" + p3team

	token, ok := g.openWar5(
		i, p3gen, "room", "owner", p3team, now, key,
	)
	if !ok {
		t.Fatal("open private view")
	}

	i.Data.CustomID = "arena3:p5:" + token + ":finance"
	i.Data.ComponentType = 2

	v, _, _, ok := g.readWar5(i, now)
	if !ok || v.Panel != key || v.Source != i.Message.ID {
		t.Fatal("private source lost")
	}

	i.Member.User.ID = "100000000000000099"

	if _, _, _, ok := g.readWar5(i, now); ok {
		t.Fatal("private actor isolation lost")
	}
}
