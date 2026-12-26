package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/activity"
	"github.com/nuxt-apps/couchfusion/internal/agent/conversations"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/agent/prompt"
	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/preview"
	"github.com/nuxt-apps/couchfusion/internal/processes"
	"github.com/nuxt-apps/couchfusion/internal/project"
	"github.com/nuxt-apps/couchfusion/internal/registry"
)

func TestCodingToolChangeWaitsForOutstandingApprovals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	agent := &agentFake{busy: true}
	service := newServiceForTest(t, Dependencies{AgentConversations: agent, Configs: LocalConfigs{}, GlobalConfigPath: path})
	initial, err := service.GlobalConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root, tool := "/projects", "claude"
	updated, err := service.WriteGlobalConfig(t.Context(), config.Override{Revision: initial.Revision, Workspace: &config.WorkspaceOverride{DefaultRoot: &root}})
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []config.Override{
		{Revision: updated.Revision, Agent: &config.AgentOverride{Provider: &tool}},
		{Revision: updated.Revision, Reset: []string{"agent.provider"}},
	} {
		_, err := service.WriteGlobalConfig(t.Context(), edit)
		var failure *Error
		if !errors.As(err, &failure) || failure.Fields["agent.provider"] == "" {
			t.Fatalf("provider change while busy: %v", err)
		}
	}
	agent.busy = false
	next, err := service.WriteGlobalConfig(t.Context(), config.Override{Revision: updated.Revision, Agent: &config.AgentOverride{Provider: &tool}})
	if err != nil || next.Config.Agent.Provider != tool || next.Config.Workspace.DefaultRoot != root {
		t.Fatalf("could not retry provider change: %v", err)
	}
}

func TestStaleComposerStopsBeforeRecoveryOrDispatch(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "settings.yaml")
	if err := os.WriteFile(path, []byte("agent: {provider: codex}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(root, "apps", "shop")
	if err := os.MkdirAll(site, 0755); err != nil {
		t.Fatal(err)
	}
	agent := &agentFake{}
	service := newServiceForTest(t, Dependencies{Configs: LocalConfigs{}, GlobalConfigPath: path, AgentConversations: agent,
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: root, Available: true}}},
		Projects: &projectFake{site: project.Site{ID: "shop", Root: site}}})
	var request AgentPromptRequest
	if err := json.Unmarshal([]byte(`{"prompt":"Only for Claude","expectedProvider":"claude"}`), &request); err != nil {
		t.Fatal(err)
	}
	_, createErr := service.CreateAgentConversation(t.Context(), "w1", "shop", request)
	_, turnErr := service.StartAgentTurn(t.Context(), "c1", request)
	if errorCode(createErr) != ErrorConflict || errorCode(turnErr) != ErrorConflict || agent.recoverCalls != 0 || agent.createRequest.Prompt != "" {
		t.Fatalf("server dispatched before checking provider: %v, %v, recovery calls=%d", createErr, turnErr, agent.recoverCalls)
	}
}

func TestAgentCreateResolvesTrustedSiteBinding(t *testing.T) {
	workspaceRoot := t.TempDir()
	siteRoot := filepath.Join(workspaceRoot, "apps", "shop")
	if err := os.MkdirAll(siteRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	agent := &agentFake{readiness: model.AgentReadiness{Status: model.AgentReady, Available: true}}
	service := newServiceForTest(t, Dependencies{
		Registry:           &registryFake{entries: []registry.Entry{{ID: "w1", Root: workspaceRoot, Available: true}}},
		Projects:           &projectFake{site: project.Site{ID: "shop", Root: siteRoot}},
		AgentConversations: agent,
	})
	created, err := service.CreateAgentConversation(context.Background(), "w1", "shop", AgentPromptRequest{Prompt: "Build a hero", IdempotencyKey: "request-1"})
	if err != nil || created.ID != "conversation-1" {
		t.Fatalf("CreateAgentConversation() = %#v, %v", created, err)
	}
	wantAppsRoot, _ := filepath.EvalSymlinks(filepath.Join(workspaceRoot, "apps"))
	wantSiteRoot, _ := filepath.EvalSymlinks(siteRoot)
	if agent.createRequest.WorkspaceID != "w1" || agent.createRequest.SiteID != "shop" ||
		agent.createRequest.AppsRoot != wantAppsRoot || agent.createRequest.SiteRoot != wantSiteRoot ||
		agent.createRequest.Prompt != "Build a hero" {
		t.Fatalf("trusted request = %#v", agent.createRequest)
	}
	if agent.recoverCalls != 1 {
		t.Fatalf("agent recovery calls = %d, want 1 before create", agent.recoverCalls)
	}
}

func TestAgentCreateRejectsSiteOutsideRegisteredApps(t *testing.T) {
	workspaceRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspaceRoot, "apps"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	agent := &agentFake{}
	service := newServiceForTest(t, Dependencies{
		Registry:           &registryFake{entries: []registry.Entry{{ID: "w1", Root: workspaceRoot, Available: true}}},
		Projects:           &projectFake{site: project.Site{ID: "shop", Root: outside}},
		AgentConversations: agent,
	})
	if _, err := service.CreateAgentConversation(context.Background(), "w1", "shop", AgentPromptRequest{Prompt: "Build a hero"}); errorCode(err) != ErrorValidation {
		t.Fatalf("error = %v", err)
	}
	if agent.createCalls != 0 {
		t.Fatalf("agent create calls = %d", agent.createCalls)
	}
}

func TestAgentCollectionIncludesReadiness(t *testing.T) {
	workspaceRoot := t.TempDir()
	siteRoot := filepath.Join(workspaceRoot, "apps", "shop")
	if err := os.MkdirAll(siteRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	agent := &agentFake{readiness: model.AgentReadiness{Status: model.AgentUnauthenticated, Problem: "Authenticate locally"}}
	service := newServiceForTest(t, Dependencies{
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: workspaceRoot, Available: true}}},
		Projects: &projectFake{site: project.Site{ID: "shop", Root: siteRoot}}, AgentConversations: agent,
	})
	collection, err := service.AgentConversationList(context.Background(), "w1", "shop")
	if err != nil || collection.Readiness.Status != model.AgentUnauthenticated {
		t.Fatalf("collection = %#v, error = %v", collection, err)
	}
}

