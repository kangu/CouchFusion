//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

const (
	requestJob = "llm.request"
	applyJob   = "llm.request.apply"
)

func (s *server) registerRequests() {
	s.mux.HandleFunc("GET "+sitePrefix+"/pages", s.siteHandler(s.pages))
	s.mux.HandleFunc("GET "+sitePrefix+"/requests", s.siteHandler(s.requestHistory))
	s.mux.HandleFunc("POST "+sitePrefix+"/requests", s.siteHandler(s.createRequest))
	s.mux.HandleFunc("POST "+sitePrefix+"/requests/{jid}/apply", s.siteHandler(s.applyRequest))
}

// Retries are allowed after the dev session has stopped or the pending file
// has moved. begin() checks this key again under the mutation lease.
func (s *server) replay(w http.ResponseWriter, r *http.Request, site, kind, key string) bool {
	job, err := s.store.ByKey(r.Context(), key)
	if err != nil {
		fail(w, "internal", "Could not check the retry key.")
		return true
	}
	if job == nil {
		return false
	}
	if !s.requestForSite(job, site, kind) {
		fail(w, "conflict", "Retry key belongs to a different operation.")
		return true
	}
	controlapi.WriteData(w, 202, job)
	return true
}

type llmRequest struct {
	Prompt          string  `json:"prompt"`
	CurrentPath     string  `json:"currentPath"`
	ParentRequestID string  `json:"parentRequestId"`
	Screenshot      *string `json:"screenshot"`
}

func (s *server) createRequest(w http.ResponseWriter, r *http.Request, site *config.Site) {
	// The packaged service has a 256 MiB budget. Bound large request
	// decoders globally, before the per-site job lease can be acquired.
	select {
	case s.uploadSlots <- struct{}{}:
		defer func() { <-s.uploadSlots }()
	case <-r.Context().Done():
		return
	case <-s.ctx.Done():
		fail(w, "unavailable", "Server is shutting down.")
		return
	}
	var req llmRequest
	if !readBody(w, r, &req, 15<<20) {
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	key := agentKey(w, r, "request", site.ID, req.Prompt)
	if key == "" {
		return
	}
	req.CurrentPath = strings.TrimSpace(req.CurrentPath)
	if path := req.CurrentPath; path != "" && (!strings.HasPrefix(path, "/") || len(path) > 512 || strings.IndexFunc(path, unicode.IsControl) >= 0) {
		fail(w, "validation", "currentPath must be a site path starting with /.")
		return
	}
	if req.Screenshot != nil && !validScreenshot(*req.Screenshot) {
		fail(w, "validation", "Attach one PNG, JPEG or WebP screenshot up to 10 MiB.")
		return
	}
	if s.replay(w, r, site.ID, requestJob, key) {
		return
	}
	conversation, p := s.conversation(r.Context(), site.ID, req.ParentRequestID)
	if p != nil {
		controlapi.WriteError(w, p)
		return
	}
	d := s.dev[site.ID]
	d.op.Lock()
	defer d.op.Unlock()
	if _, p = d.pageToken(); p != nil {
		controlapi.WriteError(w, p)
		return
	}
	j, p := s.submit(site.ID, requestJob, key, guarded(func(t *task) (any, *controlapi.Error) {
		result := map[string]any{"prompt": req.Prompt, "currentPath": optional(req.CurrentPath), "model": optional(s.cfg.Agent.Model)}
		if req.ParentRequestID != "" {
			result["parentRequestId"] = req.ParentRequestID
		}
		t.setResult(result)
		return result, t.runRequest(d, req, conversation, result)
	}))
	respond(w, 202, j, p)
}

func (t *task) runRequest(d *devSession, req llmRequest, conversation []map[string]any, result map[string]any) *controlapi.Error {
	t.info("request.context", "Reading pages from the dev server.")
	_, list, p := d.pageControl(t.ctx, "pages", nil, 30*time.Second)
	if p != nil {
		return p
	}
	docs, p := d.documents(t.ctx, req.CurrentPath)
	if p != nil {
		return p
	}
	folder, err := newRequestFolder(t.s.appFiles(t.snapshot.SiteID))
	if err != nil {
		return problem("filesystem", "Could not create a fresh .couchfusion/request folder. Check for an interrupted request.")
	}
	defer func() {
		if err := folder.close(); err != nil {
			t.warn("request.cleanup", "Could not fully remove the temporary request folder.")
		}
	}()
	revisions, err := folder.writeContext(list, docs, req.CurrentPath)
	if err != nil {
		return problem("filesystem", "Could not write the page context.")
	}
	if docs.truncated {
		t.info("request.context", "Only the current page's documents were included because the full context exceeded 20 MiB.")
	} else {
		t.info("request.context", fmt.Sprintf("Prepared %d pages and %d documents.", docs.count, len(revisions)))
	}
	if len(conversation) > 0 {
		b, err := json.Marshal(conversation)
		if err != nil || folder.write("conversation.json", b) != nil {
			return problem("filesystem", "Could not write the preceding conversation.")
		}
	}
	message, p := t.runAgent(runSpec{Prompt: req.Prompt, Kind: "request", Screenshot: req.Screenshot != nil, image: req.Screenshot}, result)
	if p != nil {
		return p
	}
	proposal, descriptions, err := readProposal(folder)
	return t.checkProposal(proposal, descriptions, err, message, revisions, result)
}
