//go:build linux || darwin

package managed

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
	"github.com/nuxt-apps/couchfusion/internal/project"
)

type trashEntry struct {
	TrashID     string `json:"trashId"`
	ComponentID string `json:"componentId"`
	Source      string `json:"source"`
	SHA256      string `json:"sha256"`
	Git         string `json:"git"`
	DeletedAt   string `json:"deletedAt"`
	Restorable  bool   `json:"restorable"`
	Problem     string `json:"problem,omitempty"`
}

func (s *server) deleteComponent(w http.ResponseWriter, r *http.Request, site *config.Site) {
	var req struct {
		ExpectedSHA256   string `json:"expectedSha256"`
		AcknowledgeUsage bool   `json:"acknowledgeUsage"`
	}
	if !readBody(w, r, &req, maxBody) {
		return
	}
	use, p := s.usage(r.Context(), site, r.PathValue("cid"))
	if p != nil {
		controlapi.WriteError(w, p)
		return
	}
	if req.ExpectedSHA256 != use.SHA256 {
		controlapi.WriteError(w, &controlapi.Error{Code: "conflict", Message: "The component has changed.", Fields: map[string]any{"sha256": use.SHA256}})
		return
	}
	if !req.AcknowledgeUsage && (len(use.Pages)+len(use.CodeReferences) > 0 || use.PageScan != "ok") {
		controlapi.WriteError(w, &controlapi.Error{Code: "conflict", Message: "The component is in use or its usage could not be checked. Acknowledge to continue.", Fields: map[string]any{"pages": use.Pages, "codeReferences": use.CodeReferences, "pageScan": use.PageScan}})
		return
	}
	j, p := s.submit(site.ID, "component.delete", "", guarded(func(t *task) (any, *controlapi.Error) {
		return s.moveToTrash(t, use)
	}))
	respond(w, 202, j, p)
}

func (s *server) moveToTrash(t *task, use componentUsage) (any, *controlapi.Error) {
	id, site := t.snapshot.ID, t.snapshot.SiteID
	source, b, p := s.resolve(t.ctx, site, use.ComponentID)
	if p != nil {
		return nil, p
	}
	if source != use.Source || fileHash(b) != use.SHA256 {
		return nil, problem("conflict", "The component changed since it was reviewed.")
	}
	t.info("component.resolve", "Verified "+source+".")
	root := filepath.Join(s.cfg.Server.StateDir, "trash", id)
	target := filepath.Join(root, source)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return nil, problem("filesystem", "Could not prepare the trash directory.")
	}
	if err := (tree{root: root}).createExclusive(source, b, 0600); err != nil {
		return nil, problem("filesystem", "Could not save a private backup.")
	}
	meta, _ := json.Marshal(map[string]string{"jobId": id, "siteId": site, "componentId": use.ComponentID, "source": source, "sha256": use.SHA256, "git": use.Git, "deletedAt": time.Now().UTC().Format(time.RFC3339Nano)})
	if err := atomicFile(filepath.Join(root, "meta.json"), meta, 0600); err != nil {
		return nil, problem("filesystem", "Could not save the trash metadata.")
	}
	entry := state.TrashRow{Site: site, ID: id, Path: target, Source: source, SHA256: use.SHA256, Git: use.Git}
	if err := s.store.RecordTrash(t.ctx, entry); err != nil {
		return nil, problem("internal", "Could not save the trash record.")
	}
	if t.ctx.Err() != nil {
		return nil, problem("process", "Delete cancelled.")
	}
	if err := s.appFiles(site).removeMatching(source, use.SHA256); err != nil {
		return nil, problem("conflict", "Could not safely remove the component. A backup was kept.")
	}
	t.info("component.trash", "Moved "+source+" to trash.")
	result := map[string]string{"componentId": use.ComponentID, "trashId": id}
	_, p = t.waitRegistry(func(ids []string) bool { return !slices.Contains(ids, use.ComponentID) })
	if p != nil {
		return result, p
	}
	s.feed(site).publish("registry.changed", registryChange{Added: []string{}, Removed: []string{use.ComponentID}})
	t.info("component.deleted", "Deleted "+use.ComponentID+".")
	return result, nil
}

var (
	wordBoundary    = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	acronymBoundary = regexp.MustCompile(`([A-Z])([A-Z][a-z])`)
	separator       = regexp.MustCompile(`[\s_-]+`)
)

