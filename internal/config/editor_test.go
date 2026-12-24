package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGlobalEditBoundToFileAndReview(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "global.yaml")
	initial, err := LoadEffective(path, "")
	if err != nil {
		t.Fatal(err)
	}
	branch := "stable"
	update := Override{Revision: initial.Revision, Repos: map[string]RepoOverride{"new": {Branch: &branch}}}
	if err := WriteGlobalOverride(filepath.Join(parent, "other.yaml"), update); !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("revision applied to other path: %v", err)
	}
	unlock, err := lockWorkspace(parent)
	if err != nil {
		t.Fatal(err)
	}
	err = WriteGlobalOverride(path, update)
	unlock()
	if !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("ignored active writer: %v", err)
	}
	if err := WriteGlobalOverride(path, update); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("expected private settings: %v %v", info, err)
	}
	data, _ := os.ReadFile(path)
	if err := WriteGlobalOverride(path, update); !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("accepted stale edit: %v", err)
	}
	if err := os.Symlink(path, filepath.Join(parent, "linked.yaml")); err != nil {
		t.Skip(err)
	}
	linked, err := LoadEffective(filepath.Join(parent, "linked.yaml"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteGlobalOverride(linked.Target, Override{Revision: linked.Revision, Reset: []string{"repos.new.branch"}}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("accepted linked edit: %v", err)
	}
	if now, _ := os.ReadFile(path); string(now) != string(data) {
		t.Fatal("rejected edits changed file")
	}
}

func TestRuntimePreferenceIsInheritedValidatedAndResetIndependently(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "global.yaml")
	read := func(root, want string, source Source) Effective {
		t.Helper()
		view, err := LoadEffective(path, root)
		if err != nil || string(view.Config.Workspace.Runtime) != want || view.Sources["workspace.runtime"] != source {
			t.Fatalf("runtime %q (%s), want %q (%s): %v", view.Config.Workspace.Runtime, view.Sources["workspace.runtime"], want, source, err)
		}
		return view
	}
	edit := func(view Effective, runtime string) Override {
		var result Override
		if err := json.Unmarshal([]byte(`{"workspace":{"runtime":"`+runtime+`"}}`), &result); err != nil {
			t.Fatal(err)
		}
		result.Revision = view.Revision
		return result
	}
	initial := read("", "bun", SourceEmbedded)
	for _, invalid := range []string{"", "npx", "/tmp/bun", "npm run dev"} {
		if err := WriteGlobalOverride(path, edit(initial, invalid)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("accepted runtime %q: %v", invalid, err)
		}
	}
	if err := WriteGlobalOverride(path, edit(initial, "node")); err != nil {
		t.Fatal(err)
	}
	inherited := read(dir, "node", SourceGlobal)
	if err := WriteWorkspace(dir, path, edit(inherited, "bun")); err != nil {
		t.Fatal(err)
	}
	local := read(dir, "bun", SourceWorkspace)
	if err := WriteWorkspace(dir, path, Override{Revision: local.Revision, Reset: []string{"workspace.runtime"}}); err != nil {
		t.Fatal(err)
	}
	read(dir, "node", SourceGlobal)
}

func TestEditorRejectsUnsafeEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defaults.yaml")
	const original = "# team defaults\nrepos: {new: {branch: dev}, create_app: {branch: hidden}}\nmodules: {custom: {description: Hi, plugin: keep}}\n"
	writeConfigFixture(t, path, original)
	loaded, err := LoadEffective(path, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"workspace":{"defaultRoot":"relative"}}`,
		`{"workspace":{"defaultRoot":"C:folder"}}`,
		`{"repos":{"new":{"branch":"--bad"}}}`,
		`{"repos":{"init":{"branch":"feature..broken"}}}`,
		`{"repos":{"init":{"protocol":"ftp"}}}`,
		`{"repos":{"new":{"url":"https://sample:secret@repo.test/starter"}}}`,
		`{"repos":{"new":{"url":"https://repo.test/starter?token=secret"}}}`,
		`{"repos":{"create_layer":{"url":"-x"}}}`,
		`{"repos":{"init":{"url":"ssh://git:secret@repo.test/starter"}}}`,
		`{"modules":{"../outside":{"extends":"@layers/custom"}}}`,
		`{"prompts":{"defaultLayerSelection":["content","content"]}}`,
		`{"reset":["modules.custom"]}`,
		`{"reset":["modules.custom.plugin"]}`,
		`{"reset":["modules.custom.description"],"modules":{"custom":{"description":"Changed"}}}`,
	} {
		var edit Override
		if err := json.Unmarshal([]byte(body), &edit); err != nil {
			t.Fatal(err)
		}
		edit.Revision = loaded.Revision
		if err := WriteGlobalOverride(path, edit); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("expected invalid edit for %s, got %v", body, err)
		}
		if data, _ := os.ReadFile(path); string(data) != original {
			t.Fatalf("invalid edit changed file for %s", body)
		}
	}
	if err := WriteGlobalOverride(path, Override{Revision: loaded.Revision, Reset: []string{"repos.new.branch"}}); err != nil {
		t.Fatal(err)
	}
	after, err := LoadEffective(path, "")
	if err != nil || after.Config.Repos["new"].Branch != "main" {
		t.Fatalf("reset unmasked a shadowed alias, %v", err)
	}
}

func TestEditorCustomModulesAndSSH(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defaults.yaml")
	for _, remote := range []string{"git@example.test:org/repo.git", "ssh://git@example.test:2222/org/repo.git", "file:///tmp/Local%20starter"} {
		loaded, err := LoadEffective(path, "")
		if err != nil {
			t.Fatal(err)
		}
		name := "Search"
		root := `\\fileserver\shared drive\Projects`
		if err := WriteGlobalOverride(path, Override{Revision: loaded.Revision, Repos: map[string]RepoOverride{"new": {URL: &remote}}, Modules: map[string]ModuleOverride{"search": {Description: &name}}, Workspace: &WorkspaceOverride{DefaultRoot: &root}}); err != nil {
			t.Fatal(err)
		}
		added, err := LoadEffective(path, "")
		if err != nil || added.Config.Modules["search"].Description != name || added.Config.Repos["new"].URL != remote || added.Config.Workspace.DefaultRoot != root {
			t.Fatalf("valid values not applied: %v", err)
		}
		if err := WriteGlobalOverride(path, Override{Revision: added.Revision, Reset: []string{"modules.search"}}); err != nil {
			t.Fatal(err)
		}
		removed, err := LoadEffective(path, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := removed.Config.Modules["search"]; ok {
			t.Fatal("removed module still configured")
		}
	}
}

func TestCLILoadsSparseEditorSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external.yaml")
	if _, _, err := Load(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("explicit missing file returned %v", err)
	}
	writeConfigFixture(t, path, "inherits: embedded\nrepos:\n  new: {branch: feature/editor}\nprompts:\n  defaultLayerSelection: []\nworkspace:\n  defaultRoot: /New Sites\n")
	cfg, fallback, err := Load(path)
	if err != nil || fallback || cfg.Repos["new"].Branch != "feature/editor" || cfg.Repos["new"].URL == "" || len(cfg.Prompts.DefaultLayerSelection) != 0 || cfg.Workspace.DefaultRoot != "/New Sites" {
		t.Fatalf("legacy command cannot use settings saved by the editor: %#v %v", cfg, err)
	}
}

func TestEditorGlobalInheritsEvenWithAllThreeStarters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.yaml")
	before, err := LoadEffective(path, "")
	if err != nil {
		t.Fatal(err)
	}
	branch := "release/site"
	edit := Override{Revision: before.Revision, Repos: map[string]RepoOverride{}}
	for _, name := range []string{"init", "new", "create_layer"} {
		url := "https://example.test/" + name
		edit.Repos[name] = RepoOverride{URL: &url, Branch: &branch}
	}
	if err := WriteGlobalOverride(path, edit); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil || cfg.Modules["content"].Extends == "" || len(cfg.DefaultModuleSelection()) == 0 || cfg.Repos["new"].Branch != branch {
		t.Fatalf("all starter URLs and branches masked inherited settings in CLI: %+v %v", cfg, err)
	}
	// Legacy full files are authoritative even when their catalog is empty.
	for _, catalog := range []string{"", "modules: {}\n", "modules: {team: {description: Team}}\n"} {
		writeConfigFixture(t, path, "repos:\n  init: {url: /base, branch: main}\n  new: {url: /sites, branch: main}\n  create_layer: {url: /layers, branch: main}\n"+catalog)
		cfg, _, err := Load(path)
		if err != nil || len(cfg.DefaultModuleSelection()) != 0 || cfg.Modules["content"].Extends != "" {
			t.Fatalf("legacy catalog or selection changed: %+v %v", cfg, err)
		}
	}
}

func TestCLILoaderRejectsInvalidExplicitInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.yaml")
	for _, data := range []string{
		"", "# truncated file", "reops: {init: {url: /wrong}}\n",
		"repos: {init: {url: /base, branch: main}, new: {url: /sites, branch: main}, create_layer: {url: /layers}}\n",
		"repos: {init: {url: /base, branch: main}, new: {url: /sites, branch: main}}\n",
		"repos: {new: {brnach: broken}}\n",
		"repos: {new: {protocol: file}}\n",
	} {
		writeConfigFixture(t, path, data)
		if _, _, err := Load(path); err == nil {
			t.Errorf("treated invalid explicit input %q as defaults", data)
		}
	}
}

func TestEditingUnmarkedSparseFileKeepsInheritedCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.yaml")
	for _, contents := range []string{"# existing file\nrepos:\n  new: {branch: dev}\n", "{workspace: {defaultRoot: /apps}, extra: intact}\n", "# settings\n"} {
		writeConfigFixture(t, path, contents)
		current, err := LoadEffective(path, "")
		if err != nil {
			t.Fatal(err)
		}
		branch := "main"
		change := Override{Revision: current.Revision, Repos: map[string]RepoOverride{}}
		for _, name := range []string{"init", "new", "create_layer"} {
			url := "/fixtures/" + name
			change.Repos[name] = RepoOverride{URL: &url, Branch: &branch}
		}
		if err := WriteGlobalOverride(path, change); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := Load(path)
		if err != nil || cfg.Modules["content"].Extends == "" || len(cfg.DefaultModuleSelection()) == 0 {
			t.Errorf("lost inherited defaults for %q: %v", contents, err)
		}
	}
}

func TestUnknownStoredCodingToolIsOffAndRemainsUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "web.yaml")
	writeConfigFixture(t, path, "agent: {provider: unknown-tool}\n")
	settings, err := LoadEffective(path, "")
	if err != nil || settings.Config.Agent.Provider != "off" || settings.Sources["agent.provider"] != SourceGlobal {
		t.Fatalf("unknown provider did not fail closed: %+v %v", settings.Config.Agent, err)
	}
	root := "/Sites"
	if err := WriteGlobalOverride(path, Override{Revision: settings.Revision, Workspace: &WorkspaceOverride{DefaultRoot: &root}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "unknown-tool") {
		t.Fatal("an unrelated edit changed an unknown stored provider")
	}
}