func TestAgentCollectionDegradesWhenRecoveryIsUnavailable(t *testing.T) {
	workspaceRoot := t.TempDir()
	siteRoot := filepath.Join(workspaceRoot, "apps", "shop")
	if err := os.MkdirAll(siteRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	agent := &agentFake{recoverErr: errors.New("control database unavailable")}
	service := newServiceForTest(t, Dependencies{
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: workspaceRoot, Available: true}}},
		Projects: &projectFake{site: project.Site{ID: "shop", Root: siteRoot}}, AgentConversations: agent,
	})
	collection, err := service.AgentConversationList(context.Background(), "w1", "shop")
	if err != nil || collection.Readiness.Available || collection.Readiness.Status != model.AgentLaunchFailed || len(collection.Conversations) != 0 {
		t.Fatalf("collection = %#v, error = %v", collection, err)
	}
}

func TestAgentRegistryCompletionUsesExactCuratedTask(t *testing.T) {
	tasks := &taskFake{
		tasks:    []project.Task{{ID: "script:registry:build", Name: "registry:build"}},
		commands: map[string]project.Command{"script:registry:build": {Executable: "bun", Args: []string{"run", "registry:build"}, Dir: "/workspace/apps/shop"}},
	}
	runner := &commandRunnerFake{}
	hook := NewRegistryCompletionHook(tasks, runner)
	result := hook.Complete(context.Background(), conversations.CompletionRequest{
		WorkspaceID: "w1", SiteID: "shop", SiteRoot: "/workspace/apps/shop",
		ChangedFiles: []model.ChangedFile{{Path: "app/components/content/TestimonialCarousel.vue", Kind: model.ChangeAdded}},
	})
	if result.State != model.RegistrySucceeded || runner.calls != 1 || tasks.resolvedID != "script:registry:build" {
		t.Fatalf("result = %#v, runner = %#v, resolved = %q", result, runner, tasks.resolvedID)
	}
	if result.GeneratedComponentID != "testimonial-carousel" {
		t.Fatalf("generated component ID = %q", result.GeneratedComponentID)
	}
}

