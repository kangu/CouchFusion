package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/gitutil"
	"github.com/nuxt-apps/couchfusion/internal/workspace"
)

func linkForProvisioning(t *testing.T, dest, link string) {
	t.Helper()
	if err := os.Symlink(dest, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func provisioningRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestWebProvisioningRejectsLinkedDestinations(t *testing.T) {
	for _, path := range []string{"init/apps", "init/layers", "apps", "apps/shop", "layers", "layers/shared"} {
		t.Run(path, func(t *testing.T) {
			root, outside := provisioningRoot(t), t.TempDir()
			link := filepath.Join(root, strings.TrimPrefix(path, "init/"))
			if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			linkForProvisioning(t, outside, link)
			called := false
			deps := workspace.Dependencies{Clone: func(_ context.Context, _, _, _, _ string, _ bool, _ ...gitutil.CloneOption) error {
				called = true
				return context.Canceled
			}}
			ctx := provisioningContext(t.Context(), "browser")
			var err error
			switch {
			case strings.HasPrefix(path, "init/"):
				err = workspace.Init(ctx, &config.Config{}, workspace.InitRequest{Root: root}, deps)
			case strings.HasPrefix(path, "apps"):
				err = workspace.CreateSite(ctx, &config.Config{}, workspace.CreateSiteRequest{Root: root, Name: "shop", DBLoginPrefix: "db"}, deps)
			default:
				err = workspace.CreateLayer(ctx, &config.Config{}, workspace.CreateLayerRequest{Root: root, Name: "shared"}, deps)
			}
			if err == nil || called {
				t.Errorf("linked destination reached clone: %v, error %v", called, err)
			}
			// Existing terminal workflows may intentionally use linked workspace directories.
			if path == "layers" {
				_ = workspace.CreateLayer(provisioningContext(t.Context(), CLISessionID), &config.Config{}, workspace.CreateLayerRequest{Root: root, Name: "shared"}, deps)
				if !called {
					t.Error("legacy layer invocation changed")
				}
			}
		})
	}
}

func TestWebStarterLinksStopBeforeAnyEdits(t *testing.T) {
	for _, path := range []string{"package.json", "nuxt.config.ts", ".env", "couchfusion.json", "docs", "docs/module_setup.json"} {
		t.Run(path, func(t *testing.T) {
			root, outside := provisioningRoot(t), t.TempDir()
			target := filepath.Join(root, "apps", "shop")
			const manifest = "{\"dependencies\":{}}\n"
			const nuxt = "export default defineNuxtConfig({ extends: [], runtimeConfig: { dbLoginPrefix: 'ns-' } })\n"
			sentinel, before := filepath.Join(outside, "module_setup.json"), "preserve this file"
			if path == "package.json" {
				before = manifest
			} else if path == "nuxt.config.ts" {
				before = nuxt
			}
			write := func(name, contents string) {
				t.Helper()
				if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(sentinel, before)
			clone := func(_ context.Context, _, _, dir, _ string, _ bool, _ ...gitutil.CloneOption) error {
				if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
					t.Fatal(err)
				}
				write(filepath.Join(dir, ".git/marker"), "original")
				for name, contents := range map[string]string{"package.json": manifest, "nuxt.config.ts": nuxt} {
					if name != path {
						write(filepath.Join(dir, name), contents)
					}
				}
				if path == "docs" {
					linkForProvisioning(t, outside, filepath.Join(dir, path))
				} else {
					link := filepath.Join(dir, path)
					if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
						t.Fatal(err)
					}
					linkForProvisioning(t, sentinel, link)
				}
				return nil
			}
			cfg := &config.Config{Modules: map[string]config.ModuleConfig{"content": {}}}
			request := workspace.CreateSiteRequest{Root: root, Name: "shop", Modules: []string{"content"}, DBLoginPrefix: "ac"}
			err := workspace.CreateSite(provisioningContext(t.Context(), "browser"), cfg, request, workspace.Dependencies{Clone: clone})
			if err == nil {
				t.Error("accepted a link at a generated path")
			} else if msg := provisioningError(err, "browser", "failed", "busy").Error(); !strings.Contains(msg, "link") {
				t.Errorf("no guidance for linked files: %v", msg)
			}
			for file, expected := range map[string]string{
				sentinel: before, filepath.Join(target, ".git/marker"): "original",
				filepath.Join(target, "package.json"): manifest, filepath.Join(target, "nuxt.config.ts"): nuxt,
			} {
				if data, err := os.ReadFile(file); err != nil || string(data) != expected {
					t.Errorf("unexpected write to %s", file)
				}
			}
		})
	}
}
