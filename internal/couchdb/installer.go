package couchdb

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type CommandRunner interface {
	Run(context.Context, string, ...string) error
	Output(context.Context, string, ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) error {
	var cmd *exec.Cmd
	if name == "bash" && len(args) == 2 && args[0] == "-lc" {
		// The package scripts contain generated secrets. Read them over a
		// pipe, preserving the original terminal for interactive CLI setup.
		script := args[1]
		args = []string{"-l", "-s"}
		cmd = exec.CommandContext(ctx, name, args...)
		cmd.ExtraFiles = []*os.File{os.Stdin}
		cmd.Stdin = strings.NewReader("{\n" + script + "\n} <&3\n")
	} else {
		cmd = exec.CommandContext(ctx, name, args...)
		cmd.Stdin = os.Stdin
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return commandError{name: name, args: args, err: err, output: string(output)}
	}
	return nil
}

func (execRunner) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.Output()
}

type commandError struct {
	name   string
	args   []string
	err    error
	output string
}

func (e commandError) Error() string {
	output := strings.TrimSpace(e.output)
	if len(output) > 4000 {
		output = output[len(output)-4000:]
	}
	if output == "" {
		return fmt.Sprintf("%s %s failed: %v", e.name, strings.Join(e.args, " "), e.err)
	}
	return fmt.Sprintf("%s %s failed: %v\n%s", e.name, strings.Join(e.args, " "), e.err, output)
}

func (e commandError) Unwrap() error {
	return e.err
}

type SystemInstaller struct {
	Runner CommandRunner
	OS     string
	// Browser setup only requests CouchDB. An optional third-party download
	// must not strand the generated login after the database has started.
	SkipPhoton bool
}

func (i SystemInstaller) Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	runner := i.Runner
	if runner == nil {
		runner = execRunner{}
	}
	goos := i.OS
	if goos == "" {
		goos = runtime.GOOS
	}
	adminUser := opts.AdminUser
	if adminUser == "" {
		adminUser = defaultAdmin
	}
	password := opts.adminPassword
	if password == "" {
		var err error
		password, err = generatePassword()
		if err != nil {
			return InstallResult{}, err
		}
	}
	auth := EncodeAdminAuth(adminUser, password)

	switch goos {
	case "darwin":
		if err := installDarwin(ctx, runner, adminUser, password); err != nil {
			return InstallResult{}, err
		}
	case "linux":
		if err := installLinux(ctx, runner, adminUser, password); err != nil {
			return InstallResult{}, err
		}
	default:
		return InstallResult{}, fmt.Errorf("managed CouchDB installation is supported on macOS and Debian/Ubuntu only (detected %s)", goos)
	}

	status, err := waitForCouchDB(ctx, DefaultURL)
	if err != nil {
		return InstallResult{}, err
	}
	if err := ensureSystemDatabases(ctx, DefaultURL, adminUser, password); err != nil {
		return InstallResult{}, err
	}
	if !i.SkipPhoton {
		if err := installPhoton(ctx, DefaultURL, adminUser, password); err != nil {
			return InstallResult{}, err
		}
	}

	return InstallResult{
		URL:           DefaultURL,
		AdminUser:     adminUser,
		AdminPassword: password,
		AdminAuth:     auth,
		Version:       status.Version,
	}, nil
}

func installDarwin(ctx context.Context, runner CommandRunner, adminUser, password string) error {
	if err := runner.Run(ctx, "bash", "-lc", buildDarwinInstallScript()); err != nil {
		return fmt.Errorf("failed to install CouchDB with Homebrew: %w", err)
	}

	if err := runner.Run(ctx, "bash", "-lc", buildDarwinConfigScript(adminUser, password)); err != nil {
		return fmt.Errorf("failed to configure CouchDB on macOS: %w", err)
	}
	return nil
}

func buildDarwinInstallScript() string {
	return progressPrelude + darwinHomebrewPrelude() + `
set -euo pipefail
ensure_homebrew
ensure_homebrew_shellenv_profiles
cf_progress brew.update
brew update
cf_progress brew.install
brew list couchdb >/dev/null 2>&1 || brew install couchdb
`
}