func TestAgentRegistryCompletionHonorsNodeSite(t *testing.T) {
	root := t.TempDir()
	for file, body := range map[string]string{
		"couchfusion.json": `{"runtime":"node"}`,
		"package.json":     `{"scripts":{"registry:build":"node generate.mjs"}}`,
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runner := &commandRunnerFake{}
	hook := NewRegistryCompletionHook(project.Catalog{}, runner)
	result := hook.Complete(t.Context(), conversations.CompletionRequest{SiteID: "shop", SiteRoot: root})
	if result.State != model.RegistrySucceeded || runner.calls != 1 || runner.command.Executable != "npm" ||
		!reflect.DeepEqual(runner.command.Args, []string{"run", "registry:build"}) {
		t.Fatalf("completion = %+v, command = %#v", result, runner.command)
	}
}

func TestShutdownStopsAgentBeforeJobsAndProcesses(t *testing.T) {
	agent := &agentFake{}
	jobs := &shutdownJobManager{agent: agent}
	processes := &shutdownProcessManager{agent: agent}
	service := newServiceForTest(t, Dependencies{AgentConversations: agent, Jobs: jobs, Processes: processes})
	if err := service.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !agent.shutdown || !jobs.shutdown || !processes.shutdown {
		t.Fatalf("shutdown state: agent=%v jobs=%v processes=%v", agent.shutdown, jobs.shutdown, processes.shutdown)
	}
}

func TestInitializeRegistersOnlyAfterProvisioningSuccess(t *testing.T) {
	t.Run("failure", func(t *testing.T) {
		registry := &registryFake{}
		provisioner := &provisionerFake{initializeErr: errors.New("clone failed")}
		service := newServiceForTest(t, Dependencies{Registry: registry, Provisioner: provisioner})

		started, err := service.InitializeWorkspace(context.Background(), InitializeWorkspaceRequest{Root: t.TempDir(), Name: "Demo"}, "session")
		if err != nil {
			t.Fatal(err)
		}
		waitForJobStatus(t, service, started.ID, jobs.Failed)
		if registry.registerCalls != 0 {
			t.Fatalf("register calls = %d", registry.registerCalls)
		}
	})

	t.Run("success", func(t *testing.T) {
		registry := &registryFake{registerEntry: registry.Entry{ID: "workspace-1", Name: "Demo", Root: "/workspace"}}
		provisioner := &provisionerFake{}
		service := newServiceForTest(t, Dependencies{Registry: registry, Provisioner: provisioner})

		started, err := service.InitializeWorkspace(context.Background(), InitializeWorkspaceRequest{Root: "/workspace", Name: "Demo"}, "session")
		if err != nil {
			t.Fatal(err)
		}
		waitForJobStatus(t, service, started.ID, jobs.Succeeded)
		if provisioner.initializeCalls != 1 || registry.registerCalls != 1 {
			t.Fatalf("initialize calls = %d, register calls = %d", provisioner.initializeCalls, registry.registerCalls)
		}
		if registry.registerRoot != "/workspace" || registry.registerName != "Demo" {
			t.Fatalf("register args = %q, %q", registry.registerRoot, registry.registerName)
		}
	})
}

func TestProvisioningConflictsExplainHowToKeepExistingWork(t *testing.T) {
	root := t.TempDir()
	for _, dest := range []string{"apps/shop", "layers/search"} {
		if err := os.MkdirAll(filepath.Join(root, dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dest, "keep.txt"), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := newServiceForTest(t, Dependencies{
		Registry:    &registryFake{entries: []registry.Entry{{ID: "w1", Root: root, Available: true}}},
		Provisioner: workspaceProvisioner{},
	})
	check := func(job jobs.Snapshot, err error, message string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		failed := waitForJobStatus(t, service, job.ID, jobs.Failed)
		if failed.Error == nil || failed.Error.Message != message {
			t.Errorf("%s recovery guidance = %#v", job.Type, failed.Error)
		}
		if len(failed.Events) == 0 || failed.Events[len(failed.Events)-1].Text != message {
			t.Errorf("%s event does not match the job result: %#v", job.Type, failed.Events)
		}
	}
	job, err := service.InitializeWorkspace(t.Context(), InitializeWorkspaceRequest{Root: root}, "browser")
	check(job, err, "The layers directory contains files. Choose Register existing or a different workspace path.")
	job, err = service.CreateSite(t.Context(), "w1", CreateSiteRequest{Name: "shop", DBLoginPrefix: "ac"}, "browser")
	check(job, err, "The site directory contains files. Choose a different site name.")
	job, err = service.CreateLayer(t.Context(), "w1", CreateLayerRequest{Name: "search"}, "browser")
	check(job, err, "The layer directory contains files. Choose a different layer name.")

	// Legacy scripts consume these messages through the job stream too.
	job, err = service.InitializeWorkspace(t.Context(), InitializeWorkspaceRequest{Root: root}, "cli")
	check(job, err, "Workspace provisioning failed")
	job, err = service.CreateSiteAtRoot(t.Context(), root, CreateSiteRequest{Name: "shop", DBLoginPrefix: "ac"}, "cli")
	check(job, err, "Site provisioning failed")
	job, err = service.CreateLayerAtRoot(t.Context(), root, CreateLayerRequest{Name: "search"}, "cli")
	check(job, err, "Layer provisioning failed")
}

func TestWebAuthJobExplainsMissingCredentialsBeforeClone(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COUCHDB_ADMIN_AUTH", "")
	t.Setenv("PATH", home)
	for _, name := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	service := newServiceForTest(t, Dependencies{
		Registry:    &registryFake{entries: []registry.Entry{{ID: "w1", Root: root, Available: true}}},
		Provisioner: workspaceProvisioner{}, Configs: LocalConfigs{},
	})
	job, err := service.CreateSite(t.Context(), "w1", CreateSiteRequest{Name: "studio", DBLoginPrefix: "ac", Modules: []string{"auth"}}, "web")
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForJobStatus(t, service, job.ID, jobs.Failed)
	if failed.Error == nil || !strings.Contains(failed.Error.Message, "CouchDB") || !strings.Contains(failed.Error.Message, "credentials") {
		t.Fatalf("no recovery guidance: %+v", failed.Error)
	}
	if _, err := os.Stat(filepath.Join(root, "apps", "studio")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial site created")
	}
}

func TestWebCloneIsNoninteractiveAndPreservesLegacyEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Git shim")
	}
	root, bin := t.TempDir(), t.TempDir()
	for _, name := range []string{"apps", "layers"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	git := `#!/bin/sh
printf '%s\n' "$GIT_TERMINAL_PROMPT" "$GIT_ASKPASS" "$GIT_SSH_COMMAND" "$GCM_INTERACTIVE" "$SSH_AUTH_SOCK" "$@" > "$CF_CLONE_RECORD"
echo "private helper diagnostics" >&2
exit 128
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(git), 0700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(bin, "args")
	t.Setenv("PATH", bin)
	t.Setenv("HOME", bin)
	t.Setenv("CF_CLONE_RECORD", record)
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_ASKPASS", "ask-user")
	t.Setenv("GIT_SSH_COMMAND", "ssh-interactive")
	t.Setenv("GCM_INTERACTIVE", "always")
	t.Setenv("SSH_AUTH_SOCK", "agent-socket")
	service := newServiceForTest(t, Dependencies{
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: root, Available: true}}},
		Configs:  LocalConfigs{}, Provisioner: workspaceProvisioner{},
	})
	check := func(job jobs.Snapshot, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		failed := waitForJobStatus(t, service, job.ID, jobs.Failed)
		args, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(args), "0\n\nssh -o BatchMode=yes") || !strings.Contains(string(args), "\nnever\nagent-socket\n") || !strings.Contains(string(args), "\n--\n") {
			t.Errorf("%s may prompt for credentials", job.Type)
		}
		if failed.Error == nil || !strings.Contains(failed.Error.Message, "SSH agent") || strings.Contains(failed.Error.Message, "private helper") {
			t.Errorf("%s missing safe recovery guidance", job.Type)
		}
		if err := os.Remove(record); err != nil {
			t.Fatal(err)
		}
	}
	check(service.InitializeWorkspace(t.Context(), InitializeWorkspaceRequest{Root: root}, "browser"))
	check(service.CreateSite(t.Context(), "w1", CreateSiteRequest{Name: "shop", DBLoginPrefix: "ac"}, "browser"))
	check(service.CreateLayer(t.Context(), "w1", CreateLayerRequest{Name: "test-layer"}, "browser"))
	job, err := service.CreateSiteAtRoot(t.Context(), root, CreateSiteRequest{Name: "legacy", DBLoginPrefix: "ac"}, CLISessionID)
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, job.ID, jobs.Failed)
	args, err := os.ReadFile(record)
	if err != nil || !strings.HasPrefix(string(args), "1\nask-user\nssh-interactive\nalways\nagent-socket\nclone\n") {
		t.Fatal("CLI Git environment or invocation changed")
	}
}

func TestWebRejectsInteractiveGitPromptsBeforeProvisioning(t *testing.T) {
	root := t.TempDir()
	global := filepath.Join(root, "global.yaml")
	if err := os.WriteFile(global, []byte(`repos:
  init: {authPrompt: true}
  create_app: {authPrompt: true}
  create_layer: {authPrompt: true}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	provisioner := &provisionerFake{}
	service := newServiceForTest(t, Dependencies{
		Registry:         &registryFake{entries: []registry.Entry{{ID: "w1", Root: root, Available: true}}},
		Configs:          LocalConfigs{},
		GlobalConfigPath: global,
		Provisioner:      provisioner,
	})
	check := func(job jobs.Snapshot, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		failed := waitForJobStatus(t, service, job.ID, jobs.Failed)
		if failed.Error == nil || !strings.Contains(failed.Error.Message, "authPrompt") {
			t.Fatalf("missing configuration guidance for %s: %#v", job.Type, failed.Error)
		}
	}
	check(service.InitializeWorkspace(t.Context(), InitializeWorkspaceRequest{Root: root}, "browser"))
	site := CreateSiteRequest{Name: "shop", DBLoginPrefix: "ac"}
	check(service.CreateSite(t.Context(), "w1", site, "browser"))
	check(service.CreateLayer(t.Context(), "w1", CreateLayerRequest{Name: "search"}, "browser"))
	if provisioner.initializeCalls+provisioner.siteCalls+provisioner.layerCalls != 0 {
		t.Fatal("browser reached the interactive provisioner")
	}
	job, err := service.CreateSiteAtRoot(t.Context(), root, site, "cli")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, job.ID, jobs.Succeeded)
	if provisioner.siteCalls != 1 {
		t.Fatal("legacy interactive clone was blocked")
	}
}

func TestSiteAndLayerProvisioningRunAsWorkspaceJobs(t *testing.T) {
	registry := &registryFake{entries: []registry.Entry{{ID: "w1", Name: "Demo", Root: "/workspace", Available: true}}}
	provisioner := &provisionerFake{}
	service := newServiceForTest(t, Dependencies{Registry: registry, Provisioner: provisioner})

	site, err := service.CreateSite(context.Background(), "w1", CreateSiteRequest{Name: "shop", Modules: []string{"auth"}, DBLoginPrefix: "ac", RequireSplitBuilds: true}, "browser")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, site.ID, jobs.Succeeded)
	layer, err := service.CreateLayer(context.Background(), "w1", CreateLayerRequest{Name: "content"}, "browser")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, layer.ID, jobs.Succeeded)

	if provisioner.siteCalls != 1 || provisioner.layerCalls != 1 {
		t.Fatalf("site calls = %d, layer calls = %d", provisioner.siteCalls, provisioner.layerCalls)
	}
	if provisioner.siteRoot != "/workspace" || provisioner.layerRoot != "/workspace" {
		t.Fatalf("provision roots = %q, %q", provisioner.siteRoot, provisioner.layerRoot)
	}
	if provisioner.siteRequest.DBLoginPrefix != "ac" {
		t.Fatalf("database login prefix = %q, want ac", provisioner.siteRequest.DBLoginPrefix)
	}
	if !provisioner.siteRequest.RequireSplitBuilds {
		t.Fatal("provisioning job lost the split build requirement")
	}
}

