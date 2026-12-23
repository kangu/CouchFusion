//go:build linux || darwin

package managed

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
	"golang.org/x/sys/unix"
)

func (s *server) probeRelease(parent context.Context, p *config.Production) int {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d%s", p.Port, p.ProbePath), nil)
	if err != nil {
		return 0
	}
	req.Header.Set("Accept", "text/html")
	res, err := s.client.Do(req)
	if err != nil {
		return 0
	}
	res.Body.Close()
	return res.StatusCode
}

func (t *task) restartRelease(ctx context.Context, p *config.Production) error {
	t.info("release.restart", "Restarting "+p.Unit+".")
	if err := t.s.units.action(ctx, "restart", p.Unit); err != nil {
		return err
	}
	timing := t.s.releaseTiming
	active, stop := context.WithTimeout(ctx, timing.active)
	defer stop()
	for {
		state, err := t.s.units.state(active, p.Unit)
		if err == nil && state.active == "active" {
			break
		}
		if !sleepContext(active, min(timing.interval, 500*time.Millisecond)) {
			return active.Err()
		}
	}
	// Production can serve redirects or access-controlled pages. Preserve the
	// existing requirement of three consecutive HTTP answers below 500.
	probe, cancel := context.WithTimeout(ctx, timing.health)
	defer cancel()
	consecutive := 0
	for {
		status := t.s.probeRelease(probe, p)
		if status > 0 && status < 500 {
			consecutive++
		} else {
			consecutive = 0
		}
		if consecutive >= 3 {
			t.info("release.healthy", fmt.Sprintf("Three consecutive health checks passed on %s.", p.ProbePath))
			return nil
		}
		if !sleepContext(probe, timing.interval) {
			return probe.Err()
		}
	}
}

// Both an initial deployment and an explicit rollback use this transaction.
// Once current has switched, a cancellation must still restore the prior target.
func (t *task) activate(p *config.Production, id string, result map[string]any) *controlapi.Error {
	if t.ctx.Err() != nil {
		return problem("process", "Cancelled before activation.")
	}
	previous, err := currentRelease(p)
	if err != nil || previous == id || (previous != "" && !hasEntry(releases(p), previous)) {
		return problem("filesystem", "The current release is invalid or cannot be restored.")
	}
	if previous != "" {
		result["previous"] = previous
	}
	dir, err := (tree{root: p.WWWDir}).directory(".")
	if err != nil {
		return problem("filesystem", "Could not access the production directory.")
	}
	defer dir.Close()
	if !releaseID.MatchString(id) || !hasEntry(releases(p), id) || switchLink(dir, "current", "releases/"+id) != nil {
		return problem("filesystem", "Could not activate the release.")
	}
	t.info("release.switch", "Switched current to "+id+".")
	if t.restartRelease(t.ctx, p) == nil {
		return nil
	}
	t.warn("release.unhealthy", id+" did not pass the health check.")
	recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(t.ctx), 3*time.Minute)
	defer cancel()
	if current, err := currentRelease(p); err != nil || current != id {
		return problem("conflict", "The active release changed during verification. Check the production service.")
	}
	if previous == "" {
		if t.s.units.action(recoverCtx, "stop", p.Unit) != nil || unix.Unlinkat(int(dir.Fd()), "current", 0) != nil {
			return problem("process", "The first release failed. Check the production service manually.")
		}
		return problem("process", "The first release failed its health check and was deactivated.")
	}
	t.warn("release.rollback", "Restoring "+previous+".")
	if !hasEntry(releases(p), previous) || switchLink(dir, "current", "releases/"+previous) != nil {
		return problem("filesystem", "The release was unhealthy and the previous target could not be restored.")
	}
	result["rolledBackTo"] = previous
	if err = t.restartRelease(recoverCtx, p); err != nil {
		return problem("process", "The previous release was restored but also failed its health check.")
	}
	return problem("process", "The release failed its health check. Restored "+previous+".")
}
