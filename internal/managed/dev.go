//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"github.com/nuxt-apps/couchfusion/internal/managed/state"
)

type restartReason struct {
	Reason string `json:"reason"`
}
type devView struct {
	SiteID           string         `json:"siteId"`
	Unit             string         `json:"unit"`
	Status           string         `json:"status"`
	URL              string         `json:"url"`
	StartedAt        string         `json:"startedAt,omitempty"`
	MemoryBytes      *uint64        `json:"memoryBytes,omitempty"`
	NeedsRestart     *restartReason `json:"needsRestart,omitempty"`
	Problem          string         `json:"problem,omitempty"`
	ReadyTimeoutSecs int            `json:"readyTimeoutSecs"`
}

type devSession struct {
	server     *server
	site       *config.Site
	op         sync.Mutex // serialize start, restart, stop and reconciliation
	mu         sync.RWMutex
	row        state.DevSession
	problem    string
	memory     *uint64
	generation uint64
	stopProbe  context.CancelFunc
	logs       chan devLine
}

type devLine struct{ stream, text string }

func (s *server) registerDev() {
	s.dev = map[string]*devSession{}
	for i := range s.cfg.Sites {
		site := &s.cfg.Sites[i]
		s.dev[site.ID] = &devSession{server: s, site: site, row: state.DevSession{Status: "stopped"}, logs: make(chan devLine, 256)}
	}
	s.mux.HandleFunc("GET "+sitePrefix+"/dev", s.siteHandler(func(w http.ResponseWriter, r *http.Request, site *config.Site) {
		controlapi.WriteData(w, 200, s.dev[site.ID].view(identity(r)))
	}))
	for _, action := range []string{"start", "restart", "stop"} {
		s.mux.HandleFunc("POST "+sitePrefix+"/dev/"+action, s.siteHandler(func(w http.ResponseWriter, r *http.Request, site *config.Site) {
			if !readBody(w, r, &struct{}{}, maxBody) {
				return
			}
			d := s.dev[site.ID]
			if err := d.action(r.Context(), action); err != nil {
				controlapi.WriteError(w, err)
				return
			}
			controlapi.WriteData(w, 202, d.view(identity(r)))
		}))
	}
}

func (d *devSession) current() state.DevSession {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.row
}

func (d *devSession) view(c caller) devView {
	d.mu.RLock()
	defer d.mu.RUnlock()
	v := devView{SiteID: d.site.ID, Unit: d.site.DevUnit, Status: d.row.Status, URL: c.origin(d.site.SlotPort),
		StartedAt: d.row.StartedAt, MemoryBytes: d.memory, Problem: d.problem, ReadyTimeoutSecs: d.server.cfg.Server.DevReadyTimeoutSecs}
	if d.row.NeedsRestart != "" {
		v.NeedsRestart = &restartReason{d.row.NeedsRestart}
	}
	return v
}

// Caller holds op. Persist the private record before notifying subscribers.
func (d *devSession) update(row state.DevSession, message string, memory *uint64) error {
	if err := d.server.store.SaveDev(d.server.ctx, d.site.ID, row); err != nil {
		return err
	}
	d.mu.Lock()
	d.row, d.problem, d.memory = row, message, memory
	d.mu.Unlock()
	d.server.feed(d.site.ID).publish("dev.status", d.view(caller{host: d.server.cfg.Server.PublicHost, login: "tailnet"}))
	return nil
}

func (d *devSession) needsRestart(reason string) {
	d.op.Lock()
	defer d.op.Unlock()
	row := d.current()
	row.NeedsRestart = reason
	_ = d.update(row, d.problem, d.memory)
}

func (s *server) marker(id string) string {
	return filepath.Join(s.cfg.Server.RunDir, "dev", id+".agent-running")
}

func atomicFile(path string, body []byte, mode os.FileMode) error {
	return atomicGroupFile(path, body, mode, -1)
}