func TestCreateSiteRejectsInvalidEditorBeforeStartingJob(t *testing.T) {
	provisioner := &provisionerFake{}
	service := newServiceForTest(t, Dependencies{Provisioner: provisioner})
	for _, test := range []struct {
		modules []string
		editor  EditorAccount
	}{
		{[]string{"auth"}, EditorAccount{Mode: "create", Username: "writer", Password: "test-only-password"}},
		{[]string{"content"}, EditorAccount{Mode: "create", Username: "writer", Password: "test-only-password"}},
		{[]string{"auth", "content"}, EditorAccount{Mode: "promote", Username: "writer", Password: "test-only-password"}},
		{[]string{"auth", "content"}, EditorAccount{Mode: "create", Username: "../writer", Password: "test-only-password"}},
		{[]string{"auth", "content"}, EditorAccount{Mode: "create", Username: "writer", Password: "short"}},
		{[]string{"auth", "content"}, EditorAccount{Mode: "existing", Username: "writer", Password: ""}},
	} {
		_, err := service.CreateSite(t.Context(), "w1", CreateSiteRequest{
			Name: "test", DBLoginPrefix: "ac", Modules: test.modules, Editor: &test.editor,
		}, "browser")
		var validation *Error
		if !errors.As(err, &validation) || validation.Code != ErrorValidation || validation.Fields["editor"] == "" || provisioner.siteCalls != 0 {
			t.Fatal("invalid editor request reached provisioning or was not actionable")
		}
	}
}

func TestCreateSiteValidatesDBLoginPrefixBeforeStartingJob(t *testing.T) {
	for _, prefix := range []string{"", "Aq", "a1", "a", "abc"} {
		t.Run(prefix, func(t *testing.T) {
			registry := &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}}
			provisioner := &provisionerFake{}
			service := newServiceForTest(t, Dependencies{Registry: registry, Provisioner: provisioner})

			_, err := service.CreateSite(context.Background(), "w1", CreateSiteRequest{Name: "shop", DBLoginPrefix: prefix}, "browser")
			var validation *Error
			if !errors.As(err, &validation) || validation.Code != ErrorValidation {
				t.Fatalf("CreateSite() error = %#v, want validation error", err)
			}
			if validation.Fields["dbLoginPrefix"] == "" {
				t.Fatalf("validation fields = %#v, want dbLoginPrefix message", validation.Fields)
			}
			if provisioner.siteCalls != 0 {
				t.Fatalf("provisioner calls = %d, want 0", provisioner.siteCalls)
			}
		})
	}
}

func TestCLIProvisioningUsesExplicitRootWithoutImplicitRegistration(t *testing.T) {
	registry := &registryFake{}
	provisioner := &provisionerFake{}
	service := newServiceForTest(t, Dependencies{Registry: registry, Provisioner: provisioner})

	site, err := service.CreateSiteAtRoot(context.Background(), "/workspace", CreateSiteRequest{Name: "shop", DBLoginPrefix: "ns", ConfigPath: "/config.yaml"}, "cli")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, site.ID, jobs.Succeeded)
	layer, err := service.CreateLayerAtRoot(context.Background(), "/workspace", CreateLayerRequest{Name: "content", ConfigPath: "/config.yaml"}, "cli")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, layer.ID, jobs.Succeeded)

	if registry.registerCalls != 0 {
		t.Fatalf("CLI provisioning registered workspace %d times", registry.registerCalls)
	}
	if provisioner.siteRoot != "/workspace" || provisioner.layerRoot != "/workspace" {
		t.Fatalf("provision roots = %q, %q", provisioner.siteRoot, provisioner.layerRoot)
	}
}

func TestHealthInspectionDoesNotInstallDependencies(t *testing.T) {
	health := &healthFake{result: Health{Git: DependencyHealth{Available: false}, Bun: DependencyHealth{Available: true}, Node: DependencyHealth{Available: true}, CouchDB: DependencyHealth{Available: false}}}
	installer := &installerFake{}
	service := newServiceForTest(t, Dependencies{Health: health, Installer: installer})

	result, err := service.Health(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Bun.Available || !result.Node.Available || health.calls != 1 || result.Agent.Status != model.AgentMissing {
		t.Fatalf("health = %#v, calls = %d", result, health.calls)
	}
	if installer.calls != 0 {
		t.Fatalf("health triggered %d install calls", installer.calls)
	}
}

func TestExplicitDependencyInstallRunsAsJobAndHandsOffSecret(t *testing.T) {
	installer := &installerFake{secret: "generated-password"}
	health := &healthFake{result: Health{CouchDB: DependencyHealth{InstallMethod: "apt"}}}
	service := newServiceForTest(t, Dependencies{Installer: installer, Health: health})

	started, err := service.InstallDependency(context.Background(), "couchdb", "browser-a")
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, started.ID, jobs.Succeeded)
	snapshot, err := service.Job(started.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(data), installer.secret) {
		t.Fatal("job history must not contain the generated password")
	}
	if _, err := service.ConsumeJobSecret(started.ID, "browser-b"); !errors.Is(err, jobs.ErrSecretForbidden) {
		t.Fatalf("foreign session: %v", err)
	}
	secret, err := service.ConsumeJobSecret(started.ID, "browser-a")
	if err != nil || secret != "generated-password" {
		t.Fatalf("secret = %q, error = %v", secret, err)
	}
	if installer.component != "couchdb" || installer.calls != 1 {
		t.Fatalf("installer = %#v", installer)
	}
	if _, err := service.ConsumeJobSecret(started.ID, "browser-a"); !errors.Is(err, jobs.ErrSecretUnavailable) {
		t.Fatalf("second retrieval: %v", err)
	}
}

