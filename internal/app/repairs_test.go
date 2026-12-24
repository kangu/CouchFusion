package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/gitsetup"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func TestCancelledRepairKeepsLeaseUntilPackageCommandSettles(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("uses a POSIX package stub")
	}
	for _, component := range []string{"git", "bun", "node", "couchdb"} {
		t.Run(component, func(t *testing.T) { checkCancelledRepair(t, component) })
	}
}

func checkCancelledRepair(t *testing.T, component string) {
	dir := t.TempDir()
	t.Setenv("REPAIR", dir)
	release := func() { _ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600) }
	child := `#!/bin/sh
touch "$REPAIR/started"
while [ ! -e "$REPAIR/release" ]; do sleep 0.02; done
touch "$REPAIR/finished"
`
	if err := os.WriteFile(filepath.Join(dir, "package"), []byte(child), 0700); err != nil {
		t.Fatal(err)
	}
	waitFile := func(name string) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", name)
	}
	manager := jobs.NewManager(jobs.Options{})
	defer func() {
		release()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = manager.Shutdown(ctx)
	}()
	done := make(chan struct{})
	first, err := manager.Start(jobs.Request{Type: "dependency.install." + component, SystemScope: "dependencies",
		Run: func(ctx context.Context, reporter jobs.Reporter) error {
			defer close(done)
			if component == "bun" {
				return (webBunRunner{}).Run(ctx, os.Environ(), "bash", "-c", `printf '%s\n' 'exec "$REPAIR/package" >/dev/null 2>&1' | bash
touch "$REPAIR/next"`)
			}
			runner := webInstallRunner{}
			if component == "couchdb" {
				runner = couchDBRunner(ctx, reporter)
			}
			return runner.Run(ctx, "bash", "-lc", `"$REPAIR/package" >/dev/null 2>&1
touch "$REPAIR/next"`)
		}})
	if err != nil {
		t.Fatal(err)
	}
	waitFile("started")
	if err := manager.Cancel(first.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Error("shell left a running package child")
	case <-time.After(150 * time.Millisecond):
	}
	if snapshot, err := manager.Get(first.ID); err != nil || snapshot.Status != "stopping" {
		t.Errorf("repair must stay stopping, got %s", snapshot.Status)
	}
	other := jobs.Request{Type: "dependency.install.bun", SystemScope: "dependencies",
		Run: func(context.Context, jobs.Reporter) error { return nil }}
	var conflict jobs.ConflictError
	if _, err := manager.Start(other); !errors.As(err, &conflict) {
		t.Error("a second repair started while the package child was still running")
	}
	release()
	waitFile("finished")
	service := newServiceForTest(t, Dependencies{Jobs: manager})
	waitForJobStatus(t, service, first.ID, jobs.Cancelled)
	if _, err := os.Stat(filepath.Join(dir, "next")); !os.IsNotExist(err) {
		t.Error("a cancelled repair started another command")
	}
	if _, err := manager.Start(other); err != nil {
		t.Fatalf("lease did not release: %v", err)
	}
}

func TestWebGitInstallationCannotAskForInput(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux shell fixtures")
	}
	dir := t.TempDir()
	t.Setenv("BASH_ENV", filepath.Join(dir, "bad-profile"))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("RECORD", filepath.Join(dir, "record"))
	for name, body := range map[string]string{
		"bad-profile": "exit 11",
		"sudo": `if read -r line; then exit 12; fi
test "$1" = -n || exit 13
echo "$*" >>"$RECORD"`,
		"git": "echo 'git version fixture'",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	result, err := (gitsetup.SystemInstaller{OS: "linux", Runner: webInstallRunner{}}).Install(t.Context())
	if err != nil || result.Version != "git version fixture" {
		t.Fatalf("noninteractive install: %+v %v", result, err)
	}
	record, err := os.ReadFile(os.Getenv("RECORD"))
	if err != nil || !strings.Contains(string(record), "DEBIAN_FRONTEND=noninteractive apt install -y git") {
		t.Fatalf("sudo commands: %q, %v", record, err)
	}
}

func TestWebInstallDoesNotExposeScriptsInArgumentsOrErrors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux procfs")
	}
	runner := webInstallRunner{}
	out, err := runner.Output(t.Context(), "bash", "-lc", `value=private-fixture
cat /proc/$$/cmdline`)
	if err != nil || len(out) == 0 || strings.Contains(string(out), "private-fixture") {
		t.Fatalf("unexpected command line: %q %v", out, err)
	}
	err = runner.Run(t.Context(), "bash", "-lc", "echo private-fixture >&2; exit 1")
	if err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatalf("unsafe installer error: %v", err)
	}
}

