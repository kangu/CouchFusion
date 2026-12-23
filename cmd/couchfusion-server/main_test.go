//go:build linux || darwin

package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

func TestCandidateRequiresExplicitConfigAndSharesLoginState(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{}, {"serve"}, {"login-url"}, {"serve", "--config", "missing", "extra"}, {"invalid"}} {
		if err := run(t.Context(), args, &out); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "server.toml")
	content := fmt.Sprintf(`[server]
state_dir="%[1]s/state"
run_dir="%[1]s/run"
spa_dir="%[1]s/ui"
public_host="demo.example"
unix_listeners=false
control_port=19180
[workspace]
id="demo"
name="Test"
root="%[1]s/ws"
`, dir)
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), []string{"login-url", "--config", file}, &out); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(out.String()[:out.Len()-1])
	if err != nil || u.Scheme != "http" || u.Host != "localhost:19180" || u.Path != "/auth/exchange" {
		t.Fatal("bad login URL")
	}
	db, err := state.Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exchange(t.Context(), u.Query().Get("token")); err != nil {
		t.Fatal("unusable token")
	}
}

func TestVersionAndDoctorDoNotInvokeConfiguredTools(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), []string{"--version"}, &out); err != nil || !strings.HasPrefix(out.String(), "couchfusion-server go-") {
		t.Error("missing candidate version", err)
	}
	dir := t.TempDir()
	for _, name := range []string{"ui", "ws/apps", "state"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("ui/index.html", "workbench")
	write("tool", "#!/bin/sh\ntouch "+filepath.Join(dir, "ran")+"\n")
	write("server.toml", fmt.Sprintf(`[server]
state_dir="%[1]s/state"
run_dir="%[1]s/run"
spa_dir="%[1]s/ui"
public_host="demo.example"
runner="process_group"
unix_listeners=false
[toolchain]
bun="%[1]s/tool"
git="%[1]s/tool"
codex="%[1]s/tool"
[workspace]
id="demo"
name="Demo"
root="%[1]s/ws"
`, dir))
	args := []string{"doctor", "--config", filepath.Join(dir, "server.toml")}
	out.Reset()
	if err := run(t.Context(), args, &out); err != nil || !strings.Contains(out.String(), "state db") || !strings.Contains(out.String(), "workspace") {
		t.Fatal("doctor failed", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(err) {
		t.Fatal("doctor executed a configured tool")
	}
	if err := os.Remove(filepath.Join(dir, "ui/index.html")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(t.Context(), args, &out); err == nil || !strings.Contains(out.String(), "FAIL SPA") {
		t.Fatal("doctor did not diagnose missing SPA", out.String())
	}
}
