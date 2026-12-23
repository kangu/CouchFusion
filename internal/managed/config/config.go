// Package config reads the managed server's operator-owned server.toml.
// It never consults launcher settings or files supplied by a workspace.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const DefaultFile = "/etc/couchfusion/server.toml"

type Config struct {
	Server    Server    `toml:"server"`
	Workspace Workspace `toml:"workspace"`
	Auth      struct {
		AllowedLogins []string `toml:"allowed_logins"`
	} `toml:"auth"`
	Toolchain Toolchain `toml:"toolchain"`
	Services  struct {
		Units []string `toml:"units"`
	} `toml:"services"`
	Sites        []Site               `toml:"sites"`
	ProcessGroup map[string]LocalUnit `toml:"process_group"`
	Git          struct {
		Remotes          []Remote `toml:"remotes"`
		CredentialsDir   string   `toml:"credentials_dir"`
		AllowFileRemotes bool     `toml:"allow_file_remotes"`
	} `toml:"git"`
	Agent struct {
		Model           string `toml:"model"`
		ReasoningEffort string `toml:"reasoning_effort"`
	} `toml:"agent"`
}

type Server struct {
	StateDir            string `toml:"state_dir"`
	RunDir              string `toml:"run_dir"`
	SPADir              string `toml:"spa_dir"`
	PublicHost          string `toml:"public_host"`
	ControlPort         int    `toml:"control_port"`
	Runner              string `toml:"runner"`
	UnixListeners       bool   `toml:"unix_listeners"`
	TCPListeners        bool   `toml:"tcp_listeners"`
	DevReadyTimeoutSecs int    `toml:"dev_ready_timeout_secs"`
	RegistryTimeoutSecs int    `toml:"registry_timeout_secs"`
}

type Workspace struct {
	ID    string   `toml:"id"`
	Name  string   `toml:"name"`
	Root  string   `toml:"root"`
	Repos []string `toml:"repos"`
}

type Toolchain struct {
	Bun        string `toml:"bun"`
	Git        string `toml:"git"`
	Codex      string `toml:"codex"`
	Systemctl  string `toml:"systemctl"`
	Journalctl string `toml:"journalctl"`
}

type Site struct {
	ID           string      `toml:"id"`
	SlotPort     int         `toml:"slot_port"`
	DevPort      int         `toml:"dev_port"`
	DevUnit      string      `toml:"dev_unit"`
	AgentUnit    string      `toml:"agent_unit"`
	RegistryUnit string      `toml:"registry_unit"`
	Prod         *Production `toml:"prod"`
}

type Production struct {
	Unit             string  `toml:"unit"`
	BuildUnit        string  `toml:"build_unit"`
	Port             int     `toml:"port"`
	WWWDir           string  `toml:"www_dir"`
	BuildDir         string  `toml:"build_dir"`
	KeepReleases     int     `toml:"keep_releases"`
	KeepSnapshots    int     `toml:"keep_snapshots"`
	BuildTimeoutSecs int     `toml:"build_timeout_secs"`
	MinMemoryMiB     *uint64 `toml:"min_memory_mib"`
	MinDiskGiB       *uint64 `toml:"min_disk_gib"`
	ProbePath        string  `toml:"probe_path"`
	PreviewPort      int     `toml:"preview_port"`
	PublicURL        string  `toml:"public_url"`
}

type LocalUnit struct {
	Argv         []string          `toml:"argv"`
	CWD          string            `toml:"cwd"`
	Env          map[string]string `toml:"env"`
	EnvFiles     []string          `toml:"env_files"`
	StdoutAppend string            `toml:"stdout_append"`
}

type Remote struct {
	Repo       string   `toml:"repo"`
	Remote     string   `toml:"remote"`
	URL        string   `toml:"url"`
	Credential string   `toml:"credential"`
	Branches   []string `toml:"branches"`
}

func (c *Config) Site(id string) *Site {
	for i := range c.Sites {
		if c.Sites[i].ID == id {
			return &c.Sites[i]
		}
	}
	return nil
}
func (c *Config) Remote(repo string) *Remote {
	for i := range c.Git.Remotes {
		if c.Git.Remotes[i].Repo == repo {
			return &c.Git.Remotes[i]
		}
	}
	return nil
}
func (c *Config) AppDir(site string) string { return filepath.Join(c.Workspace.Root, "apps", site) }
func (c *Config) DevEnv(site string) string {
	return filepath.Join(c.Server.RunDir, "dev", site+".env")
}
func (c *Config) Socket(port int) string {
	return filepath.Join(c.Server.RunDir, fmt.Sprintf("ts-%d.sock", port))
}

