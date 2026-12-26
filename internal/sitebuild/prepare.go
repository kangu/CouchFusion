// Package sitebuild prepares the production targets of a newly cloned StarterApp.
package sitebuild

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/atomicfile"
)

// The standalone starter ships this directory itself. Carry the same policy for
// freshly cloned copies of the previous standard starter (dc3fec3).
//
//go:embed starter/build-policy
var policy embed.FS

var ErrUnsupported = errors.New("separate public and admin builds require a compatible CouchFusion starter")

const (
	directory      = "build-policy"
	importPolicy   = `import { productionBuild } from "./build-policy/module.mjs";`
	previousOutput = `    // Keep the dev server's temporary files separate from the last production build.
    $production: {
        nitro: {
            output: {
                dir: './.output/dist',
                publicDir: './.output/dist/public',
                serverDir: './.output/dist/server',
            }
        }
    }`
)

var commands = map[string]string{
	"build":          "build public",
	"build:public":   "build public",
	"build:admin":    "build admin",
	"generate":       "generate public",
	"preview":        "preview public",
	"preview:public": "preview public",
	"preview:admin":  "preview admin",
}

const runner = "node build-policy/run.mjs "

// Prepare is called before the first site edit. Never retrofit an arbitrary
// starter, silently replace custom commands or change an existing workspace.
func Prepare(site string, required bool) (bool, error) {
	manifest := filepath.Join(site, "package.json")
	data, err := os.ReadFile(manifest)
	if errors.Is(err, os.ErrNotExist) {
		return unsupported(required)
	}
	if err != nil {
		return false, err
	}
	var pkg map[string]any
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false, fmt.Errorf("failed to parse package.json: %w", err)
	}
	options, _ := pkg["couchfusion"].(map[string]any)
	scripts, _ := pkg["scripts"].(map[string]any)
	native := options["splitBuilds"] == true
	if !native && (pkg["name"] != "couchfusion-starter" || options["componentRegistry"] != true ||
		scripts["build"] != "nuxt build" || scripts["generate"] != "nuxt generate" || scripts["preview"] != "nuxt preview") {
		return unsupported(required)
	}
	configPath := filepath.Join(site, "nuxt.config.ts")
	config, err := os.ReadFile(configPath)
	if err != nil {
		return false, err
	}
	if native {
		// Native starters own their files. Reject incomplete support instead
		// of merging two versions of the build policy.
		if !bytes.Contains(config, []byte(importPolicy)) || !bytes.Contains(config, []byte("$production: productionBuild()")) {
			return false, ErrUnsupported
		}
		for name, args := range commands {
			if scripts[name] != runner+args {
				return false, ErrUnsupported
			}
		}
		if err := checkPolicy(site); err != nil {
			return false, err
		}
		return true, nil
	}
	newline := "\n"
	if bytes.Contains(config, []byte("\r\n")) {
		newline = "\r\n"
	}
	original := strings.ReplaceAll(previousOutput, "\n", newline)
	text := string(config)
	if strings.Count(text, original) != 1 || strings.Contains(text, "productionBuild") ||
		!strings.Contains(text, "// CouchFusion rewrites this list when it scaffolds a site.") {
		return unsupported(required)
	}
	for name := range commands {
		if strings.Contains(name, ":") && scripts[name] != nil || scripts["pre"+name] != nil || scripts["post"+name] != nil {
			return unsupported(required)
		}
	}
	dir := filepath.Join(site, directory)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return false, ErrUnsupported
		}
		return unsupported(required)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	ignore := filepath.Join(site, ".gitignore")
	if info, err := os.Lstat(ignore); err == nil {
		if !info.Mode().IsRegular() {
			return false, ErrUnsupported
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	ignored, err := os.ReadFile(ignore)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	// Take exclusive ownership of the new directory, without following a
	// pre-existing symlink or writing into a starter's own policy.
	if err := os.Mkdir(dir, 0o755); err != nil {
		return false, err
	}
	tree, err := fs.Sub(policy, "starter/"+directory)
	if err != nil {
		return false, err
	}
	if err := os.CopyFS(dir, tree); err != nil {
		return false, err
	}
	lines := "\n" + strings.ReplaceAll(string(ignored), "\r\n", "\n") + "\n"
	var missing []string
	for _, path := range []string{".nuxt-public", ".nuxt-admin", ".output", ".output_admin"} {
		if !strings.Contains(lines, "\n"+path+"\n") {
			missing = append(missing, path)
		}
	}
	if len(missing) != 0 {
		extra := newline + "# CouchFusion production builds" + newline + strings.Join(missing, newline) + newline
		if err := atomicfile.Write(ignore, append(ignored, extra...), 0o644); err != nil {
			return false, err
		}
	}
	updated := importPolicy + newline + strings.Replace(text, original, "    $production: productionBuild(),", 1)
	if err := atomicfile.Write(configPath, []byte(updated), 0o644); err != nil {
		return false, err
	}
	for name, args := range commands {
		scripts[name] = runner + args
	}
	options["splitBuilds"] = true
	data, err = json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return false, err
	}
	return true, atomicfile.Write(manifest, append(data, '\n'), 0o644)
}

func unsupported(required bool) (bool, error) {
	if required {
		return false, ErrUnsupported
	}
	return false, nil
}

func checkPolicy(site string) error {
	dir := filepath.Join(site, directory)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return ErrUnsupported
	}
	for _, name := range []string{"module.mjs", "public.mjs", "run.mjs", "routes.mjs", "entry.mjs", "public-boundary.ts", "public-pages.ts", "public-imagekit.ts"} {
		if info, err := os.Lstat(filepath.Join(dir, name)); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return ErrUnsupported
		}
	}
	return nil
}
