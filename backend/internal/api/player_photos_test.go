package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPlayerPhotoHandler(t *testing.T) {
	dir := t.TempDir()
	data := []byte("RIFFtestWEBP")
	if err := os.WriteFile(filepath.Join(dir, "virat-kohli.webp"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	h := playerPhotoHandler(dir)
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"GET", "/assets/players/virat-kohli.webp", 200}, {"HEAD", "/assets/players/virat-kohli.webp", 200}, {"GET", "/assets/players/missing.webp", 404}, {"GET", "/assets/players/", 404}, {"GET", "/assets/players/secret.txt", 404}, {"GET", "/assets/players/../secret.txt", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.status)
		}
		if tc.status == 200 && w.Header().Get("Content-Type") != "image/webp" {
			t.Error("invalid content type")
		}
		if tc.status == 200 && tc.method == "GET" && w.Body.String() != string(data) {
			t.Error("wrong file body")
		}
		if tc.method == "HEAD" && w.Body.Len() != 0 {
			t.Error("HEAD must not return body")
		}
	}
}