func Load(path string) (*Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	c := &Config{
		Server:    Server{ControlPort: 9180, Runner: "systemd", UnixListeners: true, TCPListeners: true, DevReadyTimeoutSecs: 180, RegistryTimeoutSecs: 15},
		Toolchain: Toolchain{Bun: "/opt/couchfusion/toolchain/bin/bun", Git: "/usr/bin/git", Codex: "/opt/couchfusion/toolchain/bin/codex", Systemctl: "/usr/bin/systemctl", Journalctl: "/usr/bin/journalctl"},
	}
	md, err := toml.NewDecoder(file).Decode(c)
	if err != nil {
		// Decoder errors can contain the value of an invalid credential.
		var parse toml.ParseError
		if errors.As(err, &parse) {
			return nil, fmt.Errorf("invalid server.toml at line %d", parse.Position.Line)
		}
		return nil, errors.New("invalid server.toml")
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return nil, fmt.Errorf("unknown server.toml option %q", keys[0].String())
	}
	if c.Services.Units == nil {
		c.Services.Units = []string{"kangu.service", "clients-kangu.service", "clients-kangu-dev.service", "mindarchy.service", "caddy.service", "couchdb.service", "email-sender.service", "cf-dev@radustanciu.service", "couchfusion.service"}
	}
	for i := range c.Sites {
		site := &c.Sites[i]
		if site.RegistryUnit == "" {
			site.RegistryUnit = "cf-registry@" + site.ID + ".service"
		}
		if p := site.Prod; p != nil {
			if p.KeepReleases == 0 {
				p.KeepReleases = 5
			}
			if p.KeepSnapshots == 0 {
				p.KeepSnapshots = 2
			}
			if p.BuildTimeoutSecs == 0 {
				p.BuildTimeoutSecs = 1200
			}
			if p.ProbePath == "" {
				p.ProbePath = "/"
			}
			if p.MinMemoryMiB == nil {
				v := uint64(1229)
				p.MinMemoryMiB = &v
			}
			if p.MinDiskGiB == nil {
				v := uint64(3)
				p.MinDiskGiB = &v
			}
		}
	}
	for i := range c.Git.Remotes {
		if c.Git.Remotes[i].Remote == "" {
			c.Git.Remotes[i].Remote = "origin"
		}
	}
	if err = c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

var (
	slug     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	service  = regexp.MustCompile(`^[a-zA-Z0-9@_:.-][a-zA-Z0-9@_:.-]{0,119}\.service$`)
	model    = regexp.MustCompile(`^[\w.:][\w.:-]{0,63}$`)
	branch   = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./-]{0,99}$`)
	hostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,251}[a-zA-Z0-9]$`)
)

func ValidSlug(id string) bool    { return slug.MatchString(id) }
func ValidModel(name string) bool { return model.MatchString(name) }
func ValidEffort(name string) bool {
	return slices.Contains([]string{"minimal", "low", "medium", "high", "xhigh"}, name)
}
func ValidBranch(name string) bool {
	if !branch.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
func absolute(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) != "/" && !strings.ContainsRune(path, 0)
}
func validTimeout(seconds int) bool { return seconds > 0 && seconds <= 86400 }

// Keep app-controlled trees, the static asset root and the controller's
// private data disjoint. A build must never snapshot the database or itself.
func (c *Config) isolatedPaths() bool {
	dirs := []string{c.Server.StateDir, c.Server.RunDir, c.Server.SPADir, c.Workspace.Root}
	for _, site := range c.Sites {
		if p := site.Prod; p != nil {
			dirs = append(dirs, p.WWWDir, p.BuildDir)
		}
	}
	for i, dir := range dirs {
		a := filepath.Clean(dir) + string(filepath.Separator)
		for _, other := range dirs[:i] {
			b := filepath.Clean(other) + string(filepath.Separator)
			if strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
				return false
			}
		}
	}
	return true
}

