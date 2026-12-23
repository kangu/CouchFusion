//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type requestResult struct {
	Prompt, CurrentPath, Summary *string
	ParentRequestID              string
	ChangedFiles                 []string
	Operations                   []operationSummary
}

func (s *server) requestForSite(j *jobs.Snapshot, site, kind string) bool {
	return j != nil && j.WorkspaceID == s.cfg.Workspace.ID && j.SiteID == site && j.Type == kind
}

func (s *server) requestHistory(w http.ResponseWriter, r *http.Request, site *config.Site) {
	limit := 30
	if text := r.URL.Query().Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > 100 {
			fail(w, "validation", "limit must be 1–100.")
			return
		}
		limit = n
	}
	requests, err := s.store.History(r.Context(), site.ID, requestJob, limit)
	if err != nil {
		fail(w, "internal", "Could not read the request history.")
		return
	}
	applies, err := s.store.History(r.Context(), site.ID, applyJob, limit*4)
	if err != nil {
		fail(w, "internal", "Could not read the apply history.")
		return
	}
	latest := map[string]map[string]any{}
	for _, a := range applies {
		if !s.requestForSite(&a, site.ID, applyJob) {
			continue
		}
		var result struct{ RequestJobID string }
		if json.Unmarshal(a.Result, &result) == nil && result.RequestJobID != "" && latest[result.RequestJobID] == nil {
			latest[result.RequestJobID] = map[string]any{"id": a.ID, "status": a.Status}
		}
	}
	rows := make([]map[string]any, 0, len(requests))
	for _, j := range requests {
		if !s.requestForSite(&j, site.ID, requestJob) {
			continue
		}
		var result requestResult
		_ = json.Unmarshal(j.Result, &result)
		var message *string
		if j.Error != nil {
			message = &j.Error.Message
		}
		var completed *time.Time
		if !j.CompletedAt.IsZero() {
			completed = &j.CompletedAt
		}
		rows = append(rows, map[string]any{
			"id": j.ID, "status": j.Status, "createdAt": j.CreatedAt, "completedAt": completed,
			"prompt": result.Prompt, "currentPath": result.CurrentPath, "summary": result.Summary,
			"changedFiles": len(result.ChangedFiles), "operations": len(result.Operations),
			"error": message, "proposal": s.proposalState(j.ID), "applyJob": latest[j.ID],
		})
	}
	controlapi.WriteData(w, 200, map[string]any{"requests": rows})
}

func (s *server) conversation(ctx context.Context, site, id string) ([]map[string]any, *controlapi.Error) {
	var items []map[string]any
	seen := map[string]bool{}
	for id != "" && len(items) < 12 {
		parent, err := s.store.Job(ctx, id)
		if err != nil {
			return nil, problem("internal", "Could not read the preceding request.")
		}
		if seen[id] || !s.requestForSite(parent, site, requestJob) || !slices.Contains([]jobs.Status{jobs.Succeeded, jobs.Cancelled, jobs.Failed}, parent.Status) {
			return nil, problem("validation", "Choose a finished request from this site.")
		}
		seen[id] = true
		var prev requestResult
		_ = json.Unmarshal(parent.Result, &prev)
		items = append(items, map[string]any{"prompt": prev.Prompt, "summary": prev.Summary, "changedFiles": prev.ChangedFiles,
			"operations": prev.Operations, "status": parent.Status, "currentPath": prev.CurrentPath,
			"proposalState": s.proposalState(parent.ID), "error": parent.Error})
		id = prev.ParentRequestID
	}
	slices.Reverse(items)
	return items, nil
}
