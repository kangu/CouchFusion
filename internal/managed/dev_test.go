//go:build linux || darwin

package managed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

func TestDevControlUsesTheOperationDeadline(t *testing.T) {
	if testing.Short() {
		t.Skip("exercises a response slower than the 10-second health probe")
	}
	t.Parallel()
	s := testServer(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10500 * time.Millisecond):
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer upstream.Close()
	d := s.dev["blog"]
	d.site.DevPort = upstream.Listener.Addr().(*net.TCPAddr).Port
	if _, _, err := d.control(t.Context(), "GET", controlPrefix+"ping", "token", nil, 50*time.Millisecond, 1024); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("short probe deadline: %v", err)
	}
	status, body, err := d.control(t.Context(), "POST", controlPrefix+"pages/apply", "token", []byte("{}"), 30*time.Second, 1024)
	if err != nil || status != 200 || string(body) != `{"ok":true}` {
		t.Fatalf("page operation cut short: HTTP %d, %v", status, err)
	}
}

func unusedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func fakeDev(t *testing.T, s *server) *config.Site {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("requires Python 3 for the repository's dev-server fixture")
	}
	fake, err := filepath.Abs("../../server/tests/smoke/fake-dev.py")
	if err != nil {
		t.Fatal(err)
	}
	root := s.cfg.AppDir("blog")
	site := s.cfg.Site("blog")
	site.DevPort = unusedPort(t)
	s.cfg.Server.DevReadyTimeoutSecs = 6
	s.cfg.ProcessGroup = map[string]config.LocalUnit{
		site.DevUnit:      {CWD: root, Argv: []string{python, fake}, EnvFiles: []string{s.cfg.DevEnv("blog")}},
		site.RegistryUnit: {CWD: root, Argv: []string{python, fake, "--once"}},
	}
	return site
}

func awaitDev(t *testing.T, s *server, want string) devView {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var view devView
	for time.Now().Before(deadline) {
		view = dataOf[devView](t, get(s, sitePath+"/dev"))
		if view.Status == want {
			return view
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("want %s, got %+v", want, view)
	return view
}

func startDev(t *testing.T, s *server) {
	t.Helper()
	if w := post(s, sitePath+"/dev/start", "{}"); w.Code != 202 {
		t.Fatalf("start %d: %s", w.Code, w.Body)
	}
	awaitDev(t, s, "ready")
}

func TestManagedDevLifecycleRotatesPrivateTokens(t *testing.T) {
	s := testServer(t)
	prepareSite(t, s)
	site := fakeDev(t, s)
	if v := awaitDev(t, s, "stopped"); v.URL != "https://demo.example.test:9181" || v.Unit != site.DevUnit || v.ReadyTimeoutSecs != 6 {
		t.Fatalf("bad view %+v", v)
	}
	startDev(t, s)
	file := s.cfg.DevEnv("blog")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unprotected dev env")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.store.Dev(t.Context(), "blog")
	if err != nil || len(first.Token) != 43 || !strings.Contains(string(b), "COUCHFUSION_CONTROL_TOKEN="+first.Token+"\n") || !strings.Contains(string(b), fmt.Sprintf("CF_DEV_PORT=%d\n", site.DevPort)) || !strings.Contains(string(b), "blog.agent-running") {
		t.Fatal("inconsistent dev env")
	}
	if strings.Contains(get(s, sitePath+"/dev").Body.String(), first.Token) {
		t.Fatal("dev token in status response")
	}
	startDev(t, s)
	if second, _ := s.store.Dev(t.Context(), "blog"); second.Token != first.Token {
		t.Fatal("start was not idempotent")
	}
	j, e := s.submit("blog", "component.generate", "", func(t *task) (any, *controlapi.Error) { <-t.ctx.Done(); return nil, problem("process", "cancelled") })
	if e != nil {
		t.Fatal(e)
	}
	checkError(t, post(s, sitePath+"/dev/stop", "{}"), 409, "conflict")
	checkError(t, post(s, sitePath+"/dev/restart", "{}"), 409, "conflict")
	post(s, api+"/jobs/"+j.ID+"/cancel", "{}")
	waitJob(t, s, j.ID)
	if w := post(s, sitePath+"/dev/restart", "{}"); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	awaitDev(t, s, "ready")
	if second, _ := s.store.Dev(t.Context(), "blog"); second.Token == first.Token {
		t.Fatal("restart reused control token")
	}
	if w := post(s, sitePath+"/dev/stop", "{}"); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	awaitDev(t, s, "stopped")
	if st, _ := s.units.state(t.Context(), site.DevUnit); st.running() {
		t.Fatal("dev child is still active")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("stale env file")
	}
}

func TestStopSupersedesAnInFlightReadinessProbe(t *testing.T) {
	s := testServer(t)
	prepareSite(t, s)
	fakeDev(t, s)
	if post(s, sitePath+"/dev/start", "{}").Code != 202 {
		t.Fatal("start failed")
	}
	if post(s, sitePath+"/dev/stop", "{}").Code != 202 {
		t.Fatal("stop failed")
	}
	awaitDev(t, s, "stopped")
	if view := dataOf[devView](t, get(s, sitePath+"/dev")); view.StartedAt != "" {
		t.Fatal("stale start metadata")
	}
}

func TestControlProbeRejectsRedirectsAndInvalidToken(t *testing.T) {
	s := testServer(t)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("private request followed a redirect") }))
	defer bad.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.WriteHeader(200)
			return
		}
		if r.Header.Get("X-Couchfusion-Control-Token") != "expected" {
			w.WriteHeader(403)
			return
		}
		http.Redirect(w, r, bad.URL, 302)
	}))
	defer app.Close()
	d := s.dev["blog"]
	s.cfg.Site("blog").DevPort = app.Listener.Addr().(*net.TCPAddr).Port
	if d.probe(t.Context(), "expected") || d.probe(t.Context(), "other") {
		t.Fatal("a rejected control endpoint must not mark the site ready")
	}
}