func buildDarwinConfigScript(adminUser, password string) string {
	return progressPrelude + fmt.Sprintf(darwinHomebrewPrelude()+`
set -euo pipefail
ensure_homebrew
ensure_homebrew_shellenv_profiles
cf_progress configure
BREW_PREFIX="$(brew --prefix)"
CONF_FILE="$BREW_PREFIX/etc/local.ini"
LOCAL_D="$BREW_PREFIX/etc/local.d"
umask 077
[[ ! -L "$CONF_FILE" && ! -L "$LOCAL_D" && ! -L "$LOCAL_D/10-single-node.ini" ]] || exit 1
mkdir -p "$LOCAL_D"
touch "$CONF_FILE"
chmod 0600 "$CONF_FILE"
tmp="$(mktemp "$CONF_FILE.XXXXXX")"
trap 'rm -f "$tmp"' EXIT
# Read the password on stdin. Keep it out of awk arguments and preserve
# unrelated settings, including similarly named keys in other sections.
awk -v user='%[1]s' '
NR == 1 { password = $0; next }
/^[[:space:]]*\[/ {
  section = $1
  print
  if (section == "[admins]") { print user " = " password; admins = 1 }
  if (section == "[couchdb]") { print "single_node = true"; couch = 1 }
  next
}
section == "[admins]" && $0 ~ ("^[[:space:]]*" user "[[:space:]]*=") { next }
section == "[couchdb]" && /^[[:space:]]*single_node[[:space:]]*=/ { next }
{ print }
END {
  if (!admins) print "[admins]\n" user " = " password
  if (!couch) print "[couchdb]\nsingle_node = true"
}' - "$CONF_FILE" >"$tmp" <<'LOGIN'
%[2]s
LOGIN
mv "$tmp" "$CONF_FILE"
cat > "$LOCAL_D/10-single-node.ini" <<'EOF'
[chttpd]
bind_address = 127.0.0.1
port = 5984

[cluster]
n = 1
EOF
chmod 0644 "$LOCAL_D/10-single-node.ini"
cf_progress start
brew services stop couchdb >/dev/null 2>&1 || true
brew services start couchdb
cf_progress verify
`, shellEscape(adminUser), shellEscape(password))
}

func darwinHomebrewPrelude() string {
	return `
ensure_homebrew() {
  if [ -x /opt/homebrew/bin/brew ]; then
    eval "$(/opt/homebrew/bin/brew shellenv)"
  elif [ -x /usr/local/bin/brew ]; then
    eval "$(/usr/local/bin/brew shellenv)"
  fi

  if ! command -v brew >/dev/null 2>&1; then
    if [ "${COUCHFUSION_WEB_INSTALL:-}" = 1 ]; then exit 1; fi
    /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
    if [ -x /opt/homebrew/bin/brew ]; then
      eval "$(/opt/homebrew/bin/brew shellenv)"
    elif [ -x /usr/local/bin/brew ]; then
      eval "$(/usr/local/bin/brew shellenv)"
    fi
  fi
}

ensure_homebrew_shellenv_profiles() {
  if [ "${COUCHFUSION_WEB_INSTALL:-}" = 1 ]; then return 0; fi
  if [ -x /opt/homebrew/bin/brew ]; then
    BREW_SHELLENV='eval "$(/opt/homebrew/bin/brew shellenv)"'
  elif [ -x /usr/local/bin/brew ]; then
    BREW_SHELLENV='eval "$(/usr/local/bin/brew shellenv)"'
  else
    return 0
  fi

  for profile in "$HOME/.zprofile" "$HOME/.zshrc" "$HOME/.bash_profile" "$HOME/.bashrc" "$HOME/.profile"; do
    mkdir -p "$(dirname "$profile")"
    touch "$profile"
    if ! grep -Fq 'brew shellenv' "$profile"; then
      printf '\n# Homebrew\n%s\n' "$BREW_SHELLENV" >> "$profile"
    fi
  done
}
`
}

func installLinux(ctx context.Context, runner CommandRunner, adminUser, password string) error {
	cookie, err := randomHex(16)
	if err != nil {
		return err
	}

	if err := runner.Run(ctx, "bash", "-lc", buildLinuxInstallScript(adminUser, password, cookie)); err != nil {
		return fmt.Errorf("failed to install CouchDB on Debian/Ubuntu: %w", err)
	}
	return nil
}

