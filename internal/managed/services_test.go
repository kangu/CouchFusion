//go:build linux || darwin

package managed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func script(t *testing.T, path, body string) string {
	t.Helper()
	putFile(t, path, "#!/bin/sh\nset -eu\n"+body+"\n")
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestManagedServicesAreAllowlistedAndRedacted(t *testing.T) {
	s := testServer(t)
	dir := t.TempDir()
	s.cfg.Services.Units = []string{"cf-site@blog.service", "caddy.service", "kangu.service"}
	s.cfg.Toolchain.Systemctl = script(t, filepath.Join(dir, "status"), `
test "$1" = show && test "$3" = -p && test "$5" = --timestamp=unix || exit 1
printf 'Description=demo\nActiveState=active\nSubState=running\nMainPID=123\nMemoryCurrent=0\nActiveEnterTimestamp=@1793300000\nUser=demo\nUnitFileState=disabled\n'
`)
	s.cfg.Toolchain.Journalctl = script(t, filepath.Join(dir, "journal"), `
test "$*" = "-u kangu.service -n 2 -o json --no-pager" || exit 1
echo '{"MESSAGE":[104,105],"PRIORITY":"6","__REALTIME_TIMESTAMP":"1793300000000000"}'
echo 'malformed'
echo '{"MESSAGE":"AuthSession=secret-value; Version=1","PRIORITY":"3","__REALTIME_TIMESTAMP":"1793300001123456"}'
`)
	values := dataOf[[]serviceSnapshot](t, get(s, api+"/services"))
	if len(values) != 3 || values[0].Kind != "prod" || values[1].Kind != "system" || values[2].Kind != "adopted" || values[0].MainPID != 123 || values[0].MemoryCurrentBytes == nil || *values[0].MemoryCurrentBytes != 0 || values[0].StartsAtBoot == nil || *values[0].StartsAtBoot {
		t.Fatalf("bad unit snapshots: %+v", values)
	}
	path := api + "/services/kangu.service/logs"
	checkError(t, get(s, api+"/services/unknown.service/logs"), 404, "not_found")
	for _, bad := range []string{"-1", "0", "1001", "bad"} {
		checkError(t, get(s, path+"?lines="+bad), 422, "validation")
	}
	w := get(s, path+"?lines=2")
	events := dataOf[[]jobs.Event](t, w)
	if len(events) != 2 || events[0].Text != "hi" || events[1].ID != 2 || events[1].Stream != "stderr" || events[1].Time.UnixMicro() != 1793300001123456 || strings.Contains(w.Body.String(), "secret-value") {
		t.Fatal("invalid log redaction or parsing")
	}
	s.cfg.Toolchain.Journalctl = "/missing/journalctl"
	checkError(t, get(s, path), 503, "unavailable")
}

func TestManagedHealthConfinesToolsAndCouchDB(t *testing.T) {
	s := testServer(t)
	dir := t.TempDir()
	t.Setenv("UNRELATED_SECRET", "private")
	bin := script(t, filepath.Join(dir, "version"), `
test "$1" = --version && test "$HOME" = /nonexistent && test -z "${UNRELATED_SECRET:-}" || exit 1
echo 'v1.0'
echo 'second line'
`)
	script(t, filepath.Join(dir, "node"), "echo v2")
	s.cfg.Toolchain.Git = bin
	s.cfg.Toolchain.Bun = bin
	s.cfg.Toolchain.Codex = bin
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Accept") != "application/json" {
			t.Error("wrong CouchDB probe headers")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", 302)
			return
		}
		w.Write([]byte(`{"version":"3.5.0"}`))
	}))
	defer upstream.Close()
	s.couchURL = upstream.URL + "/"
	checkError(t, get(s, api+"/workspaces/other/health"), 404, "not_found")
	h := dataOf[controlapi.Health](t, get(s, wsPath+"/health"))
	if !h.Git.Available || h.Bun.Version != "v1.0" || h.Node.Version != "v2" || h.Agent.AccountType != "model demo-model" || !h.CouchDB.Available || h.CouchDB.Version != "3.5.0" {
		t.Fatalf("bad health %+v", h)
	}
	s.cfg.Toolchain.Codex = "/missing/codex"
	s.couchURL = upstream.URL + "/redirect"
	h = dataOf[controlapi.Health](t, get(s, wsPath+"/health"))
	if h.CouchDB.Available || h.Agent.Status != "missing" {
		t.Fatalf("followed redirect or missed absent tool %+v", h)
	}
}

func TestToolOutputAndLifetimeAreBounded(t *testing.T) {
	slow := script(t, filepath.Join(t.TempDir(), "slow"), "sleep 20")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := runTool(ctx, 1024, slow, nil); err == nil || time.Since(start) > 2*time.Second {
		t.Fatal("process group outlived timeout")
	}
	loud := script(t, filepath.Join(t.TempDir(), "loud"), "echo 123456789")
	if b, err := runTool(t.Context(), 5, loud, nil); err == nil || len(b) > 5 {
		t.Fatal("unbounded output")
	}
}