func (c *Config) validate() error {
	s := c.Server
	if s.Runner != "systemd" && s.Runner != "process_group" {
		return errors.New("invalid server.runner")
	}
	if !s.UnixListeners && !s.TCPListeners {
		return errors.New("no control listener enabled")
	}
	if !hostname.MatchString(s.PublicHost) || strings.Contains(s.PublicHost, "..") {
		return errors.New("invalid server.public_host")
	}
	if !validTimeout(s.DevReadyTimeoutSecs) || !validTimeout(s.RegistryTimeoutSecs) {
		return errors.New("invalid server timeout")
	}
	if s.UnixListeners && len(c.Auth.AllowedLogins) == 0 {
		return errors.New("Unix listeners require auth.allowed_logins")
	}
	for _, login := range c.Auth.AllowedLogins {
		if strings.TrimSpace(login) == "" || strings.ContainsAny(login, " ,\t\r\n") {
			return errors.New("invalid allowed login")
		}
	}
	if !ValidSlug(c.Workspace.ID) || strings.TrimSpace(c.Workspace.Name) == "" {
		return errors.New("invalid workspace ID or name")
	}
	for _, path := range []string{s.StateDir, s.RunDir, s.SPADir, c.Workspace.Root, c.Toolchain.Bun, c.Toolchain.Git, c.Toolchain.Systemctl, c.Toolchain.Journalctl, c.Toolchain.Codex} {
		if !absolute(path) {
			return errors.New("server, toolchain and workspace paths must be absolute and distinct from /")
		}
	}
	if c.Agent.Model != "" && !ValidModel(c.Agent.Model) {
		return errors.New("invalid agent.model")
	}
	if c.Agent.ReasoningEffort != "" && !ValidEffort(c.Agent.ReasoningEffort) {
		return errors.New("invalid agent.reasoning_effort")
	}
	for _, unit := range c.Services.Units {
		if strings.HasPrefix(unit, "-") || !service.MatchString(unit) {
			return errors.New("invalid service name")
		}
	}
	used := map[int]bool{}
	reserve := func(p int) bool {
		if p < 1 || p > 65535 || used[p] {
			return false
		}
		used[p] = true
		return true
	}
	if !reserve(s.ControlPort) {
		return errors.New("invalid control port")
	}
	units := map[string]bool{}
	seen := map[string]bool{}
	for _, site := range c.Sites {
		if !ValidSlug(site.ID) || seen[site.ID] {
			return errors.New("invalid or duplicate site ID")
		}
		seen[site.ID] = true
		if !reserve(site.SlotPort) || !reserve(site.DevPort) {
			return fmt.Errorf("invalid or duplicate port for %s", site.ID)
		}
		suffix := "@" + site.ID + ".service"
		if site.DevUnit != "cf-dev"+suffix || site.AgentUnit != "cf-agent"+suffix || site.RegistryUnit != "cf-registry"+suffix {
			return fmt.Errorf("unexpected unit name for %s", site.ID)
		}
		units[site.DevUnit], units[site.AgentUnit], units[site.RegistryUnit] = true, true, true
		if p := site.Prod; p != nil {
			if p.Unit != "cf-site"+suffix || p.BuildUnit != "cf-build"+suffix {
				return fmt.Errorf("unexpected production unit for %s", site.ID)
			}
			units[p.Unit], units[p.BuildUnit] = true, true
			if !reserve(p.Port) || (p.PreviewPort != 0 && !reserve(p.PreviewPort)) {
				return fmt.Errorf("invalid production ports for %s", site.ID)
			}
			if !absolute(p.WWWDir) || !absolute(p.BuildDir) || p.KeepReleases < 2 || p.KeepSnapshots < 1 || !validTimeout(p.BuildTimeoutSecs) {
				return fmt.Errorf("invalid production paths or retention for %s", site.ID)
			}
			if !strings.HasPrefix(p.ProbePath, "/") || strings.HasPrefix(p.ProbePath, "//") || strings.ContainsAny(p.ProbePath, "\r\n") {
				return errors.New("invalid production probe path")
			}
			if p.PublicURL != "" {
				u, err := url.Parse(p.PublicURL)
				if err != nil || u.Hostname() == "" || u.User != nil || len(p.PublicURL) > 200 || (u.Scheme != "https" && u.Scheme != "http") {
					return errors.New("invalid public_url")
				}
			}
		}
	}
	if !c.isolatedPaths() {
		return errors.New("server, workspace and production directories must not overlap")
	}
	for name, cmd := range c.ProcessGroup {
		if !units[name] || len(cmd.Argv) == 0 || cmd.Argv[0] == "" || !absolute(cmd.CWD) {
			return errors.New("invalid process_group command or unit")
		}
		for _, file := range cmd.EnvFiles {
			if !absolute(file) {
				return errors.New("invalid process_group environment file")
			}
		}
		if cmd.StdoutAppend != "" && !absolute(cmd.StdoutAppend) {
			return errors.New("invalid process_group output file")
		}
	}
	return c.validateGit()
}

func (c *Config) validateGit() error {
	if c.Git.CredentialsDir != "" && !absolute(c.Git.CredentialsDir) {
		return errors.New("invalid Git credential directory")
	}
	for i, repo := range c.Workspace.Repos {
		if slices.Contains(c.Workspace.Repos[:i], repo) || !filepath.IsLocal(repo) || filepath.Clean(repo) != repo || repo == "." || strings.ContainsAny(repo, "\\\r\n\x00") {
			return errors.New("invalid workspace repository path")
		}
	}
	seen := map[string]bool{}
	for _, r := range c.Git.Remotes {
		if !slices.Contains(c.Workspace.Repos, r.Repo) || seen[r.Repo] {
			return errors.New("unknown or duplicate Git repository")
		}
		seen[r.Repo] = true
		if !ValidSlug(r.Remote) || (r.Credential != "" && !ValidSlug(r.Credential)) {
			return errors.New("invalid remote or credential name")
		}
		u, err := url.Parse(r.URL)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(r.URL, " \t\r\n") {
			return errors.New("invalid Git remote URL")
		}
		https := u.Scheme == "https" && u.Hostname() != ""
		file := u.Scheme == "file" && u.Host == "" && absolute(u.Path) && c.Git.AllowFileRemotes && r.Credential == "" && c.Server.Runner == "process_group"
		if !https && !file {
			return errors.New("remote URL must use HTTPS or a local test fixture")
		}
		for _, b := range r.Branches {
			if !ValidBranch(b) {
				return errors.New("invalid push branch")
			}
		}
	}
	return nil
}
