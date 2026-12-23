//go:build linux || darwin

package managed

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

func (s *server) slot(site *config.Site, tailnet bool) http.Handler {
	dev := s.dev[site.ID]
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", site.DevPort)}
	ancestors := "'self' " + s.origins(s.cfg.Server.ControlPort)
	proxy := &httputil.ReverseProxy{
		Transport: s.client.Transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			c := identity(p.In)
			p.SetURL(target)
			p.Out.Host = target.Host
			h := p.Out.Header
			for name := range h {
				key := strings.ToLower(name)
				if strings.HasPrefix(key, "tailscale-") || strings.HasPrefix(key, "x-forwarded-") || key == "forwarded" || key == "x-couchfusion-control-token" {
					h.Del(name)
				}
			}
			cookies := []string{}
			for _, line := range h.Values("Cookie") {
				for cookie := range strings.SplitSeq(line, ";") {
					part := strings.TrimSpace(cookie)
					name, _, ok := strings.Cut(part, "=")
					if ok && strings.TrimSpace(name) != sessionCookie {
						cookies = append(cookies, part)
					}
				}
			}
			h.Del("Cookie")
			if len(cookies) > 0 {
				h.Set("Cookie", strings.Join(cookies, "; "))
			}
			proto := "http"
			if tailnet {
				proto = "https"
			}
			h.Set("X-Forwarded-Proto", proto)
			h.Set("X-Forwarded-Host", fmt.Sprintf("%s:%d", c.host, c.port))
			h.Set("X-Forwarded-Port", strconv.Itoa(c.port))
		},
		ModifyResponse: func(res *http.Response) error {
			h := res.Header
			h.Del("X-Frame-Options")
			// A preview on another port shares the tunnel cookie's host. Neither
			// expose the control cookie to the app nor let the app overwrite it.
			cookies := h.Values("Set-Cookie")
			h.Del("Set-Cookie")
			for _, cookie := range cookies {
				name, _, ok := strings.Cut(cookie, "=")
				if ok && strings.TrimSpace(name) != sessionCookie {
					h.Add("Set-Cookie", cookie)
				}
			}
			policies := h.Values("Content-Security-Policy")
			h.Del("Content-Security-Policy")
			if len(policies) == 0 {
				policies = []string{""}
			}
			for _, policy := range policies {
				kept := []string{}
				for rule := range strings.SplitSeq(policy, ";") {
					rule = strings.TrimSpace(rule)
					if rule != "" && !strings.HasPrefix(strings.ToLower(rule), "frame-ancestors") {
						kept = append(kept, rule)
					}
				}
				kept = append(kept, "frame-ancestors "+ancestors)
				h.Add("Content-Security-Policy", strings.Join(kept, "; "))
			}
			compressSlot(res)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			if r.Method == "GET" && strings.Contains(r.Header.Get("Accept"), "text/html") {
				bootPage(w, site.ID, "starting", ancestors)
				return
			}
			http.Error(w, "Dev server unavailable.", http.StatusBadGateway)
		},
	}
	return s.guard(tailnet, site.SlotPort, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := dev.current().Status
		clean := path.Clean(r.URL.Path)
		switch {
		case clean == "/__cf/slot-status":
			controlapi.WriteJSON(w, 200, map[string]string{"status": status})
		case strings.HasPrefix(clean, "/__couchfusion/control"):
			http.NotFound(w, r)
		case status != "ready":
			bootPage(w, site.ID, status, ancestors)
		default:
			if r.Header.Get("Upgrade") != "" && (!strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || !mutationAllowed(r, identity(r))) {
				http.Error(w, "Upgrade not allowed.", 403)
				return
			}
			w.Header().Del("Cache-Control")
			proxy.ServeHTTP(w, r)
		}
	}))
}

func bootPage(w http.ResponseWriter, site, status, ancestors string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "1")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors "+ancestors+"; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprintf(w, `<!doctype html><meta charset=utf-8><title>Starting %s</title>
<style>body{display:grid;min-height:90vh;place-items:center;background:#0f172a;color:#e2e8f0;font:15px system-ui}</style>
<p>%s dev server is <span id="state">%s</span>. This page reloads when it is ready.</p>
<script>async function poll(){try{const r=await fetch('/__cf/slot-status',{cache:'no-store'});const v=await r.json();document.getElementById('state').textContent=v.status;if(v.status==='ready'){location.reload();return}}catch{}setTimeout(poll,1000)}poll()</script>`, site, site, status)
}

func encodingFor(accept string) string {
	var choice string
	var best float64
	for entry := range strings.SplitSeq(accept, ",") {
		name, param, _ := strings.Cut(strings.TrimSpace(entry), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "br" && name != "gzip" {
			continue
		}
		score := 1.0
		if param != "" {
			var err error
			score, err = strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(param), "q="), 64)
			if err != nil || score < 0 || score > 1 {
				continue
			}
		}
		if score > best || score > 0 && score == best && name == "br" {
			best, choice = score, name
		}
	}
	return choice
}

func compressSlot(res *http.Response) {
	h := res.Header
	if res.StatusCode != 200 || res.Request.Method == "HEAD" || h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || strings.Contains(h.Get("Cache-Control"), "no-transform") || res.ContentLength >= 0 && res.ContentLength < 64 {
		return
	}
	media, _, _ := strings.Cut(strings.ToLower(h.Get("Content-Type")), ";")
	switch media {
	case "text/html", "text/css", "text/javascript", "application/javascript", "text/plain", "application/json", "image/svg+xml":
	default:
		return
	}
	h.Add("Vary", "Accept-Encoding")
	encoding := encodingFor(res.Request.Header.Get("Accept-Encoding"))
	if encoding == "" {
		return
	}
	h.Set("Content-Encoding", encoding)
	h.Del("Content-Length")
	h.Del("Accept-Ranges")
	if tag := h.Get("ETag"); strings.HasPrefix(tag, "\"") {
		h.Set("ETag", "W/"+tag)
	}
	res.ContentLength = -1
	src := res.Body
	reader, writer := io.Pipe()
	res.Body = &slotBody{PipeReader: reader, source: src}
	go func() {
		var zip io.WriteCloser
		if encoding == "br" {
			zip = brotli.NewWriterLevel(writer, 1)
		} else {
			zip, _ = gzip.NewWriterLevel(writer, gzip.BestSpeed)
		}
		_, err := io.Copy(zip, src)
		if e := zip.Close(); err == nil {
			err = e
		}
		_ = writer.CloseWithError(err)
	}()
}

type slotBody struct {
	*io.PipeReader
	source io.ReadCloser
}

func (b *slotBody) Close() error {
	_ = b.PipeReader.Close()
	return b.source.Close()
}