func buildLinuxInstallScript(adminUser, password, cookie string) string {
	return progressPrelude + fmt.Sprintf(`
set -euo pipefail
. /etc/os-release
if [ -z "${VERSION_CODENAME:-}" ]; then
  echo "Unsupported Linux distribution: missing VERSION_CODENAME" >&2
  exit 1
fi
apt_progress=()
if [ "${COUCHFUSION_WEB_INSTALL:-}" = 1 ]; then
  apt_progress=(-o APT::Status-Fd=1)
fi
cf_progress update
sudo -v
sudo apt update -y
cf_progress dependencies
sudo apt install -y curl apt-transport-https gnupg debconf-utils openssl "${apt_progress[@]}"
cf_progress repository
curl -fsSL https://couchdb.apache.org/repo/keys.asc | gpg --dearmor | sudo tee /usr/share/keyrings/couchdb-archive-keyring.gpg >/dev/null
echo "deb [signed-by=/usr/share/keyrings/couchdb-archive-keyring.gpg] https://apache.jfrog.io/artifactory/couchdb-deb/ ${VERSION_CODENAME} main" | sudo tee /etc/apt/sources.list.d/couchdb.list >/dev/null
cf_progress refresh
sudo apt update -y
cf_progress configure
echo "couchdb couchdb/mode select standalone" | sudo debconf-set-selections
echo "couchdb couchdb/bindaddress string 127.0.0.1" | sudo debconf-set-selections
echo "couchdb couchdb/cookie string %[3]s" | sudo debconf-set-selections
echo "couchdb couchdb/adminpass password %[2]s" | sudo debconf-set-selections
echo "couchdb couchdb/adminpass_again password %[2]s" | sudo debconf-set-selections
cf_progress packages
sudo DEBIAN_FRONTEND=noninteractive apt install -y couchdb "${apt_progress[@]}"
cf_progress start
sudo systemctl restart couchdb
cf_progress verify
`, shellEscape(adminUser), shellEscape(password), shellEscape(cookie))
}

func waitForCouchDB(ctx context.Context, baseURL string) (Status, error) {
	deadline := time.Now().Add(45 * time.Second)
	var last Status
	for time.Now().Before(deadline) {
		status, err := Probe(ctx, baseURL, nil)
		if err != nil {
			return Status{}, err
		}
		last = status
		if status.Running {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return last, errors.New("CouchDB did not become reachable at http://127.0.0.1:5984")
}

func ensureSystemDatabases(ctx context.Context, baseURL, username, password string) error {
	for _, db := range []string{"_users", "_replicator", "_global_changes"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(baseURL, "/")+"/"+db, nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(username, password)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return fmt.Errorf("failed to ensure CouchDB database %s: %w", db, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 || resp.StatusCode == http.StatusPreconditionFailed {
			continue
		}
		return fmt.Errorf("failed to ensure CouchDB database %s: HTTP %s", db, resp.Status)
	}
	return nil
}

func installPhoton(ctx context.Context, baseURL, username, password string) error {
	client := http.DefaultClient
	couch := strings.TrimRight(baseURL, "/")
	if err := putJSON(ctx, client, couch+"/photon", username, password, nil); err != nil && !strings.Contains(err.Error(), "412") {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://raw.githubusercontent.com/ermouth/couch-photon/master/photon.json", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to download Photon design document: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("failed to download Photon design document: HTTP %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if err := putJSON(ctx, client, couch+"/photon/_design/photon", username, password, body); err != nil {
		return err
	}
	if err := putJSON(ctx, client, couch+"/photon/_security", username, password, []byte(`{}`)); err != nil {
		return err
	}
	if err := putJSON(ctx, client, couch+"/_node/_local/_config/csp/attachments_enable", username, password, []byte(`"false"`)); err != nil {
		return err
	}
	if err := putJSON(ctx, client, couch+"/_node/_local/_config/chttpd_auth/same_site", username, password, []byte(`"lax"`)); err != nil {
		return err
	}
	return nil
}

func putJSON(ctx context.Context, client *http.Client, url, username, password string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(username, password)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to PUT %s: %w", url, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("failed to PUT %s: HTTP %s %s", url, resp.Status, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func generatePassword() (string, error) {
	return randomHex(24)
}

func randomHex(bytesLen int) (string, error) {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate random password: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func shellEscape(value string) string {
	return strings.ReplaceAll(value, `'`, `'\''`)
}
