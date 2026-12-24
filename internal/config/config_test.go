package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yaml "gopkg.in/yaml.v3"
)

func TestLoadEffectiveUsesEmbeddedDefaultsWhenFilesAreMissing(t *testing.T) {
	root := t.TempDir()

	effective, err := LoadEffective(filepath.Join(t.TempDir(), "missing.yaml"), root)

	if err != nil {
		t.Fatalf("LoadEffective() error = %v", err)
	}
	if effective.Config.Repos["new"].Branch != "main" {
		t.Fatalf("new branch = %q", effective.Config.Repos["new"].Branch)
	}
	if effective.Sources["repos.new.branch"] != SourceEmbedded {
		t.Fatalf("source = %q", effective.Sources["repos.new.branch"])
	}
}

func TestLegacyCompleteConfigurationIncludesDefaultRuntime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFixture(t, path, `repos:
  init: {url: /tmp/layers, branch: main}
  new: {url: /tmp/app, branch: main}
  create_layer: {url: /tmp/layer, branch: main}
`)
	cfg, _, err := Load(path)
	if err != nil || cfg.Workspace.Runtime != "bun" {
		t.Fatalf("expected Bun as legacy default, got %+v, %v", cfg, err)
	}
}

func TestLoadEffectiveMergesGlobalAndWorkspaceValuesWithSources(t *testing.T) {
	base := t.TempDir()
	globalPath := filepath.Join(base, "global.yaml")
	workspaceRoot := filepath.Join(base, "workspace")
	if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfigFixture(t, globalPath, `
repos:
  new:
    branch: preview
    authPrompt: true
modules:
  content:
    description: Global content
  search:
    description: Search layer
    extends: "@layers/search"
prompts:
  defaultLayerSelection: [content, search]
`)
	writeConfigFixture(t, filepath.Join(workspaceRoot, WorkspaceConfigName), `
repos:
  new:
    branch: workspace-preview
    authPrompt: false
modules:
  content:
    description: Workspace content
prompts:
  defaultLayerSelection: []
`)

	effective, err := LoadEffective(globalPath, workspaceRoot)

	if err != nil {
		t.Fatalf("LoadEffective() error = %v", err)
	}
	newRepo := effective.Config.Repos["new"]
	if newRepo.URL == "" || newRepo.Branch != "workspace-preview" || newRepo.AuthPrompt {
		t.Fatalf("new repo = %#v", newRepo)
	}
	if effective.Config.Modules["content"].Description != "Workspace content" {
		t.Fatalf("content = %#v", effective.Config.Modules["content"])
	}
	if effective.Config.Modules["search"].Extends != "@layers/search" {
		t.Fatalf("search = %#v", effective.Config.Modules["search"])
	}
	if len(effective.Config.Prompts.DefaultLayerSelection) != 0 {
		t.Fatalf("defaults = %#v", effective.Config.Prompts.DefaultLayerSelection)
	}
	wantSources := map[string]Source{
		"repos.new.url":                 SourceEmbedded,
		"repos.new.branch":              SourceWorkspace,
		"repos.new.authPrompt":          SourceWorkspace,
		"modules.content.description":   SourceWorkspace,
		"modules.search.extends":        SourceGlobal,
		"prompts.defaultLayerSelection": SourceWorkspace,
	}
	for path, want := range wantSources {
		if got := effective.Sources[path]; got != want {
			t.Errorf("source[%q] = %q, want %q", path, got, want)
		}
	}
}

func TestLoadEffectiveRejectsUnknownDefaultModule(t *testing.T) {
	globalPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigFixture(t, globalPath, "prompts:\n  defaultLayerSelection: [missing]\n")

	_, err := LoadEffective(globalPath, t.TempDir())

	if err == nil || !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("LoadEffective() error = %v, want ErrInvalidConfig", err)
	}
}

func TestWriteGlobalRejectsInvalidConfigWithoutReplacingExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	original := []byte("existing: true\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	err := WriteGlobal(path, Config{})

	if err == nil || !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WriteGlobal() error = %v, want ErrInvalidConfig", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != string(original) {
		t.Fatalf("file changed to %q", data)
	}
}

func TestWriteGlobalPersistsValidatedConfigPrivately(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "state", "config.yaml")
	cfg, _, err := Load("")
	if err != nil {
		t.Fatal(err)
	}

	if err := WriteGlobal(path, *cfg); err != nil {
		t.Fatalf("WriteGlobal() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %o, want 600", got)
	}
	loaded, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Repos["new"].URL != cfg.Repos["new"].URL {
		t.Fatalf("loaded new repo = %#v", loaded.Repos["new"])
	}
}

