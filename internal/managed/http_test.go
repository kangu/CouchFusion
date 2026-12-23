//go:build linux || darwin

package managed

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

const api = "/api/v1"
const wsPath = api + "/workspaces/demo"
const sitePath = wsPath + "/sites/blog"

func putFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func testServer(t *testing.T) *server {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "server.toml")
	putFile(t, file, fmt.Sprintf(`
[server]
state_dir="%[1]s/state"
run_dir="%[1]s/run"
spa_dir="%[1]s/spa"
public_host="demo.example.test"
runner="process_group"
[auth]
allowed_logins=["operator@example.test"]
[workspace]
id="demo"
name="Test workspace"
root="%[1]s/workspace"
repos=["apps/blog"]
[agent]
model="demo-model"
[[sites]]
id="blog"
slot_port=9181
dev_port=4511
dev_unit="cf-dev@blog.service"
agent_unit="cf-agent@blog.service"
`, dir))
	c, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	db, err := state.Open(c.Server.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	putFile(t, filepath.Join(c.Server.SPADir, "index.html"), "<script>app()</script><script src=\"/_nuxt/test.js\"></script>")
	putFile(t, filepath.Join(c.Server.SPADir, "_nuxt", "test.js"), "ok()")
	s := newServer(c, db)
	t.Cleanup(s.close)
	return s
}

func tailRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, "http://proxy"+path, strings.NewReader(body))
	r.Header.Set("X-Forwarded-Host", "demo.example.test:9180")
	r.Header.Set("Tailscale-User-Login", "operator@example.test")
	r.Header.Set("Content-Type", "application/json")
	return r
}

func perform(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(s *server, path string) *httptest.ResponseRecorder {
	return perform(s.control(true), tailRequest("GET", path, ""))
}

func dataOf[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var envelope struct {
		Data *T `json:"data"`
	}
	if w.Code < 200 || w.Code >= 300 || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Data == nil {
		t.Fatalf("expected data: %d %.500s", w.Code, w.Body.String())
	}
	return *envelope.Data
}

func checkError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var envelope struct {
		Error controlapi.Error `json:"error"`
	}
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Error.Code != code || envelope.Error.Message == "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("want %d %q, got %d %.500s", status, code, w.Code, w.Body.String())
	}
}

func TestManagedIdentityComesFromListener(t *testing.T) {
	s := testServer(t)
	tunnel, tail := s.control(false), s.control(true)
	r := tailRequest("GET", api+"/bootstrap", "")
	checkError(t, perform(tunnel, r), 403, "forbidden")
	r.Host = "localhost:9180"
	checkError(t, perform(tunnel, r), 401, "unauthorized")
	data := dataOf[controlapi.Bootstrap](t, perform(tail, r))
	if data.Mode != "managed" || data.Backend != "rust" || data.WorkspaceID != "demo" || data.SiteID != "blog" || data.Agent == nil || data.Agent.Model == nil || *data.Agent.Model != "demo-model" || data.Agent.ReasoningEffort != nil || data.Capabilities == nil {
		t.Fatalf("bad bootstrap %+v", data)
	}
	r.Header.Add("Tailscale-User-Login", "other")
	checkError(t, perform(tail, r), 401, "unauthorized")
	r.Header.Set("Tailscale-User-Login", "other")
	checkError(t, perform(tail, r), 401, "unauthorized")
	r.Header.Set("Tailscale-User-Login", "OPERATOR@example.test")
	r.Header.Set("X-Forwarded-Host", "demo.example.test:9181")
	checkError(t, perform(tail, r), 403, "forbidden")
	r.Header.Set("X-Forwarded-Host", "DEMO.example.test:9180")
	if w := perform(tail, r); w.Code != 200 {
		t.Fatal(w.Code)
	}
	r.Header.Add("X-Forwarded-Host", "localhost:9180")
	checkError(t, perform(tail, r), 403, "forbidden")
}

