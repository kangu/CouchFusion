//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type releaseTiming struct{ active, health, interval time.Duration }

func (s *server) registerProduction() {
	s.releaseTiming = releaseTiming{active: 30 * time.Second, health: time.Minute, interval: time.Second}
	for route, h := range map[string]siteHandler{"GET /prod": s.production, "POST /prod/deploy": s.deploy, "POST /prod/rollback": s.rollback} {
		method, suffix, _ := strings.Cut(route, " ")
		s.mux.HandleFunc(method+" "+sitePrefix+suffix, s.siteHandler(func(w http.ResponseWriter, r *http.Request, site *config.Site) {
			if site.Prod == nil {
				fail(w, "not_found", "This site has no production configured.")
				return
			}
			h(w, r, site)
		}))
	}
}

func (s *server) deploy(w http.ResponseWriter, r *http.Request, site *config.Site) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	if !readBody(w, r, &req, maxBody) {
		return
	}
	if req.Confirm != site.ID {
		fail(w, "validation", "Type "+site.ID+" to confirm the deploy.")
		return
	}
	if adm := buildAdmission(site.Prod); !adm.OK {
		fail(w, "conflict", adm.Problem)
		return
	}
	j, p := s.submit(site.ID, "release.deploy", "", func(t *task) (any, *controlapi.Error) { return t.deploy(site.Prod) })
	respond(w, 202, j, p)
}

func (s *server) rollback(w http.ResponseWriter, r *http.Request, site *config.Site) {
	var req struct {
		Confirm   string `json:"confirm"`
		ReleaseID string `json:"releaseId"`
	}
	if !readBody(w, r, &req, maxBody) {
		return
	}
	if req.Confirm != site.ID {
		fail(w, "validation", "Type "+site.ID+" to confirm the rollback.")
		return
	}
	p := site.Prod
	if !releaseID.MatchString(req.ReleaseID) || !hasEntry(releases(p), req.ReleaseID) {
		fail(w, "not_found", "Release not found.")
		return
	}
	if current, _ := currentRelease(p); current == req.ReleaseID {
		fail(w, "validation", "This release is already live.")
		return
	}
	j, issue := s.submit(site.ID, "release.rollback", "", func(t *task) (any, *controlapi.Error) {
		result := map[string]any{"release": req.ReleaseID}
		if issue := t.activate(p, req.ReleaseID, result); issue != nil {
			return result, issue
		}
		t.info("release.rolledback", req.ReleaseID+" is live.")
		return result, nil
	})
	respond(w, 202, j, issue)
}

func (t *task) snapshotWorkspace(p *config.Production, stamp string) (releaseMetadata, []byte, error) {
	s := t.s
	root := tree{root: s.cfg.Workspace.Root}
	site := t.snapshot.SiteID
	repos := []string{"apps/" + site}
	for _, id := range s.cfg.Workspace.Repos {
		if id != "apps" && !strings.HasPrefix(id, "apps/") && root.isDir(id) {
			repos = append(repos, id)
		}
	}
	meta := releaseMetadata{App: site, Snapshot: stamp, Source: "worktree", Repos: map[string]releaseRepo{}}
	t.info("release.snapshot", "Snapshotting "+strings.Join(repos, ", ")+".")
	dir, err := (tree{root: p.BuildDir}).directory(".")
	if err != nil {
		return meta, nil, err
	}
	defer dir.Close()
	snap, err := newDirectory(dir, stamp, snapshotMode.directory)
	if err != nil {
		return meta, nil, err
	}
	defer snap.Close()
	complete := false
	defer func() {
		if !complete {
			_ = removePinned(dir, stamp, snap, 0)
		}
	}()
	total := 0
	for _, id := range repos {
		dest, err := makeParents(snap, path.Dir(id), snapshotMode.directory)
		if err != nil {
			return meta, nil, err
		}
		count, err := copySubtree(t.ctx, tree{root: root.root, prefix: id}, dest, path.Base(id), id, snapshotMode, nil)
		dest.Close()
		if err != nil {
			return meta, nil, err
		}
		total += count
		repo := releaseRepo{Head: "unknown"}
		if s.allowedRepo(id) {
			st := s.repository(id).releaseStatus(t.ctx)
			if st.Head != nil && revisionID.MatchString(st.Head.SHA) {
				repo.Head = st.Head.SHA
			}
			repo.Dirty = len(st.Files) > 0
		}
		meta.Repos[id] = repo
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return meta, nil, err
	}
	if err = (tree{dir: snap}).createExclusive("release.json", data, 0660); err != nil {
		return meta, nil, err
	}
	if err = t.ctx.Err(); err != nil {
		return meta, nil, err
	}
	if err = switchLink(dir, "next", stamp); err != nil {
		return meta, nil, err
	}
	complete = true
	t.info("release.snapshot", fmt.Sprintf("Snapshot %s contains %d files.", stamp, total))
	return meta, data, nil
}

