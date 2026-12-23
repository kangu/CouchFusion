package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/app"
	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/registry"
)

type editorResponse struct {
	Config    config.Config
	Sources   config.SourceMap
	Scope     string
	Target    string
	Revision  string
	Inherited struct {
		Config  config.Config
		Sources config.SourceMap
	}
}

func editorAPI(t *testing.T, path string) (*app.Service, func(string, string, string, int) editorResponse) {
	t.Helper()
	service, err := app.NewService(app.Dependencies{
		Registry:         &registry.Service{Store: registry.Store{Path: filepath.Join(t.TempDir(), "workspaces.json")}},
		GlobalConfigPath: path,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Shutdown(context.Background()) })
	server, cookie := newAuthenticatedAPIServer(t, service)
	return service, func(method, url, body string, status int) editorResponse {
		t.Helper()
		response := authenticatedAPIRequest(server, cookie, method, url, body)
		if strings.Contains(response.Body.String(), "fake-secret") {
			t.Fatal("credentials in configuration response")
		}
		if response.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, url, response.Code, status, response.Body)
		}
		var result struct{ Data editorResponse }
		if status == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Data.Revision == "" {
				t.Fatal("missing edit revision")
			}
		}
		return result.Data
	}
}

func TestCodingToolCheckOnlyProbesNamedLocalClients(t *testing.T) {
	calls := 0
	path := filepath.Join(t.TempDir(), "custom.yaml")
	service, err := app.NewService(app.Dependencies{
		Registry:         &registry.Service{Store: registry.Store{Path: filepath.Join(t.TempDir(), "registry.json")}},
		GlobalConfigPath: path,
		CheckCodingTool: func(ctx context.Context, provider string) model.AgentReadiness {
			calls++
			if _, ok := ctx.Deadline(); !ok {
				t.Error("unbounded connection check")
			}
			return model.AgentReadiness{Provider: provider, Status: model.AgentReady, Available: true, Version: "1.2.3"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Shutdown(context.Background()) })
	server, cookie := newAuthenticatedAPIServer(t, service)
	const url = "/api/v1/config/agent/check"
	for _, body := range []string{`{}`, `{"provider":"shell"}`, `{"provider":"off"}`, `{"provider":"codex","executable":"other"}`, `{"provider":"claude","token":"fake-secret"}`} {
		r := authenticatedAPIRequest(server, cookie, "POST", url, body)
		if r.Code != 422 || strings.Contains(r.Body.String(), "fake-secret") {
			t.Fatalf("invalid check: %d", r.Code)
		}
	}
	if calls != 0 {
		t.Fatal("invalid request launched a tool")
	}
	for _, provider := range []string{"codex", "claude"} {
		r := authenticatedAPIRequest(server, cookie, "POST", url, fmt.Sprintf(`{"provider":%q}`, provider))
		var result struct{ Data model.AgentReadiness }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || !result.Data.Available || result.Data.Provider != provider {
			t.Fatalf("probe failed: %d %q", r.Code, r.Body.String())
		}
	}
	if calls != 2 {
		t.Fatalf("probes = %d", calls)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("checking saved settings")
	}
}

func TestGlobalConfigBeforeWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, "My defaults", "global.yaml")
	_, request := editorAPI(t, "~/My defaults/global.yaml")
	const url = "/api/v1/config"
	first := request("GET", url, "", 200)
	if first.Target != path || first.Scope != "global" || first.Inherited.Config.Repos["new"].Branch != "main" || first.Sources["repos.new.branch"] != config.SourceEmbedded {
		t.Fatalf("unexpected defaults: %#v", first)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("GET created a directory")
	}
	request("PUT", url, `{"workspace":{"defaultRoot":"/ignored"}}`, 422)
	request("PUT", url, fmt.Sprintf(`{"revision":%q,"path":"elsewhere.yaml","workspace":{"defaultRoot":"/ignored"}}`, first.Revision), 422)
	second := request("PUT", url, fmt.Sprintf(`{"revision":%q,"repos":{"new":{"branch":"staging","authPrompt":false}},"prompts":{"defaultLayerSelection":[]},"workspace":{"defaultRoot":"C:\\Team Sites"}}`, first.Revision), 200)
	if second.Config.Repos["new"].Branch != "staging" || second.Sources["repos.new.authPrompt"] != config.SourceGlobal || len(second.Config.Prompts.DefaultLayerSelection) != 0 || second.Sources["repos.init.url"] != config.SourceEmbedded || second.Config.Workspace.DefaultRoot != `C:\Team Sites` {
		t.Fatal("first edit lost supplied values or their sources")
	}
	if _, err := os.Stat(filepath.Join(home, ".couchfusion", "config.yaml")); !os.IsNotExist(err) {
		t.Fatal("wrote outside launcher-selected path")
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "url:") || strings.Contains(string(data), "revision:") {
		t.Fatalf("expected sparse document, got %q, %v", data, err)
	}
	request("PUT", url, fmt.Sprintf(`{"revision":%q,"workspace":{"defaultRoot":"/stale"}}`, first.Revision), 409)
	if now, err := os.ReadFile(path); err != nil || string(now) != string(data) {
		t.Fatal("stale edit changed bytes")
	}
	reset := request("PUT", url, fmt.Sprintf(`{"revision":%q,"reset":["workspace.defaultRoot","repos.new.branch","prompts.defaultLayerSelection"]}`, second.Revision), 200)
	if reset.Config.Repos["new"].Branch != "main" || reset.Config.Workspace.DefaultRoot != "." || reset.Sources["workspace.defaultRoot"] != config.SourceEmbedded || len(reset.Config.Prompts.DefaultLayerSelection) == 0 || reset.Sources["repos.new.authPrompt"] != config.SourceGlobal {
		t.Fatalf("incorrect reset result: %#v", reset)
	}
}

