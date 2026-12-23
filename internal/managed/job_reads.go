//go:build linux || darwin

package managed

import (
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

func (s *server) visible(j *jobs.Snapshot) bool {
	return j != nil && (j.WorkspaceID == "" || j.WorkspaceID == s.cfg.Workspace.ID) && (j.SiteID == "" || s.cfg.Site(j.SiteID) != nil)
}

func (s *server) lookupJob(w http.ResponseWriter, r *http.Request) *jobs.Snapshot {
	j, err := s.store.Job(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, "internal", "Could not read the saved job.")
		return nil
	}
	if !s.visible(j) {
		fail(w, "not_found", "Job not found.")
		return nil
	}
	return j
}

func (s *server) job(w http.ResponseWriter, r *http.Request) {
	if j := s.lookupJob(w, r); j != nil {
		controlapi.WriteData(w, 200, j)
	}
}

func (s *server) jobEvents(w http.ResponseWriter, r *http.Request) {
	j := s.lookupJob(w, r)
	if j == nil {
		return
	}
	cursor, err := controlapi.Cursor(r)
	if err != nil {
		cursor = 0
	}
	stream := controlapi.StartStream(w, "job")
	if stream == nil {
		return
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		for _, e := range j.Events {
			if e.ID <= cursor {
				continue
			}
			if !stream.Send(e.ID, e) {
				return
			}
			cursor = e.ID
		}
		if j.Status != jobs.Queued && j.Status != jobs.Running {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if !stream.KeepAlive() {
				return
			}
		case <-time.After(time.Second):
		}
		j, err = s.store.Job(r.Context(), j.ID)
		if err != nil || !s.visible(j) {
			return
		}
	}
}