func TestTunnelExchangeAndCookieScope(t *testing.T) {
	s := testServer(t)
	token, err := s.store.IssueLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := "/auth/exchange?token=" + token
	if w := get(s, path); w.Code != 404 || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("exchanged a tunnel token through tailnet")
	}
	send := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost:9180"+path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return perform(s.control(false), r)
	}
	if w := send("HEAD", path, nil); w.Header().Get("Set-Cookie") != "" {
		t.Fatal("HEAD consumed the token")
	}
	w := send("GET", path, nil)
	if w.Code != 303 || w.Header().Get("Location") != "/" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || len(w.Result().Cookies()) != 1 {
		t.Fatalf("exchange failed %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Name != "cf_cp_s" || !cookie.HttpOnly || cookie.Path != "/" || cookie.Domain != "" || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 2592000 {
		t.Fatal("incorrect tunnel cookie")
	}
	if send("GET", path, nil).Code != 401 {
		t.Fatal("link replay")
	}
	if send("GET", api+"/bootstrap", cookie).Code != 200 {
		t.Fatal("missing tunnel session")
	}
	r := tailRequest("GET", api+"/bootstrap", "")
	r.AddCookie(cookie)
	r.Header.Del("Tailscale-User-Login")
	checkError(t, perform(s.control(true), r), 401, "unauthorized")
	r.Host = "localhost:9181"
	checkError(t, perform(s.control(false), r), 403, "forbidden")
}

func TestManagedGuardsAndAudit(t *testing.T) {
	s := testServer(t)
	for _, path := range []string{"/system", "/config", "/workspaces/register", "/bootstrap/trailing", "/nonexistent"} {
		checkError(t, get(s, api+path), 404, "not_found")
	}
	for _, h := range []struct {
		name, value string
		status      int
		code        string
	}{
		{"Sec-Fetch-Site", "same-site", 403, "forbidden"}, {"Sec-Fetch-Site", "cross-site", 403, "forbidden"},
		{"Origin", "https://demo.example.test:9181", 403, "forbidden"}, {"Origin", "null", 403, "forbidden"},
		{"Origin", "http://demo.example.test:9180", 403, "forbidden"}, {"Content-Type", "text/plain", 415, "unsupported_media_type"},
		{"Content-Type", "application/json; charset=utf-8", 404, "not_found"},
	} {
		r := tailRequest("POST", api+"/workspaces/register?key=private", `{"secret":"not for the audit log"}`)
		r.Header.Set("Origin", "https://demo.example.test:9180")
		r.Header.Set(h.name, h.value)
		checkError(t, perform(s.control(true), r), h.status, h.code)
	}
	db, err := sql.Open("sqlite", filepath.Join(s.cfg.Server.StateDir, "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err = db.QueryRow("SELECT count(*) FROM audit WHERE path=? AND status=404 AND login=? AND via='tailnet'", api+"/workspaces/register", "operator@example.test").Scan(&count); err != nil || count != 1 {
		t.Fatalf("missing sanitized audit %v %d", err, count)
	}
}

func TestManagedSPAAuthenticatesAndConfinesAssets(t *testing.T) {
	s := testServer(t)
	if w := perform(s.control(false), httptest.NewRequest("GET", "http://localhost:9180/", nil)); w.Code != 401 || strings.Contains(w.Body.String(), "app()") {
		t.Fatal("anonymous SPA")
	}
	a, b := get(s, "/"), get(s, "/workspace/demo")
	csp := a.Header().Get("Content-Security-Policy")
	if a.Code != 200 || b.Code != 200 || strings.Count(a.Body.String(), "<script nonce=") != 2 || a.Body.String() == b.Body.String() || !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "https://demo.example.test:9181") || !strings.Contains(csp, "http://127.0.0.1:9181") || strings.Contains(csp, "localhost:*") || a.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("bad managed CSP %q", csp)
	}
	if w := get(s, "/_nuxt/test.js"); w.Code != 200 || w.Body.String() != "ok()" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("asset unavailable")
	}
	putFile(t, filepath.Join(s.cfg.Server.SPADir, ".secret"), "private")
	if err := os.Symlink(s.cfg.Server.StateDir, filepath.Join(s.cfg.Server.SPADir, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/.secret", "/%2esecret", "/missing.js", "/escape/control.db", "/%2e%2e/state/control.db"} {
		if w := get(s, path); w.Code != 404 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}
