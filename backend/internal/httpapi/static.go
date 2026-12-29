package httpapi

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// spaHandler раздаёт собранный frontend из dir. Неизвестные пути отдают index.html —
// маршруты (/dispatcher, /track/КОД…) обрабатывает React Router.
// Файлы из /assets/ (с хешем в имени) кэшируются надолго, index.html и sw.js — нет,
// чтобы новая версия приложения подхватывалась сразу.
func spaHandler(dir string) http.HandlerFunc {
	fs := http.Dir(dir)
	index := filepath.Join(dir, "index.html")
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusNotFound, "Не найдено", nil)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		if f, err := fs.Open(p); err == nil {
			st, statErr := f.Stat()
			f.Close()
			if statErr == nil && !st.IsDir() {
				switch {
				case strings.HasPrefix(p, "/assets/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case p == "/sw.js" || p == "/manifest.webmanifest":
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFile(w, r, filepath.Join(dir, filepath.FromSlash(p)))
				return
			}
		}
		if strings.HasPrefix(p, "/assets/") {
			http.NotFound(w, r) // старый файл сборки — не подменяем его index.html
			return
		}
		if _, err := os.Stat(index); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	}
}
