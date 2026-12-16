package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApp(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<html>board</html>", "assets/app-1a2b.js": "js", "icon.svg": "svg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app, err := App(dir)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", path, nil))
		return rec
	}

	cases := []struct{ path, body, cache string }{
		{"/app/", "board", "no-cache"},
		{"/app/some/route", "board", "no-cache"},
		{"/app/assets/app-1a2b.js", "js", "immutable"},
		{"/app/icon.svg", "svg", "no-cache"},
	}
	for _, c := range cases {
		rec := get(c.path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.body) || !strings.Contains(rec.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s: %d %q cache %q", c.path, rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
		}
	}

	if rec := get("/app/../../etc/passwd"); rec.Code != http.StatusBadRequest {
		t.Errorf("a path out of the app: %d %q", rec.Code, rec.Body)
	}
	if _, err := App(t.TempDir()); err == nil {
		t.Error("a directory without index.html was accepted")
	}
}
