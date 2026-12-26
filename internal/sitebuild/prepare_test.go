package sitebuild

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const starterManifest = `{
  "name": "couchfusion-starter",
  "couchfusion": {"componentRegistry": true},
  "scripts": {"dev": "nuxt dev", "build": "nuxt build", "preview": "nuxt preview", "generate": "nuxt generate"}
}`

func stockStarter(t *testing.T, newline string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"package.json": starterManifest,
		".gitignore":   ".output\n.env\n",
		"nuxt.config.ts": "// CouchFusion rewrites this list when it scaffolds a site.\n" +
			"export default defineNuxtConfig({\n" + previousOutput + "\n})\n",
	}
	for name, content := range files {
		write(t, root, name, strings.ReplaceAll(content, "\n", newline))
	}
	return root
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPrepareStockThenNative(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		root := stockStarter(t, newline)
		if ok, err := Prepare(root, false); err != nil || !ok {
			t.Fatalf("stock starter: %v, %v", ok, err)
		}
		var pkg struct {
			Scripts     map[string]string
			CouchFusion map[string]bool
		}
		if err := json.Unmarshal([]byte(read(t, root, "package.json")), &pkg); err != nil {
			t.Fatal(err)
		}
		if !pkg.CouchFusion["splitBuilds"] || !pkg.CouchFusion["componentRegistry"] || pkg.Scripts["dev"] != "nuxt dev" {
			t.Fatal("lost the original settings or split build marker")
		}
		for name, args := range commands {
			if pkg.Scripts[name] != runner+args {
				t.Fatalf("incorrect %s command", name)
			}
		}
		config := read(t, root, "nuxt.config.ts")
		if !strings.HasPrefix(config, importPolicy+newline) || !strings.Contains(config, "$production: productionBuild(),"+newline) {
			t.Fatalf("config = %q", config)
		}
		ignore := read(t, root, ".gitignore")
		for _, line := range []string{".env", ".output", ".output_admin", ".nuxt-public", ".nuxt-admin"} {
			if strings.Count(ignore, line+newline) != 1 {
				t.Fatalf("unexpected ignored paths: %q", ignore)
			}
		}
		const custom = "export const publicSite = { pages: [] }"
		write(t, root, "build-policy/public.mjs", custom)
		if ok, err := Prepare(root, true); !ok || err != nil || read(t, root, "build-policy/public.mjs") != custom {
			t.Fatalf("failed to preserve native policy: %v, %v", ok, err)
		}
		if config != read(t, root, "nuxt.config.ts") || ignore != read(t, root, ".gitignore") {
			t.Fatal("native configuration was rewritten")
		}
	}
}

func TestCustomStarterIsUntouched(t *testing.T) {
	for _, change := range []string{"custom build", "lifecycle", "config", "directory", "custom name"} {
		t.Run(change, func(t *testing.T) {
			root := stockStarter(t, "\n")
			switch change {
			case "custom build":
				write(t, root, "package.json", strings.Replace(starterManifest, "nuxt build", "company build", 1))
			case "lifecycle":
				write(t, root, "package.json", strings.Replace(starterManifest, `"dev":`, `"postbuild": "deploy", "dev":`, 1))
			case "config":
				write(t, root, "nuxt.config.ts", "export default defineNuxtConfig({})")
			case "directory":
				if err := os.Mkdir(filepath.Join(root, directory), 0o755); err != nil {
					t.Fatal(err)
				}
			case "custom name":
				write(t, root, "package.json", strings.Replace(starterManifest, "couchfusion-starter", "custom", 1))
			}
			pkg, config := read(t, root, "package.json"), read(t, root, "nuxt.config.ts")
			if ok, err := Prepare(root, false); ok || err != nil {
				t.Fatalf("optional: %v, %v", ok, err)
			}
			if ok, err := Prepare(root, true); ok || !errors.Is(err, ErrUnsupported) {
				t.Fatalf("required: %v, %v", ok, err)
			}
			if pkg != read(t, root, "package.json") || config != read(t, root, "nuxt.config.ts") ||
				read(t, root, ".gitignore") != ".output\n.env\n" {
				t.Fatal("changed the custom starter")
			}
		})
	}
}

func TestIncompleteOrLinkedPolicyIsRejected(t *testing.T) {
	for _, name := range []string{".gitignore", "build-policy", "build-policy/run.mjs", "package.json", "nuxt.config.ts"} {
		t.Run(name, func(t *testing.T) {
			root := stockStarter(t, "\n")
			if name != directory && name != ".gitignore" {
				if _, err := Prepare(root, true); err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "package.json":
				write(t, root, name, strings.ReplaceAll(read(t, root, name), "build public", "build admin"))
			case "nuxt.config.ts":
				write(t, root, name, "export default defineNuxtConfig({})")
			default:
				file := filepath.Join(root, name)
				if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), file); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			if ok, err := Prepare(root, false); ok || !errors.Is(err, ErrUnsupported) {
				t.Fatalf("broken policy accepted: %v, %v", ok, err)
			}
		})
	}
}
