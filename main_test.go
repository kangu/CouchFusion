package main

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/app"
	"github.com/nuxt-apps/couchfusion/internal/cli"
	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/couchdb"
	"github.com/nuxt-apps/couchfusion/internal/onboarding"
)

func TestLegacyPreflightHonorsNodeWithoutInstallingBun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell fixtures")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for name, version := range map[string]string{"node": "v22.14.0", "npm": "10.8.2"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho "+version+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensureSiteRuntime(t.Context(), "node", false); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspacePreflightUsesTheWorkspaceRuntimeForSitesAndLayers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell fixtures")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	for _, root := range []string{"apps", "layers"} {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for file, data := range map[string]string{
		"git":                      "#!/bin/sh\necho 'git version 2.45.0'\n",
		"node":                     "#!/bin/sh\necho v18.0.0\n",
		config.WorkspaceConfigName: "workspace:\n  runtime: node\n",
	} {
		if err := os.WriteFile(file, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Stop at the deliberately incompatible Node version, before any setup.
	for _, run := range []func(context.Context, *app.Service, []string) error{runNew, runCreateLayer} {
		if err := run(t.Context(), nil, []string{"--name", "example"}); err == nil || !strings.Contains(err.Error(), "Node.js preflight failed") {
			t.Fatalf("ignored the workspace runtime: %v", err)
		}
	}
}

func TestNewUIServiceUsesSavedToolWithoutRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home)
	service, err := newUIService(filepath.Join(home, "custom", "settings.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	settings, err := service.GlobalConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"off", "codex", "claude", "off"} {
		if settings.Config.Agent.Provider != provider {
			settings, err = service.WriteGlobalConfig(t.Context(), config.Override{Revision: settings.Revision, Agent: &config.AgentOverride{Provider: &provider}})
			if err != nil {
				t.Fatal(err)
			}
		}
		status, _ := service.Health(t.Context(), "")
		if status.Agent.Provider != provider || status.Agent.Available {
			t.Fatalf("expected %s, got %#v", provider, status.Agent)
		}
		if provider == "off" && status.Agent.Status != model.AgentDisabled {
			t.Fatal("unconfigured client launched")
		}
		if provider != "off" && status.Agent.Status != model.AgentMissing {
			t.Fatalf("installation check skipped: %#v", status.Agent)
		}
	}
}

func TestPreSettingsJourneyKeepsCodexUntilDisconnected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store, err := onboarding.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(t.Context(), onboarding.State{Version: 1, Status: onboarding.StatusActive, WorkspaceID: "existing"}); err != nil {
		t.Fatal(err)
	}
	service, err := newUIService("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	settings, err := service.GlobalConfig(t.Context())
	if err != nil || settings.Config.Agent.Provider != "codex" {
		t.Fatal("existing journey lost Codex")
	}
	off := "off"
	saved, err := service.WriteGlobalConfig(t.Context(), config.Override{Revision: settings.Revision, Agent: &config.AgentOverride{Provider: &off}})
	if err != nil || saved.Config.Agent.Provider != "off" {
		t.Fatal("existing journey cannot disconnect")
	}
}

func TestCodingToolDefaultSurvivesJourneyChangesAndRestart(t *testing.T) {
	for _, test := range []struct {
		name   string
		before onboarding.State
		action onboarding.Action
		want   string
	}{
		{"new client selecting workspace directly", onboarding.DefaultState(), onboarding.Action{Type: onboarding.ActionSelectWorkspace, ResourceID: "one"}, "off"},
		{"legacy client restarting setup", onboarding.State{Version: 1, Status: onboarding.StatusCompleted, WorkspaceID: "existing"}, onboarding.Action{Type: onboarding.ActionReset}, "codex"},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			store, err := onboarding.DefaultStore()
			if err != nil {
				t.Fatal(err)
			}
			next, err := onboarding.Apply(test.before, test.action, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Save(t.Context(), next); err != nil {
				t.Fatal(err)
			}
			service, err := newUIService("")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
			cfg, err := service.GlobalConfig(t.Context())
			if err != nil || cfg.Config.Agent.Provider != test.want {
				t.Fatalf("journey changed coding tool, got %q want %q (%v)", cfg.Config.Agent.Provider, test.want, err)
			}
		})
	}
}

func TestNewUIServiceMaterializesAgentSkillWithoutStartingCodex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	service, err := newUIService("")
	if err != nil {
		t.Fatalf("newUIService() error = %v", err)
	}
	_ = service.Shutdown(context.Background())
	matches, err := filepath.Glob(filepath.Join(home, ".couchfusion", "agent", "skills", "*", "couchfusion-component-builder", "SKILL.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("materialized skills = %#v, error = %v", matches, err)
	}
}

