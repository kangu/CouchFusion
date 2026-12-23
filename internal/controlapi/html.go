package controlapi

import (
	"bytes"
	"net/http"
)

// WriteHTML applies the per-response nonce to every Nuxt script. Each host
// supplies the frame origins allowed by its own deployment.
func WriteHTML(w http.ResponseWriter, r *http.Request, doc []byte, nonce, frames string) {
	if frames == "" {
		frames = "'none'"
	}
	w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; frame-src "+frames+"; object-src 'none'; connect-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self' 'nonce-"+nonce+"'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(bytes.ReplaceAll(doc, []byte("<script"), []byte(`<script nonce="`+nonce+`"`)))
	}
}
