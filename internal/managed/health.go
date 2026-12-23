//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

// Internal probes never use environment proxies or follow a redirect from an
// app to another origin carrying the app's private control headers.
func localClient() *http.Client {
	// Each control call sets its own deadline. A page apply can take two
	// minutes. Leave room for cold Nuxt requests through the slot proxy too.
	return &http.Client{
		Transport: &http.Transport{
			IdleConnTimeout:       30 * time.Second,
			MaxIdleConnsPerHost:   4,
			ResponseHeaderTimeout: 3 * time.Minute,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func toolHealth(ctx context.Context, bin string, extraPath ...string) controlapi.DependencyHealth {
	h := controlapi.DependencyHealth{Path: bin}
	raw, err := runTool(ctx, 64<<10, bin, extraPath, "--version")
	switch {
	case errors.Is(err, os.ErrNotExist):
		h.Problem = "not installed"
	case errors.Is(err, context.DeadlineExceeded):
		h.Problem = "did not answer within 10 s"
	case err != nil:
		h.Problem = "version check failed"
	default:
		line, _, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
		h.Version = redact.Text(strings.TrimSpace(line))
		if v := []rune(h.Version); len(v) > 120 {
			h.Version = string(v[:120])
		}
		h.Available = true
	}
	return h
}

func (s *server) couchHealth(parent context.Context) controlapi.DependencyHealth {
	ctx, cancel := context.WithTimeout(parent, toolTimeout)
	defer cancel()
	result := controlapi.DependencyHealth{URL: s.couchURL, Problem: "not reachable"}
	req, err := http.NewRequestWithContext(ctx, "GET", s.couchURL, nil)
	if err != nil {
		return result
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return result
	}
	defer res.Body.Close()
	var reply struct{ Version string }
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10+1))
	if res.StatusCode != 200 || err != nil || len(b) > 64<<10 || json.Unmarshal(b, &reply) != nil || reply.Version == "" {
		result.Problem = fmt.Sprintf("unexpected answer (HTTP %d)", res.StatusCode)
		return result
	}
	result.Available, result.Version, result.Problem = true, reply.Version, ""
	return result
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if !s.checkWorkspace(w, r) {
		return
	}
	t := s.cfg.Toolchain
	bin := filepath.Dir(t.Bun)
	ctx := r.Context()
	var health controlapi.Health
	var wg sync.WaitGroup
	for _, probe := range []func(){
		func() { health.Git = toolHealth(ctx, t.Git) },
		func() { health.Bun = toolHealth(ctx, t.Bun) },
		func() { health.Node = toolHealth(ctx, filepath.Join(bin, "node")) },
		func() { health.CouchDB = s.couchHealth(ctx) },
		func() {
			c := toolHealth(ctx, t.Codex, filepath.Dir(t.Codex), bin)
			a := model.AgentReadiness{Available: c.Available, Version: c.Version, Problem: c.Problem, Status: model.AgentLaunchFailed}
			if c.Available {
				a.Status = model.AgentReady
				a.AccountType = "Codex default model"
				if s.cfg.Agent.Model != "" {
					a.AccountType = "model " + s.cfg.Agent.Model
				}
			} else if c.Problem == "not installed" {
				a.Status = model.AgentMissing
			}
			health.Agent = a
		},
	} {
		wg.Add(1)
		go func() { defer wg.Done(); probe() }()
	}
	wg.Wait()
	controlapi.WriteData(w, 200, health)
}
