package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSPAHandler(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "assets", "app-123.js"), []byte("js"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sw.js"), []byte("sw"), 0o644)
	h := spaHandler(dir)

	cases := []struct {
		path, body, cache string
		code              int
	}{
		{"/", "app", "no-cache", 200},
		{"/dispatcher/couriers", "app", "no-cache", 200},
		{"/track/ABCD2345", "app", "no-cache", 200},
		{"/assets/app-123.js", "js", "immutable", 200},
		{"/assets/old-999.js", "", "", 404},
		{"/sw.js", "sw", "no-cache", 200},
		{"/../../etc/passwd", "", "", 400}, // попытку выйти из каталога отклоняет http.ServeFile
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.body) || !strings.Contains(rec.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s: %d %q cache=%q", c.path, rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control"))
		}
	}
}
