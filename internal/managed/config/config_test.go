package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPackagedServers(t *testing.T) {
	for _, host := range []string{"hetzner1", "hydra1"} {
		t.Run(host, func(t *testing.T) {
			c, err := Load(filepath.Join("..", "..", "..", "server", "packaging", host, "phase1", "server.toml"))
			if err != nil {
				t.Fatal(err)
			}
			site := c.Site("radustanciu")
			if c.Workspace.ID != host || !c.Server.UnixListeners || !c.Server.TCPListeners || site == nil || site.RegistryUnit != "cf-registry@radustanciu.service" || c.Server.ControlPort != 9180 || site.SlotPort != 9181 || c.Site("unknown") != nil {
				t.Fatal("wrong workspace or slot configuration")
			}
			if host == "hydra1" && (site.Prod == nil || site.Prod.PreviewPort != 9189 || site.Prod.ProbePath != "/" || site.Prod.KeepReleases != 5 || c.Agent.Model == "") {
				t.Fatal("missing production defaults or agent model")
			}
		})
	}
}

const demoConfig = `
[server]
state_dir="/state"
run_dir="/run/demo"
spa_dir="/web"
public_host="demo.example"
runner="process_group"
[auth]
allowed_logins=["demo@example.com"]
[workspace]
id="demo"
name="Example"
root="/workspace"
repos=["apps/demo"]
[services]
units=["cf-dev@demo.service"]
[[sites]]
id="demo"
slot_port=9181
dev_port=4401
dev_unit="cf-dev@demo.service"
agent_unit="cf-agent@demo.service"
[process_group."cf-dev@demo.service"]
argv=["bun","dev"]
cwd="/workspace/apps/demo"
[process_group."cf-dev@demo.service".env]
CUSTOM="abc"
[[git.remotes]]
repo="apps/demo"
url="https://example.com/demo.git"
credential="git-demo"
branches=["main"]
`

func loadText(t *testing.T, s string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "server.toml")
	if err := os.WriteFile(file, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	return Load(file)
}

func TestProcessGroupAndRemoteDefaults(t *testing.T) {
	c, err := loadText(t, demoConfig)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProcessGroup["cf-dev@demo.service"].Env["CUSTOM"] != "abc" || c.Remote("apps/demo").Remote != "origin" || c.Remote("other") != nil || c.Server.DevReadyTimeoutSecs != 180 || !c.Server.TCPListeners || !c.Server.UnixListeners {
		t.Fatal("unexpected defaults")
	}
	tcp, err := loadText(t, strings.Replace(strings.Replace(demoConfig, "[server]", "[server]\nunix_listeners=false", 1), `["demo@example.com"]`, `[]`, 1))
	if err != nil || tcp.Server.UnixListeners {
		t.Fatalf("explicitly disabled socket mode: %v", err)
	}
}

func TestRejectUnsafeOrAmbiguousConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"unknown option", "[server]", "[server]\nalways_allow=true"},
		{"unknown runner", "process_group", "shell"},
		{"no listener", "[server]", "[server]\nunix_listeners=false\ntcp_listeners=false"},
		{"bad host", "demo.example", "demo.example:80"},
		{"timeout", "[server]", "[server]\ndev_ready_timeout_secs=0"},
		{"missing login", "demo@example.com", ""},
		{"relative state", "/state", "state"},
		{"untrusted state", "/state", "/workspace/apps/demo/state"},
		{"serving state", "/web", "/state"},
		{"run collision", "/run/demo", "/state"},
		{"duplicate repo", `repos=["apps/demo"]`, `repos=["apps/demo","apps/demo"]`},
		{"escaping repo", "apps/demo", "apps/../demo"},
		{"unsafe workspace", "/workspace", "/"},
		{"collision", "9181", "9180"},
		{"zero dev", "4401", "0"},
		{"wrong unit", "cf-agent@demo", "cf-agent@another"},
		{"unsafe service", "cf-dev@demo.service", "../../demo.service"},
		{"unconfigured git repo", `repo="apps/demo"`, `repo="apps/other"`},
		{"embedded password", "example.com/demo.git", "user:invalid-secret@example.com/demo.git"},
		{"remote path", "https://example.com/demo.git", "file:///local"},
		{"ref", "main", "--all"},
		{"remote credential", "git-demo", "../secret"},
		{"missing agent model", "[server]", "[agent]\nmodel='-x'\n[server]"},
		{"long agent model", "[server]", "[agent]\nmodel='" + strings.Repeat("x", 65) + "'\n[server]"},
		{"duplicate ID", "slot_port=9181", "slot_port=9181\ndev_port=4402\ndev_unit='cf-dev@demo.service'\nagent_unit='cf-agent@demo.service'\n[[sites]]\nid='demo'\nslot_port=9182"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadText(t, strings.Replace(demoConfig, tc.from, tc.to, 1))
			if err == nil || strings.Contains(err.Error(), "invalid-secret") {
				t.Fatalf("expected a safe rejection, got %v", err)
			}
		})
	}
}

func TestProductionPathsAreIsolatedFromSourceAndState(t *testing.T) {
	const prod = `[sites.prod]
unit="cf-site@demo.service"
build_unit="cf-build@demo.service"
port=4501
www_dir="/www/demo"
build_dir="/build/demo"
`
	for _, bad := range []string{"/workspace/apps/demo/.cache", "/state", "/www/demo/current", "/build/../workspace/layers"} {
		cfg := strings.Replace(demoConfig, "[process_group.", strings.Replace(prod, "/build/demo", bad, 1)+"[process_group.", 1)
		if _, err := loadText(t, cfg); err == nil {
			t.Errorf("accepted overlapping path %q", bad)
		}
	}
}
