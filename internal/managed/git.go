//go:build linux || darwin

package managed

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

type repository struct {
	s       *server
	id, dir string
}

type headInfo struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

type repoInfo struct {
	ID           string    `json:"id"`
	Branch       string    `json:"branch"`
	Head         *headInfo `json:"head,omitempty"`
	HasRemote    bool      `json:"hasRemote"`
	Upstream     string    `json:"upstream,omitempty"`
	Ahead        *int      `json:"ahead,omitempty"`
	Behind       *int      `json:"behind,omitempty"`
	PushBranches []string  `json:"pushBranches"`
}

type repoSummary struct {
	repoInfo
	Path  string `json:"path"`
	Dirty int    `json:"dirty"`
}

type repoFile struct {
	Path      string `json:"path"`
	Index     string `json:"index"`
	Worktree  string `json:"worktree"`
	Untracked bool   `json:"untracked"`
}

type repoStatus struct {
	repoInfo
	Files          []repoFile      `json:"files"`
	WorkbenchNotes []workbenchNote `json:"workbenchNotes,omitempty"`
}

type repoDiff struct {
	Path      string `json:"path"`
	Diff      string `json:"diff"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

func (s *server) repository(id string) repository {
	return repository{s: s, id: id, dir: filepath.Join(s.cfg.Workspace.Root, id)}
}
func (g repository) scope() string {
	if site, ok := strings.CutPrefix(g.id, "apps/"); ok {
		return site
	}
	return "repo:" + g.id
}

func deniedPath(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
		return true
	}
	for segment := range strings.SplitSeq(name, "/") {
		switch segment {
		case ".git", "node_modules", ".output", ".nuxt":
			return true
		}
	}
	base := strings.ToLower(path.Base(name))
	return strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".pem") || base == "auth.json"
}

func riskyGitKey(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "diff.external", "core.sshcommand", "core.pager", "core.editor", "core.hookspath", "core.fsmonitor", "core.askpass", "core.gitproxy", "core.worktree", "core.attributesfile", "core.excludesfile", "sequence.editor", "extensions.worktreeconfig", "commit.gpgsign", "push.gpgsign", "push.pushoption", "push.followtags":
		return true
	}
	for _, prefix := range []string{"include", "filter.", "credential.", "uploadpack.", "gpg.", "url.", "protocol.", "http.", "https.", "submodule.", "pager.", "alias."} {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	if strings.HasPrefix(k, "remote.") {
		for _, suffix := range []string{".proxy", ".uploadpack", ".receivepack", ".vcs", ".mirror", ".promisor"} {
			if strings.HasSuffix(k, suffix) {
				return true
			}
		}
	}
	return strings.HasPrefix(k, "diff.") && (strings.HasSuffix(k, ".command") || strings.HasSuffix(k, ".textconv")) || strings.HasPrefix(k, "merge.") && strings.HasSuffix(k, ".driver")
}

func (g repository) check(ctx context.Context) *controlapi.Error {
	root := tree{root: g.s.cfg.Workspace.Root, prefix: g.id}
	if !root.isDir(".git") {
		return problem("not_found", "Not a managed Git repository.")
	}
	if info, err := fs.Stat(root, ".git/config"); err != nil || !info.Mode().IsRegular() {
		return problem("git", "Cannot safely open the Git configuration.")
	}
	data, err := g.run(ctx, "config", "--local", "--no-includes", "--name-only", "--null", "--list")
	if err != nil {
		return err
	}
	for key := range strings.SplitSeq(string(data), "\x00") {
		if riskyGitKey(key) {
			return problem("git", "The repository contains an unsupported Git configuration setting.")
		}
	}
	return nil
}

// Git operates only in configured repositories, with literal pathspecs, no
// inherited credentials or global configuration, and no hooks or pager.
func (g repository) command(ctx context.Context, auth *gitAuth, args ...string) *exec.Cmd {
	options := []string{"-C", g.dir, "-c", "safe.directory=" + g.dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.pager=cat", "-c", "color.ui=false", "-c", "submodule.recurse=false", "-c", "http.followRedirects=false", "-c", "credential.helper="}
	if runtime.GOOS == "linux" {
		options = append(options, "-c", "core.ignorecase=false")
	}
	if auth != nil {
		// The helper program is fixed. The credential itself stays out of argv and env.
		options = append(options, "-c", "credential."+auth.origin+".helper=!f() { test \"$1\" = get && cat \"$CF_GIT_CREDENTIAL\"; }; f", "-c", "credential.useHttpPath=false")
	}
	cmd := limitedCommand(ctx, g.s.cfg.Toolchain.Git, append(options, args...)...)
	protocols := "https"
	if g.s.cfg.Git.AllowFileRemotes && g.s.cfg.Server.Runner == "process_group" {
		protocols += ":file"
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_SSH_COMMAND=/bin/false", "GIT_LITERAL_PATHSPECS=1", "GIT_ALLOW_PROTOCOL="+protocols, "GIT_NO_LAZY_FETCH=1")
	if auth != nil {
		cmd.Env = append(cmd.Env, "CF_GIT_CREDENTIAL="+auth.file)
	}
	return cmd
}

func (g repository) run(ctx context.Context, args ...string) ([]byte, *controlapi.Error) {
	return g.runWith(ctx, nil, args...)
}

func (g repository) runWith(parent context.Context, auth *gitAuth, args ...string) ([]byte, *controlapi.Error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	cmd := g.command(ctx, auth, args...)
	out := &cappedOutput{limit: 4 << 20}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, problem("git", "The Git command timed out or was cancelled.")
		}
		return nil, problem("git", "Git could not complete the operation. Check the repository and its configuration.")
	}
	if out.exceeded {
		return nil, problem("git", "Git output exceeded the server limit.")
	}
	return out.data.Bytes(), nil
}

func (g repository) head(ctx context.Context) *headInfo {
	raw, err := g.run(ctx, "log", "-1", "--format=%H%x00%s")
	if err != nil {
		return nil
	}
	sha, subject, ok := strings.Cut(strings.TrimRight(string(raw), "\n"), "\x00")
	if !ok {
		return nil
	}
	return &headInfo{SHA: sha, Subject: subject}
}

func parseStatus(data []byte) repoStatus {
	result := repoStatus{Files: []repoFile{}}
	records := strings.Split(string(data), "\x00")
	for i := 0; i < len(records); i++ {
		rec := records[i]
		switch {
		case strings.HasPrefix(rec, "# branch.head "):
			result.Branch = strings.TrimPrefix(rec, "# branch.head ")
		case strings.HasPrefix(rec, "# branch.upstream "):
			result.Upstream = strings.TrimPrefix(rec, "# branch.upstream ")
		case strings.HasPrefix(rec, "# branch.ab "):
			ab := strings.Fields(strings.TrimPrefix(rec, "# branch.ab "))
			if len(ab) == 2 {
				ahead, ea := strconv.Atoi(strings.TrimPrefix(ab[0], "+"))
				behind, eb := strconv.Atoi(strings.TrimPrefix(ab[1], "-"))
				if ea == nil && eb == nil {
					result.Ahead, result.Behind = &ahead, &behind
				}
			}
		case strings.HasPrefix(rec, "? "):
			result.Files = append(result.Files, repoFile{Path: rec[2:], Index: ".", Worktree: "?", Untracked: true})
		case strings.HasPrefix(rec, "1 "), strings.HasPrefix(rec, "2 "), strings.HasPrefix(rec, "u "):
			count := 9
			if rec[0] == '2' {
				count = 10
				i++
			}
			if rec[0] == 'u' {
				count = 11
			}
			parts := strings.SplitN(rec, " ", count)
			if len(parts) == count && len(parts[1]) == 2 {
				xy := parts[1]
				if rec[0] == 'u' {
					xy = "UU"
				}
				result.Files = append(result.Files, repoFile{Path: parts[count-1], Index: xy[:1], Worktree: xy[1:]})
			}
		}
	}
	return result
}

func (g repository) status(ctx context.Context) (repoStatus, *controlapi.Error) {
	raw, err := g.run(ctx, "status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		return repoStatus{}, err
	}
	status := parseStatus(raw)
	status.ID = g.id
	status.Head = g.head(ctx)
	remotes, _ := g.run(ctx, "remote")
	status.HasRemote = len(remotes) > 0
	status.PushBranches = []string{}
	if r := g.s.cfg.Remote(g.id); r != nil {
		status.PushBranches = append(status.PushBranches, r.Branches...)
	}
	return status, nil
}

func (st repoStatus) find(name string) *repoFile {
	for i := range st.Files {
		if st.Files[i].Path == name {
			return &st.Files[i]
		}
	}
	return nil
}

func (g repository) diff(parent context.Context, file repoFile) (repoDiff, *controlapi.Error) {
	ctx, cancel := context.WithTimeout(parent, toolTimeout)
	defer cancel()
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv"}
	if file.Untracked {
		if info, err := fs.Stat(tree{root: g.s.cfg.Workspace.Root, prefix: g.id}, file.Path); err != nil || !info.Mode().IsRegular() {
			return repoDiff{}, problem("validation", "Select a regular file.")
		}
		args = append(args, "--no-index", "--", "/dev/null", file.Path)
	} else {
		args = append(args, "HEAD", "--", file.Path)
	}
	cmd := g.command(ctx, nil, args...)
	out := &cappedOutput{limit: 256 << 10}
	cmd.Stdout = out
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !(file.Untracked && errors.As(err, &exit) && exit.ExitCode() == 1) {
		return repoDiff{}, problem("git", "Could not read the file diff.")
	}
	text := out.data.String()
	if out.exceeded {
		text += "\n… (truncated)\n"
	}
	return repoDiff{Path: file.Path, Diff: text, Binary: strings.Contains(text, "Binary files "), Truncated: out.exceeded}, nil
}

func (s *server) allowedRepo(id string) bool { return slices.Contains(s.cfg.Workspace.Repos, id) }
