package app

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/couchdb"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

type repairHost struct {
	system, distro, codename   string
	has                        func(string) bool
	canElevate, couchDBPresent func() bool
	pendingLogin               bool
}

// These checks never run an installer, read a password or refresh a sudo ticket.
func inspectRepairHost(ctx context.Context) repairHost {
	host := repairHost{
		system: runtime.GOOS,
		has: func(name string) bool {
			_, err := exec.LookPath(name)
			if name == "systemctl" && err == nil {
				_, err = os.Stat("/run/systemd/system")
			}
			return err == nil
		},
		canElevate: sync.OnceValue(func() bool {
			timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return exec.CommandContext(timeout, "sudo", "-n", "-N", "-v").Run() == nil
		}),
		couchDBPresent: existingCouchDB,
	}
	if store, err := couchdb.DefaultStore(); err == nil {
		host.pendingLogin = store.HasPending()
	}
	if host.system == "linux" {
		release, _ := os.ReadFile("/etc/os-release")
		for line := range strings.Lines(string(release)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
			value = strings.Trim(value, `"'`)
			switch key {
			case "ID":
				host.distro = value
			case "VERSION_CODENAME":
				host.codename = value
			}
		}
	}
	return host
}

func (h repairHost) describe(component string, status *DependencyHealth) {
	switch {
	case component == "couchdb" && h.pendingLogin:
		status.Problem = "Setup saved a private login in ~/.couchfusion/couchdb.env.pending. Check the service and verify this login before retrying."
	case status.Available:
		return
	case status.Path != "":
		status.Problem = "The executable failed its version check. Fix your PATH and check again."
	case h.system != "linux" && h.system != "darwin" || !h.has("bash"):
		status.Problem = "Install manually on this system."
	case component == "bun":
		if h.has("curl") && h.has("unzip") {
			status.InstallMethod = "bun"
		} else {
			status.Problem = "Install curl and unzip first, or install Bun manually."
		}
	case component == "couchdb" && h.couchDBPresent():
		status.Problem = "Check your existing CouchDB configuration and start the service on 127.0.0.1:5984."
	case h.system == "darwin":
		if h.has("brew") {
			status.InstallMethod = "homebrew"
		} else {
			status.Problem = "Install Homebrew first, or install manually."
		}
	case (h.distro != "debian" && h.distro != "ubuntu") || !h.has("apt"):
		status.Problem = "Install manually. Automatic setup needs Debian or Ubuntu with apt."
	case component == "couchdb" && (h.codename == "" || !h.has("systemctl")):
		status.Problem = "Install manually. CouchDB setup needs systemd and a distribution codename."
	case !h.canElevate():
		status.Problem = "Automatic setup needs noninteractive sudo access. Install manually and check again."
	default:
		status.InstallMethod = "apt"
	}
}

// A failed HTTP probe alone cannot distinguish a new machine from a stopped
// database or an occupied port. Preserve prior configuration in all three cases.
func existingCouchDB() bool {
	store, err := couchdb.DefaultStore()
	if err != nil {
		return true
	}
	if _, err := exec.LookPath("couchdb"); err == nil {
		return true
	}
	for _, path := range []string{
		store.Path, "/opt/couchdb", "/etc/couchdb", "/var/lib/couchdb",
		"/opt/homebrew/etc/local.ini", "/usr/local/etc/local.ini",
		"/opt/homebrew/var/lib/couchdb", "/usr/local/var/lib/couchdb",
	} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return true
		}
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:5984", 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// The legacy Git and CouchDB installers normally start a login shell and
// inherit the terminal. For web jobs, send the script over a pipe (it may
// contain a generated password), detach its input and fail closed if sudo
// authorization expires midway through installation.
type webInstallRunner struct {
	onOutput func(string)
}

func couchDBRunner(ctx context.Context, reporter jobs.Reporter) webInstallRunner {
	return webInstallRunner{onOutput: couchdb.InstallProgress(func(stage, text string, percent int) {
		if ctx.Err() == nil {
			reporter.Progress("couchdb."+stage, text, percent)
		}
	})}
}

func (r webInstallRunner) Run(ctx context.Context, name string, args ...string) error {
	_, err := r.Output(ctx, name, args...)
	return err
}

func (r webInstallRunner) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name != "bash" || len(args) != 2 || args[0] != "-lc" {
		return nil, errors.New("unsupported installer command")
	}
	const prelude = `set -euo pipefail
export NONINTERACTIVE=1 GIT_TERMINAL_PROMPT=0
COUCHFUSION_WEB_INSTALL=1
sudo() {
  if [ "$1" = apt ]; then
    command sudo -n DEBIAN_FRONTEND=noninteractive "$@"
  else
    command sudo -n "$@"
  fi
}
`
	return runRepairCommand(ctx, os.Environ(), prelude+args[1], r.onOutput)
}

// Bun supplies its own environment, including BUN_INSTALL and PATH. Give
// its download pipeline the same cancellation behavior as apt and Homebrew.
type webBunRunner struct{}

func (r webBunRunner) Run(ctx context.Context, env []string, name string, args ...string) error {
	_, err := r.Output(ctx, env, name, args...)
	return err
}

func (webBunRunner) Output(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	if name != "bash" || len(args) != 2 || args[0] != "-c" {
		return nil, errors.New("unsupported installer command")
	}
	return runRepairCommand(ctx, env, args[1], nil)
}
