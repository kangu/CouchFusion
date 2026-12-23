//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

const prodURL = sitePath + "/prod"
const oldRelease = "20260402T121718Z-0123456789ab"

func releaseFixture(t *testing.T, s *server, build string, health func(string) int) (*config.Production, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	www := filepath.Join(dir, "www")
	buildDir := filepath.Join(dir, "build")
	if err := os.MkdirAll(buildDir, 0755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(www, "releases", oldRelease, "server/index.mjs"), "old")
	putFile(t, filepath.Join(www, "releases", oldRelease, "release.json"), `{"app":"blog","snapshot":"20260402T121718Z","repos":{"apps/blog":{"head":"0123456789ab","dirty":false}}}`)
	if err := os.Symlink("releases/"+oldRelease, filepath.Join(www, "current")); err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" || r.Header.Get("Accept") != "text/html" {
			t.Error("wrong probe")
		}
		link, err := os.Readlink(filepath.Join(www, "current"))
		if err != nil {
			t.Error("non-atomic switch")
		}
		count.Add(1)
		w.WriteHeader(health(filepath.Base(link)))
	}))
	t.Cleanup(h.Close)
	zero := uint64(0)
	p := &config.Production{WWWDir: www, BuildDir: buildDir, Port: h.Listener.Addr().(*net.TCPAddr).Port, Unit: "cf-site@blog.service", BuildUnit: "cf-build@blog.service",
		MinMemoryMiB: &zero, MinDiskGiB: &zero, ProbePath: "/probe", KeepReleases: 2, KeepSnapshots: 1,
		BuildTimeoutSecs: 5, PreviewPort: 9189, PublicURL: "https://example.test"}
	s.cfg.Site("blog").Prod = p
	s.cfg.Toolchain.Systemctl = script(t, filepath.Join(dir, "show"), "echo ActiveState=active")
	s.cfg.ProcessGroup = map[string]config.LocalUnit{
		p.Unit:      {CWD: www, Argv: []string{"/bin/sh", "-c", "exec sleep 60"}},
		p.BuildUnit: {CWD: buildDir, Argv: []string{script(t, filepath.Join(dir, "build-it"), build)}},
	}
	s.releaseTiming = releaseTiming{active: 300 * time.Millisecond, health: 250 * time.Millisecond, interval: 10 * time.Millisecond}
	return p, &count
}

const fakeBuild = `cd next/apps/blog
test -f package.json
test ! -e .env
test ! -e .env.local
test ! -e .git
test ! -e node_modules
test ! -e .output
test ! -e .couchfusion
test ! -e .nuxt-admin
mkdir -p .output/server/node_modules/lib
echo 'test module' > .output/server/node_modules/lib/index.mjs
ln -s node_modules/lib/index.mjs .output/server/local.mjs
echo 'production' > .output/server/index.mjs
echo 'runtime' > .output/server/exec
chmod 755 .output/server/exec
mkdir -p .output/admin/server .output/dist/server
echo 'admin' > .output/admin/server/index.mjs
echo 'public' > .output/dist/server/index.mjs
echo 'token=superprivate' >&2
echo 'build complete'`