func TestWriteGlobalRejectsCredentialBearingRepositoryURL(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, _, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	repo := cfg.Repos["new"]
	repo.URL = "https://user:secret@example.test/repo.git"
	cfg.Repos["new"] = repo

	err = WriteGlobal(filepath.Join(t.TempDir(), "config.yaml"), *cfg)

	if err == nil || !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WriteGlobal() error = %v, want ErrInvalidConfig", err)
	}
}

func TestWriteWorkspaceValidatesMergedConfiguration(t *testing.T) {
	root := t.TempDir()
	selection := []string{"missing"}
	override := Override{Prompts: &PromptOverride{DefaultLayerSelection: &selection}}

	err := WriteWorkspace(root, filepath.Join(t.TempDir(), "missing-global.yaml"), override)

	if err == nil || !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WriteWorkspace() error = %v, want ErrInvalidConfig", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, WorkspaceConfigName)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("workspace config stat error = %v", statErr)
	}
}

func TestWorkspaceEditPreservesOverrides(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, WorkspaceConfigName)
	global := filepath.Join(t.TempDir(), "global.yaml")
	writeConfigFixture(t, global, "repos:\n  new:\n    authPrompt: true\n    url: https://example.test/global.git\n")
	writeConfigFixture(t, path, `# Team settings
repos:
  new:
    branch: staging # Keep this pinned
    authPrompt: false
    futureOption: [one, two]
modules:
  search:
    description: Search layer
    extends: "@layers/search"
prompts:
  defaultLayerSelection: []
workspace:
  defaultRoot: /old # Local path
  editor: custom
extension:
  enabled: true
`)
	value := "/projects/new root"
	if err := WriteWorkspace(root, global, Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadEffective(global, root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Config.Workspace.DefaultRoot != value || got.Sources["workspace.defaultRoot"] != SourceWorkspace {
		t.Fatalf("default root not updated: %#v", got)
	}
	if repo := got.Config.Repos["new"]; repo.Branch != "staging" || repo.AuthPrompt || got.Sources["repos.new.url"] != SourceGlobal {
		t.Errorf("workspace branch or authentication changed: %#v", repo)
	}
	if got.Config.Modules["search"].Extends != "@layers/search" || len(got.Config.Prompts.DefaultLayerSelection) != 0 {
		t.Errorf("module configuration changed: %#v", got.Config)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, preserved := range []string{"# Team settings", "# Keep this pinned", "# Local path", "futureOption: [one, two]", "editor: custom", "enabled: true"} {
		if !strings.Contains(string(data), preserved) {
			t.Errorf("lost %q:\n%s", preserved, data)
		}
	}
	if strings.Contains(string(data), "url:") || strings.Contains(string(data), "analytics:") {
		t.Errorf("inherited settings leaked into workspace overrides:\n%s", data)
	}
}

func TestWorkspaceEditMergesNestedFieldsAndReplacesSelections(t *testing.T) {
	root := t.TempDir()
	global := filepath.Join(t.TempDir(), "missing.yaml")
	path := filepath.Join(root, WorkspaceConfigName)
	writeConfigFixture(t, path, `repos:
  new: {branch: preview, authPrompt: true}
modules:
  search: {description: Original, extends: "@layers/search"}
prompts:
  defaultLayerSelection: [content, search]
`)
	disabled, description, selection := false, "Updated", []string{"search"}
	patch := Override{
		Repos:   map[string]RepoOverride{"new": {AuthPrompt: &disabled}},
		Modules: map[string]ModuleOverride{"search": {Description: &description}},
		Prompts: &PromptOverride{DefaultLayerSelection: &selection},
	}
	if err := WriteWorkspace(root, global, patch); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted Override
	if err := yaml.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	repo, module := persisted.Repos["new"], persisted.Modules["search"]
	if repo.Branch == nil || *repo.Branch != "preview" || repo.AuthPrompt == nil || *repo.AuthPrompt {
		t.Errorf("repo fields were lost: %s", data)
	}
	if module.Extends == nil || *module.Extends != "@layers/search" || module.Description == nil || *module.Description != description {
		t.Errorf("module fields were lost: %s", data)
	}
	if persisted.Prompts == nil || persisted.Prompts.DefaultLayerSelection == nil || strings.Join(*persisted.Prompts.DefaultLayerSelection, ",") != "search" {
		t.Fatalf("selection was not replaced: %s", data)
	}
}

func TestWorkspaceEditRejectsUnsafeDocumentsWithoutReplacingThem(t *testing.T) {
	for name, original := range map[string]string{
		"malformed":          "workspace: [\n",
		"nested scalar":      "workspace: invalid\n",
		"duplicate key":      "workspace: {}\nworkspace: {}\n",
		"multiple documents": "workspace: {}\n---\nexternal: keep\n",
		"shared value":       "workspace: &paths {defaultRoot: /old}\ncopy: *paths\n",
		"inherited mapping":  "defaults: &settings {workspace: {defaultRoot: /old, editor: custom}}\n<<: *settings\n",
		"alias as key":       "customKey: &workspace foo\n*workspace: {defaultRoot: /custom, editor: tester}\nworkspace: {defaultRoot: /old}\n",
		"nested alias key":   "customKey: &defaultRoot other\nworkspace:\n  *defaultRoot: /custom\n  defaultRoot: /old\n",
		"invalid selection":  "prompts:\n  defaultLayerSelection: [missing]\n",
		"masked repo URL":    "repos:\n  new: {branch: staging}\n  create_app: {url: https://sample:secret@repo.example/dev.git}\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, WorkspaceConfigName)
			writeConfigFixture(t, path, original)
			value := "/new"
			err := WriteWorkspace(root, filepath.Join(root, "global.yaml"), Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}})
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("expected invalid configuration, got %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != original {
				t.Errorf("replaced existing document: %q, %v", data, err)
			}
		})
	}
}