func TestTaskRoutingUsesJobsForFiniteWorkAndProcessesForLongRunningWork(t *testing.T) {
	registry := &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}}
	projects := &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}}
	tasks := &taskFake{
		tasks: []project.Task{
			{ID: "script:build", Kind: "build"},
			{ID: "script:dev", Kind: "dev", LongRunning: true},
		},
		commands: map[string]project.Command{
			"script:build": {Executable: "bun", Args: []string{"run", "build"}, Dir: "/workspace/apps/shop"},
			"script:dev":   {Executable: "bun", Args: []string{"run", "dev"}, Dir: "/workspace/apps/shop"},
		},
	}
	runner := &commandRunnerFake{}
	processManager := &processManagerFake{}
	service := newServiceForTest(t, Dependencies{Registry: registry, Projects: projects, Tasks: tasks, Commands: runner, Processes: processManager})

	finite, err := service.RunTask(context.Background(), "w1", "shop", "script:build", "browser")
	if err != nil {
		t.Fatal(err)
	}
	if finite.Job == nil || finite.Process != nil {
		t.Fatalf("finite result = %#v", finite)
	}
	waitForJobStatus(t, service, finite.Job.ID, jobs.Succeeded)
	if runner.calls != 1 || runner.command.Executable != "bun" {
		t.Fatalf("runner = %#v", runner)
	}

	longRunning, err := service.RunTask(context.Background(), "w1", "shop", "script:dev", "browser")
	if err != nil {
		t.Fatal(err)
	}
	if longRunning.Process == nil || longRunning.Job != nil {
		t.Fatalf("long-running result = %#v", longRunning)
	}
	if processManager.startCalls != 1 || processManager.request.Command.Args[1] != "dev" {
		t.Fatalf("process manager = %#v", processManager)
	}
}

func TestComponentsAddsRebuildCapabilityFromCuratedTasks(t *testing.T) {
	components := &componentServiceFake{registry: project.ComponentRegistry{
		Status:     project.ComponentRegistryReady,
		Components: []project.ComponentDefinition{},
	}}
	tasks := &taskFake{tasks: []project.Task{{ID: "script:registry:build", Name: "registry:build", Kind: "script"}}}
	service := newServiceForTest(t, Dependencies{
		Registry:   &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects:   &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Tasks:      tasks,
		Components: components,
	})

	got, err := service.Components(context.Background(), "w1", "shop")

	if err != nil || !got.CanRebuild || components.inspectedRoot != "/workspace/apps/shop" {
		t.Fatalf("Components() = %#v, inspected root = %q, error = %v", got, components.inspectedRoot, err)
	}
}

func TestComponentsRejectsLongRunningRegistryTaskAsRebuildCapability(t *testing.T) {
	service := newServiceForTest(t, Dependencies{
		Registry:   &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects:   &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Tasks:      &taskFake{tasks: []project.Task{{ID: "script:registry:build", LongRunning: true}}},
		Components: &componentServiceFake{registry: project.ComponentRegistry{Status: project.ComponentRegistryMissing, Components: []project.ComponentDefinition{}}},
	})

	got, err := service.Components(context.Background(), "w1", "shop")

	if err != nil || got.CanRebuild {
		t.Fatalf("Components() = %#v, error = %v", got, err)
	}
}

func TestRebuildComponentRegistryRunsOnlyExactCuratedTask(t *testing.T) {
	tasks := &taskFake{
		tasks: []project.Task{{ID: "script:registry:build", Name: "registry:build", Kind: "script"}},
		commands: map[string]project.Command{
			"script:registry:build": {Executable: "bun", Args: []string{"run", "registry:build"}, Dir: "/workspace/apps/shop"},
		},
	}
	runner := &commandRunnerFake{}
	service := newServiceForTest(t, Dependencies{
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects: &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Tasks:    tasks,
		Commands: runner,
	})

	job, err := service.RebuildComponentRegistry(context.Background(), "w1", "shop", "browser")

	if err != nil || job.Type != "component-registry.rebuild" {
		t.Fatalf("RebuildComponentRegistry() = %#v, error = %v", job, err)
	}
	waitForJobStatus(t, service, job.ID, jobs.Succeeded)
	if runner.calls != 1 || !reflect.DeepEqual(runner.command.Args, []string{"run", "registry:build"}) {
		t.Fatalf("runner = %#v", runner)
	}
}

func TestRebuildComponentRegistryRejectsUnavailableOrManagedTask(t *testing.T) {
	for _, tasks := range [][]project.Task{
		{{ID: "script:build"}},
		{{ID: "script:registry:build", LongRunning: true}},
	} {
		service := newServiceForTest(t, Dependencies{
			Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
			Projects: &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
			Tasks:    &taskFake{tasks: tasks},
		})
		if _, err := service.RebuildComponentRegistry(context.Background(), "w1", "shop", "browser"); err == nil {
			t.Fatalf("RebuildComponentRegistry() accepted tasks %#v", tasks)
		}
	}
}

func TestOpenComponentSourceResolvesRegisteredIDBeforeOpening(t *testing.T) {
	components := &componentServiceFake{source: "/workspace/apps/shop/app/components/content/Hero.vue"}
	opener := &fileOpenerFake{}
	service := newServiceForTest(t, Dependencies{
		Registry:   &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects:   &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Components: components,
		Files:      opener,
	})

	err := service.OpenComponentSource(context.Background(), "w1", "shop", "hero")

	if err != nil || components.resolvedID != "hero" || opener.filename != components.source {
		t.Fatalf("components = %#v, opener = %#v, error = %v", components, opener, err)
	}
}

