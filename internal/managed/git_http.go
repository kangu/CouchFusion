//go:build linux || darwin

package managed

import (
	"net/http"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

func (s *server) registerGit() {
	const base = "/api/v1/workspaces/{ws}/repos"
	s.mux.HandleFunc("GET "+base, s.repos)
	for _, op := range []string{"status", "diff", "commit", "discard", "fetch", "pull", "push"} {
		method := "POST"
		if op == "status" || op == "diff" {
			method = "GET"
		}
		s.mux.HandleFunc(method+" "+base+"/{repo}/"+op, func(w http.ResponseWriter, r *http.Request) {
			if !s.checkWorkspace(w, r) {
				return
			}
			id := r.PathValue("repo")
			if !s.allowedRepo(id) {
				fail(w, "not_found", "Repository not found.")
				return
			}
			g := s.repository(id)
			if err := g.check(r.Context()); err != nil {
				controlapi.WriteError(w, err)
				return
			}
			switch op {
			case "status", "diff":
				g.read(w, r, op)
			case "commit":
				g.commitRequest(w, r)
			case "discard":
				g.discardRequest(w, r)
			default:
				g.remoteRequest(w, r, op)
			}
		})
	}
}

func (s *server) repos(w http.ResponseWriter, r *http.Request) {
	if !s.checkWorkspace(w, r) {
		return
	}
	repos := []repoSummary{}
	for _, id := range s.cfg.Workspace.Repos {
		g := s.repository(id)
		if g.check(r.Context()) != nil {
			continue
		}
		st, err := g.status(r.Context())
		if err == nil {
			repos = append(repos, repoSummary{repoInfo: st.repoInfo, Path: g.dir, Dirty: len(st.Files)})
		}
	}
	controlapi.WriteData(w, 200, repos)
}

func (g repository) read(w http.ResponseWriter, r *http.Request, op string) {
	st, err := g.status(r.Context())
	if err != nil {
		controlapi.WriteError(w, err)
		return
	}
	if op == "status" {
		st.WorkbenchNotes = g.notes(r.Context(), st.Files)
		controlapi.WriteData(w, 200, st)
		return
	}
	file := st.find(r.URL.Query().Get("path"))
	if file == nil {
		fail(w, "not_found", "No changes for that path.")
		return
	}
	if deniedPath(file.Path) {
		fail(w, "validation", "This file cannot be shown in the workbench.")
		return
	}
	diff, err := g.diff(r.Context(), *file)
	respond(w, 200, diff, err)
}

func (g repository) discardRequest(w http.ResponseWriter, r *http.Request) {
	var selection changeSelection
	if !readBody(w, r, &selection, maxBody) {
		return
	}
	t, _, err := g.s.begin(g.scope(), "git.discard", "")
	if err != nil {
		controlapi.WriteError(w, err)
		return
	}
	err = t.execute(func(t *task) (any, *controlapi.Error) {
		if err := g.validateSelection(t.ctx, selection, true); err != nil {
			return nil, err
		}
		_, err := g.run(t.ctx, append([]string{"restore", "--worktree", "--"}, selection.Paths...)...)
		return map[string]any{}, err
	})
	respond(w, 200, t.snapshot, err)
}

func (g repository) commitRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		changeSelection
		Message string `json:"message"`
	}
	if !readBody(w, r, &req, maxBody) {
		return
	}
	message := strings.TrimSpace(req.Message)
	if message == "" || len(message) > 10000 || strings.ContainsRune(message, 0) {
		fail(w, "validation", "Enter a commit message of 1–10000 characters.")
		return
	}
	if err := g.validateSelection(r.Context(), req.changeSelection, false); err != nil {
		controlapi.WriteError(w, err)
		return
	}
	j, err := g.s.submit(g.scope(), "git.commit", "", func(t *task) (any, *controlapi.Error) { return g.commit(t, message, req.changeSelection) })
	respond(w, 202, j, err)
}

func (g repository) remoteRequest(w http.ResponseWriter, r *http.Request, op string) {
	var req pushRequest
	if op == "push" {
		if !readBody(w, r, &req, maxBody) {
			return
		}
	} else if !readBody(w, r, &struct{}{}, maxBody) {
		return
	}
	branch, err := g.validateRemote(r.Context(), op, req)
	if err != nil {
		controlapi.WriteError(w, err)
		return
	}
	j, err := g.s.submit(g.scope(), "git."+op, "", func(t *task) (any, *controlapi.Error) { return g.remoteAction(t, op, branch) })
	respond(w, 202, j, err)
}