func TestWorkspaceEditValidatesFullResultBeforeReplacingFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, WorkspaceConfigName)
	original := "modules:\n  search: {description: Custom}\n"
	writeConfigFixture(t, path, original)
	bad := []string{"search", "missing"}
	patch := Override{Prompts: &PromptOverride{DefaultLayerSelection: &bad}}
	if err := WriteWorkspace(root, filepath.Join(root, "global.yaml"), patch); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid update result: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("invalid update replaced existing document: %q, %v", data, err)
	}
}

func TestUnchangedWorkspaceEditDoesNotRewriteOrCreateFile(t *testing.T) {
	root := t.TempDir()
	global, path := filepath.Join(root, "global.yaml"), filepath.Join(root, WorkspaceConfigName)
	if err := WriteWorkspace(root, global, Override{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty update created a file: %v", err)
	}
	original := "# custom formatting\nrepos: {new: {branch: 'staging'}}\n"
	writeConfigFixture(t, path, original)
	if err := WriteWorkspace(root, global, Override{Workspace: &WorkspaceOverride{}}); err != nil {
		t.Fatal(err)
	}
	branch := "staging"
	if err := WriteWorkspace(root, global, Override{Repos: map[string]RepoOverride{"new": {Branch: &branch}}}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("unchanged update rewrote file: %q, %v", data, err)
	}
}

func TestConcurrentWorkspaceEdits(t *testing.T) {
	for _, reviewed := range []bool{false, true} {
		name := "merge independent legacy edits"
		if reviewed {
			name = "only the first reviewed edit commits"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			global := filepath.Join(root, "absent.yaml")
			initial, err := LoadEffective(global, root)
			if err != nil {
				t.Fatal(err)
			}
			branch, folder := "staging", "/projects"
			edits := []Override{
				{Workspace: &WorkspaceOverride{DefaultRoot: &folder}},
				{Repos: map[string]RepoOverride{"new": {Branch: &branch}}},
			}
			start := make(chan struct{})
			results := make(chan error, len(edits))
			for _, edit := range edits {
				if reviewed {
					edit.Revision = initial.Revision
				}
				go func() {
					<-start
					results <- WriteWorkspace(root, global, edit)
				}()
			}
			close(start)
			conflicts := 0
			for range edits {
				if err := <-results; errors.Is(err, ErrConfigChanged) {
					conflicts++
				} else if err != nil {
					t.Fatal(err)
				}
			}
			got, err := LoadEffective(global, root)
			if err != nil {
				t.Fatal(err)
			}
			changedBranch := got.Config.Repos["new"].Branch == branch
			changedRoot := got.Config.Workspace.DefaultRoot == folder
			if reviewed {
				if conflicts != 1 || changedBranch == changedRoot {
					t.Errorf("expected exactly one write and one conflict, got %d conflicts and %#v", conflicts, got.Config)
				}
			} else if conflicts != 0 || !changedBranch || !changedRoot {
				t.Errorf("expected both writes, got %d conflicts and %#v", conflicts, got.Config)
			}
		})
	}
}

