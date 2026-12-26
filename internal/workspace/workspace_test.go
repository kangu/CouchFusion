package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/gitutil"
	"github.com/nuxt-apps/couchfusion/internal/project"
	"github.com/nuxt-apps/couchfusion/internal/sitebuild"
)

func TestSiteMetadataUsesTheActiveProductVersion(t *testing.T) {
	for _, current := range []string{"0.6.0", "0.6.0-rc.1"} {
		t.Setenv("COUCHFUSION_VERSION", current)
		if got := version(); got != current {
			t.Fatalf("site metadata version = %q, want %q", got, current)
		}
	}
}

func TestCreateSiteUsesExplicitRoot(t *testing.T) {
	root := newWorkspaceFixture(t)
	other := t.TempDir()
	t.Chdir(other)
	clone := &fakeClone{scaffoldSite: true}

	err := CreateSite(context.Background(), testWorkspaceConfig(), CreateSiteRequest{
		Root:          root,
		Name:          "alpha",
		Modules:       []string{"content"},
		DBLoginPrefix: "ns",
	}, Dependencies{Clone: clone.Clone})

	if err != nil {
		t.Fatalf("CreateSite() error = %v", err)
	}
	wantTarget := filepath.Join(root, "apps", "alpha")
	if clone.target != wantTarget {
		t.Fatalf("clone target = %q, want %q", clone.target, wantTarget)
	}
	if _, err := os.Stat(filepath.Join(wantTarget, "couchfusion.json")); err != nil {
		t.Fatalf("site metadata missing: %v", err)
	}
}