func TestSiteLoginNeverBecomesAGlobalControlLoginOnRestart(t *testing.T) {
	t.Setenv("COUCHDB_ADMIN_AUTH", "")
	for _, expired := range []bool{false, true} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("PATH", home)
		var attempts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, password, _ := r.BasicAuth()
			if password == "site-only" {
				attempts.Add(1)
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer server.Close()
		cfg := filepath.Join(home, "config.yaml")
		if err := os.WriteFile(cfg, []byte("agent: {provider: codex}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(home, "workspace")
		site := filepath.Join(root, "apps", "shop")
		for _, dir := range []string{site, filepath.Join(root, "layers")} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(site, "package.json"), []byte(`{"name":"shop"}`), 0600); err != nil {
			t.Fatal(err)
		}
		siteEnv := couchdb.Store{Path: filepath.Join(site, ".env")}
		if err := siteEnv.Save(couchdb.Credentials{URL: server.URL, AdminAuth: couchdb.EncodeAdminAuth("local", "site-only")}); err != nil {
			t.Fatal(err)
		}
		global, err := couchdb.DefaultStore()
		if err != nil {
			t.Fatal(err)
		}
		if expired {
			if err := global.Save(couchdb.Credentials{URL: server.URL, AdminAuth: couchdb.EncodeAdminAuth("local", "expired")}); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := os.ReadFile(global.Path)
		initial, err := newUIService(cfg)
		if err != nil {
			t.Fatal(err)
		}
		entry, err := initial.RegisterWorkspace(t.Context(), root, "Sample")
		if err != nil {
			t.Fatal(err)
		}
		_ = initial.Shutdown(t.Context())
		for range 2 {
			service, err := newUIService(cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, err = service.AgentConversationList(t.Context(), entry.ID, "shop")
			_ = service.Shutdown(t.Context())
			if err != nil {
				t.Fatal(err)
			}
		}
		after, _ := os.ReadFile(global.Path)
		if string(before) != string(after) || attempts.Load() != 0 {
			t.Errorf("used site credentials implicitly on restart (expired=%v)", expired)
		}
	}
}

func TestOnlyLegacyWorkflowsConstructTheLegacyService(t *testing.T) {
	calls := 0
	failure := errors.New("legacy service")
	commands := launcherCommands(cli.IO{}, func(string) (*app.Service, error) {
		calls++
		return nil, failure
	})
	for _, args := range [][]string{nil, {"ui", "--bad"}, {"version"}, {"-v"}, {"--version"}, {"unknown"}} {
		_ = cli.Run(t.Context(), args, cli.IO{}, commands)
	}
	if calls != 0 {
		t.Fatalf("unexpected legacy services: %d", calls)
	}
	for _, name := range []string{"init", "new", "create_layer"} {
		if err := cli.Run(t.Context(), []string{name}, cli.IO{}, commands); !errors.Is(err, failure) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if calls != 3 {
		t.Fatalf("expected 3 legacy services, got %d", calls)
	}
}

func TestWorkflowFlagErrorsReturnWithoutExiting(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func() error
	}{
		{name: "init", run: func() error { return runInit(context.Background(), nil, []string{"--unknown"}) }},
		{name: "new", run: func() error { return runNew(context.Background(), nil, []string{"--unknown"}) }},
		{name: "create layer", run: func() error { return runCreateLayer(context.Background(), nil, []string{"--unknown"}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.run(); err == nil {
				t.Fatal("expected flag parsing error")
			}
		})
	}
}

func TestAddYesFlagsAcceptsLongAndShortForms(t *testing.T) {
	for _, args := range [][]string{{"--yes"}, {"-y"}} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		yes := addYesFlags(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatalf("Parse(%v) error = %v", args, err)
		}
		if !*yes {
			t.Fatalf("yes flag for args %v = false, want true", args)
		}
	}
}

func TestWaitForEnterReturnsAfterNewline(t *testing.T) {
	original := os.Stdin
	defer func() { os.Stdin = original }()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	os.Stdin = reader

	if _, err := writer.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	if err := waitForEnter(""); err != nil {
		t.Fatalf("waitForEnter() error = %v", err)
	}
}

func TestFormatCouchDBInstallDetailsIncludesPhotonURL(t *testing.T) {
	output := formatCouchDBInstallDetails(couchdb.Result{
		AdminUser:     "admin",
		AdminPassword: "secret",
		StorePath:     "/tmp/couchdb.env",
	})

	if !strings.Contains(output, "CouchDB admin credentials") {
		t.Fatalf("output missing credentials heading:\n%s", output)
	}
	if !strings.Contains(output, "Photon UI") {
		t.Fatalf("output missing Photon section:\n%s", output)
	}
	if !strings.Contains(output, "http://localhost:5984/photon/_design/photon/index.html") {
		t.Fatalf("output missing Photon URL:\n%s", output)
	}
}
