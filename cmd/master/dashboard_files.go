package main

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var fingerprintedAsset = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.[a-z0-9]+$`)

func dashboardFiles(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(name, "/api/") || strings.HasPrefix(name, "/ws/") {
			http.NotFound(w, r)
			return
		}
		file := filepath.Join(dir, name)
		if name != "/" && name != "/index.html" {
			if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(name, "/assets/") && fingerprintedAsset.MatchString(path.Base(name)) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFile(w, r, file)
				return
			}
			if strings.HasPrefix(name, "/assets/") || (path.Ext(name) != "" && !strings.Contains(r.Header.Get("Accept"), "text/html")) {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}
