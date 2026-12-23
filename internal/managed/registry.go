//go:build linux || darwin

package managed

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

type registryChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// The Nuxt watcher checks this marker to suppress duplicate full reloads while
// jobs write components. Always release it before the terminal job is visible.
func guarded(fn work) work {
	return func(t *task) (any, *controlapi.Error) {
		marker := t.s.marker(t.snapshot.SiteID)
		if err := atomicFile(marker, nil, 0640); err != nil {
			return nil, problem("filesystem", "Could not create the reload marker.")
		}
		defer os.Remove(marker)
		return fn(t)
	}
}

func idsOf(reg project.ComponentRegistry) []string {
	ids := make([]string, 0, len(reg.Components))
	for _, c := range reg.Components {
		ids = append(ids, c.ID)
	}
	return ids
}

func setDifference(after, before []string) []string {
	out := []string{}
	for _, id := range after {
		if !slices.Contains(before, id) {
			out = append(out, id)
		}
	}
	return out
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (t *task) pollRegistry(timeout time.Duration, accept func([]string) bool) []string {
	deadline := time.Now().Add(timeout)
	for t.ctx.Err() == nil {
		reg := t.s.registry(t.ctx, t.snapshot.SiteID)
		if usable(reg) {
			ids := idsOf(reg)
			if accept(ids) {
				return ids
			}
		}
		if time.Now().After(deadline) || !sleepContext(t.ctx, 100*time.Millisecond) {
			break
		}
	}
	return nil
}

func (t *task) settleRegistry() {
	quiet := t.s.registryQuiet
	files := t.s.appFiles(t.snapshot.SiteID)
	now := time.Now()
	deadline, stable := now.Add(15*time.Second), now
	var modified time.Time
	for time.Now().Before(deadline) && time.Since(stable) < quiet {
		for _, ext := range []string{".ts", ".json"} {
			if f, err := fs.Stat(files, registryBase+ext); err == nil && f.ModTime().After(modified) {
				modified = f.ModTime()
				stable = time.Now()
			}
		}
		if !sleepContext(t.ctx, min(quiet, 150*time.Millisecond)) {
			return
		}
	}
}

func (t *task) runRegistry() *controlapi.Error {
	unit := t.s.cfg.Site(t.snapshot.SiteID).RegistryUnit
	t.info("registry.rebuild", "Running "+unit+".")
	// Repository code runs only in the site's cf-registry unit.
	if err := t.s.units.once(t.ctx, unit, 150*time.Second); err != nil {
		return problem("filesystem", "The registry generator failed. Check the registry unit logs.")
	}
	return nil
}

func (t *task) waitRegistry(accept func([]string) bool) ([]string, *controlapi.Error) {
	t.info("registry.wait", "Waiting for the component registry to update.")
	timeout := time.Duration(t.s.cfg.Server.RegistryTimeoutSecs) * time.Second
	ids := t.pollRegistry(timeout, accept)
	if ids == nil && t.ctx.Err() == nil {
		t.warn("registry.fallback", "The watcher did not update in time. Running the registry generator once.")
		if p := t.runRegistry(); p != nil {
			t.warn("registry.fallback", p.Message)
		}
		ids = t.pollRegistry(3*time.Second, accept)
	}
	if ids == nil {
		return nil, problem("filesystem", "The component registry did not update.")
	}
	t.info("registry.updated", "Component registry updated.")
	t.settleRegistry()
	return ids, nil
}

func (s *server) rebuild(w http.ResponseWriter, r *http.Request, site *config.Site) {
	if !readBody(w, r, &struct{}{}, maxBody) {
		return
	}
	j, err := s.submit(site.ID, "component-registry.rebuild", "", guarded(func(t *task) (any, *controlapi.Error) {
		before := idsOf(s.registry(t.ctx, site.ID))
		if p := t.runRegistry(); p != nil {
			return nil, p
		}
		after := t.pollRegistry(5*time.Second, func([]string) bool { return true })
		if after == nil {
			return nil, problem("filesystem", "The generated component registry is not usable.")
		}
		change := registryChange{Added: setDifference(after, before), Removed: setDifference(before, after)}
		if len(change.Added)+len(change.Removed) > 0 {
			s.feed(site.ID).publish("registry.changed", change)
		}
		t.info("registry.updated", "Component registry rebuilt.")
		return map[string]int{"components": len(after)}, nil
	}))
	respond(w, 202, j, err)
}
