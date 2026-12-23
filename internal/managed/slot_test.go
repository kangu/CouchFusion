//go:build linux || darwin

package managed

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

func slotRequest(path string) *http.Request {
	r := tailRequest("GET", path, "")
	r.Header.Set("X-Forwarded-Host", "demo.example.test:9181")
	return r
}

func TestSlotProxiesOnlyItsSiteAndStripsControlIdentity(t *testing.T) {
	s := testServer(t)
	site := s.cfg.Site("blog")
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != fmt.Sprintf("127.0.0.1:%d", site.DevPort) || r.Header.Get("X-Forwarded-Host") != "demo.example.test:9181" || r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-Port") != "9181" || r.URL.RequestURI() != "/view?ok=1" {
			t.Errorf("bad proxy target %s %s %v", r.Host, r.URL.RequestURI(), r.Header)
		}
		for _, key := range []string{"Tailscale-User-Login", "Tailscale-User-Name", "X-Forwarded-For", "Forwarded", "X-Couchfusion-Control-Token", "X-Forwarded-Server"} {
			if r.Header.Get(key) != "" {
				t.Errorf("forwarded %s", key)
			}
		}
		if r.Header.Get("Cookie") != "AuthSession=keep; other=ok" {
			t.Errorf("cookies %q", r.Header.Values("Cookie"))
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Add("Set-Cookie", "cf_cp_s=bad; Path=/")
		w.Header().Add("Set-Cookie", "other=kept; Path=/")
		io.WriteString(w, strings.Repeat("compressible", 256))
	}))
	defer app.Close()
	site.DevPort = app.Listener.Addr().(*net.TCPAddr).Port
	h := s.slot(site, true)
	r := slotRequest("/view?ok=1")
	r.Header.Set("Accept", "text/html")
	if w := perform(h, r); w.Code != 503 || !strings.Contains(w.Body.String(), "/__cf/slot-status") {
		t.Fatal("proxied another process before this dev unit was ready")
	}
	if w := perform(h, slotRequest("/__cf/slot-status")); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"stopped"`) {
		t.Fatal(w.Code, w.Body)
	}
	if err := s.dev["blog"].update(state.DevSession{Status: "ready", Token: "secret"}, "", nil); err != nil {
		t.Fatal(err)
	}
	r = slotRequest("/view?ok=1")
	r.Header.Del("Tailscale-User-Login")
	if w := perform(h, r); w.Code != 401 {
		t.Fatal("anonymous slot")
	}
	if w := perform(h, slotRequest("/__couchfusion/control/ping")); w.Code != 404 {
		t.Fatal("exposed private control routes")
	}
	send := func(encoding string) *httptest.ResponseRecorder {
		r := slotRequest("/view?ok=1")
		r.Header.Set("Cookie", "cf_cp_s=hide; AuthSession=keep")
		r.Header.Add("Cookie", "other=ok; cf_cp_s=hide-too")
		for _, key := range []string{"Tailscale-User-Name", "X-Forwarded-For", "Forwarded", "X-Forwarded-Server", "X-Couchfusion-Control-Token"} {
			r.Header.Set(key, "sensitive")
		}
		r.Header.Set("Accept-Encoding", encoding)
		return perform(h, r)
	}
	w := send("gzip")
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("X-Frame-Options") != "" || len(w.Header().Values("Set-Cookie")) != 1 || !strings.HasPrefix(w.Header().Get("Set-Cookie"), "other=") {
		t.Fatalf("bad response headers %d %v", w.Code, w.Header())
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'self' https://demo.example.test:9180") || strings.Contains(csp, "'none'") {
		t.Fatal(csp)
	}
	unzip, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(unzip)
	unzip.Close()
	if err != nil || string(data) != strings.Repeat("compressible", 256) {
		t.Fatal("corrupt compressed response")
	}
	if w := send("gzip;q=0, br;q=0"); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("ignored encoding exclusion")
	}
	if w := send("br"); w.Header().Get("Content-Encoding") != "br" {
		t.Fatal("brotli not available")
	}
}

func TestSlotWebsocketUpgradeBidirectional(t *testing.T) {
	s := testServer(t)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Tailscale-User-Login") != "" {
			t.Error("private HMR headers")
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		b := make([]byte, 4)
		if _, err := io.ReadFull(buf, b); err == nil {
			fmt.Fprintf(conn, "echo:%s", b)
		}
	}))
	defer app.Close()
	site := s.cfg.Site("blog")
	site.DevPort = app.Listener.Addr().(*net.TCPAddr).Port
	if err := s.dev["blog"].update(state.DevSession{Status: "ready"}, "", nil); err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(s.slot(site, true))
	defer proxy.Close()
	conn, err := net.DialTimeout("tcp", proxy.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	fmt.Fprint(conn, "GET /_nuxt/ HTTP/1.1\r\nHost: localhost\r\nX-Forwarded-Host: demo.example.test:9181\r\nTailscale-User-Login: operator@example.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nCookie: cf_cp_s=test\r\nAccept-Encoding: gzip, br\r\n\r\n")
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil || response.StatusCode != 101 || response.Header.Get("Content-Encoding") != "" {
		t.Fatal("upgrade failed", err)
	}
	defer response.Body.Close()
	fmt.Fprint(conn, "ping")
	got := make([]byte, 9)
	if _, err := io.ReadFull(reader, got); err != nil || string(got) != "echo:ping" {
		t.Fatal("HMR did not echo", err)
	}
}
