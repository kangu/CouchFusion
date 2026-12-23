//go:build linux || darwin

package managed

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type changeSelection struct {
	Paths        []string `json:"paths"`
	ExpectedHead string   `json:"expectedHead"`
}

func (g repository) validateSelection(ctx context.Context, selection changeSelection, discard bool) *controlapi.Error {
	if len(selection.Paths) < 1 || len(selection.Paths) > 1000 {
		return problem("validation", "Select 1–1000 files.")
	}
	st, err := g.status(ctx)
	if err != nil {
		return err
	}
	head := ""
	if st.Head != nil {
		head = st.Head.SHA
	}
	if head != selection.ExpectedHead || (discard && head == "") {
		return &controlapi.Error{Code: "conflict", Message: "The repository HEAD changed. Refresh first.", Fields: map[string]any{"head": head}}
	}
	root := tree{root: g.s.cfg.Workspace.Root, prefix: g.id}
	for _, name := range selection.Paths {
		f := st.find(name)
		if f == nil || deniedPath(name) || root.isDir(name) {
			return problem("validation", "Select changed files that are safe to commit or restore.")
		}
		if discard && !(f.Index == "." && (f.Worktree == "M" || f.Worktree == "D")) {
			return problem("validation", "Discard only unstaged changes to tracked files.")
		}
	}
	return nil
}

func (g repository) commit(t *task, message string, selection changeSelection) (any, *controlapi.Error) {
	if err := g.check(t.ctx); err != nil {
		return nil, err
	}
	if err := g.validateSelection(t.ctx, selection, false); err != nil {
		return nil, err
	}
	t.info("git.commit", "Committing "+strconv.Itoa(len(selection.Paths))+" selected files in "+g.id+".")
	// A staged deletion need not exist in the index or the working tree anymore.
	raw, err := g.run(t.ctx, append([]string{"ls-files", "-z", "--cached", "--"}, selection.Paths...)...)
	if err != nil {
		return nil, err
	}
	indexed := map[string]bool{}
	for name := range strings.SplitSeq(string(raw), "\x00") {
		indexed[name] = true
	}
	var add []string
	for _, name := range selection.Paths {
		if _, err := os.Lstat(filepath.Join(g.dir, name)); err == nil || indexed[name] {
			add = append(add, name)
		}
	}
	if len(add) > 0 {
		if _, err = g.run(t.ctx, append([]string{"add", "--"}, add...)...); err != nil {
			return nil, err
		}
	}
	// Preserve the managed commit identity and trailer across the migration.
	args := []string{"-c", "user.name=Radu Stanciu", "-c", "user.email=radu@kangu.ro", "commit", "--no-verify", "--author", "Radu Stanciu <radu@kangu.ro>", "-m", message + "\n\nCommitted-Via: couchfusion-cp\n", "--only", "--"}
	if _, err = g.run(t.ctx, append(args, selection.Paths...)...); err != nil {
		return nil, err
	}
	h := g.head(t.ctx)
	if h == nil {
		return nil, problem("git", "Could not read the committed revision.")
	}
	t.info("git.commit", "Committed "+h.SHA[:min(12, len(h.SHA))]+".")
	return map[string]string{"sha": h.SHA}, nil
}

type gitAuth struct{ origin, file string }

func (g repository) remoteAuth(ctx context.Context) (*config.Remote, *gitAuth, *controlapi.Error) {
	remote := g.s.cfg.Remote(g.id)
	if remote == nil {
		return nil, nil, problem("validation", "No remote is configured for this repository.")
	}
	// Verify all fetch and push URLs, including any separate pushurl. Never
	// reflect the actual URL to the browser as it might contain credentials.
	for _, args := range [][]string{{"remote", "get-url", "--all", remote.Remote}, {"remote", "get-url", "--push", "--all", remote.Remote}} {
		raw, err := g.run(ctx, args...)
		if err != nil || strings.TrimSuffix(string(raw), "\n") != remote.URL {
			return nil, nil, problem("config", "The Git remote does not match server.toml.")
		}
	}
	if remote.Credential == "" {
		return remote, nil, nil
	}
	base := g.s.cfg.Git.CredentialsDir
	if base == "" {
		base = os.Getenv("CREDENTIALS_DIRECTORY")
	}
	if !filepath.IsAbs(base) {
		return nil, nil, problem("config", "Git credentials directory is unavailable.")
	}
	file := filepath.Join(base, remote.Credential)
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, nil, problem("config", "The Git credential file is unavailable.")
	}
	u, err := url.Parse(remote.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, nil, problem("config", "Invalid remote origin.")
	}
	return remote, &gitAuth{"https://" + u.Host, file}, nil
}

type pushRequest struct {
	Branch  string `json:"branch"`
	Confirm string `json:"confirm"`
}

func (g repository) validateRemote(ctx context.Context, op string, req pushRequest) (string, *controlapi.Error) {
	remote, _, err := g.remoteAuth(ctx)
	if err != nil {
		return "", err
	}
	st, err := g.status(ctx)
	if err != nil {
		return "", err
	}
	if !config.ValidBranch(st.Branch) {
		return "", problem("validation", "Select a valid branch first.")
	}
	if op == "push" && (req.Branch != st.Branch || req.Confirm != req.Branch || !slices.Contains(remote.Branches, req.Branch)) {
		return "", problem("validation", "Type the name of the checked-out, allowed branch to confirm the push.")
	}
	return st.Branch, nil
}

func (g repository) remoteAction(t *task, op, branch string) (any, *controlapi.Error) {
	if err := g.check(t.ctx); err != nil {
		return nil, err
	}
	remote, auth, err := g.remoteAuth(t.ctx)
	if err != nil {
		return nil, err
	}
	current, err := g.run(t.ctx, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(string(current)) != branch {
		return nil, problem("conflict", "The checked-out branch changed.")
	}
	name := remote.Remote
	t.info("git."+op, "Running "+op+" for "+g.id+" on "+branch+".")
	if op == "push" {
		ref := "refs/heads/" + branch
		if _, err = g.runWith(t.ctx, auth, "push", "--porcelain", "--no-verify", "--no-follow-tags", name, ref+":"+ref); err != nil {
			return nil, err
		}
		if _, err = g.run(t.ctx, "branch", "--set-upstream-to="+name+"/"+branch, branch); err != nil {
			return nil, err
		}
	} else {
		// Restrict fetch destinations to remote-tracking refs. Never update a
		// checked-out branch from a repository-controlled refspec.
		if _, err = g.runWith(t.ctx, auth, "fetch", "--prune", "--no-tags", "--no-write-fetch-head", "--refmap=", name, "refs/heads/*:refs/remotes/"+name+"/*"); err != nil {
			return nil, err
		}
		if op == "fetch" {
			return map[string]any{}, nil
		}
		if _, err = g.run(t.ctx, "merge", "--ff-only", "--no-edit", "refs/remotes/"+name+"/"+branch); err != nil {
			return nil, err
		}
	}
	head := g.head(t.ctx)
	if head == nil {
		return nil, problem("git", "Unable to read the new revision.")
	}
	return map[string]string{"sha": head.SHA}, nil
}
