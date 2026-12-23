//go:build linux || darwin

package managed

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path/filepath"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/onboarding"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

func (s *server) registerReads() {
	s.mux.HandleFunc("GET /api/v1/services", s.services)
	s.mux.HandleFunc("GET /api/v1/services/{unit}/logs", s.serviceLogs)
	s.mux.HandleFunc("GET /api/v1/workspaces/{ws}/health", s.health)
	s.mux.HandleFunc("GET /api/v1/onboarding", s.onboarding)
	s.mux.HandleFunc("GET /api/v1/workspaces", func(w http.ResponseWriter, _ *http.Request) {
		controlapi.WriteData(w, 200, []controlapi.WorkspaceSummary{s.summary()})
	})
	s.mux.HandleFunc("GET /api/v1/workspaces/{ws}", s.workspace)
	s.mux.HandleFunc("GET "+sitePrefix, s.siteHandler(func(w http.ResponseWriter, _ *http.Request, site *config.Site) {
		controlapi.WriteData(w, 200, s.inspectSite(site.ID))
	}))
	s.mux.HandleFunc("GET "+sitePrefix+"/components", s.siteHandler(s.components))
	s.mux.HandleFunc("GET /api/v1/jobs/{id}", s.job)
	s.mux.HandleFunc("GET /api/v1/jobs/{id}/events", s.jobEvents)
}

func (s *server) checkWorkspace(w http.ResponseWriter, r *http.Request) bool {
	if r.PathValue("ws") != s.cfg.Workspace.ID {
		fail(w, "not_found", "Workspace not found.")
		return false
	}
	return true
}

type siteHandler func(http.ResponseWriter, *http.Request, *config.Site)

func (s *server) siteHandler(next siteHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.checkWorkspace(w, r) {
			return
		}
		site := s.cfg.Site(r.PathValue("site"))
		if site == nil {
			fail(w, "not_found", "Site not found.")
			return
		}
		next(w, r, site)
	}
}

func (s *server) onboarding(w http.ResponseWriter, _ *http.Request) {
	result := onboarding.State{Version: onboarding.CurrentVersion, Status: onboarding.StatusCompleted, WorkspaceID: s.cfg.Workspace.ID, UpdatedAt: time.Now().UTC()}
	if len(s.cfg.Sites) > 0 {
		result.SiteID = s.cfg.Sites[0].ID
	}
	controlapi.WriteData(w, 200, result)
}

func (s *server) summary() controlapi.WorkspaceSummary {
	cfg := s.cfg.Workspace
	root := tree{root: cfg.Root}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result := controlapi.WorkspaceSummary{ID: cfg.ID, Name: cfg.Name, Root: cfg.Root, Available: root.isDir("apps"), CreatedAt: now, LastOpenedAt: now}
	if !result.Available {
		result.Problem = "The workspace root is unavailable."
	}
	if info, err := fs.Stat(root, "."); err == nil {
		result.CreatedAt = info.ModTime().UTC().Format(time.RFC3339Nano)
	}
	return result
}

func (s *server) workspace(w http.ResponseWriter, r *http.Request) {
	if !s.checkWorkspace(w, r) {
		return
	}
	summary := s.summary()
	result := project.Workspace{ID: summary.ID, Name: summary.Name, Root: summary.Root, Available: summary.Available, Problem: summary.Problem, Sites: []project.Site{}, Layers: []project.Layer{}, Warnings: []project.Warning{}}
	// A managed workspace may contain other apps. Only configured sites are public to operators.
	for _, site := range s.cfg.Sites {
		result.Sites = append(result.Sites, s.inspectSite(site.ID))
	}
	if (tree{root: result.Root}).isDir("layers") {
		result.Layers = append(result.Layers, project.Layer{ID: "layers", Name: "layers", Root: filepath.Join(result.Root, "layers")})
	}
	controlapi.WriteData(w, 200, result)
}

func (s *server) inspectSite(id string) project.Site {
	files := s.appFiles(id)
	result := project.Site{ID: id, Name: id, Root: s.cfg.AppDir(id), PackageManager: "bun", Modules: []string{},
		Scripts: map[string]string{}, Dependencies: map[string]string{}, DevDependencies: map[string]string{},
		DependenciesInstalled: files.isDir("node_modules"), Lockfiles: []string{}, Warnings: []project.Warning{}}
	if data, err := files.read("package.json", 2<<20); err == nil {
		var pkg struct {
			Name                                   string
			Scripts, Dependencies, DevDependencies map[string]string
		}
		if json.Unmarshal(data, &pkg) == nil {
			result.PackageName = pkg.Name
			if pkg.Scripts != nil {
				result.Scripts = pkg.Scripts
			}
			if pkg.Dependencies != nil {
				result.Dependencies = pkg.Dependencies
			}
			if pkg.DevDependencies != nil {
				result.DevDependencies = pkg.DevDependencies
			}
		}
	} else {
		result.Warnings = append(result.Warnings, project.Warning{Code: "package_missing", Message: "package.json is missing."})
	}
	for _, name := range []string{"bun.lock", "bun.lockb", "package-lock.json", "pnpm-lock.yaml", "yarn.lock"} {
		if f, err := fs.Stat(files, name); err == nil && f.Mode().IsRegular() {
			result.Lockfiles = append(result.Lockfiles, name)
		}
	}
	return result
}

func (s *server) components(w http.ResponseWriter, r *http.Request, site *config.Site) {
	reg := (project.ComponentInspector{}).InspectFS(r.Context(), s.appFiles(site.ID))
	_, rebuild := s.inspectSite(site.ID).Scripts["registry:build"]
	controlapi.WriteData(w, 200, struct {
		project.ComponentRegistry
		CanRebuild bool `json:"canRebuild"`
	}{reg, rebuild})
}
