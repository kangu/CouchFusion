//go:build linux || darwin

package managed

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

const repoPath = wsPath + "/repos/apps%2Fblog"

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.test", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file"}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %s: %v %s", args[0], err, output)
	}
	return strings.TrimSpace(string(output))
}

func testRepo(t *testing.T, s *server) string {
	t.Helper()
	root := prepareSite(t, s)
	putFile(t, filepath.Join(root, "notes file"), "original\n")
	putFile(t, filepath.Join(root, "leave alone"), "untouched\n")
	fixtureGit(t, root, "init", "-q", "-b", "main")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fixture")
	return root
}

func postJob(t *testing.T, s *server, path, body string) jobs.Snapshot {
	t.Helper()
	w := post(s, path, body)
	if w.Code != 202 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	j := dataOf[jobs.Snapshot](t, w)
	result := waitJob(t, s, j.ID)
	if result.Status != jobs.Succeeded {
		t.Fatalf("%s failed: %+v", path, result.Error)
	}
	return result
}

func TestManagedGitStatusDiffAndSelectiveCommit(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	putFile(t, filepath.Join(root, "notes file"), "edited\n")
	putFile(t, filepath.Join(root, "leave alone"), "staged separately\n")
	fixtureGit(t, root, "add", "leave alone")
	putFile(t, filepath.Join(root, "*.md"), "literal filename\n")
	putFile(t, filepath.Join(root, "other.md"), "not included\n")
	putFile(t, filepath.Join(root, ".env"), "PRIVATE=private\n")
	list := dataOf[[]repoSummary](t, get(s, wsPath+"/repos"))
	if len(list) != 1 || list[0].ID != "apps/blog" || list[0].Dirty != 5 || list[0].Branch != "main" || list[0].Head == nil || list[0].Head.Subject != "fixture" {
		t.Fatalf("unexpected repositories %+v", list)
	}
	status := dataOf[repoStatus](t, get(s, repoPath+"/status"))
	if status.HasRemote || len(status.Files) != 5 || status.PushBranches == nil {
		t.Fatalf("bad repo status %+v", status)
	}
	for _, item := range []struct{ name, want string }{{"notes file", "+edited"}, {"*.md", "+literal filename"}} {
		diff := dataOf[repoDiff](t, get(s, repoPath+"/diff?path="+url.QueryEscape(item.name)))
		if diff.Truncated || diff.Binary || !strings.Contains(diff.Diff, item.want) || strings.Contains(diff.Diff, "+not included") {
			t.Fatalf("bad literal diff %q", diff.Diff)
		}
	}
	checkError(t, get(s, repoPath+"/diff?path=.env"), 422, "validation")
	checkError(t, get(s, repoPath+"/diff?path=missing"), 404, "not_found")
	checkError(t, get(s, wsPath+"/repos/apps%2Fother/status"), 404, "not_found")
	commit := func(head, paths string) string {
		return fmt.Sprintf(`{"expectedHead":%q,"paths":%s,"message":"Update notes"}`, head, paths)
	}
	checkError(t, post(s, repoPath+"/commit", commit("old", `["notes file"]`)), 409, "conflict")
	checkError(t, post(s, repoPath+"/commit", commit(status.Head.SHA, `[".env"]`)), 422, "validation")
	checkError(t, post(s, repoPath+"/commit", commit(status.Head.SHA, `["../outside"]`)), 422, "validation")
	j := postJob(t, s, repoPath+"/commit", commit(status.Head.SHA, `["notes file","*.md"]`))
	if !strings.Contains(string(j.Result), fixtureGit(t, root, "rev-parse", "HEAD")) {
		t.Fatal("missing commit SHA")
	}
	if names := fixtureGit(t, root, "log", "-1", "--format=", "--name-only"); names != "*.md\nnotes file" {
		t.Fatalf("committed %q", names)
	}
	if names := fixtureGit(t, root, "diff", "--cached", "--name-only"); names != "leave alone" {
		t.Fatal("changed the user's index")
	}
	if !strings.Contains(fixtureGit(t, root, "log", "-1", "--format=%B"), "Committed-Via: couchfusion-cp") {
		t.Fatal("missing trailer")
	}
}

