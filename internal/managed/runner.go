//go:build linux || darwin

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/prompt"
	"github.com/nuxt-apps/couchfusion/internal/managed/config"
)

type runSpec struct {
	image           *string // in-memory handoff only, never serialized into the spec
	JobID           string  `json:"jobId"`
	Screenshot      bool    `json:"screenshot,omitempty"`
	Prompt          string  `json:"prompt"`
	ThreadID        string  `json:"threadId,omitempty"`
	Kind            string  `json:"kind"`
	Model           string  `json:"model,omitempty"`
	ReasoningEffort string  `json:"reasoningEffort,omitempty"`
}

var agentID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func validPrompt(text string) bool {
	n := len(strings.TrimSpace(text))
	return n > 0 && n <= prompt.MaxPromptBytes
}

func (spec runSpec) valid() bool {
	return agentID.MatchString(spec.JobID) && validPrompt(spec.Prompt) &&
		(!spec.Screenshot || (spec.Kind == "request" && spec.ThreadID == "")) &&
		(spec.ThreadID == "" || agentID.MatchString(spec.ThreadID)) &&
		(spec.Kind == "" || spec.Kind == "component" || spec.Kind == "request") &&
		(spec.Model == "" || config.ValidModel(spec.Model)) &&
		(spec.ReasoningEffort == "" || config.ValidEffort(spec.ReasoningEffort))
}

func (spec runSpec) text() string {
	if spec.ThreadID != "" {
		return strings.TrimSpace(spec.Prompt)
	}
	if spec.Kind == "request" {
		return prompt.ManagedRequest(spec.Prompt)
	}
	return prompt.ManagedComponent(spec.Prompt)
}

// RunAgent is the entry point of cf-agent@. It runs under the separate agent
// account, with no controller configuration, database handle or dev token.
func RunAgent(ctx context.Context, app, specDir, workspace, codex string, out io.Writer) error {
	if !config.ValidSlug(app) || !filepath.IsAbs(specDir) || !filepath.IsAbs(workspace) || !filepath.IsAbs(codex) {
		return errors.New("invalid agent arguments")
	}
	raw, err := (tree{root: specDir}).read(app+".json", 256<<10)
	if err != nil {
		return errors.New("could not read agent spec")
	}
	var spec runSpec
	if json.Unmarshal(raw, &spec) != nil || !spec.valid() {
		return errors.New("invalid agent spec")
	}
	if !(tree{root: workspace}).isDir("apps/" + app) {
		return errors.New("invalid application root")
	}
	dir := filepath.Join(workspace, "apps", app)
	if spec.Screenshot {
		return runScreenshot(ctx, spec, specDir, dir, codex, out)
	}
	args := []string{"exec", "--json", "--skip-git-repo-check", "-C", dir,
		"--sandbox", "workspace-write", "-c", `approval_policy="never"`,
		"-c", "sandbox_workspace_write.network_access=false", "-c", "notify=[]"}
	if spec.Model != "" {
		args = append(args, "-m", spec.Model)
	}
	if spec.ReasoningEffort != "" {
		args = append(args, "-c", `model_reasoning_effort="`+spec.ReasoningEffort+`"`)
	}
	if spec.ThreadID != "" {
		args = append(args, "resume", spec.ThreadID)
	}
	cmd := exec.CommandContext(ctx, codex, append(args, "-")...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(spec.text())
	cmd.Stdout = out
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}
