package httpapi

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
)

// Если собран фронтенд, Go раздаёт его с того же адреса, что и API.
func WithWebApp(api http.Handler, dir string) (http.Handler, error) {
	public := os.DirFS(dir)
	index, err := fs.Stat(public, "index.html")
	if err != nil || !index.Mode().IsRegular() {
		return nil, errors.New("WEB_DIR должен содержать собранный frontend с файлом index.html")
	}
	assets, err := fs.Stat(public, "assets")
	if err != nil || !assets.IsDir() {
		return nil, errors.New("в WEB_DIR отсутствует папка assets")
	}

	indexPage := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, public, "index.html")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", indexPage)
	mux.HandleFunc("GET /demo", indexPage)
	mux.HandleFunc("GET /demo/{$}", indexPage)
	mux.Handle("GET /assets/", http.FileServerFS(public))
	mux.Handle("/", api)
	return mux, nil
}