func TestOpenComponentSourceMapsResolverAndLauncherErrors(t *testing.T) {
	resolver := &componentServiceFake{err: project.ErrComponentNotFound}
	service := newServiceForTest(t, Dependencies{
		Registry:   &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects:   &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Components: resolver,
		Files:      &fileOpenerFake{},
	})
	if err := service.OpenComponentSource(context.Background(), "w1", "shop", "missing"); errorCode(err) != ErrorNotFound {
		t.Fatalf("resolver error = %#v", err)
	}
	resolver.err = project.ErrComponentRegistryInvalid
	if err := service.OpenComponentSource(context.Background(), "w1", "shop", "hero"); errorCode(err) != ErrorValidation {
		t.Fatalf("invalid registry error = %#v", err)
	}

	launcher := &fileOpenerFake{err: errors.New("launcher unavailable")}
	resolver.err = nil
	resolver.source = "/workspace/apps/shop/app/components/content/Hero.vue"
	service = newServiceForTest(t, Dependencies{
		Registry:   &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects:   &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Components: resolver,
		Files:      launcher,
	})
	err := service.OpenComponentSource(context.Background(), "w1", "shop", "hero")
	var appErr *Error
	if !errors.As(err, &appErr) || appErr.Code != ErrorProcess || appErr.Message != "Could not open component source" {
		t.Fatalf("launcher error = %#v", err)
	}
}

func TestComponentPreviewHostUsesOnlyCuratedDevTask(t *testing.T) {
	hosts := &previewHostFake{view: preview.View{Status: preview.Starting, ProcessID: "preview-1"}}
	tasks := &taskFake{
		tasks: []project.Task{{ID: "script:dev", Name: "dev", Kind: "dev", LongRunning: true}},
		commands: map[string]project.Command{
			"script:dev": {Executable: "bun", Args: []string{"run", "dev"}, Dir: "/workspace/apps/shop"},
		},
	}
	service := newServiceForTest(t, Dependencies{
		Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
		Projects: &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
		Tasks:    tasks, PreviewHosts: hosts,
	})

	started, err := service.StartComponentPreviewHost(context.Background(), "w1", "shop")
	if err != nil || started.ProcessID != "preview-1" {
		t.Fatalf("StartComponentPreviewHost() = %#v, %v", started, err)
	}
	if hosts.startCalls != 1 || hosts.command.Executable != "bun" || !reflect.DeepEqual(hosts.command.Args, []string{"run", "dev"}) {
		t.Fatalf("preview hosts = %#v", hosts)
	}
	status, err := service.ComponentPreviewHost(context.Background(), "w1", "shop")
	if err != nil || status.Status != preview.Starting || hosts.statusCalls != 1 {
		t.Fatalf("ComponentPreviewHost() = %#v, %v", status, err)
	}
	stopped, err := service.StopComponentPreviewHost(context.Background(), "w1", "shop")
	if err != nil || stopped.Status != preview.Starting || hosts.stopCalls != 1 {
		t.Fatalf("StopComponentPreviewHost() = %#v, %v", stopped, err)
	}
}

func TestComponentPreviewHostRejectsMissingOrFiniteDevTask(t *testing.T) {
	for _, availableTasks := range [][]project.Task{
		{{ID: "script:build"}},
		{{ID: "script:dev", LongRunning: false}},
	} {
		hosts := &previewHostFake{}
		service := newServiceForTest(t, Dependencies{
			Registry: &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace", Available: true}}},
			Projects: &projectFake{site: project.Site{ID: "shop", Root: "/workspace/apps/shop"}},
			Tasks:    &taskFake{tasks: availableTasks}, PreviewHosts: hosts,
		})

		_, err := service.StartComponentPreviewHost(context.Background(), "w1", "shop")
		var appError *Error
		if !errors.As(err, &appError) || appError.Code != ErrorValidation {
			t.Fatalf("tasks %#v error = %#v, want validation", availableTasks, err)
		}
		if hosts.startCalls != 0 {
			t.Fatalf("tasks %#v started preview host", availableTasks)
		}
	}
}

func TestNavigationDoesNotOpenTheWorkspace(t *testing.T) {
	reg := &registryFake{entries: []registry.Entry{{ID: "one", Root: "/one"}}}
	s := newServiceForTest(t, Dependencies{Registry: reg, Projects: &projectFake{workspace: project.Workspace{ID: "one"}}})
	ctx := context.Background()
	if ws, err := s.InspectWorkspace(ctx, "one"); err != nil || ws.ID != "one" {
		t.Fatalf("inspect returned %#v, %v", ws, err)
	}
	if _, err := s.WorkspaceActivity(ctx, "two"); err == nil {
		t.Fatal("returned activity for an unregistered workspace")
	}
	if _, err := s.WorkspaceActivity(ctx, "one"); err != nil || reg.touchCalls != 0 {
		t.Fatalf("passive navigation updated the registry or failed: %d, %v", reg.touchCalls, err)
	}
	if _, err := s.Workspace(ctx, "one"); err != nil || reg.touchCalls != 1 {
		t.Fatalf("explicit open did not update the registry: %d, %v", reg.touchCalls, err)
	}
}

func TestForgetWorkspaceOnlyMutatesRegistry(t *testing.T) {
	registry := &registryFake{entries: []registry.Entry{{ID: "w1", Root: "/workspace"}}}
	service := newServiceForTest(t, Dependencies{Registry: registry})

	if err := service.ForgetWorkspace(context.Background(), "w1"); err != nil {
		t.Fatal(err)
	}
	if registry.forgotID != "w1" || registry.forgetCalls != 1 {
		t.Fatalf("registry = %#v", registry)
	}
}

func TestRenameWorkspaceDelegatesToRegistry(t *testing.T) {
	registry := &registryFake{renameEntry: registry.Entry{ID: "w1", Name: "Storefront", Root: "/workspace"}}
	service := newServiceForTest(t, Dependencies{Registry: registry})

	updated, err := service.RenameWorkspace(context.Background(), "w1", "Storefront")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Storefront" || registry.renamedID != "w1" || registry.renamedName != "Storefront" {
		t.Fatalf("updated = %#v, registry = %#v", updated, registry)
	}
}

func TestServiceMapsDomainErrorsToStableCodes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code ErrorCode
	}{
		{name: "not found", err: registry.ErrNotFound, code: ErrorNotFound},
		{name: "conflict", err: registry.ErrDuplicate, code: ErrorConflict},
		{name: "config", err: config.ErrInvalidConfig, code: ErrorConfig},
		{name: "process", err: processes.ErrAlreadyRunning, code: ErrorProcess},
		{name: "unavailable", err: context.DeadlineExceeded, code: ErrorUnavailable},
		{name: "internal", err: errors.New("unexpected"), code: ErrorInternal},
		{name: "agent conflict", err: conversations.ErrConflict, code: ErrorConflict},
		{name: "agent not found", err: conversations.ErrNotFound, code: ErrorNotFound},
		{name: "agent validation", err: prompt.ErrInvalidPrompt, code: ErrorValidation},
		{name: "agent unavailable", err: conversations.ErrUnavailable, code: ErrorUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mapped := MapError(test.err)
			var appErr *Error
			if !errors.As(mapped, &appErr) || appErr.Code != test.code {
				t.Fatalf("MapError(%v) = %#v", test.err, mapped)
			}
		})
	}
}

