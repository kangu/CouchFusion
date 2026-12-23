//go:build linux || darwin

package managed

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

func TestOnlyConfiguredWorkloadUnitsCanBeControlled(t *testing.T) {
	s := testServer(t)
	dir := t.TempDir()
	s.cfg.Server.Runner = "systemd"
	marker := filepath.Join(dir, "calls")
	s.cfg.Toolchain.Systemctl = script(t, filepath.Join(dir, "systemctl"), `echo "$*" >> "`+marker+`"
if [ "$1" = show ]; then
 printf 'ActiveState=active\nMainPID=171\nMemoryCurrent=0\nResult=success\nExecMainStatus=0\n'
fi`)
	for _, unit := range []string{"caddy.service", "cf-dev@other.service", "../../a", "cf-agent@blog.service --now", "-a"} {
		if err := s.units.action(t.Context(), "start", unit); err == nil {
			t.Fatalf("started %q", unit)
		}
	}
	if err := s.units.action(t.Context(), "enable", "cf-dev@blog.service"); err == nil {
		t.Fatal("enabled a unit")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("systemctl ran for a non-allowlisted request")
	}
	site := s.cfg.Site("blog")
	if err := s.units.action(t.Context(), "start", site.DevUnit); err != nil {
		t.Fatal(err)
	}
	st, err := s.units.state(t.Context(), site.DevUnit)
	if err != nil || !st.running() || st.pid != 171 || st.memory == nil || *st.memory != 0 {
		t.Fatal(st, err)
	}
	calls, err := os.ReadFile(marker)
	if err != nil || !strings.HasPrefix(string(calls), "start cf-dev@blog.service\nshow cf-dev@blog.service -p ") {
		t.Fatalf("bad systemctl argv %q", calls)
	}
}

func TestProcessGroupExecutesOnlyConfiguredArgvAndCleansUp(t *testing.T) {
	s := testServer(t)
	root := prepareSite(t, s)
	unit := s.cfg.Site("blog").RegistryUnit
	scriptPath := script(t, filepath.Join(root, "unit"), `test "$FOO" = file && test "$BAR" = override
test "$1" = 'literal; echo bad'
echo done`)
	env := filepath.Join(root, "file.env")
	putFile(t, env, "# fixture\nFOO=file\nBAR=old\n")
	output := filepath.Join(root, "output")
	local := config.LocalUnit{CWD: root, Argv: []string{scriptPath, "literal; echo bad"}, EnvFiles: []string{env}, Env: map[string]string{"BAR": "override"}, StdoutAppend: output}
	s.cfg.ProcessGroup = map[string]config.LocalUnit{unit: local}
	if err := s.units.once(t.Context(), unit, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(output); err != nil || string(b) != "done\n" {
		t.Fatal(string(b), err)
	}
	local.Argv = []string{script(t, filepath.Join(root, "block"), "sleep 60")}
	s.cfg.ProcessGroup[unit] = local
	if err := s.units.once(t.Context(), unit, 100*time.Millisecond); err == nil {
		t.Fatal("timeout ignored")
	}
	if st, err := s.units.state(t.Context(), unit); err != nil || st.running() {
		t.Fatal("timed out process still active")
	}
	local.Argv = []string{"/usr/bin/false"}
	s.cfg.ProcessGroup[unit] = local
	if err := s.units.once(t.Context(), unit, 3*time.Second); err == nil {
		t.Fatal("oneshot failure ignored")
	}
}
