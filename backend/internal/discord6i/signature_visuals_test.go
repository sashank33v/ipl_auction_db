package discord6i

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func checkSignaturePNG(t *testing.T, f mediaFile) {
	t.Helper()
	if len(f.Data) == 0 || len(f.Data) > maxMediaBytes {
		t.Fatal("signature media size")
	}
	if !safeMediaName.MatchString(f.Name) {
		t.Fatal("unsafe signature filename")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(f.Data))
	if err != nil || cfg.Width != 960 || cfg.Height <= 0 || cfg.Height > 2048 {
		t.Fatalf("signature image bounds: %+v %v", cfg, err)
	}
}

func signatureFixture() State {
	n := 1
	p := Player{
		ID: p3team, Name: "Sample player",
		Role: "WICKET_KEEPER", Country: "India",
		Base: "2.00", Category: "CAPPED_WICKETKEEPER",
		Status: "AVAILABLE", Order: &n,
	}
	return State{
		Room: p3gen, Status: "ACTIVE", RoundType: "MAIN",
		MaxSquad: 25, MinSquad: 18, MaxOverseas: 8,
		Current: &p, Players: []Player{p},
		Bid: "2.10", Next: "2.20", Leader: p3team,
		Teams: []Team{{
			ID: p3team, Code: "CSK", Name: "Chennai Super Kings",
			Purse:     "118.00",
			Purchases: []Purchase{{Player: p, Price: "2.00"}},
		}},
	}
}

func TestSignatureGraphics(t *testing.T) {
	ctx := context.Background()
	m := newMedia("", t.TempDir(), &mediaStats{})
	s := signatureFixture()
	team := s.Teams[0]

	for _, f := range []mediaFile{
		signatureLive(ctx, m, s),
		signatureTeam(ctx, m, s, team),
		signatureGrid(m, s, "teams"),
		signatureGrid(m, s, "presence"),
		signatureSquad(ctx, m, team, team.Purchases, 1, 1),
		signatureXI(ctx, m, team, []string{p3team}),
		signatureQueue(ctx, m, s),
		signatureRecords(ctx, m, s, nil),
		signatureFinance(team),
		signatureProfile(ctx, m, team, *s.Current),
		signatureCommentary(ctx, m, s),
	} {
		checkSignaturePNG(t, f)
	}

	for _, status := range []string{
		"WAITING", "PAUSED", "RECOVERING", "COMPLETED",
	} {
		s.Status = status
		s.Current = nil
		checkSignaturePNG(t, signatureLive(ctx, m, s))
	}
}

func TestSignatureTenTeams(t *testing.T) {
	s := signatureFixture()
	s.Teams = nil
	m := newMedia("", t.TempDir(), &mediaStats{})

	for _, code := range []string{
		"CSK", "MI", "RCB", "SRH", "KKR", "RR", "DC", "PBKS", "GT", "LSG",
	} {
		s.Teams = append(s.Teams, Team{
			Code: code, Name: code, Purse: "120.00",
		})
	}

	checkSignaturePNG(t, signatureGrid(m, s, "teams"))
	checkSignaturePNG(t, signatureGrid(m, s, "spending"))

	s.Teams = s.Teams[:4]
	checkSignaturePNG(t, signatureGrid(m, s, "teams"))
}

func TestSignatureRealImageComposition(t *testing.T) {
	c := newSignature(960, 300, Team{})
	defer c.close()
	if c.headline != nil {
		defer c.headline.Close()
	}

	src := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			src.Set(x, y, color.RGBA{200, 20, 10, 255})
		}
	}

	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}

	if !signatureImage(c, mediaFile{Data: b.Bytes()},
		image.Rect(40, 40, 100, 100)) {
		t.Fatal("valid image not composed")
	}

	r, g, _, _ := c.img.At(70, 70).RGBA()
	if r <= g {
		t.Fatal("image pixels not rendered")
	}
}

func TestSignatureCacheAndIdentity(t *testing.T) {
	ctx := context.Background()
	m := newMedia("", t.TempDir(), &mediaStats{})
	s := signatureFixture()
	p := render(s, "")[0]
	k := signatureKey(s, p, Team{})
	calls := 0

	makeImage := func() mediaFile {
		calls++
		return signatureLive(ctx, m, s)
	}

	a := m.signatureCached(ctx, k, makeImage)
	b := m.signatureCached(ctx, k, makeImage)
	if calls != 1 || a.Name != b.Name {
		t.Fatal("unchanged graphic not reused")
	}

	s.Bid = "2.20"
	if signatureKey(s, p, Team{}) == k {
		t.Fatal("bid update did not invalidate visual")
	}

	s.Bid = "2.10"
	s.Room = p3team
	if signatureKey(s, p, Team{}) == k {
		t.Fatal("room cache identity not isolated")
	}
}

func TestSignatureControlsAndFilters(t *testing.T) {
	s := signatureFixture()
	s.Events = []Event{
		{Type: "BID_ACCEPTED", Seq: 2, Payload: json.RawMessage(`{}`)},
		{Type: "PLAYER_SOLD", Seq: 1, Payload: json.RawMessage(`{}`)},
	}

	filtered := signatureEventFilter(s, "SOLD")
	if len(filtered.Events) != 1 ||
		filtered.Events[0].Type != "PLAYER_SOLD" ||
		len(s.Events) != 2 {
		t.Fatal("event filter or state mutation")
	}

	panels := render(s, "")
	for i := range panels {
		p := &panels[i]
		addControls(p, p3gen, s)
		if !validPanel(*p) {
			t.Fatal("invalid native panel")
		}

		if p.Key == "commentary" {
			if len(p.Body.Components) != 1 {
				t.Fatal("commentary control missing")
			}

			c := p.Body.Components[0].Components[0]
			_, act, val, ok := parseControl(c.CustomID, []string{"SOLD"})
			if !ok || val != "SOLD" || controlPanel(act) != "commentary" {
				t.Fatal("commentary binding")
			}
			if _, _, _, ok := parseControl(c.CustomID,
				[]string{"BID", "SOLD"}); ok {
				t.Fatal("multiple filter values accepted")
			}
			if _, _, _, ok := parseControl(c.CustomID,
				[]string{"pause"}); ok {
				t.Fatal("mutation filter accepted")
			}
		}
	}

	p := Player{Country: "India"}
	if !signatureFilter(p, "IND") || signatureFilter(p, "OS") {
		t.Fatal("domestic filter")
	}

	p.Overseas = true
	if signatureFilter(p, "IND") || !signatureFilter(p, "OS") {
		t.Fatal("overseas filter")
	}

	for _, a := range []string{
		"bid", "start", "pause", "resume", "sell", "vote", "cancel_skip",
	} {
		if _, _, _, ok := parseControl(controlID(p3gen, a), nil); ok {
			t.Fatal("auction mutation accepted")
		}
	}

	ctx := context.Background()
	m := newMedia("", t.TempDir(), &mediaStats{})
	team := s.Teams[0]

	if len(signatureXI(ctx, m, team,
		[]string{p3team, p3team}).Data) != 0 {
		t.Fatal("duplicate XI accepted")
	}

	if len(signatureXI(ctx, m, team,
		[]string{p3gen}).Data) != 0 {
		t.Fatal("unowned XI player accepted")
	}

	raw, _ := json.Marshal(panels[0].Body)
	if !strings.Contains(string(raw), `"parse":[]`) {
		t.Fatal("mentions enabled")
	}
}
