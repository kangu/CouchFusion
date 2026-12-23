//go:build linux || darwin

package managed

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

func TestDevReconcilesSurvivingUnitsAndUnexpectedExit(t *testing.T) {
	s := testServer(t)
	site := s.cfg.Site("blog")
	dir := t.TempDir()
	marker := filepath.Join(dir, "running")
	putFile(t, marker, "")
	s.cfg.Server.Runner = "systemd"
	s.cfg.Toolchain.Systemctl = script(t, filepath.Join(dir, "systemctl"), fmt.Sprintf(`
test "$1" = show || exit 8
if [ -e "%s" ]; then
 printf 'ActiveState=active\nMemoryCurrent=32000000\nResult=success\n'
else
 printf 'ActiveState=failed\nResult=exit-code\n'
fi`, marker))
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Couchfusion-Control-Token") != "surviving-token" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"ready": true}`)
	}))
	defer app.Close()
	site.DevPort = app.Listener.Addr().(*net.TCPAddr).Port
	persisted := state.DevSession{Status: "ready", Token: "surviving-token", StartedAt: "2026-10-29T12:00:00Z", NeedsRestart: "changed env"}
	if err := s.store.SaveDev(t.Context(), "blog", persisted); err != nil {
		t.Fatal(err)
	}
	d := s.dev["blog"]
	d.reconcile(true)
	v := awaitDev(t, s, "ready")
	if v.StartedAt != persisted.StartedAt || v.NeedsRestart == nil || v.NeedsRestart.Reason != persisted.NeedsRestart || v.MemoryBytes == nil || *v.MemoryBytes != 32000000 {
		t.Fatalf("lost persisted dev session %+v", v)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	d.reconcile(false)
	if v := awaitDev(t, s, "failed"); v.Problem == "" {
		t.Fatal("missing failure message")
	}
}

func TestDevLogBatchDoesNotExposeTokens(t *testing.T) {
	s := testServer(t)
	d := s.dev["blog"]
	token := state.RandomToken()
	if err := d.update(state.DevSession{Status: "ready", Token: token}, "", nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.background(func() { d.flushLogs(ctx) })
	w := unitWriter{unit: d.site.DevUnit, stream: "stdout", log: s.units.log}
	w.Write([]byte("exact " + token[:12]))
	w.Write([]byte(token[12:] + "\n"))
	s.units.log(d.site.DevUnit, "stderr", "AuthSession=private")
	feed := s.feed("blog")
	deadline := time.After(2 * time.Second)
	for {
		events, changed := feed.after(0)
		for _, e := range events {
			if e.kind != "log" {
				continue
			}
			raw := string(e.payload)
			if strings.Contains(raw, token) || strings.Contains(raw, "private") || !strings.Contains(raw, `"stream":"stderr"`) || strings.Count(raw, "[redacted]") != 2 {
				t.Fatal("unsafe or fragmented dev log")
			}
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatal("missing dev log event")
		}
	}
}