func newServiceForTest(t *testing.T, dependencies Dependencies) *Service {
	t.Helper()
	counter := 0
	if dependencies.Jobs == nil {
		dependencies.Jobs = jobs.NewManager(jobs.Options{
			NewID: func() (string, error) {
				counter++
				return fmt.Sprintf("job-%d", counter), nil
			},
		})
	}
	if dependencies.Registry == nil {
		dependencies.Registry = &registryFake{}
	}
	if dependencies.Configs == nil {
		dependencies.Configs = &configFake{effective: config.Effective{Config: config.Config{Modules: map[string]config.ModuleConfig{}}}}
	}
	if dependencies.Projects == nil {
		dependencies.Projects = &projectFake{}
	}
	if dependencies.Tasks == nil {
		dependencies.Tasks = &taskFake{}
	}
	if dependencies.Provisioner == nil {
		dependencies.Provisioner = &provisionerFake{}
	}
	if dependencies.Health == nil {
		dependencies.Health = &healthFake{}
	}
	if dependencies.Installer == nil {
		dependencies.Installer = &installerFake{}
	}
	if dependencies.Commands == nil {
		dependencies.Commands = &commandRunnerFake{}
	}
	if dependencies.Processes == nil {
		dependencies.Processes = &processManagerFake{}
	}
	service, err := NewService(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = service.Shutdown(ctx)
	})
	return service
}

func waitForJobStatus(t *testing.T, service *Service, id string, want jobs.Status) jobs.Snapshot {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err := service.Job(id)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Status == want {
			return snapshot
		}
		time.Sleep(2 * time.Millisecond)
	}
	snapshot, _ := service.Job(id)
	t.Fatalf("job status = %q, want %q; snapshot=%#v", snapshot.Status, want, snapshot)
	return jobs.Snapshot{}
}

type registryFake struct {
	touchCalls    int
	entries       []registry.Entry
	listErr       error
	registerEntry registry.Entry
	registerErr   error
	registerCalls int
	registerRoot  string
	registerName  string
	forgetCalls   int
	forgotID      string
	relinkEntry   registry.Entry
	relinkErr     error
	renameEntry   registry.Entry
	renameErr     error
	renamedID     string
	renamedName   string
}

func (f *registryFake) List(context.Context) ([]registry.Entry, error) {
	return append([]registry.Entry{}, f.entries...), f.listErr
}

func (f *registryFake) Register(_ context.Context, root, name string) (registry.Entry, error) {
	f.registerCalls++
	f.registerRoot = root
	f.registerName = name
	return f.registerEntry, f.registerErr
}

func (f *registryFake) Forget(_ context.Context, id string) error {
	f.forgetCalls++
	f.forgotID = id
	return nil
}

func (f *registryFake) Relink(context.Context, string, string) (registry.Entry, error) {
	return f.relinkEntry, f.relinkErr
}

func (f *registryFake) Touch(context.Context, string) error { f.touchCalls++; return nil }

func (f *registryFake) Rename(_ context.Context, id, name string) (registry.Entry, error) {
	f.renamedID = id
	f.renamedName = name
	return f.renameEntry, f.renameErr
}

type configFake struct {
	effective config.Effective
	err       error
}

func (f *configFake) Load(string, string) (config.Effective, error)        { return f.effective, f.err }
func (f *configFake) WriteWorkspace(string, string, config.Override) error { return f.err }
func (f *configFake) WriteGlobalOverride(string, config.Override) error    { return f.err }

type projectFake struct {
	workspace project.Workspace
	site      project.Site
	err       error
}

func (f *projectFake) Workspace(context.Context, registry.Entry) (project.Workspace, error) {
	return f.workspace, f.err
}

func (f *projectFake) Site(context.Context, string, string) (project.Site, error) {
	return f.site, f.err
}

type taskFake struct {
	tasks      []project.Task
	commands   map[string]project.Command
	err        error
	resolvedID string
}

func (f *taskFake) Tasks(project.Site) []project.Task { return append([]project.Task{}, f.tasks...) }
func (f *taskFake) Resolve(_ project.Site, id string) (project.Command, error) {
	f.resolvedID = id
	if f.err != nil {
		return project.Command{}, f.err
	}
	command, exists := f.commands[id]
	if !exists {
		return project.Command{}, project.ErrTaskNotFound
	}
	return command, nil
}

type agentFake struct {
	busy          bool
	readiness     model.AgentReadiness
	conversations []model.Conversation
	createRequest conversations.CreateRequest
	createCalls   int
	shutdown      bool
	recoverCalls  int
	recoverErr    error
}

func (f *agentFake) Readiness(context.Context) model.AgentReadiness { return f.readiness }
func (f *agentFake) Busy() bool                                     { return f.busy }
func (f *agentFake) ListSite(context.Context, string, string) ([]model.Conversation, error) {
	return append([]model.Conversation{}, f.conversations...), nil
}
func (f *agentFake) Get(context.Context, string) (model.Conversation, error) {
	return model.Conversation{ID: "conversation-1"}, nil
}
func (f *agentFake) Create(_ context.Context, request conversations.CreateRequest) (model.Conversation, error) {
	f.createCalls++
	f.createRequest = request
	return model.Conversation{ID: "conversation-1"}, nil
}
func (f *agentFake) StartTurn(context.Context, string, conversations.TurnRequest) (model.Conversation, error) {
	return model.Conversation{ID: "conversation-1"}, nil
}
func (f *agentFake) AnswerQuestion(context.Context, string, string, map[string]string) error {
	return nil
}
func (f *agentFake) ResolveApproval(context.Context, string, string, conversations.ApprovalDecision) error {
	return nil
}
func (f *agentFake) GrantConsent(context.Context, string, string, model.ConsentKind, bool) error {
	return nil
}
func (f *agentFake) Interrupt(context.Context, string) error { return nil }
func (f *agentFake) Subscribe(context.Context, string, uint64) (<-chan model.Event, error) {
	return make(chan model.Event), nil
}
func (f *agentFake) Recover(context.Context, []conversations.RecoveryBinding) error {
	f.recoverCalls++
	return f.recoverErr
}
func (f *agentFake) Shutdown(context.Context) error { f.shutdown = true; return nil }

type shutdownJobManager struct {
	agent    *agentFake
	shutdown bool
}

