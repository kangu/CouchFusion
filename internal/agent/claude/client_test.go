package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
)

func TestClaudeFixture(t *testing.T) {
	mode := os.Getenv("CF_CLAUDE_FIXTURE")
	if mode == "" {
		return
	}
	args := strings.Join(os.Args[3:], " ")
	if args == "--version" {
		fmt.Println("2.1.355 (Claude Code)")
	} else if args == "--help" {
		fmt.Println("--safe-mode --strict-mcp-config --json-schema --no-session-persistence --permission-mode --tools")
	} else if strings.HasSuffix(args, "auth status") {
		if mode == "signed-out" {
			fmt.Print(`{"loggedIn":false,"email":"private@example.test"}`)
			os.Exit(1)
		}
		method := "claude.ai"
		if mode == "api" {
			method = "api_key"
		}
		fmt.Printf(`{"loggedIn":true,"authMethod":%q,"apiProvider":"firstParty","email":"private@example.test"}`, method)
	} else {
		for _, required := range []string{"-p", "--safe-mode", "--tools  ", "--strict-mcp-config", "--permission-mode dontAsk", "--output-format json", "--no-session-persistence", "--json-schema"} {
			if !strings.Contains(args, required) {
				os.Exit(2)
			}
		}
		cwd, _ := os.Getwd()
		if strings.Contains(args, "Test request") || strings.Contains(args, "--dangerously") || cwd == os.Getenv("CF_SITE") {
			os.Exit(2)
		}
		input, _ := io.ReadAll(os.Stdin)
		if !strings.Contains(string(input), "Test request") || !strings.Contains(string(input), "builderFieldMeta") {
			os.Exit(2)
		}
		if mode == "error" {
			fmt.Print(`{"is_error":true,"result":"fake-secret"}`)
			fmt.Fprint(os.Stderr, "fake-secret")
			os.Exit(1)
		}
		if mode == "invalid" {
			fmt.Print(`{"structured_output":{"name":"../escape","source":"<template></template>"}}`)
			os.Exit(0)
		}
		if mode == "oversize" {
			fmt.Print(strings.Repeat("X", 1000000))
			os.Exit(0)
		}
		if mode == "followup" {
			if !strings.Contains(string(input), "First version") {
				os.Exit(2)
			}
			fmt.Print(`{"is_error":false,"result":"{\"name\":\"TestBanner\",\"source\":\"<template><p>Second version</p></template>\"}"}`)
		} else {
			fmt.Print(`{"is_error":false,"structured_output":{"name":"TestBanner","source":"<template><p>First version</p></template>"}}`)
		}
	}
	os.Exit(0)
}

func fixture(mode, site string) Client {
	return Client{command: func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestClaudeFixture$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "CF_CLAUDE_FIXTURE="+mode, "CF_SITE="+site)
		return cmd
	}}
}

func TestChecksOnlyLocalSubscription(t *testing.T) {
	for _, mode := range []string{"ready", "api", "signed-out"} {
		health := fixture(mode, "").Check(t.Context())
		if health.Provider != "claude" || health.Available != (mode == "ready") || health.Version != "2.1.355" {
			t.Fatalf("mode %s: %#v", mode, health)
		}
		if !health.Available && health.Status != model.AgentUnauthenticated {
			t.Fatal(health.Status)
		}
		if data, _ := json.Marshal(health); strings.Contains(string(data), "private@") {
			t.Fatal("exposed account identifier")
		}
	}
}

func TestProposalRequiresApprovalAndProtectsLocalChanges(t *testing.T) {
	root := t.TempDir()
	first, err := fixture("ready", root).Draft(t.Context(), root, Component{}, "Test request")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "app", "components", "content", "TestBanner.vue")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("unapproved component installed")
	}
	saved, err := first.Apply(root, Component{})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || !strings.Contains(string(data), "First version") {
		t.Fatal("approved component missing")
	}
	if _, err := first.Apply(root, Component{}); err == nil {
		t.Fatal("replaced existing component")
	}
	follow, err := fixture("followup", root).Draft(t.Context(), root, saved, "Test request")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := follow.Apply(root, saved); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), "Second version") {
		t.Fatal("follow-up was not applied")
	}
	if err := os.WriteFile(target, []byte("Manual work"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := follow.Apply(root, saved); err == nil {
		t.Fatal("overwrote a later edit")
	}
	if _, err := fixture("followup", root).Draft(t.Context(), root, saved, "Test request"); err == nil {
		t.Fatal("sent a manually changed file to the provider")
	}
	if data, _ := os.ReadFile(target); string(data) != "Manual work" {
		t.Fatal("lost local changes")
	}
}

func TestRejectsUnsafeProposals(t *testing.T) {
	root := t.TempDir()
	for _, mode := range []string{"api", "signed-out", "error", "invalid", "oversize"} {
		if _, err := fixture(mode, root).Draft(t.Context(), root, Component{}, "Test request"); err == nil || strings.Contains(err.Error(), "fake-secret") {
			t.Fatalf("%s: %v", mode, err)
		}
	}
	for _, name := range []string{"../other", "Hero.vue", "sub/Other", "", `..\Parent`} {
		if _, err := (Proposal{Name: name, Source: "<template></template>"}).Apply(root, Component{}); err == nil {
			t.Fatal("accepted unsafe name")
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "app")); err != nil {
		t.Skip(err)
	}
	if _, err := (Proposal{Name: "Hero", Source: "<template></template>"}).Apply(root, Component{}); err == nil {
		t.Fatal("followed symlink")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("wrote outside application")
	}
}

func TestApprovedComponentPublishIsIndependentOfWorkingDirectory(t *testing.T) {
	root, cwd := t.TempDir(), t.TempDir()
	t.Chdir(cwd)
	if err := os.Mkdir("content", 0755); err != nil {
		t.Fatal(err)
	}
	first := Proposal{Name: "Hero", Source: "<template>First</template>"}
	prior, err := first.Apply(root, Component{})
	if err != nil {
		t.Fatal(err)
	}
	next := Proposal{Name: "Hero", Source: "<template>Second</template>"}
	if _, err = next.Apply(root, prior); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, first.Path())); err != nil || string(data) != next.Source {
		t.Fatal("did not update selected site", err)
	}
	if entries, err := os.ReadDir("content"); err != nil || len(entries) != 0 {
		t.Fatal("wrote to process working directory")
	}
}
