//go:build linux || darwin

package managed

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

func agentKey(w http.ResponseWriter, r *http.Request, action, site, text string) string {
	if !validPrompt(text) {
		fail(w, "validation", "The prompt must be 1–16384 bytes.")
		return ""
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 128 || len(r.Header.Values("Idempotency-Key")) != 1 {
		fail(w, "validation", "A single Idempotency-Key header of 1–128 characters is required.")
		return ""
	}
	return action + ":" + site + ":" + key
}

func (s *server) generate(w http.ResponseWriter, r *http.Request, site *config.Site) {
	var req struct {
		Prompt string `json:"prompt"`
	}
	if !readBody(w, r, &req, maxBody) {
		return
	}
	text := strings.TrimSpace(req.Prompt)
	key := agentKey(w, r, "generate", site.ID, text)
	if key == "" {
		return
	}
	j, p := s.submit(site.ID, "component.generate", key, guarded(func(t *task) (any, *controlapi.Error) {
		result := map[string]any{"prompt": text}
		_, p := t.runAgent(runSpec{Kind: "component", Prompt: text}, result)
		return result, p
	}))
	respond(w, 202, j, p)
}

func (t *task) runAgent(spec runSpec, result map[string]any) (string, *controlapi.Error) {
	site := t.snapshot.SiteID
	files := t.s.appFiles(site)
	before, err := capture(t.ctx, files, spec.Kind == "request")
	if err != nil {
		return "", problem("filesystem", "Could not record the starting files.")
	}
	t.info("codex.baseline", fmt.Sprintf("Recorded a baseline of %d files.", len(before)))
	spec.JobID = t.snapshot.ID
	spec.Model = t.s.cfg.Agent.Model
	spec.ReasoningEffort = t.s.cfg.Agent.ReasoningEffort
	var a agentOutcome
	runErr := t.runAgentUnit(spec, &a)
	if a.thread != "" {
		result["threadId"] = a.thread
	}
	if u := a.usage; u != nil {
		result["usage"] = u
		t.info("codex.usage", fmt.Sprintf("Tokens: in %d (%d cached), out %d.", u.Input, u.Cached, u.Output))
	}
	after, err := capture(t.ctx, files, spec.Kind == "request")
	if err != nil {
		if t.ctx.Err() != nil {
			return "", problem("process", "The run was cancelled.")
		}
		return "", problem("filesystem", "Could not inspect the edited files.")
	}
	changes := changesBetween(before, after)
	result["changedFiles"] = changes.files
	switch {
	case a.sandboxFailure:
		return "", problem("process", "Codex could not apply the sandbox. The run was stopped.")
	case runErr != nil:
		return "", runErr
	case a.failed || !a.completed:
		return "", problem("process", "Codex exited without completing the turn successfully.")
	}
	return a.message, t.validateChanges(changes, result, spec.Kind == "component")
}

func (t *task) runAgentUnit(spec runSpec, a *agentOutcome) *controlapi.Error {
	ctx, cancel := context.WithTimeout(t.ctx, 30*time.Minute)
	defer cancel()
	id := t.snapshot.SiteID
	cfg := t.s.cfg
	unit := cfg.Site(id).AgentUnit
	units := t.s.units
	st, err := units.state(ctx, unit)
	if err != nil {
		return problem("process", "Could not inspect the agent unit.")
	}
	if st.running() || st.active == "deactivating" {
		return problem("conflict", "An agent is already running for this site.")
	}
	specFile := filepath.Join(cfg.Server.RunDir, "agent", id+".json")
	outFile := filepath.Join(cfg.Server.StateDir, "agent-out", id+".jsonl")
	b, err := json.Marshal(spec)
	// Both packaged units belong to cfsrc. Only the run spec crosses the
	// account boundary. systemd opens the private output before dropping uid.
	if err != nil || writeAgentSpec(specFile, b, cfg.Server.Runner) != nil {
		return problem("filesystem", "Could not write the agent run spec.")
	}
	defer os.Remove(specFile)
	var handoff *screenshotHandoff
	if spec.image != nil {
		handoff, err = bindScreenshot(filepath.Join(filepath.Dir(specFile), spec.JobID+".sock"), cfg.Server.Runner)
		if err != nil {
			return problem("filesystem", "Could not prepare the screenshot handoff.")
		}
		defer handoff.Close()
	}
	if atomicFile(outFile, nil, 0600) != nil {
		return problem("filesystem", "Could not prepare the agent output.")
	}
	defer os.Remove(outFile)
	f, err := os.Open(outFile)
	if err != nil {
		return problem("filesystem", "Could not open the agent output.")
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, 64<<10)
	stopped := false
	defer func() {
		if !stopped {
			_ = units.action(context.Background(), "stop", unit)
		}
	}()
	if err = units.action(ctx, "start", unit); err != nil {
		return problem("process", "Could not start the agent unit.")
	}
	if handoff != nil {
		err = handoff.send(ctx, *spec.image)
		*spec.image = "" // release the upload while the agent runs
		if err != nil {
			return problem("process", "The agent did not receive the screenshot.")
		}
	}
	t.info("codex.start", "Codex is working on the request.")
	for ctx.Err() == nil {
		st, err = units.state(ctx, unit)
		if err != nil {
			return problem("process", "Lost contact with the agent unit.")
		}
		stopped = !st.running() && st.active != "deactivating"
		if err = a.drain(t, reader, stopped); err != nil {
			return problem("process", "Could not read the agent response.")
		}
		if a.sandboxFailure {
			return problem("process", "The agent sandbox failed.")
		}
		if stopped {
			if st.active != "inactive" || st.exit != 0 || (st.result != "" && st.result != "success") {
				return problem("process", "The agent unit failed.")
			}
			return nil
		}
		if !sleepContext(ctx, 200*time.Millisecond) {
			break
		}
	}
	return problem("process", "The agent run was cancelled or timed out.")
}

func writeAgentSpec(name string, data []byte, runner string) error {
	if runner == "process_group" {
		return atomicFile(name, data, 0600)
	}
	gid, err := sourceGroup()
	if err != nil {
		return err
	}
	return atomicGroupFile(name, data, 0640, gid)
}

func sourceGroup() (int, error) {
	group, err := user.LookupGroup("cfsrc")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(group.Gid)
}