func TestCodingToolIsGlobalAndOptional(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defaults.yaml")
	root := t.TempDir()
	for _, name := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	service, request := editorAPI(t, path)
	const url = "/api/v1/config"
	initial := request("GET", url, "", 200)
	if initial.Config.Agent.Provider != "off" || initial.Sources["agent.provider"] != config.SourceEmbedded {
		t.Fatal("new installations must not launch a coding tool")
	}
	for _, payload := range []string{`{"provider":"other"}`, `{"provider":"codex","executable":"other"}`, `{"provider":"claude","token":"fake-secret"}`} {
		request("PUT", url, fmt.Sprintf(`{"revision":%q,"agent":%s}`, initial.Revision, payload), 422)
	}
	updated := request("PUT", url, fmt.Sprintf(`{"revision":%q,"agent":{"provider":"claude"},"workspace":{"defaultRoot":"/Team"}}`, initial.Revision), 200)
	if updated.Config.Agent.Provider != "claude" || updated.Sources["agent.provider"] != config.SourceGlobal {
		t.Fatal("missing global provider")
	}
	entry, err := service.RegisterWorkspace(t.Context(), root, "Shop")
	if err != nil {
		t.Fatal(err)
	}
	localURL := "/api/v1/workspaces/" + entry.ID + "/config"
	if err := os.WriteFile(filepath.Join(root, config.WorkspaceConfigName), []byte("agent: {provider: codex}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	local := request("GET", localURL, "", 200)
	if local.Config.Agent.Provider != "claude" || local.Sources["agent.provider"] != config.SourceGlobal {
		t.Fatal("workspace changed the selected provider")
	}
	request("PUT", localURL, fmt.Sprintf(`{"revision":%q,"agent":{"provider":"codex"}}`, local.Revision), 422)
	request("PUT", localURL, fmt.Sprintf(`{"revision":%q,"reset":["agent.provider"]}`, local.Revision), 422)
	saved := request("PUT", url, fmt.Sprintf(`{"revision":%q,"agent":{"provider":"codex"}}`, updated.Revision), 200)
	if saved.Config.Agent.Provider != "codex" {
		t.Fatal("switch failed")
	}
	reset := request("PUT", url, fmt.Sprintf(`{"revision":%q,"reset":["agent.provider"]}`, saved.Revision), 200)
	if reset.Config.Agent.Provider != "off" || reset.Config.Workspace.DefaultRoot != "/Team" {
		t.Fatal("provider reset lost other settings")
	}
}

func TestGlobalConfigDoesNotExposeCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defaults.yaml")
	_, request := editorAPI(t, path)
	const url = "/api/v1/config"
	first := request("GET", url, "", 200)
	for _, remote := range []string{"https://user:fake-secret@repo.test/starter.git", "https://repo.test/starter.git?token=fake-secret", "ssh://git:fake-secret@repo.test/starter.git"} {
		request("PUT", url, fmt.Sprintf(`{"revision":%q,"repos":{"new":{"url":%q}}}`, first.Revision, remote), 422)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("rejected save created a file")
		}
	}
	if err := os.WriteFile(path, []byte("repos: {new: {url: 'https://user:fake-secret@repo.test/site.git'}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	request("GET", url, "", 422)
}

func TestEditorResetsUseCurrentInheritedLayer(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, folder), 0755); err != nil {
			t.Fatal(err)
		}
	}
	global := filepath.Join(t.TempDir(), "custom.yaml")
	globalData := "# Global settings\nrepos:\n  create_app: {branch: staging, extra: keep}\nother: future\n"
	if err := os.WriteFile(global, []byte(globalData), 0600); err != nil {
		t.Fatal(err)
	}
	service, request := editorAPI(t, global)
	const url = "/api/v1/config"
	start := request("GET", url, "", 200)
	request("PUT", url, fmt.Sprintf(`{"revision":%q,"repos":{"new":{"branch":"testing"}},"modules":{"search":{"description":"Site search","extends":"@layers/search"}},"prompts":{"defaultLayerSelection":["search"]}}`, start.Revision), 200)
	data, _ := os.ReadFile(global)
	for _, item := range []string{"# Global settings", "create_app:", "extra: keep", "other: future"} {
		if !strings.Contains(string(data), item) {
			t.Fatalf("lost %q in %s", item, data)
		}
	}
	entry, err := service.RegisterWorkspace(t.Context(), root, "Shop")
	if err != nil {
		t.Fatal(err)
	}
	localURL := "/api/v1/workspaces/" + entry.ID + "/config"
	path := filepath.Join(root, config.WorkspaceConfigName)
	original := "# Workspace settings\nrepos:\n  create_app: {branch: local, extra: keep}\nmodules:\n  search: {description: Local}\nprompts:\n  defaultLayerSelection: []\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	local := request("GET", localURL, "", 200)
	if local.Target != path || local.Scope != "workspace" || local.Inherited.Config.Repos["new"].Branch != "testing" || local.Inherited.Sources["repos.new.branch"] != config.SourceGlobal || local.Inherited.Sources["repos.init.branch"] != config.SourceEmbedded {
		t.Fatal("incorrect inherited layer or edit target")
	}
	request("PUT", localURL, `{"reset":["repos.new.branch"]}`, 422)
	for _, invalid := range []string{`"reset":["repos.new.extra"]`, `"reset":["repos.new.branch"],"repos":{"new":{"branch":"override"}}`, `"reset":["modules.search.description","modules.search.description"]`, `"reset":["repos.new"]`} {
		request("PUT", localURL, fmt.Sprintf(`{"revision":%q,%s}`, local.Revision, invalid), 422)
		if current, _ := os.ReadFile(path); string(current) != original {
			t.Fatal("invalid reset wrote to disk")
		}
	}
	updated := request("PUT", localURL, fmt.Sprintf(`{"revision":%q,"reset":["repos.new.branch","modules.search.description","prompts.defaultLayerSelection"],"workspace":{"defaultRoot":"/Projects here"}}`, local.Revision), 200)
	if updated.Config.Repos["new"].Branch != "testing" || updated.Sources["repos.new.branch"] != config.SourceGlobal || updated.Config.Modules["search"].Description != "Site search" || strings.Join(updated.Config.Prompts.DefaultLayerSelection, ",") != "search" || updated.Config.Workspace.DefaultRoot != "/Projects here" {
		t.Fatal("reset failed to restore inheritance")
	}
	if saved, _ := os.ReadFile(path); !strings.Contains(string(saved), "extra: keep") || strings.Contains(string(saved), "testing") || strings.Contains(string(saved), "defaultLayerSelection") || !strings.Contains(string(saved), "# Workspace settings") {
		t.Fatalf("unexpected workspace layer: %s", saved)
	}
	if current, _ := os.ReadFile(global); string(current) != string(data) {
		t.Fatal("workspace reset changed global defaults")
	}
}