func TestWorkspaceEditDoesNotReplaceLinkedFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "settings.yaml")
	writeConfigFixture(t, target, "repos: {new: {branch: staging}}\n")
	path := filepath.Join(root, WorkspaceConfigName)
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	value := "/new"
	if err := WriteWorkspace(root, filepath.Join(root, "global.yaml"), Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}}); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("expected unsafe file rejection, got %v", err)
	}
	if got, err := os.Readlink(path); err != nil || got != target {
		t.Errorf("link changed: %q, %v", got, err)
	}
}

func TestWorkspaceEditPreservesLegacyStarterAndCustomGlobalPath(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	global := "~/custom settings.yaml"
	writeConfigFixture(t, filepath.Join(home, "custom settings.yaml"), "repos:\n  create_app: {branch: legacy}\n")
	value := "/new"
	if err := WriteWorkspace(root, global, Override{Workspace: &WorkspaceOverride{DefaultRoot: &value}}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadEffective(global, root)
	if err != nil || got.Config.Repos["new"].Branch != "legacy" || got.Sources["repos.new.branch"] != SourceGlobal {
		t.Fatalf("legacy global branch was ignored: %#v, %v", got.Config.Repos["new"], err)
	}
	writeConfigFixture(t, filepath.Join(root, WorkspaceConfigName), "repos:\n  create_app: {branch: old}\n  new: {branch: explicit}\n")
	got, err = LoadEffective(global, root)
	if err != nil || got.Config.Repos["new"].Branch != "explicit" {
		t.Fatalf("explicit new branch lost precedence: %#v, %v", got.Config.Repos["new"], err)
	}
}

func TestWorkspaceEditOfLegacyStarterKeepsItsOtherFields(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, WorkspaceConfigName)
	global := filepath.Join(root, "absent.yaml")
	writeConfigFixture(t, path, "repos:\n  create_app: {url: https://example.test/legacy.git, branch: original}\n")
	branch := "updated"
	if err := WriteWorkspace(root, global, Override{Repos: map[string]RepoOverride{"new": {Branch: &branch}}}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadEffective(global, root)
	if err != nil || got.Config.Repos["new"].URL != "https://example.test/legacy.git" || got.Config.Repos["new"].Branch != branch {
		t.Fatalf("legacy starter overwritten: %#v, %v", got.Config.Repos["new"], err)
	}
}

func TestWorkspaceEditRejectsAmbiguousStarterChanges(t *testing.T) {
	branch := "feature"
	credentialURL := "https://sample:secret@repo.example/dev.git"
	for _, tt := range []struct {
		name     string
		existing string
		repos    map[string]RepoOverride
	}{
		{
			"both aliases", "repos: {create_app: {branch: staging, url: https://elsewhere.test/old.git}}\n",
			map[string]RepoOverride{"create_app": {}, "new": {Branch: &branch}},
		},
		{
			"masked credentials", "repos: {new: {branch: staging}}\n",
			map[string]RepoOverride{"create_app": {URL: &credentialURL}},
		},
		{
			"shadowed legacy edit", "repos: {new: {branch: staging}}\n",
			map[string]RepoOverride{"create_app": {Branch: &branch}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, WorkspaceConfigName)
			writeConfigFixture(t, path, tt.existing)
			err := WriteWorkspace(root, filepath.Join(root, "absent.yaml"), Override{Repos: tt.repos})
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("expected a rejected edit, got %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tt.existing {
				t.Errorf("ambiguous edit replaced original document, read error %v", err)
			}
		})
	}
}

func TestWorkspaceEditKeepsCommentOnlyHeaderAndExplicitEmptySelection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, WorkspaceConfigName)
	global := filepath.Join(root, "absent.yaml")
	writeConfigFixture(t, path, "# Private workspace settings")
	selection := []string{}
	if err := WriteWorkspace(root, global, Override{Prompts: &PromptOverride{DefaultLayerSelection: &selection}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "# Private workspace settings\n") {
		t.Fatalf("header lost: %q, %v", data, err)
	}
	got, err := LoadEffective(global, root)
	if err != nil || got.Config.Prompts.DefaultLayerSelection == nil || len(got.Config.Prompts.DefaultLayerSelection) != 0 {
		t.Fatalf("expected an empty array, got %#v, %v", got.Config.Prompts.DefaultLayerSelection, err)
	}
}

func writeConfigFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