func TestRepairOptionsRequireSupportedNoninteractiveHost(t *testing.T) {
	for _, test := range []struct {
		name, system, distro, missing, component, method, guidance string
		elevated, existing, broken                                 bool
	}{
		{"Debian Git", "linux", "debian", "", "git", "apt", "", true, false, false},
		{"Ubuntu CouchDB", "linux", "ubuntu", "", "couchdb", "apt", "", true, false, false},
		{"no privilege", "linux", "ubuntu", "", "git", "", "sudo", false, false, false},
		{"no privilege for CouchDB", "linux", "debian", "", "couchdb", "", "sudo", false, false, false},
		{"no apt", "linux", "ubuntu", "apt", "git", "", "manually", true, false, false},
		{"other Linux", "linux", "alpine", "", "git", "", "manually", true, false, false},
		{"no systemd", "linux", "debian", "systemctl", "couchdb", "", "systemd", true, false, false},
		{"stopped CouchDB", "linux", "debian", "", "couchdb", "", "existing", true, true, false},
		{"unhealthy Git", "linux", "debian", "", "git", "", "PATH", true, false, true},
		{"macOS Git", "darwin", "", "", "git", "homebrew", "", false, false, false},
		{"macOS CouchDB", "darwin", "", "", "couchdb", "homebrew", "", false, false, false},
		{"no brew", "darwin", "", "brew", "git", "", "Homebrew", false, false, false},
		{"Windows", "windows", "", "", "bun", "", "manually", false, false, false},
		{"Bun without curl", "linux", "debian", "curl", "bun", "", "curl", false, false, false},
		{"Bun without unzip", "linux", "arch", "unzip", "bun", "", "unzip", false, false, false},
		{"unprivileged Bun", "linux", "arch", "", "bun", "bun", "", false, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := repairHost{system: test.system, distro: test.distro, codename: "bookworm",
				has:            func(command string) bool { return command != test.missing },
				canElevate:     func() bool { return test.elevated },
				couchDBPresent: func() bool { return test.existing },
			}
			dependency := DependencyHealth{}
			if test.broken {
				dependency.Path = "/bin/" + test.component
			}
			host.describe(test.component, &dependency)
			if dependency.InstallMethod != test.method || !strings.Contains(dependency.Problem, test.guidance) {
				t.Fatalf("got %+v, want method %q and guidance %q", dependency, test.method, test.guidance)
			}
		})
	}
}

func TestInterruptedCouchDBRepairDirectsOwnerToPrivateLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".couchfusion")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "couchdb.env.pending"), []byte("private-fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	host := inspectRepairHost(t.Context())
	for _, available := range []bool{false, true} {
		status := DependencyHealth{Available: available}
		host.describe("couchdb", &status)
		if status.InstallMethod != "" || !strings.Contains(status.Problem, "couchdb.env.pending") || strings.Contains(status.Problem, "private-fixture") {
			t.Error("missing safe recovery guidance or offered a second install")
		}
	}
}

func TestRepairPreservesStoredOrStoppedCouchDB(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, ".couchfusion"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".couchfusion", "couchdb.env"), []byte("prior login"), 0600); err != nil {
		t.Fatal(err)
	}
	if !existingCouchDB() {
		t.Fatal("prior configuration must prevent reinstallation")
	}
}

func TestRepairRechecksSupportBeforeJobCreation(t *testing.T) {
	for _, component := range []string{"git", "bun", "node", "couchdb"} {
		t.Run(component, func(t *testing.T) {
			health := &healthFake{}
			installer := &installerFake{}
			service := newServiceForTest(t, Dependencies{Health: health, Installer: installer})
			for _, status := range []DependencyHealth{{Problem: "Install manually"}, {Available: true, InstallMethod: "apt"}} {
				health.result = Health{Git: status, Bun: status, Node: status, CouchDB: status}
				job, err := service.InstallDependency(t.Context(), component, "owner")
				if err == nil || job.ID != "" {
					t.Fatalf("unexpected install %+v, %v", job, err)
				}
			}
			if health.calls != 2 || installer.calls != 0 {
				t.Fatalf("%d checks, %d installs", health.calls, installer.calls)
			}
		})
	}
}

type blockingInstall struct{ release chan struct{} }

func (i blockingInstall) Install(ctx context.Context, component string, reporter jobs.Reporter) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-i.release:
		return nil
	}
}

func TestDependencyRepairsShareALeaseWithoutInventingAWorkspace(t *testing.T) {
	repair := DependencyHealth{InstallMethod: "apt"}
	health := &healthFake{result: Health{Git: repair, CouchDB: repair}}
	release := make(chan struct{})
	service := newServiceForTest(t, Dependencies{Health: health, Installer: blockingInstall{release}})
	first, err := service.InstallDependency(t.Context(), "git", "a")
	if err != nil || first.WorkspaceID != "" {
		t.Fatalf("first repair: %+v %v", first, err)
	}
	_, err = service.InstallDependency(t.Context(), "couchdb", "b")
	close(release)
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != ErrorConflict {
		t.Fatalf("second repair: %v", err)
	}
	waitForJobStatus(t, service, first.ID, jobs.Succeeded)
}