func (t *task) deploy(p *config.Production) (any, *controlapi.Error) {
	for _, dir := range []string{p.WWWDir, p.BuildDir} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return nil, problem("filesystem", "A configured production directory is unavailable.")
		}
	}
	if !releases(p).isDir(".") {
		return nil, problem("filesystem", "The releases directory is unavailable.")
	}
	if st, err := t.s.units.state(t.ctx, p.BuildUnit); err != nil || st.running() || st.active == "deactivating" {
		return nil, problem("conflict", "The build unit is unavailable or still running.")
	}
	start := time.Now()
	stamp := start.UTC().Format(snapshotLayout)
	meta, data, err := t.snapshotWorkspace(p, stamp)
	if err != nil {
		return nil, problem("filesystem", "Could not prepare an isolated build snapshot.")
	}
	site := t.snapshot.SiteID
	app := "apps/" + site
	t.info("release.build", "Building the snapshot in "+p.BuildUnit+".")
	if err = t.runBuild(p); err != nil {
		return map[string]string{"snapshot": stamp}, problem("process", "The build failed. Production is unchanged.")
	}
	output := tree{root: p.BuildDir, prefix: stamp + "/" + app + "/.output"}
	if st, err := fs.Stat(output, "server/index.mjs"); err != nil || !st.Mode().IsRegular() {
		return nil, problem("process", "Build output is missing server/index.mjs. Production is unchanged.")
	}
	seconds := int(time.Since(start).Seconds())
	t.info("release.build", fmt.Sprintf("Build completed in %d s.", seconds))
	repo := meta.Repos[app]
	id := stamp + "-" + repo.Head[:min(len(repo.Head), 12)]
	if repo.Dirty {
		id += "-dirty"
	}
	dir, err := releases(p).directory(".")
	if err != nil {
		return nil, problem("filesystem", "Could not open the releases directory.")
	}
	defer dir.Close()
	if _, err = copySubtree(t.ctx, output, dir, id, ".", releaseMode, data); err != nil {
		return nil, problem("filesystem", "Could not copy the isolated release. Production is unchanged.")
	}
	t.info("release.copy", "Release "+id+" is ready.")
	result := map[string]any{"release": id, "buildSeconds": seconds}
	if issue := t.activate(p, id, result); issue != nil {
		return result, issue
	}
	previous, _ := result["previous"].(string)
	removed := pruneBuilds(releases(p), site, true, p.KeepReleases, id, previous)
	snapshots := pruneBuilds(tree{root: p.BuildDir}, site, false, p.KeepSnapshots, stamp)
	if removed+snapshots > 0 {
		t.info("release.prune", fmt.Sprintf("Removed %d old releases and %d old snapshots.", removed, snapshots))
	}
	t.info("release.deployed", "Deployed "+id+".")
	return result, nil
}

// Stream bounded, redacted build messages on the task goroutine. A slow
// browser or a very chatty build must not block the unit's output pipe.
func (t *task) runBuild(p *config.Production) error {
	lines := make(chan devLine, 128)
	log := func(_, stream, text string) {
		text = strings.TrimSpace(text)
		if text == "" || strings.Contains(text, "│ gzip:") || (strings.HasPrefix(text, "ℹ") && strings.Contains(text, " kB")) || strings.HasPrefix(text, "├─") || strings.HasPrefix(text, "└─") {
			return
		}
		select {
		case lines <- devLine{stream, text}:
		default:
		}
	}
	done := make(chan error, 1)
	go func() {
		if t.s.cfg.Server.Runner == "systemd" {
			ctx, cancel := context.WithCancel(t.ctx)
			stopped := make(chan struct{})
			go func() { defer close(stopped); t.s.followJournal(ctx, p.BuildUnit, "0", log) }()
			defer func() { cancel(); <-stopped; close(lines) }()
		} else {
			defer close(lines)
		}
		done <- t.s.units.onceLogged(t.ctx, p.BuildUnit, time.Duration(p.BuildTimeoutSecs)*time.Second, log)
	}()
	sent := 0
	for line := range lines {
		if sent >= 120 {
			continue
		}
		level := "info"
		if line.stream == "stderr" {
			level = "warn"
		}
		t.event(level, "build.log", line.text)
		sent++
	}
	return <-done
}
