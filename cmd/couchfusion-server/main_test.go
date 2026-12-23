//go:build linux || darwin

package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
