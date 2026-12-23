// Package claude uses the unmodified local Claude Code executable. It only
// receives a prompt and, on follow-up, the last approved component. File
// access, approvals and registry rebuilding remain in CouchFusion.
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/agent/prompt"
)

type Client struct {
	command func(context.Context, ...string) *exec.Cmd
}

var versionLine = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+) \(Claude Code\)$`)

const schema = `{"type":"object","properties":{"name":{"type":"string"},"source":{"type":"string"}},"required":["name","source"],"additionalProperties":false}`

var ErrGeneration = errors.New("Claude Code could not return a valid component. Check the local sign-in and try again.")

// Check never returns a profile, CLI diagnostics, environment or secret.
func (c Client) Check(ctx context.Context) model.AgentReadiness {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status := model.AgentReadiness{Provider: model.ProviderClaude, Status: model.AgentLaunchFailed, Problem: "Could not check Claude Code on this machine."}
	output, err := c.run(ctx, "", "--version")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			status.Status, status.Problem = model.AgentMissing, "Install Claude Code on this machine, then check again."
		}
		return status
	}
	match := versionLine.FindStringSubmatch(strings.TrimSpace(string(output)))
	help, err := c.run(ctx, "", "--help")
	if err != nil {
		return status
	}
	if len(match) != 2 || !supportsDrafts(string(help)) {
		status.Status, status.Problem = model.AgentUnsupported, "Update Claude Code to a version with safe mode and structured output."
		return status
	}
	status.Version = match[1]
	data, err := c.run(ctx, "", "--safe-mode", "auth", "status")
	var auth struct {
		LoggedIn    bool   `json:"loggedIn"`
		AuthMethod  string `json:"authMethod"`
		APIProvider string `json:"apiProvider"`
	}
	if json.Unmarshal(data, &auth) != nil {
		return status
	}
	if err != nil || !auth.LoggedIn || auth.AuthMethod != "claude.ai" || auth.APIProvider != "firstParty" {
		status.Status, status.Problem = model.AgentUnauthenticated, "Sign in to Claude Code with your Claude subscription on this machine, then check again."
		return status
	}
	status.Available, status.Status, status.AccountType, status.Problem = true, model.AgentReady, "claude.ai", ""
	return status
}

func supportsDrafts(help string) bool {
	for _, flag := range []string{"--safe-mode", "--tools", "--strict-mcp-config", "--permission-mode", "--no-session-persistence", "--json-schema"} {
		if !strings.Contains(help, flag) {
			return false
		}
	}
	return true
}

func (c Client) Draft(ctx context.Context, siteRoot string, prior Component, instruction string) (Proposal, error) {
	previous, err := prior.read(siteRoot)
	if err != nil {
		return Proposal{}, err
	}
	if !c.Check(ctx).Available {
		return Proposal{}, ErrGeneration
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	input := prompt.ComponentGuide() + "\n\nFor this draft you have no tools. Only return one Vue single-file component with its PascalCase name (no extension) and complete source. CouchFusion handles review, writing and registry rebuild. Include editable props, builder metadata and markers. Use only built-in Vue and Nuxt functionality. Do not fetch resources or add dependencies."
	if prior.Name != "" {
		input += "\nUpdate " + prior.Name + " without renaming it. Its approved source follows.\n" + string(previous)
	}
	input += "\n\nUser request:\n" + instruction
	data, err := c.run(ctx, input, "-p", "--safe-mode", "--tools", "", "--strict-mcp-config", "--permission-mode", "dontAsk", "--no-session-persistence", "--output-format", "json", "--json-schema", schema)
	if err != nil {
		return Proposal{}, ErrGeneration
	}
	var result struct {
		Failed     bool      `json:"is_error"`
		Structured *Proposal `json:"structured_output"`
		Text       string    `json:"result"`
	}
	if json.Unmarshal(data, &result) != nil || result.Failed {
		return Proposal{}, ErrGeneration
	}
	if result.Structured == nil {
		if json.Unmarshal([]byte(result.Text), &result.Structured) != nil {
			return Proposal{}, ErrGeneration
		}
	}
	if result.Structured == nil || !result.Structured.valid(prior) {
		return Proposal{}, ErrGeneration
	}
	if err := result.Structured.checkTarget(siteRoot, prior); err != nil {
		return Proposal{}, err
	}
	return *result.Structured, nil
}

func (c Client) run(ctx context.Context, input string, args ...string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "couchfusion-claude-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var cmd *exec.Cmd
	if c.command != nil {
		cmd = c.command(ctx, args...)
	} else {
		cmd = exec.CommandContext(ctx, "claude", args...)
	}
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(input)
	var output boundedOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	err = cmd.Run()
	return output.data.Bytes(), err
}

type boundedOutput struct{ data bytes.Buffer }

func (out *boundedOutput) Write(p []byte) (int, error) {
	if out.data.Len()+len(p) > 512<<10 {
		return 0, ErrGeneration
	}
	return out.data.Write(p)
}
