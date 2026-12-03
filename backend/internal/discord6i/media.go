package discord6i

import (
	"bytes"
	"context"
	"crypto/sha256"
	stdembed "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed media_assets/*
var builtMedia stdembed.FS

const maxMediaBytes = 2 << 20
const mediaCacheBytes = 24 << 20

var safeMediaName = regexp.MustCompile(`^[a-z0-9-]+\.(png|gif|webp|jpg)$`)
var photoPath = regexp.MustCompile(`^/assets/players/[a-z0-9-]+\.webp$`)

type mediaFile struct {
	Name string
	Data []byte
}
type mediaEntry struct {
	file   mediaFile
	expiry time.Time
}
type mediaStats struct{ hits, misses, fallback, uploads, retained atomic.Uint64 }
type Media struct {
	signature  signatureCache
	mu         sync.Mutex
	cache      map[string]mediaEntry
	bytes      int
	core, root string
	http       *http.Client
	stats      *mediaStats
}

func newMedia(core, root string, stats *mediaStats) *Media {
	if root == "" {
		root = "backend/assets/discord6i"
	}
	return &Media{cache: map[string]mediaEntry{}, core: core, root: root, stats: stats, http: &http.Client{Timeout: 1500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func fileMedia(label, ext string, b []byte) mediaFile {
	h := sha256.Sum256(b)
	return mediaFile{label + "-" + hex.EncodeToString(h[:12]) + ext, b}
}
func builtin(name string) mediaFile {
	b, e := builtMedia.ReadFile("media_assets/" + name)
	if e != nil {
		return mediaFile{}
	}
	ext := filepath.Ext(name)
	return fileMedia(strings.TrimSuffix(name, ext), ext, b)
}
func validMedia(b []byte, ext string) bool {
	if len(b) == 0 || len(b) > maxMediaBytes {
		return false
	}
	if ext == ".webp" {
		if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(b[4:8]))+8 != uint64(len(b)) {
			return false
		}
		switch string(b[12:16]) {
		case "VP8 ", "VP8L", "VP8X":
			return true
		}
		return false
	}
	c, f, e := image.DecodeConfig(bytes.NewReader(b))
	return e == nil && c.Width > 0 && c.Height > 0 && c.Width <= 4096 && c.Height <= 4096 && ((ext == ".png" && f == "png") || (ext == ".jpg" && f == "jpeg") || (ext == ".gif" && f == "gif"))
}
func (m *Media) cached(key string, load func() mediaFile) mediaFile {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if v, ok := m.cache[key]; ok {
		if now.Before(v.expiry) {
			m.stats.hits.Add(1)
			return v.file
		}
		m.bytes -= len(v.file.Data)
		delete(m.cache, key)
	}
	m.stats.misses.Add(1)
	f := load()
	ttl := 5 * time.Minute
	if len(f.Data) == 0 {
		ttl = 30 * time.Second
	}
	for len(m.cache) >= 128 || m.bytes+len(f.Data) > mediaCacheBytes {
		for k, v := range m.cache {
			m.bytes -= len(v.file.Data)
			delete(m.cache, k)
			break
		}
	}
	m.cache[key] = mediaEntry{f, now.Add(ttl)}
	m.bytes += len(f.Data)
	return f
}
func (m *Media) player(ctx context.Context, raw string) mediaFile {
	// Only the existing local public photo endpoint. Never fetch arbitrary DB URLs.
	u, e := url.Parse(m.core)
	if e != nil || u.Scheme != "http" || u.User != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !photoPath.MatchString(raw) {
		return mediaFile{}
	}
	return m.cached("photo:"+raw, func() mediaFile {
		if f := signatureLocalPhoto(raw); len(f.Data) > 0 {
			return f
		}
		r, e := http.NewRequestWithContext(ctx, "GET", m.core+raw, nil)
		if e != nil {
			return mediaFile{}
		}
		resp, e := m.http.Do(r)
		if e != nil {
			return mediaFile{}
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return mediaFile{}
		}
		b, e := io.ReadAll(io.LimitReader(resp.Body, maxMediaBytes+1))
		if e != nil || !validMedia(b, ".webp") {
			return mediaFile{}
		}
		return fileMedia("portrait", ".webp", b)
	})
}
func (m *Media) artwork(code, kind string) mediaFile {
	b, ok := brand(code)
	if !ok {
		return mediaFile{}
	}
	if m.root != "" {
		f := m.cached("art:"+b.Code+":"+kind, func() mediaFile {
			p := filepath.Join(m.root, b.Code, kind+".png")
			info, e := os.Lstat(p)
			if e != nil || !info.Mode().IsRegular() || info.Size() > maxMediaBytes {
				return mediaFile{}
			}
			h, e := os.Open(p)
			if e != nil {
				return mediaFile{}
			}
			defer h.Close()
			data, e := io.ReadAll(io.LimitReader(h, maxMediaBytes+1))
			if e != nil || !validMedia(data, ".png") {
				return mediaFile{}
			}
			return fileMedia(strings.ToLower(b.Code)+"-"+kind, ".png", data)
		})
		if len(f.Data) > 0 {
			return f
		}
	}
	return mediaFile{}
}
func (m *Media) decorate(ctx context.Context, s State, panels []Panel) []Panel {
	for i := range panels {
		p := &panels[i]
		e := &p.Body.Embeds[0]
		switch p.Key {
		case "live":
			e.Color = 0xC6A768
			if s.Current != nil {
				f := m.player(ctx, s.Current.Image)
				if len(f.Data) == 0 {
					m.stats.fallback.Add(1)
					f = m.player(ctx, "/assets/players/default-player.webp")
					e.Thumbnail = nil
				}
				if len(f.Data) > 0 {
					p.Files = append(p.Files, f)
					e.Thumbnail = &Thumbnail{"attachment://" + f.Name}
				}
			}
			for _, t := range s.Teams {
				if t.ID == s.Leader {
					if b, ok := brand(t.Code); ok {
						e.Color = b.Color
						if crest := m.artwork(b.Code, "logo"); len(crest.Data) > 0 {
							p.Files = append(p.Files, crest)
							e.Author = &EmbedAuthor4{Name: b.Name + " leads", IconURL: "attachment://" + crest.Name}
						}
					}
					break
				}
			}
		default:
			if !strings.HasPrefix(p.Key, "team-") {
				continue
			}
			for _, t := range s.Teams {
				if p.Key != "team-"+t.ID {
					continue
				}
				b, ok := brand(t.Code)
				if !ok {
					break
				}
				e.Color = b.Color
				e.Title = cut(b.Name+" · War Room", 250)
				e.Description = cut(
					b.Slogan+" · Home: "+b.Home+
						"\nOpen the controls below for the complete squad.",
					3900,
				)

				badge := m.artwork(b.Code, "logo")
				if len(badge.Data) == 0 {
					badge = builtin(strings.ToLower(b.Code) + "-badge.png")
				}

				if len(badge.Data) > 0 {
					p.Files = append(p.Files, badge)
					e.Thumbnail = &Thumbnail{
						"attachment://" + badge.Name,
					}
				}

				// Stadium artwork is now available on demand.
				// Do not dominate every public summary with it.
				e.Image = nil

				break
			}
		}
	}
	return panels
}

type discordAttachment struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
}
type attachmentParam struct {
	ID       any    `json:"id"`
	Filename string `json:"filename,omitempty"`
}

// Existing attachment IDs are scoped to this exact message. Do not share CDN URLs across rooms.
func (c *Client) mediaMessage(ctx context.Context, method, path string, msg Message, files []mediaFile, old []discordAttachment, stats *mediaStats, out any) error {
	if len(files) > 4 {
		return errors.New("too many media attachments")
	}
	keep := []attachmentParam{}
	uploads := []mediaFile{}
	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		if !safeMediaName.MatchString(f.Name) || len(f.Data) == 0 || len(f.Data) > maxMediaBytes {
			return errors.New("invalid media size")
		}
		found := false
		for _, a := range old {
			if a.Filename == f.Name && snowflake.MatchString(a.ID) {
				keep = append(keep, attachmentParam{ID: a.ID})
				found = true
				break
			}
		}
		if found {
			continue
		}
		keep = append(keep, attachmentParam{ID: len(uploads), Filename: f.Name})
		uploads = append(uploads, f)
	}
	payload := struct {
		Message
		Attachments []attachmentParam `json:"attachments"`
	}{msg, keep}
	if len(uploads) == 0 {
		e := c.json(ctx, method, path, payload, out)
		if e == nil {
			stats.retained.Add(uint64(len(keep)))
		}
		return e
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	raw, e := json.Marshal(payload)
	if e != nil {
		return e
	}
	if e = w.WriteField("payload_json", string(raw)); e != nil {
		return e
	}
	for i, f := range uploads {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[%d]"; filename="%s"`, i, f.Name))
		header.Set("Content-Type", map[string]string{".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".jpg": "image/jpeg"}[filepath.Ext(f.Name)])
		part, e := w.CreatePart(header)
		if e != nil {
			return e
		}
		if _, e = part.Write(f.Data); e != nil {
			return e
		}
	}
	if e = w.Close(); e != nil {
		return e
	}
	e = c.call(ctx, method, path, "Bot "+c.token, w.FormDataContentType(), body.Bytes(), out)
	if e == nil {
		stats.uploads.Add(uint64(len(uploads)))
		stats.retained.Add(uint64(len(keep) - len(uploads)))
	}
	return e
}
