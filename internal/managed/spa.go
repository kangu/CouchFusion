//go:build linux || darwin

package managed

import (
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

func (s *server) origins(port int) string {
	return fmt.Sprintf("https://%s:%d http://localhost:%d http://127.0.0.1:%d", s.cfg.Server.PublicHost, port, port, port)
}

func (s *server) spa(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed.", 405)
		return
	}
	name := strings.Trim(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) || strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(s.cfg.Server.SPADir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err == nil && info.IsDir() {
		name = path.Join(name, "index.html")
		info, err = root.Stat(name)
	}
	if err != nil && !strings.Contains(path.Base(name), ".") {
		name = "index.html"
		info, err = root.Stat(name)
	}
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	ext := path.Ext(name)
	if ext == ".html" {
		doc, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
		if err != nil || len(doc) > 4<<20 {
			http.Error(w, "Invalid SPA document.", 500)
			return
		}
		frames := make([]string, 0, len(s.cfg.Sites))
		for _, site := range s.cfg.Sites {
			frames = append(frames, s.origins(site.SlotPort))
		}
		controlapi.WriteHTML(w, r, doc, state.RandomToken(), strings.Join(frames, " "))
		return
	}
	media := mime.TypeByExtension(ext)
	if media == "" {
		media = "application/octet-stream"
	}
	w.Header().Set("Content-Type", media)
	if strings.HasPrefix(name, "_nuxt/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}