func TestCreateSiteWithOptionalAdminWorkspace(t *testing.T) {
	root := newWorkspaceFixture(t)
	effective, err := config.LoadEffective(filepath.Join(root, "global.yaml"), root)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &effective.Config
	if !slices.Contains(availableModules(cfg), "admin_workspace") || slices.Contains(cfg.DefaultModuleSelection(), "admin_workspace") {
		t.Fatal("admin_workspace should be available without being preselected")
	}

	// BaseLayers ships admin_workspace as a Nuxt layer without a package.json.
	for _, file := range []string{"admin_workspace/nuxt.config.ts", "auth/nuxt.config.ts", "auth/package.json"} {
		path := filepath.Join(root, "layers", file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	modules := []string{"admin_workspace", "auth"}
	err = CreateSite(ForBrowser(t.Context()), cfg, CreateSiteRequest{
		Root: root, Name: "studio", Modules: modules, DBLoginPrefix: "ac",
	}, Dependencies{
		Clone:                (&fakeClone{scaffoldSite: true}).Clone,
		ApplyLayerParameters: func(context.Context, string, []string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	site, err := (project.Inspector{}).Site(t.Context(), root, "studio")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(site.Modules, modules) || site.Dependencies["@my/auth"] != "file:../../layers/auth" {
		t.Fatalf("unexpected modules %v or dependencies %v", site.Modules, site.Dependencies)
	}
	if _, ok := site.Dependencies["@my/admin_workspace"]; ok {
		t.Fatal("Bun and npm cannot install a file dependency without a package.json")
	}
	for file, want := range map[string]string{
		"nuxt.config.ts":         "'../../layers/admin_workspace'",
		"docs/module_setup.json": "@layers/admin_workspace",
	} {
		data, err := os.ReadFile(filepath.Join(site.Root, file))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s missing %q: %v", file, want, err)
		}
	}
}

func TestOneStarterGeneratesIndependentSiteRuntimes(t *testing.T) {
	root := newWorkspaceFixture(t)
	cfg := testWorkspaceConfig()
	cfg.Workspace.Runtime = "node"
	clone := func(ctx context.Context, url, branch, target, protocol string, auth bool, options ...gitutil.CloneOption) error {
		if err := (&fakeClone{scaffoldSite: true}).Clone(ctx, url, branch, target, protocol, auth, options...); err != nil {
			return err
		}
		const starter = `{
			"couchfusion":{"componentRegistry":true},
			"scripts":{
				"postinstall":"nuxt prepare && jiti ../../layers/content/scripts/generate-component-registry.mjs",
				"registry:build":"jiti ../../layers/content/scripts/generate-component-registry.mjs",
				"registry:watch":"jiti ../../layers/content/scripts/watch-component-registry.mjs",
				"dev":"nuxt dev","custom":"keep me"
			}
		}`
		return os.WriteFile(filepath.Join(target, "package.json"), []byte(starter), 0644)
	}
	for _, tt := range []struct{ name, choice, runtime, tool, runner string }{
		{"default-site", "", "node", "npm", "node"},
		{"second-site", "bun", "bun", "bun", "bun run"},
	} {
		err := CreateSite(ForBrowser(t.Context()), cfg, CreateSiteRequest{
			Root: root, Name: tt.name, Modules: []string{"content"}, DBLoginPrefix: "ac", Runtime: tt.choice,
		}, Dependencies{Clone: clone})
		if err != nil {
			t.Fatal(err)
		}
		site, err := (project.Inspector{}).Site(t.Context(), root, tt.name)
		if err != nil || site.Runtime != tt.runtime || site.Scripts["custom"] != "keep me" {
			t.Fatalf("unexpected generated site %+v, %v", site, err)
		}
		if site.Scripts["postinstall"] != "nuxt prepare && "+tt.tool+" run registry:build" ||
			site.Scripts["registry:build"] != tt.runner+" ../../layers/content/scripts/generate-component-registry.mjs" ||
			site.Scripts["registry:watch"] != tt.runner+" ../../layers/content/scripts/watch-component-registry.mjs" {
			t.Fatalf("incorrect scripts: %v", site.Scripts)
		}
		command, err := (project.Catalog{}).Resolve(site, "install")
		if err != nil || command.Executable != tt.tool || tt.tool == "npm" && !reflect.DeepEqual(command.Args, []string{"install", "--install-links"}) {
			t.Fatalf("install %+v: %v", command, err)
		}
		settings, err := os.ReadFile(filepath.Join(site.Root, ".npmrc"))
		if tt.tool == "npm" && (err != nil || string(settings) != "install-links=true\n") {
			t.Fatalf("plain npm install also needs local layer dependencies: %q, %v", settings, err)
		}
		if tt.tool == "bun" && !os.IsNotExist(err) {
			t.Fatal("Bun site got npm settings")
		}
	}
	cfg.Workspace.Runtime = "bun"
	site, err := (project.Inspector{}).Site(t.Context(), root, "default-site")
	if err != nil || site.Runtime != "node" {
		t.Fatal("changing the default affected an existing site")
	}
}

func TestCreateSitePreparesProductionBuilds(t *testing.T) {
	root := newWorkspaceFixture(t)
	cfg := testWorkspaceConfig()
	cfg.Modules["lightning"] = config.ModuleConfig{}
	if err := os.Mkdir(filepath.Join(root, "layers", "email"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "layers", "email", "package.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	const layers = `{"dependencies":{"@getalby/sdk":"^8.0.3","light-bolt11-decoder":"^3.2.0","unrelated":"^1.0.0"}}`
	if err := os.WriteFile(filepath.Join(root, "layers", "package.json"), []byte(layers), 0644); err != nil {
		t.Fatal(err)
	}
	clone := func(_ context.Context, _, _, target, _ string, _ bool, _ ...gitutil.CloneOption) error {
		if err := os.Mkdir(target, 0755); err != nil {
			return err
		}
		const manifest = `{"name":"couchfusion-starter","couchfusion":{"componentRegistry":true},"scripts":{"dev":"nuxt dev","build":"nuxt build","preview":"nuxt preview","generate":"nuxt generate"}}`
		if err := os.WriteFile(filepath.Join(target, "package.json"), []byte(manifest), 0644); err != nil {
			return err
		}
		const config = `// CouchFusion rewrites this list when it scaffolds a site.
export default defineNuxtConfig({
    extends: [],
    runtimeConfig: { dbLoginPrefix: 'ns-' },
    // Keep the dev server's temporary files separate from the last production build.
    $production: {
        nitro: {
            output: {
                dir: './.output/dist',
                publicDir: './.output/dist/public',
                serverDir: './.output/dist/server',
            }
        }
    }
})`
		return os.WriteFile(filepath.Join(target, "nuxt.config.ts"), []byte(config), 0644)
	}
	for _, runtime := range []string{"node", "bun"} {
		req := CreateSiteRequest{Root: root, Name: "shop-" + runtime, Runtime: runtime, Modules: []string{"lightning"}, DBLoginPrefix: "ab", RequireSplitBuilds: true}
		if err := CreateSite(ForBrowser(t.Context()), cfg, req, Dependencies{Clone: clone}); err != nil {
			t.Fatal(err)
		}
		site, err := (project.Inspector{}).Site(t.Context(), root, req.Name)
		if err != nil || !site.SplitBuilds || site.Runtime != runtime || site.Scripts["dev"] != "nuxt dev" ||
			site.Dependencies["@my/email"] != "file:../../layers/email" || site.Dependencies["@getalby/sdk"] != "^8.0.3" ||
			site.Dependencies["light-bolt11-decoder"] != "^3.2.0" || site.Dependencies["unrelated"] != "" {
			t.Fatalf("generated site: %+v, %v", site, err)
		}
		for file, markers := range map[string][]string{
			"nuxt.config.ts":         {"$production: productionBuild()", "../../layers/lightning", "ab-"},
			"couchfusion.json":       {`"splitBuilds": true`},
			"docs/module_setup.json": {"build:public", "build:admin", "build-policy/public.mjs"},
		} {
			data, err := os.ReadFile(filepath.Join(site.Root, file))
			for _, marker := range markers {
				if err != nil || !strings.Contains(string(data), marker) {
					t.Fatalf("%s missing %s: %v", file, marker, err)
				}
			}
		}
	}
}

func TestRequiredBuildsRejectUnsupportedStarterBeforeConfiguration(t *testing.T) {
	root := newWorkspaceFixture(t)
	request := CreateSiteRequest{Root: root, Name: "shop", DBLoginPrefix: "ab", RequireSplitBuilds: true}
	err := CreateSite(ForBrowser(t.Context()), testWorkspaceConfig(), request, Dependencies{
		Clone: (&fakeClone{scaffoldSite: true}).Clone,
		ApplyLayerParameters: func(context.Context, string, []string) error {
			t.Fatal("configured a starter without the required builds")
			return nil
		},
	})
	if !errors.Is(err, sitebuild.ErrUnsupported) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSiteKeepsStarterNpmSettings(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, ".npmrc")
	if err := os.WriteFile(settings, []byte("audit=false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"dependencies":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := configureSitePackage(root, []string{"content"}, "node"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(settings); err != nil || string(got) != "audit=false\n" {
		t.Fatalf("overwrote the starter's npm settings: %q, %v", got, err)
	}
}

func TestSiteRuntimeRejectsArbitraryExecutablesBeforeClone(t *testing.T) {
	clone := &fakeClone{scaffoldSite: true}
	err := CreateSite(t.Context(), testWorkspaceConfig(), CreateSiteRequest{
		Root: newWorkspaceFixture(t), Name: "demo", DBLoginPrefix: "ns", Runtime: "npm --force",
	}, Dependencies{Clone: clone.Clone})
	if err == nil || clone.calls != 0 {
		t.Fatal("invalid runtime must be rejected before the clone")
	}
}

func TestNodeSiteRecognizesLegacyStarterWithoutAlteringCustomScripts(t *testing.T) {
	const previous = `{"scripts":{"postinstall":"nuxt prepare && bun run registry:build","registry:build":"bun run ../../layers/content/scripts/generate-component-registry.mjs","registry:watch":"bun run ../../layers/content/scripts/watch-component-registry.mjs"}}`
	for _, input := range []string{previous, `{"scripts":{"postinstall":"bun run custom","registry:build":"bun run custom"}}`} {
		var pkg map[string]any
		if err := json.Unmarshal([]byte(input), &pkg); err != nil {
			t.Fatal(err)
		}
		configureRegistryScripts(pkg, "node")
		scripts := pkg["scripts"].(map[string]any)
		if input == previous {
			for _, script := range scripts {
				if strings.Contains(script.(string), "bun") {
					t.Fatal("legacy starter required Bun on a new Node site")
				}
			}
		} else if scripts["postinstall"] != "bun run custom" || scripts["registry:build"] != "bun run custom" {
			t.Fatal("rewrote unrelated custom scripts")
		}
	}
}

func TestCreateLayerUsesExplicitRoot(t *testing.T) {
	root := newWorkspaceFixture(t)
	t.Chdir(t.TempDir())
	clone := &fakeClone{}

	err := CreateLayer(context.Background(), testWorkspaceConfig(), CreateLayerRequest{
		Root: root,
		Name: "search",
	}, Dependencies{Clone: clone.Clone})

	if err != nil {
		t.Fatalf("CreateLayer() error = %v", err)
	}
	wantTarget := filepath.Join(root, "layers", "search")
	if clone.target != wantTarget {
		t.Fatalf("clone target = %q, want %q", clone.target, wantTarget)
	}
}

func TestInitUsesExplicitRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	t.Chdir(t.TempDir())
	clone := &fakeClone{}

	err := Init(context.Background(), testWorkspaceConfig(), InitRequest{Root: root}, Dependencies{Clone: clone.Clone})

	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if clone.target != filepath.Join(root, "layers") {
		t.Fatalf("clone target = %q", clone.target)
	}
	if info, err := os.Stat(filepath.Join(root, "apps")); err != nil || !info.IsDir() {
		t.Fatalf("apps directory not created: info=%v err=%v", info, err)
	}
}

func TestPartialCreationOnlyReportedForFilesLeftByThisAttempt(t *testing.T) {
	root := newWorkspaceFixture(t)
	request := CreateSiteRequest{Root: root, Name: "studio", DBLoginPrefix: "ac"}
	for _, attempt := range []string{"no files", "new files", "already existed"} {
		sink := &recordingEventSink{}
		clone := func(_ context.Context, _, _, dir, _ string, _ bool, _ ...gitutil.CloneOption) error {
			if attempt == "new files" {
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("mine"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			return context.Canceled
		}
		err := CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone, Events: sink})
		if err == nil {
			t.Fatal("expected interrupted creation")
		}
		partial := false
		for _, event := range sink.events {
			partial = partial || event.Code == "provision.partial"
		}
		if partial != (attempt == "new files") {
			t.Fatalf("%s: %+v", attempt, sink.events)
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "apps/studio/keep")); err != nil || string(data) != "mine" {
		t.Fatal("lost partial work")
	}
}

func TestProvisioningPreservesExistingTargets(t *testing.T) {
	for _, test := range []struct {
		target string
		run    func(string, Dependencies) error
	}{
		{"layers", func(root string, deps Dependencies) error {
			return Init(t.Context(), testWorkspaceConfig(), InitRequest{Root: root}, deps)
		}},
		{"apps/alpha", func(root string, deps Dependencies) error {
			return CreateSite(t.Context(), testWorkspaceConfig(), CreateSiteRequest{Root: root, Name: "alpha", DBLoginPrefix: "ns"}, deps)
		}},
		{"layers/search", func(root string, deps Dependencies) error {
			return CreateLayer(t.Context(), testWorkspaceConfig(), CreateLayerRequest{Root: root, Name: "search"}, deps)
		}},
	} {
		t.Run(test.target, func(t *testing.T) {
			root := newWorkspaceFixture(t)
			target := filepath.Join(root, test.target)
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			clone := &fakeClone{scaffoldSite: test.target == "apps/alpha"}
			deps := Dependencies{Clone: clone.Clone}
			if err := test.run(root, deps); err != nil || clone.calls != 1 {
				t.Fatalf("empty target: clone calls = %d, error = %v", clone.calls, err)
			}
			file := filepath.Join(target, "keep.txt")
			if err := os.WriteFile(file, []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := test.run(root, deps); err == nil || clone.calls != 1 {
				t.Fatalf("retry should stop before a second clone: calls = %d, error = %v", clone.calls, err)
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
				t.Fatalf("existing content changed: data=%q err=%v", data, err)
			}
		})
	}
}

func TestCreateSitePassesCredentialsWithoutTerminalInput(t *testing.T) {
	root := newWorkspaceFixture(t)
	clone := &fakeClone{scaffoldSite: true}
	var got AuthCredentials

	err := CreateSite(context.Background(), testWorkspaceConfig(), CreateSiteRequest{
		Root:          root,
		Name:          "alpha",
		Modules:       []string{"auth"},
		DBLoginPrefix: "ns",
		Auth:          &AuthCredentials{Username: "admin", Password: "secret"},
	}, Dependencies{
		Clone: clone.Clone,
		ApplyLayerParameters: func(ctx context.Context, _ string, modules []string) error {
			credentials, ok := credentialsFromContext(ctx)
			if !ok {
				return errors.New("credentials missing from context")
			}
			got = AuthCredentials(credentials)
			if !reflect.DeepEqual(modules, []string{"auth"}) {
				t.Fatalf("modules = %#v", modules)
			}
			return nil
		},
	})

	if err != nil {
		t.Fatalf("CreateSite() error = %v", err)
	}
	if got.Username != "admin" || got.Password != "secret" {
		t.Fatalf("credentials = %#v", got)
	}
}

func TestCreateSiteRejectsInvalidHomepageBeforeClone(t *testing.T) {
	for _, request := range []CreateSiteRequest{
		{Homepage: "missing", Modules: []string{"content"}},
		{Homepage: "forma", Modules: []string{"auth"}},
	} {
		request.Root, request.Name, request.DBLoginPrefix = newWorkspaceFixture(t), "alpha", "ac"
		clone := &fakeClone{scaffoldSite: true}
		err := CreateSite(t.Context(), testWorkspaceConfig(), request, Dependencies{Clone: clone.Clone})
		if err == nil || clone.calls != 0 {
			t.Fatalf("invalid homepage %q for %v, error %v and %d clone calls", request.Homepage, request.Modules, err, clone.calls)
		}
	}
}

func TestCreateSiteRejectsInvalidDBLoginPrefixBeforeClone(t *testing.T) {
	root := newWorkspaceFixture(t)
	clone := &fakeClone{scaffoldSite: true}

	err := CreateSite(context.Background(), testWorkspaceConfig(), CreateSiteRequest{
		Root:          root,
		Name:          "alpha",
		DBLoginPrefix: "A1",
	}, Dependencies{Clone: clone.Clone})

	if err == nil {
		t.Fatal("CreateSite() error = nil, want database login prefix validation error")
	}
	if clone.calls != 0 {
		t.Fatalf("clone calls = %d, want 0", clone.calls)
	}
}

func TestCreateSiteConfiguresDBLoginPrefixAfterClone(t *testing.T) {
	root := newWorkspaceFixture(t)
	clone := &fakeClone{scaffoldSite: true}
	events := &recordingEventSink{}

	err := CreateSite(context.Background(), testWorkspaceConfig(), CreateSiteRequest{
		Root:          root,
		Name:          "alpha",
		DBLoginPrefix: "ac",
	}, Dependencies{Clone: clone.Clone, Events: events})

	if err != nil {
		t.Fatalf("CreateSite() error = %v", err)
	}
	contents, err := os.ReadFile(filepath.Join(root, "apps", "alpha", "nuxt.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), "dbLoginPrefix: 'ac-'") {
		t.Fatalf("nuxt.config.ts does not contain configured prefix:\n%s", contents)
	}
	if !events.contains(Event{Level: EventSuccess, Code: "site.config.database_prefix", Message: "Database login prefix configured"}) {
		t.Fatalf("events = %#v, want database prefix success event", events.events)
	}
}

type fakeClone struct {
	calls        int
	target       string
	scaffoldSite bool
}

func (f *fakeClone) Clone(_ context.Context, _, _, targetDir, _ string, _ bool, _ ...gitutil.CloneOption) error {
	f.calls++
	f.target = targetDir
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	if !f.scaffoldSite {
		return nil
	}
	if err := os.WriteFile(filepath.Join(targetDir, "package.json"), []byte("{\"dependencies\":{}}\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(targetDir, "nuxt.config.ts"), []byte("export default defineNuxtConfig({ extends: [], runtimeConfig: { dbLoginPrefix: 'ns-' } })\n"), 0o644)
}

type recordingEventSink struct {
	events []Event
}

func (s *recordingEventSink) Emit(event Event) {
	s.events = append(s.events, event)
}

func (s *recordingEventSink) contains(want Event) bool {
	for _, event := range s.events {
		if event == want {
			return true
		}
	}
	return false
}

func newWorkspaceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func testWorkspaceConfig() *config.Config {
	return &config.Config{
		Repos: map[string]config.RepoConfig{
			"init":         {URL: "https://example.test/layers.git", Branch: "main", Protocol: "https"},
			"new":          {URL: "https://example.test/app.git", Branch: "main", Protocol: "https"},
			"create_layer": {URL: "https://example.test/layer.git", Branch: "main", Protocol: "https"},
		},
		Modules: map[string]config.ModuleConfig{
			"auth":    {Description: "Authentication"},
			"content": {Description: "Content"},
		},
	}
}