func atomicGroupFile(path string, body []byte, mode os.FileMode, gid int) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".cf-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(body); err == nil && gid >= 0 {
		err = f.Chown(-1, gid)
	}
	if err == nil {
		err = f.Chmod(mode)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (d *devSession) env(token string) error {
	cfg := d.server.cfg
	p := cfg.Server.ControlPort
	body := fmt.Sprintf("CF_DEV_PORT=%d\nCOUCHFUSION_CONTROL_TOKEN=%s\nCOUCHFUSION_PUBLIC_ORIGIN=https://%s:%d\n"+
		"NUXT_PUBLIC_CONTENT_CONTROL_PLANE_ORIGINS=https://%s:%d,http://localhost:%d,http://127.0.0.1:%d\nCOUCHFUSION_AGENT_MARKER=%s\n",
		d.site.DevPort, token, cfg.Server.PublicHost, d.site.SlotPort, cfg.Server.PublicHost, p, p, p, d.server.marker(d.site.ID))
	return atomicFile(cfg.DevEnv(d.site.ID), []byte(body), 0600)
}

func (d *devSession) action(ctx context.Context, action string) *controlapi.Error {
	d.op.Lock()
	defer d.op.Unlock()
	s := d.server
	if action != "start" {
		id, kind := s.queue.current(d.site.ID)
		if slices.Contains([]string{"llm.request", "llm.request.apply", "component.generate", "component.delete", "component.restore"}, kind) {
			return &controlapi.Error{Code: "conflict", Message: "A job is using the dev server. Wait for it to finish or cancel it first.", Fields: map[string]any{"activeJobId": id}}
		}
	}
	row := d.current()
	if action == "start" {
		st, err := s.units.state(ctx, d.site.DevUnit)
		if err != nil {
			return problem("process", "Could not check the dev service.")
		}
		if st.running() {
			if row.Status == "ready" || row.Status == "starting" {
				return nil
			}
			action = "restart"
		}
	}
	d.invalidate()
	if action == "stop" {
		row.Status = "stopping"
	} else {
		row = state.DevSession{Status: "starting", Token: state.RandomToken(), StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		if err := d.env(row.Token); err != nil {
			return problem("filesystem", "Could not write the dev environment.")
		}
	}
	if err := d.update(row, "", nil); err != nil {
		return problem("internal", "Could not save dev session state.")
	}
	if err := s.units.action(ctx, action, d.site.DevUnit); err != nil {
		row.Status = "failed"
		msg := "Could not " + action + " the dev service."
		_ = d.update(row, msg, nil)
		return problem("process", msg)
	}
	if action == "stop" {
		_ = os.Remove(s.cfg.DevEnv(d.site.ID))
		if err := d.update(state.DevSession{Status: "stopped"}, "", nil); err != nil {
			return problem("internal", "Could not save dev session state.")
		}
	} else {
		d.waitReady(row.Token)
	}
	return nil
}

func (d *devSession) invalidate() {
	d.generation++
	if d.stopProbe != nil {
		d.stopProbe()
		d.stopProbe = nil
	}
}

func (d *devSession) waitReady(token string) {
	generation := d.generation
	ctx, cancel := context.WithTimeout(d.server.ctx, time.Duration(d.server.cfg.Server.DevReadyTimeoutSecs)*time.Second)
	d.stopProbe = cancel
	d.server.background(func() {
		defer cancel()
		msg := "The dev server did not become ready in time."
		status := "failed"
		for attempt := 1; ctx.Err() == nil; attempt++ {
			if d.probe(ctx, token) {
				status, msg = "ready", ""
				break
			}
			if attempt%8 == 0 {
				st, err := d.server.units.state(ctx, d.site.DevUnit)
				if err == nil && !st.running() {
					msg = "The dev service exited during startup."
					break
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(250 * time.Millisecond):
			}
		}
		d.op.Lock()
		defer d.op.Unlock()
		if generation != d.generation || d.server.ctx.Err() != nil {
			return
		}
		row := d.current()
		if row.Status != "starting" {
			return
		}
		row.Status = status
		_ = d.update(row, msg, d.memory)
	})
}

func (d *devSession) probe(ctx context.Context, token string) bool {
	if token != "" {
		status, b, err := d.control(ctx, "GET", "/__couchfusion/control/ping", token, nil, 3*time.Second, 64<<10)
		if err != nil {
			return false
		}
		if status == 200 {
			var result struct{ Ready bool }
			return json.Unmarshal(b, &result) == nil && result.Ready
		}
		// Older sites without a control route may still be previewed. Never
		// downgrade a rejected token or a redirect to a successful public probe.
		if status != 404 {
			return false
		}
	}
	status, _, err := d.control(ctx, "GET", "/", "", nil, 5*time.Second, 0)
	return err == nil && status == 200
}

func (d *devSession) control(parent context.Context, method, path, token string, body []byte, timeout time.Duration, limit int64) (int, []byte, error) {
	var data []byte
	status, err := d.controlStream(parent, method, path, token, body, timeout, func(_ int, r io.Reader) error {
		if limit == 0 {
			return nil
		}
		var err error
		data, err = io.ReadAll(io.LimitReader(r, limit+1))
		if int64(len(data)) > limit {
			data = nil
			return errFileTooLarge
		}
		return err
	})
	return status, data, err
}

func (d *devSession) controlStream(parent context.Context, method, path, token string, body []byte, timeout time.Duration, consume func(int, io.Reader) error) (int, error) {
	if path != "/" && !strings.HasPrefix(path, "/__couchfusion/control/") {
		return 0, errors.New("invalid internal dev path")
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", d.site.DevPort, path), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Couchfusion-Control-Token", token)
	}
	res, err := d.server.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return res.StatusCode, consume(res.StatusCode, res.Body)
}
