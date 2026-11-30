package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var playerPhotoName = regexp.MustCompile(`^[a-z0-9-]+\.webp$`)

// playerPhotoDirectory supports launching from the repository root or backend/.
func playerPhotoDirectory() string {
	if dir := os.Getenv("PLAYER_ASSET_DIR"); dir != "" {
		return dir
	}
	if info, err := os.Stat("assets/players"); err == nil && info.IsDir() {
		return "assets/players"
	}
	return "backend/assets/players"
}

// Only serve named WebP files; never expose directory listings or other assets.
func playerPhotoHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/assets/players/")
		if !playerPhotoName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		http.ServeContent(w, r, name, info.ModTime(), f)
	}
}