func (f *shutdownJobManager) Start(jobs.Request) (jobs.Snapshot, error) { return jobs.Snapshot{}, nil }
func (f *shutdownJobManager) Get(string) (jobs.Snapshot, error) {
	return jobs.Snapshot{}, jobs.ErrNotFound
}
func (f *shutdownJobManager) Cancel(string) error { return nil }
func (f *shutdownJobManager) Subscribe(string, uint64) (<-chan jobs.Event, func(), error) {
	return nil, nil, jobs.ErrNotFound
}
func (f *shutdownJobManager) ConsumeSecret(string, string) (string, error) {
	return "", jobs.ErrSecretUnavailable
}
func (*shutdownJobManager) CountActivity(string, string, *activity.Window) {}
func (*shutdownJobManager) ForSession(string) []jobs.Snapshot              { return nil }
func (f *shutdownJobManager) Shutdown(context.Context) error {
	if !f.agent.shutdown {
		return errors.New("agent was not shut down first")
	}
	f.shutdown = true
	return nil
}

type shutdownProcessManager struct {
	agent    *agentFake
	shutdown bool
}

func (f *shutdownProcessManager) Start(context.Context, processes.StartRequest) (processes.Snapshot, error) {
	return processes.Snapshot{}, nil
}
func (f *shutdownProcessManager) Stop(context.Context, string) error { return nil }
func (f *shutdownProcessManager) Restart(context.Context, string) (processes.Snapshot, error) {
	return processes.Snapshot{}, nil
}
func (f *shutdownProcessManager) Get(string) (processes.Snapshot, error) {
	return processes.Snapshot{}, processes.ErrNotFound
}
func (f *shutdownProcessManager) Find(string, string, string) (processes.Snapshot, error) {
	return processes.Snapshot{}, processes.ErrNotFound
}
func (f *shutdownProcessManager) Subscribe(string, uint64) (<-chan processes.Event, func(), error) {
	return nil, nil, processes.ErrNotFound
}
func (*shutdownProcessManager) CountActivity(string, *activity.Window) {}
func (f *shutdownProcessManager) Shutdown(context.Context) error {
	if !f.agent.shutdown {
		return errors.New("agent was not shut down first")
	}
	f.shutdown = true
	return nil
}

type provisionerFake struct {
	initializeErr   error
	initializeCalls int
	siteCalls       int
	layerCalls      int
	siteRoot        string
	siteRequest     CreateSiteRequest
	layerRoot       string
}

func (f *provisionerFake) Initialize(context.Context, config.Config, InitializeWorkspaceRequest, jobs.Reporter) error {
	f.initializeCalls++
	return f.initializeErr
}

func (f *provisionerFake) CreateSite(_ context.Context, _ config.Config, root string, request CreateSiteRequest, _ jobs.Reporter) error {
	f.siteCalls++
	f.siteRoot = root
	f.siteRequest = request
	return nil
}

func (f *provisionerFake) CreateLayer(_ context.Context, _ config.Config, root string, _ CreateLayerRequest, _ jobs.Reporter) error {
	f.layerCalls++
	f.layerRoot = root
	return nil
}

type healthFake struct {
	result Health
	err    error
	calls  int
}

func (f *healthFake) Check(context.Context, string) (Health, error) {
	f.calls++
	return f.result, f.err
}

type installerFake struct {
	component string
	secret    string
	err       error
	calls     int
}

func (f *installerFake) Install(_ context.Context, component string, reporter jobs.Reporter) error {
	f.calls++
	f.component = component
	if f.secret != "" {
		reporter.Secret(f.secret)
	}
	return f.err
}

type commandRunnerFake struct {
	command project.Command
	err     error
	calls   int
}

func (f *commandRunnerFake) Run(_ context.Context, command project.Command, _ jobs.Reporter) error {
	f.calls++
	f.command = command
	return f.err
}

type componentServiceFake struct {
	registry      project.ComponentRegistry
	source        string
	err           error
	inspectedRoot string
	resolvedRoot  string
	resolvedID    string
}

func (f *componentServiceFake) Inspect(_ context.Context, root string) project.ComponentRegistry {
	f.inspectedRoot = root
	return f.registry
}

func (f *componentServiceFake) ResolveSource(_ context.Context, root, componentID string) (string, error) {
	f.resolvedRoot = root
	f.resolvedID = componentID
	return f.source, f.err
}

type fileOpenerFake struct {
	filename string
	err      error
}

func (f *fileOpenerFake) Open(filename string) error {
	f.filename = filename
	return f.err
}

func errorCode(err error) ErrorCode {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

type processManagerFake struct {
	request    processes.StartRequest
	startCalls int
	found      processes.Snapshot
	findErr    error
	findCalls  int
}

type previewHostFake struct {
	view        preview.View
	err         error
	startCalls  int
	statusCalls int
	stopCalls   int
	command     project.Command
}

func (f *previewHostFake) Start(_ context.Context, _, _ string, command project.Command) (preview.View, error) {
	f.startCalls++
	f.command = command
	return f.view, f.err
}

func (f *previewHostFake) Status(context.Context, string, string) (preview.View, error) {
	f.statusCalls++
	return f.view, f.err
}

func (f *previewHostFake) Stop(context.Context, string, string) (preview.View, error) {
	f.stopCalls++
	return f.view, f.err
}

func (f *processManagerFake) Start(_ context.Context, request processes.StartRequest) (processes.Snapshot, error) {
	f.startCalls++
	f.request = request
	return processes.Snapshot{ID: "process-1", WorkspaceID: request.WorkspaceID, SiteID: request.SiteID, TaskID: request.TaskID, Status: processes.Running}, nil
}

func (f *processManagerFake) Stop(context.Context, string) error { return nil }
func (f *processManagerFake) Restart(context.Context, string) (processes.Snapshot, error) {
	return processes.Snapshot{}, nil
}
func (f *processManagerFake) Get(string) (processes.Snapshot, error) {
	return processes.Snapshot{}, processes.ErrNotFound
}
func (f *processManagerFake) Find(string, string, string) (processes.Snapshot, error) {
	f.findCalls++
	if f.findErr != nil {
		return processes.Snapshot{}, f.findErr
	}
	if f.found.ID == "" {
		return processes.Snapshot{}, processes.ErrNotFound
	}
	return f.found, nil
}
func (f *processManagerFake) Subscribe(string, uint64) (<-chan processes.Event, func(), error) {
	return nil, nil, processes.ErrNotFound
}
func (*processManagerFake) CountActivity(string, *activity.Window) {}
func (f *processManagerFake) Shutdown(context.Context) error       { return nil }