func TestGitDiscardOnlyUnstagedTrackedFiles(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	head := fixtureGit(t, root, "rev-parse", "HEAD")
	putFile(t, filepath.Join(root, "leave alone"), "staged")
	fixtureGit(t, root, "add", "leave alone")
	putFile(t, filepath.Join(root, "untracked"), "untracked")
	if err := os.Remove(filepath.Join(root, "notes file")); err != nil {
		t.Fatal(err)
	}
	req := func(h, name string) string { return fmt.Sprintf(`{"expectedHead":%q,"paths":[%q]}`, h, name) }
	path := repoPath + "/discard"
	for _, name := range []string{"leave alone", "untracked", "../file"} {
		checkError(t, post(s, path, req(head, name)), 422, "validation")
	}
	checkError(t, post(s, path, req("stale", "notes file")), 409, "conflict")
	j := dataOf[jobs.Snapshot](t, post(s, path, req(head, "notes file")))
	b, err := os.ReadFile(filepath.Join(root, "notes file"))
	if err != nil || j.Status != jobs.Succeeded || string(b) != "original\n" {
		t.Fatal("failed to restore a deletion")
	}
}

func TestManagedGitRejectsUnsafeConfigAndSymlinks(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	for _, key := range []string{"core.hooksPath", "core.fsmonitor", "diff.tool.command", "filter.demo.smudge", "credential.helper", "url.something.insteadOf", "http.proxy", "remote.origin.uploadpack"} {
		fixtureGit(t, root, "config", "--local", key, "/not-allowed")
		checkError(t, get(s, repoPath+"/status"), 502, "git")
		fixtureGit(t, root, "config", "--local", "--unset-all", key)
	}
	if err := os.Rename(root, root+"-other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"-other", root); err != nil {
		t.Fatal(err)
	}
	checkError(t, get(s, repoPath+"/status"), 404, "not_found")
}

func TestManagedRemoteRoundTripRequiresExactURLAndTypedBranch(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "-q", "-b", "main")
	target := "file://" + remote
	fixtureGit(t, root, "remote", "add", "origin", target)
	s.cfg.Git.AllowFileRemotes = true
	s.cfg.Git.Remotes = []config.Remote{{Repo: "apps/blog", Remote: "origin", URL: target, Branches: []string{"main"}}}
	checkError(t, post(s, repoPath+"/push", `{"branch":"main","confirm":"other"}`), 422, "validation")
	checkError(t, post(s, repoPath+"/push", `{"branch":"other","confirm":"other"}`), 422, "validation")
	postJob(t, s, repoPath+"/push", `{"branch":"main","confirm":"main"}`)
	st := dataOf[repoStatus](t, get(s, repoPath+"/status"))
	if st.Upstream != "origin/main" || st.Ahead == nil || *st.Ahead != 0 || st.Behind == nil || *st.Behind != 0 {
		t.Fatalf("missing tracking %+v", st)
	}
	peer := t.TempDir()
	fixtureGit(t, peer, "clone", "-q", target, ".")
	putFile(t, filepath.Join(peer, "peer.txt"), "peer")
	fixtureGit(t, peer, "add", "peer.txt")
	fixtureGit(t, peer, "commit", "-qm", "peer")
	fixtureGit(t, peer, "push", "-q", "origin", "main")
	postJob(t, s, repoPath+"/fetch", "{}")
	st = dataOf[repoStatus](t, get(s, repoPath+"/status"))
	if st.Behind == nil || *st.Behind != 1 {
		t.Fatal("fetch did not update tracking refs")
	}
	postJob(t, s, repoPath+"/pull", "{}")
	if fixtureGit(t, root, "rev-parse", "HEAD") != fixtureGit(t, peer, "rev-parse", "HEAD") {
		t.Fatal("pull did not fast-forward")
	}
	fixtureGit(t, root, "remote", "set-url", "--push", "origin", target+".different")
	checkError(t, post(s, repoPath+"/push", `{"branch":"main","confirm":"main"}`), 422, "config")
	fixtureGit(t, root, "remote", "set-url", "origin", target+".different")
	checkError(t, post(s, repoPath+"/fetch", "{}"), 422, "config")
}

func TestWorkbenchNotesReferOnlyToOutstandingFiles(t *testing.T) {
	s := testServer(t)
	root := testRepo(t, s)
	putFile(t, filepath.Join(root, "notes file"), "updated")
	for i, elapsed := range []time.Duration{-time.Hour, time.Hour} {
		j := jobs.Snapshot{ID: fmt.Sprint(i), Type: "llm.request", SiteID: "blog", Status: jobs.Succeeded, CreatedAt: time.Now(), CompletedAt: time.Now().Add(elapsed), Result: json.RawMessage(`{"changedFiles":["notes file","gone"],"summary":"Update note. Details here."}`)}
		if err := s.store.Save(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	st := dataOf[repoStatus](t, get(s, repoPath+"/status"))
	if len(st.WorkbenchNotes) != 1 || st.WorkbenchNotes[0].Title != "Update note" || st.WorkbenchNotes[0].JobID != "1" || len(st.WorkbenchNotes[0].Files) != 1 {
		t.Fatalf("bad notes %+v", st.WorkbenchNotes)
	}
}
