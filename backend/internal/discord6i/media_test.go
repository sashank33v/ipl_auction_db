package discord6i

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/gif"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestP2Assets(t *testing.T) {
	if len(franchiseBrands) != 10 {
		t.Fatal("missing team")
	}
	for code, b := range franchiseBrands {
		if b.Color == 0 || b.Slogan == "" || b.Home == "" {
			t.Fatal(code)
		}
		for _, name := range []string{strings.ToLower(code) + "-badge.png", strings.ToLower(code) + "-banner.png", "sold-" + strings.ToLower(code) + ".gif"} {
			f := builtin(name)
			if !validMedia(f.Data, filepath.Ext(name)) {
				t.Fatal(name)
			}
		}
	}
	for _, name := range []string{"sold.gif", "unsold.gif", "category.gif", "record.gif"} {
		v, e := gif.DecodeAll(bytes.NewReader(builtin(name).Data))
		if e != nil || len(v.Image) < 2 {
			t.Fatal(name, e)
		}
		n := 0
		for _, d := range v.Delay {
			n += d
		}
		if n < 50 || n > 400 {
			t.Fatal("bad duration", n)
		}
	}
}
func TestP2PhotoCache(t *testing.T) {
	b, _ := base64.StdEncoding.DecodeString("UklGRjwAAABXRUJQVlA4IDAAAADQAQCdASoEAAQAAUAmJaACdLoB+AADsAD+8ut//NgVzXPv9//S4P0uD9Lg/9KQAAA=")
	var calls atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/assets/players/valid.webp":
			w.Write(b)
		case "/assets/players/redirect.webp":
			http.Redirect(w, r, "/secret", 302)
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	stats := &mediaStats{}
	m := newMedia(s.URL, "", stats)
	ctx := context.Background()
	a := m.player(ctx, "/assets/players/valid.webp")
	if len(a.Data) == 0 || m.player(ctx, "/assets/players/valid.webp").Name != a.Name || calls.Load() != 1 {
		t.Fatal("valid photo cache failed")
	}
	for _, u := range []string{"/assets/players/../secret.webp", "http://example.com/assets/players/a.webp", "//evil/assets/players/a.webp", "/assets/players/a.webp?x=1", "/assets/players/%2e%2e.webp"} {
		if len(m.player(ctx, u).Data) > 0 || calls.Load() != 1 {
			t.Fatal("invalid photo path fetched", u)
		}
	}
	for i := 0; i < 2; i++ {
		if len(m.player(ctx, "/assets/players/redirect.webp").Data) > 0 {
			t.Fatal("redirect accepted")
		}
	}
	if calls.Load() != 2 || stats.hits.Load() != 2 {
		t.Fatal("negative cache failed")
	}
	for i := 0; i < 140; i++ {
		m.cached(time.Unix(int64(i), 0).String(), func() mediaFile { return a })
	}
	if len(m.cache) > 128 || m.bytes > mediaCacheBytes {
		t.Fatal("cache unbounded")
	}
}
func TestP2BrandOverrideAndDecorate(t *testing.T) {
	root := t.TempDir()
	if e := os.Mkdir(filepath.Join(root, "PBKS"), 0700); e != nil {
		t.Fatal(e)
	}
	b := builtin("player-fallback.png").Data
	if e := os.WriteFile(filepath.Join(root, "PBKS", "logo.png"), b, 0600); e != nil {
		t.Fatal(e)
	}
	// Both files exist, but only the stadium may be displayed.
	if e := os.WriteFile(filepath.Join(root, "PBKS", "stadium.png"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "PBKS", "jersey.png"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "PBKS", "banner.png"), b, 0600); e != nil {
		t.Fatal(e)
	}
	defaultPhoto, _ := base64.StdEncoding.DecodeString("UklGRjwAAABXRUJQVlA4IDAAAADQAQCdASoEAAQAAUAmJaACdLoB+AADsAD+8ut//NgVzXPv9//S4P0uD9Lg/9KQAAA=")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/assets/players/default-player.webp" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(defaultPhoto)
	}))
	defer server.Close()
	m := newMedia(server.URL, root, &mediaStats{})
	state := State{Current: &Player{Name: "Test", Image: ""}, Teams: []Team{{ID: "t", Code: "PBKS", Purse: "120"}}}
	p := m.decorate(context.Background(), state, render(state, ""))
	if len(p) != 4 || len(p[0].Files) != 1 || !bytes.Equal(p[0].Files[0].Data, defaultPhoto) || len(p[2].Files) != 2 || p[2].Body.Embeds[0].Color != franchiseBrands["PBKS"].Color || !bytes.Equal(p[2].Files[0].Data, b) {
		t.Fatal("incorrect decoration")
	}
	state.Leader = "t"
	live := m.decorate(context.Background(), state, render(state, ""))[0]
	if len(live.Files) != 2 || live.Body.Embeds[0].Author == nil || !strings.HasPrefix(live.Body.Embeds[0].Author.IconURL, "attachment://pbks-logo-") || live.Body.Embeds[0].Color != franchiseBrands["PBKS"].Color || !bytes.Equal(live.Files[0].Data, defaultPhoto) {
		t.Fatal("P4 leader crest, theme and player photo must coexist")
	}
	if !strings.HasPrefix(p[2].Files[1].Name, "pbks-stadium-") {
		t.Fatal("stadium must replace composite and jersey")
	}
	for _, v := range p {
		if !validPanel(v) {
			t.Fatal("invalid panel")
		}
	}
	raw, _ := json.Marshal(p)
	if bytes.Contains(raw, []byte(`"Files"`)) {
		t.Fatal("media bytes leaked into archive")
	}
}
func TestP2MultipartRetention(t *testing.T) {
	f := builtin("pbks-badge.png")
	g := builtin("pbks-banner.png")
	msg := panel("x", "franchises", "title", "desc", "attachment://"+f.Name).Body
	var count int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "Bot secret" {
			t.Error("wrong auth")
		}
		var raw []byte
		switch count {
		case 1, 3:
			if e := r.ParseMultipartForm(8 << 20); e != nil {
				t.Error(e)
				w.WriteHeader(400)
				return
			}
			raw = []byte(r.FormValue("payload_json"))
			fh, head, e := r.FormFile("files[0]")
			if e != nil {
				t.Error(e)
				return
			}
			defer fh.Close()
			data, _ := io.ReadAll(fh)
			want := f
			if count == 3 {
				want = g
			}
			if head.Filename != want.Name || !bytes.Equal(data, want.Data) {
				t.Error("wrong attachment")
			}
			if count == 3 && len(r.MultipartForm.File) != 1 {
				t.Error("retained file reuploaded")
			}
		case 2:
			raw, _ = io.ReadAll(r.Body)
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				t.Error("expected JSON retention")
			}
		}
		var v struct {
			Attachments []struct {
				ID any `json:"id"`
			} `json:"attachments"`
			Allowed map[string][]string `json:"allowed_mentions"`
		}
		if json.Unmarshal(raw, &v) != nil || len(v.Attachments) == 0 || len(v.Allowed["parse"]) != 0 {
			t.Error("bad payload")
		}
		if count > 1 && v.Attachments[0].ID != "100000000000000001" {
			t.Error("lost existing ID")
		}
		w.Write([]byte(`{"id":"100000000000000002"}`))
	}))
	defer s.Close()
	c := NewClient("secret")
	c.base = s.URL
	st := &mediaStats{}
	ctx := context.Background()
	old := []discordAttachment{{"100000000000000001", f.Name}}
	if e := c.mediaMessage(ctx, "POST", "/channels/1/messages", msg, []mediaFile{f}, nil, st, nil); e != nil {
		t.Fatal(e)
	}
	if e := c.mediaMessage(ctx, "PATCH", "/channels/1/messages/2", msg, []mediaFile{f}, old, st, nil); e != nil {
		t.Fatal(e)
	}
	if e := c.mediaMessage(ctx, "PATCH", "/channels/1/messages/2", msg, []mediaFile{f, g}, old, st, nil); e != nil {
		t.Fatal(e)
	}
	if st.uploads.Load() != 2 || st.retained.Load() != 2 {
		t.Fatal("incorrect counts")
	}
}
func TestP2Celebration(t *testing.T) {
	ev := []celebrationEvent{{1, "PLAYER_NOMINATED", "BAT", "", nil}, {2, "PLAYER_SOLD", "BAT", "MI", json.RawMessage(`{"purchase_price":"2.00"}`)}, {3, "PLAYER_NOMINATED", "BAT", "", nil}, {4, "PLAYER_SOLD", "BAT", "PBKS", json.RawMessage(`{"purchase_price":"2.10"}`)}, {5, "PLAYER_NOMINATED", "BOWL", "", nil}, {6, "PLAYER_UNSOLD", "BOWL", "", nil}, {7, "PLAYER_SOLD", "BOWL", "CSK", json.RawMessage(`{"purchase_price":"2.10"}`)}}
	for _, v := range []struct {
		first, last int64
		want        []string
	}{{1, 2, []string{"category", "sold-mi"}}, {3, 4, []string{"sold-pbks", "record"}}, {5, 7, []string{"category", "unsold", "sold-csk"}}} {
		if got := celebrationKinds(ev, v.first, v.last); !reflect.DeepEqual(got, v.want) {
			t.Fatal(got, v.want)
		}
	}
}