func releaseLink(t *testing.T, p *config.Production) string {
	t.Helper()
	link, err := os.Readlink(filepath.Join(p.WWWDir, "current"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link, "releases/") {
		t.Fatal("unexpected target", link)
	}
	return strings.TrimPrefix(link, "releases/")
}

func TestProductionRejectsUnconfiguredUnsafeAndResourceStarved(t *testing.T) {
	s := testServer(t)
	checkError(t, get(s, prodURL), 404, "not_found")
	checkError(t, post(s, prodURL+"/deploy", `{"confirm":"blog"}`), 404, "not_found")
	p, probes := releaseFixture(t, s, "exit 1", func(string) int { return 200 })
	checkError(t, post(s, prodURL+"/deploy", `{"confirm":"other"}`), 422, "validation")
	for _, id := range []string{"../other", "unknown", "-x", "other/thing", "outside"} {
		if id == "outside" {
			outside := t.TempDir()
			putFile(t, filepath.Join(outside, "server/index.mjs"), "outside")
			if err := os.Symlink(outside, filepath.Join(p.WWWDir, "releases/outside")); err != nil {
				t.Fatal(err)
			}
		}
		checkError(t, post(s, prodURL+"/rollback", fmt.Sprintf(`{"releaseId":%q,"confirm":"blog"}`, id)), 404, "not_found")
	}
	checkError(t, post(s, prodURL+"/rollback", fmt.Sprintf(`{"releaseId":%q,"confirm":"blog"}`, oldRelease)), 422, "validation")
	huge := uint64(1 << 50)
	p.MinDiskGiB = &huge
	checkError(t, post(s, prodURL+"/deploy", `{"confirm":"blog"}`), 409, "conflict")
	if probes.Load() != 0 || releaseLink(t, p) != oldRelease {
		t.Fatal("invalid request reached activation")
	}
}

func TestProductionSnapshotBuildSwitchHealthPruneAndRollback(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	for _, file := range []string{".env", ".env.local", "node_modules/x", ".couchfusion/request/context.json", ".nuxt-admin/x", ".output/server/index.mjs"} {
		putFile(t, filepath.Join(root, file), "excluded")
	}
	putFile(t, filepath.Join(root, "uncommitted.vue"), "change")
	putFile(t, filepath.Join(s.cfg.Workspace.Root, "layers/nuxt.config.ts"), "layer")
	s.cfg.Workspace.Repos = append(s.cfg.Workspace.Repos, "layers")
	p, probes := releaseFixture(t, s, fakeBuild, func(string) int { return 200 })
	stale := "20260101T010000Z-000000000000"
	putFile(t, filepath.Join(p.WWWDir, "releases", stale, "release.json"), `{"app":"blog","snapshot":"20260101T010000Z"}`)
	putFile(t, filepath.Join(p.WWWDir, "releases", "operator-data", "keep"), "keep")
	putFile(t, filepath.Join(p.BuildDir, "20260101T010000Z/release.json"), `{"app":"blog","snapshot":"20260101T010000Z"}`)
	before := dataOf[prodView](t, get(s, prodURL))
	if before.Current != oldRelease || before.PreviewURL != "https://demo.example.test:9189/" || before.PublicURL != "https://example.test" || !before.Admission.OK || len(before.Dev) == 0 || !before.Dev[0].Changed {
		t.Fatalf("bad release view %+v", before)
	}
	j := postJob(t, s, prodURL+"/deploy", `{"confirm":"blog"}`)
	events, _ := json.Marshal(j.Events)
	if !strings.Contains(string(events), "build complete") || strings.Contains(string(events), "superprivate") {
		t.Fatal("missing or unredacted build log")
	}
	var result struct{ Release, Previous string }
	if json.Unmarshal(j.Result, &result) != nil || result.Previous != oldRelease || !strings.HasSuffix(result.Release, "-dirty") || j.Type != "release.deploy" || probes.Load() != 3 {
		t.Fatalf("unexpected deployment %s %d", j.Result, probes.Load())
	}
	if releaseLink(t, p) != result.Release {
		t.Fatal("wrong activation")
	}
	release := filepath.Join(p.WWWDir, "releases", result.Release)
	for _, name := range []string{"admin", "dist"} {
		if _, err := os.Stat(filepath.Join(release, name, "server/index.mjs")); err != nil {
			t.Error("missing paired output", err)
		}
	}
	for name, want := range map[string]os.FileMode{"release.json": 0640, "server": 0750, "server/node_modules/lib/index.mjs": 0640, "server/exec": 0750} {
		info, err := os.Stat(filepath.Join(release, name))
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s permissions %v %v", name, info, err)
		}
	}
	if target, err := os.Readlink(filepath.Join(release, "server/local.mjs")); err != nil || target != "node_modules/lib/index.mjs" {
		t.Fatal("lost relative dependency link", err)
	}
	for _, name := range []string{"layers/nuxt.config.ts", "apps/blog/uncommitted.vue", "release.json"} {
		if _, err := os.Stat(filepath.Join(p.BuildDir, "next", name)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(p.WWWDir, "releases", stale)); !os.IsNotExist(err) {
		t.Error("stale release retained")
	}
	if _, err := os.Stat(filepath.Join(p.WWWDir, "releases/operator-data/keep")); err != nil {
		t.Error("pruned unrelated data")
	}
	if _, err := os.Stat(filepath.Join(p.BuildDir, "20260101T010000Z")); !os.IsNotExist(err) {
		t.Error("stale snapshot retained")
	}
	view := dataOf[prodView](t, get(s, prodURL))
	if view.Current != result.Release || len(view.Releases) < 2 || !view.Releases[0].AppDirty || view.Releases[0].AppHead != fixtureGit(t, root, "rev-parse", "HEAD") {
		t.Fatal("deployed metadata missing")
	}
	putFile(t, filepath.Join(root, "uncommitted.vue"), "after")
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(root, "uncommitted.vue"), future, future); err != nil {
		t.Fatal(err)
	}
	view = dataOf[prodView](t, get(s, prodURL))
	if !view.Dev[0].Changed || view.Dev[0].ChangedFileCount == 0 {
		t.Fatal("missed edit since snapshot")
	}
	rollback := postJob(t, s, prodURL+"/rollback", fmt.Sprintf(`{"releaseId":%q,"confirm":"blog"}`, oldRelease))
	if rollback.Type != "release.rollback" || releaseLink(t, p) != oldRelease || probes.Load() != 6 {
		t.Fatal("rollback was not health checked")
	}
}

