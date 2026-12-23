//go:build linux || darwin

package managed

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

// The managed runner cannot trust the checkout's Git settings or assume every
// changed file is tracked. Stream file contents instead of loading large assets.
type fileDigests map[string][sha256.Size]byte

func dependency(name string) bool {
	switch name {
	case "package.json", "bun.lock", "bun.lockb", "package-lock.json", "pnpm-lock.yaml", "yarn.lock":
		return true
	}
	return false
}

func componentScope(name string) bool {
	switch name {
	case ".", "app", "server", "public", "nuxt.config.ts", "nuxt.config.js", "nuxt.config.mjs", "app.config.ts", "content.config.ts", "tailwind.config.js":
		return true
	}
	first, _, _ := strings.Cut(name, "/")
	return dependency(name) || first == "app" || first == "server" || first == "public"
}

func capture(ctx context.Context, files tree, all bool) (fileDigests, error) {
	digests := make(fileDigests)
	buffer := make([]byte, 64<<10)
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.HasPrefix(name, registryBase+".") {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDir(d.Name()) || (!all && !componentScope(name)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || (!all && !componentScope(name)) {
			return nil
		}
		f, err := files.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} // concurrently removed temporary file
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		for {
			if err = ctx.Err(); err != nil {
				return err
			}
			n, err := f.Read(buffer)
			h.Write(buffer[:n])
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
		}
		digests[name] = [sha256.Size]byte(h.Sum(nil))
		return nil
	})
	return digests, err
}

type fileChanges struct {
	files, dependencies, sources []string
	components                   registryChange
	restart                      string
}

func changesBetween(before, after fileDigests) fileChanges {
	c := fileChanges{files: []string{}, components: registryChange{Added: []string{}, Removed: []string{}}}
	for name, sum := range after {
		if old, ok := before[name]; !ok || old != sum {
			c.files = append(c.files, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			c.files = append(c.files, name)
		}
	}
	slices.Sort(c.files)
	for _, name := range c.files {
		if dependency(name) {
			c.dependencies = append(c.dependencies, name)
		}
		if c.restart == "" && (strings.HasPrefix(name, "nuxt.config.") || strings.HasPrefix(name, "app/pages/") || strings.HasPrefix(name, "pages/") || strings.HasPrefix(name, "layers/") || name == "package.json" || name == "app.config.ts") {
			c.restart = name + " changed"
		}
		if !contentPath(name) {
			continue
		}
		id := kebab(strings.TrimSuffix(path.Base(name), ".vue"))
		if _, exists := after[name]; !exists {
			c.components.Removed = append(c.components.Removed, id)
		} else {
			c.sources = append(c.sources, name)
			if _, existed := before[name]; !existed {
				c.components.Added = append(c.components.Added, id)
			}
		}
	}
	return c
}

var (
	scripts   = regexp.MustCompile(`(?s)<script\b([^>]*)>(.*?)</script>`)
	unionProp = regexp.MustCompile(`(?m)^\s*([A-Za-z_][A-Za-z0-9_]*)\??\s*:\s*((?:'[^']*'|"[^"]*")(?:\s*\|\s*(?:'[^']*'|"[^"]*"))+)\s*[,;]?\s*(?://.*)?$`)
)

// Advisory metadata lint only. The content layer remains the registry authority.
func lintBuilder(source string) []string {
	var setup, plain strings.Builder
	for _, m := range scripts.FindAllStringSubmatch(source, -1) {
		if strings.Contains(m[1], "setup") {
			setup.WriteString(m[2])
		} else {
			plain.WriteString(m[2])
		}
	}
	meta := plain.String()
	var warnings []string
	for _, m := range unionProp.FindAllStringSubmatch(setup.String(), -1) {
		if pos := strings.Index(meta, m[1]); pos >= 0 && strings.Contains(meta, "builderFieldMeta") {
			window := meta[pos:min(pos+400, len(meta))]
			if strings.Contains(window, "select") && strings.Contains(window, "options") {
				continue
			}
		}
		warnings = append(warnings, fmt.Sprintf("prop \x60%s\x60 has %d options but no builderFieldMeta select entry", m[1], 1+strings.Count(m[2], "|")))
	}
	return warnings
}

func (t *task) validateChanges(c fileChanges, result map[string]any, component bool) *controlapi.Error {
	site := t.snapshot.SiteID
	if len(c.dependencies) > 0 {
		t.warn("policy.dependency_change", "Review changes to "+strings.Join(c.dependencies, ", ")+". The files have been left in place.")
		return problem("validation", "The agent changed package.json or a lockfile.")
	}
	change := c.components
	if component {
		if len(change.Added) == 0 {
			return problem("validation", "The agent did not create a new content component.")
		}
		result["componentId"] = change.Added[0]
	} else {
		result["addedComponents"] = change.Added
	}
	lint := []string{}
	for _, name := range c.sources {
		data, err := t.s.appFiles(site).read(name, maxComponentBytes)
		if err != nil {
			return problem("filesystem", "Could not read the edited component.")
		}
		for _, warning := range lintBuilder(string(data)) {
			text := name + ": " + warning
			t.warn("lint.builder_field_meta", text)
			lint = append(lint, text)
		}
	}
	result["lint"] = lint
	if c.restart != "" {
		t.s.dev[site].needsRestart(c.restart)
		result["needsRestart"] = map[string]string{"reason": c.restart}
	}
	if len(c.sources)+len(change.Removed) == 0 {
		return nil
	}
	_, p := t.waitRegistry(func(ids []string) bool {
		for _, id := range change.Added {
			if !slices.Contains(ids, id) {
				return false
			}
		}
		for _, id := range change.Removed {
			if slices.Contains(ids, id) {
				return false
			}
		}
		return true
	})
	if p != nil {
		return p
	}
	if len(change.Added)+len(change.Removed) > 0 {
		t.s.feed(site).publish("registry.changed", change)
	}
	if component {
		t.info("component.generated", "Created "+change.Added[0]+".")
	}
	return nil
}