func kebab(name string) string {
	name = wordBoundary.ReplaceAllString(name, "$1-$2")
	name = acronymBoundary.ReplaceAllString(name, "$1-$2")
	return strings.ToLower(separator.ReplaceAllString(name, "-"))
}

func (s *server) backup(id string) tree {
	return tree{root: s.cfg.Server.StateDir, prefix: "trash/" + id}
}

func (s *server) trashComponent(row state.TrashRow) string {
	b, err := s.backup(row.ID).read("meta.json", 64<<10)
	var meta struct{ ComponentID string }
	if err == nil && json.Unmarshal(b, &meta) == nil && project.ValidComponentID(meta.ComponentID) {
		return meta.ComponentID
	}
	return kebab(strings.TrimSuffix(path.Base(row.Source), ".vue"))
}

func (s *server) restoreProblem(row state.TrashRow) string {
	switch {
	case row.Restored != nil:
		return "Already restored."
	case !project.ValidComponentID(row.ID) || !contentPath(row.Source):
		return "Invalid recorded content path."
	case row.Path != filepath.Join(s.cfg.Server.StateDir, "trash", row.ID, row.Source):
		return "Unexpected trash location."
	case !s.appFiles(row.Site).absent(row.Source):
		return "A file already exists at the original path or its directory is unavailable."
	}
	f, err := s.backup(row.ID).Open(row.Source)
	if err != nil {
		return "The trashed copy is missing."
	}
	f.Close()
	return ""
}

func (s *server) trash(w http.ResponseWriter, r *http.Request, site *config.Site) {
	rows, err := s.store.Trash(r.Context(), site.ID)
	if err != nil {
		fail(w, "internal", "Could not read the trash history.")
		return
	}
	entries := make([]trashEntry, 0, len(rows))
	for _, row := range rows {
		p := s.restoreProblem(row)
		entries = append(entries, trashEntry{TrashID: row.ID, ComponentID: s.trashComponent(row), Source: row.Source, SHA256: row.SHA256, Git: row.Git, DeletedAt: time.Unix(row.Created, 0).UTC().Format(time.RFC3339), Restorable: p == "", Problem: p})
	}
	controlapi.WriteData(w, 200, entries)
}

func (s *server) restoreComponent(w http.ResponseWriter, r *http.Request, site *config.Site) {
	if !readBody(w, r, &struct{}{}, maxBody) {
		return
	}
	tid := r.PathValue("tid")
	if !project.ValidComponentID(tid) {
		fail(w, "validation", "Invalid trash ID.")
		return
	}
	row, err := s.store.Entry(r.Context(), site.ID, tid)
	if err != nil {
		fail(w, "internal", "Could not read the trash record.")
		return
	}
	if row == nil {
		fail(w, "not_found", "Trash entry not found.")
		return
	}
	if message := s.restoreProblem(*row); message != "" {
		fail(w, "conflict", message)
		return
	}
	j, p := s.submit(site.ID, "component.restore", "", guarded(func(t *task) (any, *controlapi.Error) {
		if message := s.restoreProblem(*row); message != "" {
			return nil, problem("conflict", message)
		}
		b, err := s.backup(row.ID).read(row.Source, maxComponentBytes)
		if err != nil || fileHash(b) != row.SHA256 {
			return nil, problem("conflict", "The backup is missing or has changed.")
		}
		cid := s.trashComponent(*row)
		if t.ctx.Err() != nil {
			return nil, problem("process", "Restore cancelled.")
		}
		if err = s.appFiles(site.ID).createExclusive(row.Source, b, 0664); err != nil {
			return nil, problem("conflict", "Could not restore without overwriting an existing file.")
		}
		if err = s.store.MarkRestored(s.ctx, site.ID, tid); err != nil {
			return nil, problem("internal", "The component was restored but its history could not be updated.")
		}
		t.info("component.restore", "Restored "+row.Source+" from trash.")
		result := map[string]string{"componentId": cid, "trashId": tid}
		if _, p := t.waitRegistry(func(ids []string) bool { return slices.Contains(ids, cid) }); p != nil {
			return result, p
		}
		s.feed(site.ID).publish("registry.changed", registryChange{Added: []string{cid}, Removed: []string{}})
		return result, nil
	}))
	respond(w, 202, j, p)
}
