package spa

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"

	frontend "dispatcher/web"
)

func Handler() (http.Handler, error) {
	static, err := fs.Sub(frontend.Build, "build/client")
	if err != nil {
		return nil, err
	}
	etags, err := buildETags(static)
	if err != nil {
		return nil, err
	}

	fileServer := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}

		info, err := fs.Stat(static, path)
		if err == nil && !info.IsDir() {
			setStaticHeaders(w, path, etags)
			fileServer.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Vary", "Accept")
		if !strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		setStaticHeaders(w, "index.html", etags)
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	}), nil
}

func setStaticHeaders(w http.ResponseWriter, path string, etags map[string]string) {
	switch {
	case strings.HasPrefix(path, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case path == "index.html":
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600, stale-while-revalidate=86400")
	}
	if etag, ok := etags[path]; ok {
		w.Header().Set("ETag", etag)
	}
}

func buildETags(static fs.FS) (map[string]string, error) {
	etags := map[string]string{}
	err := fs.WalkDir(static, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(static, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		etags[path] = `"` + hex.EncodeToString(sum[:16]) + `"`
		return nil
	})

	return etags, err
}