func TestProductionFailureNeverLeavesUnhealthyTarget(t *testing.T) {
	for _, tc := range []struct {
		name, build string
		switched    bool
	}{
		{"failed build", "exit 5", false},
		{"missing entry", "exit 0", false},
		{"linked entry", `cd next/apps/blog; mkdir -p .output/server; ln -s /etc/passwd .output/server/index.mjs`, false},
		{"escaping release symlink", fakeBuild + "\nln -s ../../../../outside .output/server/bad", false},
		{"unhealthy deployment", fakeBuild, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			testRepo(t, s)
			p, probes := releaseFixture(t, s, tc.build, func(id string) int {
				if id == oldRelease {
					return 200
				}
				return 503
			})
			j := waitJob(t, s, dataOf[jobs.Snapshot](t, post(s, prodURL+"/deploy", `{"confirm":"blog"}`)).ID)
			if j.Status != jobs.Failed || releaseLink(t, p) != oldRelease {
				t.Fatalf("failed deployment left wrong release %v", j.Error)
			}
			if tc.switched {
				if probes.Load() < 4 || !strings.Contains(string(j.Result), `"rolledBackTo":"`+oldRelease+`"`) {
					t.Fatal("missing recovery", j.Error, string(j.Result))
				}
			} else if probes.Load() != 0 {
				t.Fatal("switched after invalid build")
			}
		})
	}
}

func TestUnhealthyManualRollbackRestoresLastRelease(t *testing.T) {
	s := testServer(t)
	p, _ := releaseFixture(t, s, "exit 1", func(id string) int {
		if id == oldRelease {
			return 200
		}
		return 500
	})
	putFile(t, filepath.Join(p.WWWDir, "releases/bad/server/index.mjs"), "bad")
	j := waitJob(t, s, dataOf[jobs.Snapshot](t, post(s, prodURL+"/rollback", `{"releaseId":"bad","confirm":"blog"}`)).ID)
	if j.Status != jobs.Failed || releaseLink(t, p) != oldRelease || !strings.Contains(string(j.Result), "rolledBackTo") {
		t.Fatal("failed rollback did not restore old target", j.Error)
	}
}

func TestCancelAfterSwitchStillRestoresPreviousProduction(t *testing.T) {
	s := testServer(t)
	testRepo(t, s)
	switched := make(chan struct{}, 1)
	p, _ := releaseFixture(t, s, fakeBuild, func(id string) int {
		if id == oldRelease {
			return 200
		}
		select {
		case switched <- struct{}{}:
		default:
		}
		return 503
	})
	s.releaseTiming.health = 5 * time.Second
	j := dataOf[jobs.Snapshot](t, post(s, prodURL+"/deploy", `{"confirm":"blog"}`))
	select {
	case <-switched:
	case <-time.After(3 * time.Second):
		t.Fatal("no switch before cancellation")
	}
	if w := post(s, api+"/jobs/"+j.ID+"/cancel", "{}"); w.Code != 202 {
		t.Fatal(w.Body)
	}
	terminal := waitJob(t, s, j.ID)
	if terminal.Status != jobs.Cancelled || releaseLink(t, p) != oldRelease || !strings.Contains(string(terminal.Result), oldRelease) {
		t.Fatal("cancellation left unverified target live", terminal.Error)
	}
}

func TestFailedFirstReleaseDeactivatesUnverifiedBuild(t *testing.T) {
	s := testServer(t)
	testRepo(t, s)
	p, _ := releaseFixture(t, s, fakeBuild, func(string) int { return 500 })
	if err := os.Remove(filepath.Join(p.WWWDir, "current")); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, s, dataOf[jobs.Snapshot](t, post(s, prodURL+"/deploy", `{"confirm":"blog"}`)).ID)
	if j.Status != jobs.Failed {
		t.Fatal("bad first deployment succeeded")
	}
	if _, err := os.Lstat(filepath.Join(p.WWWDir, "current")); !os.IsNotExist(err) {
		t.Fatal("unhealthy first target still selected")
	}
	if st, err := s.units.state(t.Context(), p.Unit); err != nil || st.running() {
		t.Fatal("unhealthy service still running")
	}
}
