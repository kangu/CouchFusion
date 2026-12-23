//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"golang.org/x/sys/unix"
)

func (s *server) applyRequest(w http.ResponseWriter, r *http.Request, site *config.Site) {
	if !readBody(w, r, &struct{}{}, maxBody) {
		return
	}
	id := r.PathValue("jid")
	request, err := s.store.Job(r.Context(), id)
	if err != nil {
		fail(w, "internal", "Could not read the request.")
		return
	}
	if !agentID.MatchString(id) || !s.requestForSite(request, site.ID, requestJob) {
		fail(w, "not_found", "Request not found.")
		return
	}
	key := "apply:" + id
	if s.replay(w, r, site.ID, applyJob, key) {
		return
	}
	d := s.dev[site.ID]
	d.op.Lock()
	defer d.op.Unlock()
	if request.Status != jobs.Succeeded || s.proposalState(id) != "pending" {
		fail(w, "conflict", "There are no pending page changes to apply.")
		return
	}
	if _, p := d.pageToken(); p != nil {
		controlapi.WriteError(w, p)
		return
	}
	j, p := s.submit(site.ID, applyJob, key, func(t *task) (any, *controlapi.Error) {
		result := map[string]any{"requestJobId": id}
		t.setResult(result)
		return result, t.applyPages(d, id, result)
	})
	respond(w, 202, j, p)
}

type applyAnswer struct {
	OK      bool
	Applied []struct {
		Index     int    `json:"index"`
		Path      string `json:"path"`
		Documents []struct {
			ID  string `json:"id"`
			Rev string `json:"rev"`
		} `json:"documents,omitempty"`
	}
	Problems []pageProblem
	Failed   *pageProblem
}

// Retire the pending file before sending a write. If the connection or the
// controller dies, the outcome may be partial, so never replay it automatically.
// A definitive no-write conflict can go back to pending.
func (t *task) applyPages(d *devSession, id string, result map[string]any) *controlapi.Error {
	dir, err := t.s.proposals().directory(".")
	if err != nil {
		return problem("filesystem", "Could not open the saved proposals.")
	}
	defer dir.Close()
	files := tree{dir: dir}
	pending, partial, applied := id+".json", id+".partial.json", id+".applied.json"
	body, err := files.read(pending, maxControlResponse)
	var proposal checkedProposal
	if err != nil || json.Unmarshal(body, &proposal) != nil || len(proposal.Operations) == 0 || proposal.BaseRevs == nil {
		return problem("filesystem", "The checked proposal could not be read.")
	}
	if _, err = describeOperations(proposal.Operations); err != nil {
		return problem("validation", "The checked proposal is invalid.")
	}
	if t.ctx.Err() != nil {
		return problem("process", "The job was cancelled.")
	}
	move := func(from, to string) bool {
		fd := int(dir.Fd())
		return files.absent(to) && unix.Renameat(fd, from, fd, to) == nil
	}
	if !files.absent(applied) || !move(pending, partial) {
		return problem("conflict", "The proposal is no longer available.")
	}
	t.info("request.apply", fmt.Sprintf("Applying %d page operations.", len(proposal.Operations)))
	status, b, p := d.pageControl(t.ctx, "pages/apply", body, 2*time.Minute)
	if p != nil {
		return p
	}
	var answer applyAnswer
	if json.Unmarshal(b, &answer) != nil {
		return problem("process", "Could not confirm the page changes. Review page history.")
	}
	if answer.Applied == nil {
		result["applied"] = []any{}
	} else {
		result["applied"] = answer.Applied
	}
	if status == 200 && answer.OK {
		if !move(partial, applied) {
			return problem("filesystem", "Page changes were applied but the confirmation could not be saved. Check page history.")
		}
		t.info("request.applied", "Page changes applied. Previous versions are in page history.")
		return nil
	}
	if status == 409 && len(answer.Applied) == 0 {
		if !move(partial, pending) {
			return problem("filesystem", "Could not restore the pending proposal.")
		}
		result["problems"] = answer.Problems
		msg := "The pages changed since the request ran."
		if len(answer.Problems) > 0 {
			msg = answer.Problems[0].Message
		}
		return problem("validation", "Nothing was applied. "+msg)
	}
	result["failed"] = answer.Failed
	return problem("process", fmt.Sprintf("Applied %d of %d page operations. Review page history before continuing.", len(answer.Applied), len(proposal.Operations)))
}
