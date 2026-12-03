package discord6i

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestSignatureLocalPhotoSource(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DISCORD_PLAYER_ASSET_DIR", dir)

	b, err := base64.StdEncoding.DecodeString(
		"UklGRjwAAABXRUJQVlA4IDAAAADQAQCdASoEAAQAAUAmJaACdLoB+AADsAD+8ut//NgVzXPv9//S4P0uD9Lg/9KQAAA=",
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(dir, "valid.webp"), b, 0600,
	); err != nil {
		t.Fatal(err)
	}

	if len(signatureLocalPhoto(
		"/assets/players/valid.webp",
	).Data) == 0 {
		t.Fatal("Local portrait unavailable")
	}

	for _, p := range []string{
		"/assets/players/../secret.webp",
		"/assets/players/missing.webp",
		"https://example.com/valid.webp",
	} {
		if len(signatureLocalPhoto(p).Data) > 0 {
			t.Fatal("Unsafe photo accepted")
		}
	}
}

func TestSignatureCompactLive(t *testing.T) {
	s := signatureFixture()
	p := livePanel4(s, "")

	if !validPanel(p) {
		t.Fatal("Invalid live panel")
	}

	for _, f := range p.Body.Embeds[0].Fields {
		if f.Name == "Spending leaders" ||
			f.Name == "Highest confirmed sale" {
			t.Fatal("Duplicated detail in live dashboard")
		}
	}
}
