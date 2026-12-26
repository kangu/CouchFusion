package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/nuxt-apps/couchfusion/internal/activity"
	"github.com/nuxt-apps/couchfusion/internal/agent/conversations"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/bun"
	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/couchdb"
	"github.com/nuxt-apps/couchfusion/internal/editor"
	"github.com/nuxt-apps/couchfusion/internal/gitsetup"
	"github.com/nuxt-apps/couchfusion/internal/gitutil"
	"github.com/nuxt-apps/couchfusion/internal/homepage"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/jsruntime"
	"github.com/nuxt-apps/couchfusion/internal/onboarding"
	"github.com/nuxt-apps/couchfusion/internal/preview"
	"github.com/nuxt-apps/couchfusion/internal/processes"
	"github.com/nuxt-apps/couchfusion/internal/project"
	"github.com/nuxt-apps/couchfusion/internal/registry"
	"github.com/nuxt-apps/couchfusion/internal/sitebuild"
	"github.com/nuxt-apps/couchfusion/internal/workspace"
)

type Service struct {
	dependencies Dependencies
	onboardingMu sync.Mutex
	providerMu   sync.RWMutex
}

func NewService(dependencies Dependencies) (*Service, error) {
	if dependencies.Registry == nil {
		store, err := registry.DefaultStore()
		if err != nil {
			return nil, MapError(err)
		}
		dependencies.Registry = &registry.Service{Store: store}
	}
	if dependencies.Configs == nil {
		dependencies.Configs = LocalConfigs{}
	}
	if dependencies.Projects == nil {
		dependencies.Projects = project.Inspector{}
	}
	if dependencies.Tasks == nil {
		dependencies.Tasks = project.Catalog{}
	}
	if dependencies.Components == nil {
		dependencies.Components = project.ComponentInspector{}
	}
	if dependencies.Files == nil {
		dependencies.Files = editor.Opener{}
	}
	if dependencies.Provisioner == nil {
		dependencies.Provisioner = workspaceProvisioner{}
	}
	if dependencies.Health == nil {
		dependencies.Health = systemHealth{}
	}
	if dependencies.Installer == nil {
		dependencies.Installer = systemInstaller{}
	}
	if dependencies.Commands == nil {
		dependencies.Commands = execCommandRunner{}
	}
	if dependencies.Jobs == nil {
		dependencies.Jobs = jobs.NewManager(jobs.Options{})
	}
	if dependencies.Processes == nil {
		dependencies.Processes = processes.NewManager(processes.Options{})
	}
	if dependencies.PreviewHosts == nil {
		dependencies.PreviewHosts = preview.NewManager(preview.Options{Processes: dependencies.Processes})
	}
	if dependencies.AgentConversations == nil {
		dependencies.AgentConversations = unavailableAgentConversations{}
	}
	if dependencies.Onboarding == nil {
		dependencies.Onboarding = &memoryOnboardingStore{state: onboarding.DefaultState()}
	}
	return &Service{dependencies: dependencies}, nil
}

func NewDefaultService(globalConfigPath string) (*Service, error) {
	store, err := onboarding.DefaultStore()
	if err != nil {
		return nil, MapError(err)
	}
	return NewService(Dependencies{GlobalConfigPath: globalConfigPath, Onboarding: store})
}

func (s *Service) InitializeWorkspace(ctx context.Context, request InitializeWorkspaceRequest, sessionID string) (jobs.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	if strings.TrimSpace(request.Root) == "" {
		return jobs.Snapshot{}, ValidationError("root", "Workspace root is required")
	}
	snapshot, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "workspace.initialize",
		WorkspaceID: request.Root,
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			cfg, err := s.provisioningConfig(request.ConfigPath, "", "init", sessionID)
			if err != nil {
				return err
			}
			if err := s.dependencies.Provisioner.Initialize(provisioningContext(jobContext, sessionID), cfg, request, reporter); err != nil {
				return provisioningError(err, sessionID, "Workspace provisioning failed",
					"The layers directory contains files. Choose Register existing or a different workspace path.")
			}
			if _, err := s.dependencies.Registry.Register(jobContext, request.Root, request.Name); err != nil {
				return MapError(err)
			}
			return nil
		},
	})
	return snapshot, MapError(err)
}

func (s *Service) RegisterWorkspace(ctx context.Context, root, name string) (registry.Entry, error) {
	entry, err := s.dependencies.Registry.Register(ctx, root, name)
	return entry, MapError(err)
}

func (s *Service) ListWorkspaces(ctx context.Context) ([]registry.Entry, error) {
	entries, err := s.dependencies.Registry.List(ctx)
	return entries, MapError(err)
}

func (s *Service) Workspace(ctx context.Context, workspaceID string) (project.Workspace, error) {
	result, err := s.InspectWorkspace(ctx, workspaceID)
	if err == nil {
		_ = s.dependencies.Registry.Touch(ctx, workspaceID)
	}
	return result, err
}

// InspectWorkspace reads the navigation tree without marking the project opened.
func (s *Service) InspectWorkspace(ctx context.Context, workspaceID string) (project.Workspace, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return project.Workspace{}, err
	}
	result, err := s.dependencies.Projects.Workspace(ctx, entry)
	return result, MapError(err)
}

func (s *Service) WorkspaceActivity(ctx context.Context, workspaceID string) (activity.Window, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return activity.Window{}, err
	}
	window := activity.NewWindow(time.Now())
	s.dependencies.Jobs.CountActivity(workspaceID, entry.Root, &window)
	s.dependencies.Processes.CountActivity(workspaceID, &window)
	return window, nil
}

func (s *Service) ForgetWorkspace(ctx context.Context, workspaceID string) error {
	return MapError(s.dependencies.Registry.Forget(ctx, workspaceID))
}

func (s *Service) RelinkWorkspace(ctx context.Context, workspaceID, root string) (registry.Entry, error) {
	entry, err := s.dependencies.Registry.Relink(ctx, workspaceID, root)
	return entry, MapError(err)
}

func (s *Service) RenameWorkspace(ctx context.Context, workspaceID, name string) (registry.Entry, error) {
	entry, err := s.dependencies.Registry.Rename(ctx, workspaceID, name)
	return entry, MapError(err)
}

func (s *Service) CheckCodingTool(ctx context.Context, provider string) (model.AgentReadiness, error) {
	if provider != model.ProviderCodex && provider != model.ProviderClaude {
		return model.AgentReadiness{}, ValidationError("provider", "Choose Codex or Claude Code")
	}
	if s.dependencies.CheckCodingTool == nil {
		return model.AgentReadiness{Provider: provider, Status: model.AgentMissing, Problem: "Local component generation is unavailable."}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.dependencies.CheckCodingTool(ctx, provider), nil
}

func (s *Service) GlobalConfig(context.Context) (config.Effective, error) {
	effective, err := s.dependencies.Configs.Load(s.dependencies.GlobalConfigPath, "")
	return effective, MapError(err)
}

func (s *Service) WriteGlobalConfig(ctx context.Context, override config.Override) (config.Effective, error) {
	changingTool := override.Agent != nil || slices.Contains(override.Reset, "agent.provider")
	if changingTool {
		// Avoid hiding a pending approval (and its workspace lease) on a
		// tool switch. New turns must also wait for the checked write.
		s.providerMu.Lock()
		defer s.providerMu.Unlock()
		if s.dependencies.AgentConversations.Busy() {
			return config.Effective{}, ValidationError("agent.provider", "Finish or interrupt the active component generation before changing coding tools, then save again.")
		}
		if lock := s.dependencies.LockCodingTool; lock != nil {
			unlock, err := lock()
			if errors.Is(err, conversations.ErrRuntimeBusy) {
				return config.Effective{}, ValidationError("agent.provider", "Another launcher is using component generation. Finish there, then save again.")
			}
			if err != nil {
				return config.Effective{}, MapError(err)
			}
			defer unlock()
		}
	}
	if err := s.dependencies.Configs.WriteGlobalOverride(s.dependencies.GlobalConfigPath, override); err != nil {
		return config.Effective{}, MapError(err)
	}
	if changingTool && s.dependencies.DisconnectCodingTool != nil {
		s.dependencies.DisconnectCodingTool()
	}
	return s.GlobalConfig(ctx)
}

func (s *Service) EffectiveConfig(ctx context.Context, workspaceID string) (config.Effective, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return config.Effective{}, err
	}
	effective, err := s.dependencies.Configs.Load(s.dependencies.GlobalConfigPath, entry.Root)
	return effective, MapError(err)
}

func (s *Service) WriteWorkspaceConfig(ctx context.Context, workspaceID string, override config.Override) (config.Effective, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return config.Effective{}, err
	}
	if err := s.dependencies.Configs.WriteWorkspace(entry.Root, s.dependencies.GlobalConfigPath, override); err != nil {
		return config.Effective{}, MapError(err)
	}
	effective, err := s.dependencies.Configs.Load(s.dependencies.GlobalConfigPath, entry.Root)
	return effective, MapError(err)
}

func (s *Service) Health(ctx context.Context, workspaceID string) (Health, error) {
	root := ""
	if strings.TrimSpace(workspaceID) != "" {
		entry, err := s.workspaceEntry(ctx, workspaceID)
		if err != nil {
			return Health{}, err
		}
		root = entry.Root
	}
	health, err := s.dependencies.Health.Check(ctx, root)
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	health.Agent = s.dependencies.AgentConversations.Readiness(ctx)
	return health, MapError(err)
}

func (s *Service) ConnectAgentDatabase(ctx context.Context, workspaceID, siteID string) error {
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	binding, err := s.agentSiteBinding(ctx, workspaceID, siteID)
	if err != nil {
		return err
	}
	if s.dependencies.ConnectSiteDatabase == nil || !s.dependencies.AgentConversations.Readiness(ctx).CanUseSiteLogin {
		return &Error{Code: ErrorConflict, Message: "Refresh the site to check the current coding tool and database connection."}
	}
	if err := s.dependencies.ConnectSiteDatabase(ctx, binding.siteRoot); err != nil {
		return &Error{Code: ErrorUnavailable, Message: "Could not connect. Check the site's local CouchDB login and make sure CouchDB is running."}
	}
	return nil
}

func (s *Service) AgentConversationList(ctx context.Context, workspaceID, siteID string) (AgentConversationCollection, error) {
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	binding, err := s.agentSiteBinding(ctx, workspaceID, siteID)
	if err != nil {
		return AgentConversationCollection{}, err
	}
	readiness := s.dependencies.AgentConversations.Readiness(ctx)
	if readiness.CanUseSiteLogin {
		info, err := os.Lstat(filepath.Join(binding.siteRoot, ".env"))
		readiness.CanUseSiteLogin = err == nil && info.Mode().IsRegular() && s.dependencies.ConnectSiteDatabase != nil
		return AgentConversationCollection{Readiness: readiness, Conversations: []model.Conversation{}}, nil
	}
	if readiness.Status == model.AgentDisabled {
		return AgentConversationCollection{Readiness: readiness, Conversations: []model.Conversation{}}, nil
	}
	if err := s.recoverAgentBinding(ctx, workspaceID, siteID, binding); err != nil {
		if errors.Is(err, conversations.ErrRuntimeBusy) {
			return AgentConversationCollection{Readiness: model.AgentReadiness{Provider: readiness.Provider, Status: model.AgentLaunchFailed, Problem: err.Error()}, Conversations: []model.Conversation{}}, nil
		}
		if !readiness.Available && readiness.Status != "" {
			return AgentConversationCollection{Readiness: readiness, Conversations: []model.Conversation{}}, nil
		}
		return unavailableAgentCollection(), nil
	}
	items, err := s.dependencies.AgentConversations.ListSite(ctx, workspaceID, siteID)
	if err != nil {
		return unavailableAgentCollection(), nil
	}
	return AgentConversationCollection{
		Readiness: readiness, Conversations: items,
	}, nil
}

func unavailableAgentCollection() AgentConversationCollection {
	return AgentConversationCollection{
		Readiness:     model.AgentReadiness{Status: model.AgentLaunchFailed, Problem: "CouchFusion agent control data is unavailable"},
		Conversations: []model.Conversation{},
	}
}

func (s *Service) AgentConversation(ctx context.Context, conversationID string) (model.Conversation, error) {
	conversation, err := s.dependencies.AgentConversations.Get(ctx, conversationID)
	return conversation, MapError(err)
}

func (s *Service) checkPromptProvider(ctx context.Context, expected string) error {
	if expected == "" {
		return nil
	} // trusted in-process callers
	settings, err := s.GlobalConfig(ctx)
	if err != nil {
		return err
	}
	if settings.Config.Agent.Provider != expected {
		return MapError(conversations.ErrProviderChanged)
	}
	return nil
}

func (s *Service) CreateAgentConversation(ctx context.Context, workspaceID, siteID string, request AgentPromptRequest) (model.Conversation, error) {
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	if err := s.checkPromptProvider(ctx, request.ExpectedProvider); err != nil {
		return model.Conversation{}, err
	}
	binding, err := s.agentSiteBinding(ctx, workspaceID, siteID)
	if err != nil {
		return model.Conversation{}, err
	}
	if err := s.recoverAgentBinding(ctx, workspaceID, siteID, binding); err != nil {
		return model.Conversation{}, err
	}
	conversation, err := s.dependencies.AgentConversations.Create(ctx, conversations.CreateRequest{
		WorkspaceID: workspaceID, SiteID: siteID, AppsRoot: binding.appsRoot, SiteRoot: binding.siteRoot,
		Prompt: request.Prompt, IdempotencyKey: request.IdempotencyKey, ExpectedProvider: request.ExpectedProvider,
	})
	return conversation, MapError(err)
}

func (s *Service) StartAgentTurn(ctx context.Context, conversationID string, request AgentPromptRequest) (model.Conversation, error) {
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	if err := s.checkPromptProvider(ctx, request.ExpectedProvider); err != nil {
		return model.Conversation{}, err
	}
	conversation, err := s.dependencies.AgentConversations.StartTurn(ctx, conversationID, conversations.TurnRequest{
		Prompt: request.Prompt, IdempotencyKey: request.IdempotencyKey, ExpectedProvider: request.ExpectedProvider,
	})
	return conversation, MapError(err)
}

func (s *Service) AnswerAgentQuestion(ctx context.Context, conversationID, requestID string, answers map[string]string) error {
	return MapError(s.dependencies.AgentConversations.AnswerQuestion(ctx, conversationID, requestID, answers))
}

func (s *Service) ResolveAgentApproval(ctx context.Context, conversationID, requestID string, decision conversations.ApprovalDecision) error {
	return MapError(s.dependencies.AgentConversations.ResolveApproval(ctx, conversationID, requestID, decision))
}

func (s *Service) GrantAgentConsent(ctx context.Context, conversationID, requestID string, kind model.ConsentKind, granted bool) error {
	return MapError(s.dependencies.AgentConversations.GrantConsent(ctx, conversationID, requestID, kind, granted))
}

func (s *Service) InterruptAgentConversation(ctx context.Context, conversationID string) error {
	return MapError(s.dependencies.AgentConversations.Interrupt(ctx, conversationID))
}

func (s *Service) SubscribeAgentConversation(ctx context.Context, conversationID string, after uint64) (<-chan model.Event, error) {
	events, err := s.dependencies.AgentConversations.Subscribe(ctx, conversationID, after)
	return events, MapError(err)
}

func (s *Service) InstallDependency(ctx context.Context, component, sessionID string) (jobs.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	component = strings.ToLower(strings.TrimSpace(component))
	if component != "git" && component != "bun" && component != "node" && component != "couchdb" {
		return jobs.Snapshot{}, ValidationError("component", "Component must be git, bun, node, or couchdb")
	}
	// A browser may have been open for hours. Never trust an old health check.
	health, err := s.dependencies.Health.Check(ctx, "")
	if err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	status := map[string]DependencyHealth{"git": health.Git, "bun": health.Bun, "node": health.Node, "couchdb": health.CouchDB}[component]
	if status.Available || status.InstallMethod == "" {
		return jobs.Snapshot{}, &Error{Code: ErrorConflict, Message: "Setup has changed. Run checks again before installing."}
	}
	snapshot, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "dependency.install." + component,
		SystemScope: "dependencies",
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			if err := s.dependencies.Installer.Install(jobContext, component, reporter); err != nil {
				return &Error{Code: ErrorUnavailable, Message: "Dependency installation failed", cause: err}
			}
			return nil
		},
	})
	return snapshot, MapError(err)
}

func (s *Service) CreateSite(ctx context.Context, workspaceID string, request CreateSiteRequest, sessionID string) (jobs.Snapshot, error) {
	if err := validateCreateSiteRequest(request); err != nil {
		return jobs.Snapshot{}, err
	}
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return jobs.Snapshot{}, err
	}
	return s.startSiteJob(ctx, workspaceID, entry.Root, request, sessionID)
}

func (s *Service) CreateSiteAtRoot(ctx context.Context, root string, request CreateSiteRequest, sessionID string) (jobs.Snapshot, error) {
	if err := validateCreateSiteRequest(request); err != nil {
		return jobs.Snapshot{}, err
	}
	if strings.TrimSpace(root) == "" {
		return jobs.Snapshot{}, ValidationError("root", "Workspace root is required")
	}
	return s.startSiteJob(ctx, root, root, request, sessionID)
}

func validateCreateSiteRequest(request CreateSiteRequest) error {
	if request.Runtime != "" && !jsruntime.Valid(request.Runtime) {
		return ValidationError("runtime", "Choose Bun or Node.js")
	}
	if strings.TrimSpace(request.Name) == "" {
		return ValidationError("name", "Site name is required")
	}
	if err := workspace.ValidateDBLoginPrefix(request.DBLoginPrefix); err != nil {
		return ValidationError("dbLoginPrefix", err.Error())
	}
	if err := workspace.ValidateEditorAccount(request.Modules, request.Editor); err != nil {
		return ValidationError("editor", err.Error())
	}
	if request.Homepage != "" {
		if err := homepage.ValidateChoice(request.Modules, request.Homepage); err != nil {
			return ValidationError("homepage", err.Error())
		}
	}
	return nil
}

func (s *Service) startSiteJob(ctx context.Context, workspaceLock, root string, request CreateSiteRequest, sessionID string) (jobs.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	snapshot, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "site.create",
		WorkspaceID: workspaceLock,
		SiteID:      request.Name,
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			cfg, err := s.provisioningConfig(request.ConfigPath, root, "new", sessionID)
			if err != nil {
				return err
			}
			if err := s.dependencies.Provisioner.CreateSite(provisioningContext(jobContext, sessionID), cfg, root, request, reporter); err != nil {
				return provisioningError(err, sessionID, "Site provisioning failed",
					"The site directory contains files. Choose a different site name.")
			}
			return nil
		},
	})
	return snapshot, MapError(err)
}

func (s *Service) CreateLayer(ctx context.Context, workspaceID string, request CreateLayerRequest, sessionID string) (jobs.Snapshot, error) {
	if strings.TrimSpace(request.Name) == "" {
		return jobs.Snapshot{}, ValidationError("name", "Layer name is required")
	}
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return jobs.Snapshot{}, err
	}
	return s.startLayerJob(ctx, workspaceID, entry.Root, request, sessionID)
}

func (s *Service) CreateLayerAtRoot(ctx context.Context, root string, request CreateLayerRequest, sessionID string) (jobs.Snapshot, error) {
	if strings.TrimSpace(request.Name) == "" {
		return jobs.Snapshot{}, ValidationError("name", "Layer name is required")
	}
	if strings.TrimSpace(root) == "" {
		return jobs.Snapshot{}, ValidationError("root", "Workspace root is required")
	}
	return s.startLayerJob(ctx, root, root, request, sessionID)
}

func (s *Service) startLayerJob(ctx context.Context, workspaceLock, root string, request CreateLayerRequest, sessionID string) (jobs.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	snapshot, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "layer.create",
		WorkspaceID: workspaceLock,
		LayerID:     request.Name,
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			cfg, err := s.provisioningConfig(request.ConfigPath, root, "create_layer", sessionID)
			if err != nil {
				return err
			}
			if err := s.dependencies.Provisioner.CreateLayer(provisioningContext(jobContext, sessionID), cfg, root, request, reporter); err != nil {
				return provisioningError(err, sessionID, "Layer provisioning failed",
					"The layer directory contains files. Choose a different layer name.")
			}
			return nil
		},
	})
	return snapshot, MapError(err)
}

func (s *Service) Site(ctx context.Context, workspaceID, siteID string) (project.Site, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return project.Site{}, err
	}
	site, err := s.dependencies.Projects.Site(ctx, entry.Root, siteID)
	return site, MapError(err)
}

func (s *Service) SetupSiteEditor(ctx context.Context, workspaceID, siteID string, editor EditorAccount) error {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return err
	}
	if err := workspace.ValidateEditorAccount(site.Modules, &editor); err != nil {
		return ValidationError("editor", err.Error())
	}
	return MapError(workspace.SetupSiteEditor(ctx, site.Root, site.Modules, editor))
}

// SetupHomepage accepts only a catalog ID. Paths, props and publication state
// always come from the starter, never from an HTTP request.
func (s *Service) SetupHomepage(ctx context.Context, workspaceID, siteID, id string) (project.Site, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return project.Site{}, err
	}
	if err := homepage.ValidateChoice(site.Modules, id); err != nil {
		return project.Site{}, ValidationError("template", err.Error())
	}
	if site.Homepage == nil || site.Homepage.Template != homepage.Pending {
		return project.Site{}, MapError(homepage.ErrConflict)
	}
	if !site.DependenciesInstalled {
		return project.Site{}, &Error{Code: ErrorConflict, Message: "Finish installing site dependencies before choosing a homepage."}
	}
	if id != homepage.Empty {
		registry := s.dependencies.Components.Inspect(ctx, site.Root)
		if registry.Status != project.ComponentRegistryReady || !homepage.CanRender(id, func(name string) bool {
			for _, component := range registry.Components {
				if component.ID == name {
					return true
				}
			}
			return false
		}) {
			return project.Site{}, &Error{Code: ErrorConflict, Message: "Rebuild the site’s component registry before choosing a template."}
		}
	}
	if err := homepage.Choose(site.Root, id); err != nil {
		return project.Site{}, MapError(err)
	}
	site.Homepage = homepage.Selected(id)
	return site, nil
}

func (s *Service) Tasks(ctx context.Context, workspaceID, siteID string) ([]project.Task, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return nil, err
	}
	return s.dependencies.Tasks.Tasks(site), nil
}

func (s *Service) Components(ctx context.Context, workspaceID, siteID string) (ComponentRegistryView, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return ComponentRegistryView{}, err
	}
	registry := s.dependencies.Components.Inspect(ctx, site.Root)
	return ComponentRegistryView{
		ComponentRegistry: registry,
		CanRebuild:        hasComponentRegistryTask(s.dependencies.Tasks.Tasks(site)),
	}, nil
}

func (s *Service) RebuildComponentRegistry(ctx context.Context, workspaceID, siteID, sessionID string) (jobs.Snapshot, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return jobs.Snapshot{}, err
	}
	if !hasComponentRegistryTask(s.dependencies.Tasks.Tasks(site)) {
		return jobs.Snapshot{}, ValidationError("siteId", "Component registry rebuild is unavailable")
	}
	command, err := s.dependencies.Tasks.Resolve(site, "script:registry:build")
	if err != nil {
		return jobs.Snapshot{}, MapError(err)
	}
	snapshot, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "component-registry.rebuild",
		WorkspaceID: workspaceID,
		SiteID:      site.ID,
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			if err := s.dependencies.Commands.Run(jobContext, command, reporter); err != nil {
				return &Error{Code: ErrorProcess, Message: "Component registry rebuild failed", cause: err}
			}
			return nil
		},
	})
	return snapshot, MapError(err)
}

func (s *Service) OpenComponentSource(ctx context.Context, workspaceID, siteID, componentID string) error {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return err
	}
	filename, err := s.dependencies.Components.ResolveSource(ctx, site.Root, componentID)
	if err != nil {
		return MapError(err)
	}
	if err := s.dependencies.Files.Open(filename); err != nil {
		return &Error{Code: ErrorProcess, Message: "Could not open component source", cause: err}
	}
	return nil
}

func (s *Service) ComponentPreviewHost(ctx context.Context, workspaceID, siteID string) (preview.View, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return preview.View{}, err
	}
	view, err := s.dependencies.PreviewHosts.Status(ctx, workspaceID, site.ID)
	return view, MapError(err)
}

func (s *Service) StartComponentPreviewHost(ctx context.Context, workspaceID, siteID string) (preview.View, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return preview.View{}, err
	}
	// The separate preview host also starts Nuxt and initializes Content.
	if err := requireHomepageChoice(site); err != nil {
		return preview.View{}, err
	}
	found := false
	for _, task := range s.dependencies.Tasks.Tasks(site) {
		if task.ID == "script:dev" && task.LongRunning {
			found = true
			break
		}
	}
	if !found {
		return preview.View{}, ValidationError("site", "Site must expose a managed dev task")
	}
	command, err := s.dependencies.Tasks.Resolve(site, "script:dev")
	if err != nil {
		return preview.View{}, MapError(err)
	}
	view, err := s.dependencies.PreviewHosts.Start(ctx, workspaceID, site.ID, command)
	return view, MapError(err)
}

func (s *Service) StopComponentPreviewHost(ctx context.Context, workspaceID, siteID string) (preview.View, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return preview.View{}, err
	}
	view, err := s.dependencies.PreviewHosts.Stop(ctx, workspaceID, site.ID)
	return view, MapError(err)
}

func hasComponentRegistryTask(tasks []project.Task) bool {
	for _, task := range tasks {
		if task.ID == "script:registry:build" && !task.LongRunning {
			return true
		}
	}
	return false
}

func (s *Service) RunTask(ctx context.Context, workspaceID, siteID, taskID, sessionID string) (TaskRunResult, error) {
	site, task, command, err := s.resolveTask(ctx, workspaceID, siteID, taskID)
	if err != nil {
		return TaskRunResult{}, err
	}
	if task.LongRunning {
		process, err := s.dependencies.Processes.Start(ctx, processes.StartRequest{WorkspaceID: workspaceID, SiteID: site.ID, TaskID: task.ID, Command: command})
		if err != nil {
			return TaskRunResult{}, MapError(err)
		}
		return TaskRunResult{Process: &process}, nil
	}
	job, err := s.dependencies.Jobs.Start(jobs.Request{
		Type:        "task.run",
		WorkspaceID: workspaceID,
		TaskID:      task.ID,
		SiteID:      site.ID,
		SessionID:   sessionID,
		Run: func(jobContext context.Context, reporter jobs.Reporter) error {
			if task.ID == "install" {
				label := "Installing site dependencies with Bun"
				if site.Runtime == jsruntime.Node {
					label = "Installing site dependencies with npm"
				}
				reporter.Event("info", "site.install", label)
			}
			if err := s.dependencies.Commands.Run(jobContext, command, reporter); err != nil {
				return &Error{Code: ErrorProcess, Message: "Task execution failed", cause: err}
			}
			return nil
		},
	})
	if err != nil {
		return TaskRunResult{}, MapError(err)
	}
	return TaskRunResult{Job: &job}, nil
}

func (s *Service) StartProcess(ctx context.Context, workspaceID, siteID, taskID string) (processes.Snapshot, error) {
	site, task, command, err := s.resolveTask(ctx, workspaceID, siteID, taskID)
	if err != nil {
		return processes.Snapshot{}, err
	}
	if !task.LongRunning {
		return processes.Snapshot{}, ValidationError("taskId", "Task is not a managed long-running process")
	}
	snapshot, err := s.dependencies.Processes.Start(ctx, processes.StartRequest{WorkspaceID: workspaceID, SiteID: site.ID, TaskID: task.ID, Command: command})
	return snapshot, MapError(err)
}

func (s *Service) SessionJobs(sessionID string) []jobs.Snapshot {
	return s.dependencies.Jobs.ForSession(sessionID)
}

func (s *Service) Job(id string) (jobs.Snapshot, error) {
	snapshot, err := s.dependencies.Jobs.Get(id)
	return snapshot, MapError(err)
}

func (s *Service) CancelJob(id string) error {
	return MapError(s.dependencies.Jobs.Cancel(id))
}

func (s *Service) SubscribeJob(id string, after uint64) (<-chan jobs.Event, func(), error) {
	events, unsubscribe, err := s.dependencies.Jobs.Subscribe(id, after)
	return events, unsubscribe, MapError(err)
}

func (s *Service) ConsumeJobSecret(id, sessionID string) (string, error) {
	secret, err := s.dependencies.Jobs.ConsumeSecret(id, sessionID)
	return secret, MapError(err)
}

func (s *Service) Process(id string) (processes.Snapshot, error) {
	snapshot, err := s.dependencies.Processes.Get(id)
	return snapshot, MapError(err)
}

func (s *Service) SiteProcess(_ context.Context, workspaceID, siteID, taskID string) (processes.Snapshot, error) {
	snapshot, err := s.dependencies.Processes.Find(workspaceID, siteID, taskID)
	return snapshot, MapError(err)
}

func (s *Service) StopProcess(ctx context.Context, id string) error {
	return MapError(s.dependencies.Processes.Stop(ctx, id))
}

func (s *Service) RestartProcess(ctx context.Context, id string) (processes.Snapshot, error) {
	snapshot, err := s.dependencies.Processes.Restart(ctx, id)
	return snapshot, MapError(err)
}

func (s *Service) SubscribeProcess(id string, after uint64) (<-chan processes.Event, func(), error) {
	events, unsubscribe, err := s.dependencies.Processes.Subscribe(id, after)
	return events, unsubscribe, MapError(err)
}

func (s *Service) Shutdown(ctx context.Context) error {
	agentErr := s.dependencies.AgentConversations.Shutdown(ctx)
	jobErr := s.dependencies.Jobs.Shutdown(ctx)
	processErr := s.dependencies.Processes.Shutdown(ctx)
	if agentErr != nil {
		return MapError(agentErr)
	}
	if jobErr != nil {
		return MapError(jobErr)
	}
	return MapError(processErr)
}

type agentBinding struct {
	appsRoot string
	siteRoot string
}

func (s *Service) recoverAgentBinding(ctx context.Context, workspaceID, siteID string, binding agentBinding) error {
	if err := s.dependencies.AgentConversations.Recover(ctx, []conversations.RecoveryBinding{{
		WorkspaceID: workspaceID, SiteID: siteID, AppsRoot: binding.appsRoot, SiteRoot: binding.siteRoot,
	}}); err != nil {
		if errors.Is(err, conversations.ErrRuntimeBusy) {
			return MapError(err)
		}
		return &Error{Code: ErrorUnavailable, Message: "Component generation is unavailable", cause: err}
	}
	return nil
}

func (s *Service) agentSiteBinding(ctx context.Context, workspaceID, siteID string) (agentBinding, error) {
	entry, err := s.workspaceEntry(ctx, workspaceID)
	if err != nil {
		return agentBinding{}, err
	}
	workspaceRoot, err := filepath.EvalSymlinks(entry.Root)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	workspaceRoot, err = filepath.Abs(workspaceRoot)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	appsRoot, err := filepath.EvalSymlinks(filepath.Join(workspaceRoot, "apps"))
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	appsRoot, err = filepath.Abs(appsRoot)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	appsRelative, err := filepath.Rel(workspaceRoot, appsRoot)
	if err != nil || filepath.Clean(appsRelative) != "apps" {
		return agentBinding{}, MapError(project.ErrPathEscape)
	}
	site, err := s.dependencies.Projects.Site(ctx, entry.Root, siteID)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	if site.ID != siteID {
		return agentBinding{}, MapError(project.ErrPathEscape)
	}
	siteRoot, err := filepath.EvalSymlinks(site.Root)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	siteRoot, err = filepath.Abs(siteRoot)
	if err != nil {
		return agentBinding{}, MapError(err)
	}
	relative, err := filepath.Rel(appsRoot, siteRoot)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return agentBinding{}, MapError(project.ErrPathEscape)
	}
	return agentBinding{appsRoot: appsRoot, siteRoot: siteRoot}, nil
}

func (s *Service) workspaceEntry(ctx context.Context, workspaceID string) (registry.Entry, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return registry.Entry{}, ValidationError("workspaceId", "Workspace ID is required")
	}
	entries, err := s.dependencies.Registry.List(ctx)
	if err != nil {
		return registry.Entry{}, MapError(err)
	}
	for _, entry := range entries {
		if entry.ID == workspaceID {
			return entry, nil
		}
	}
	return registry.Entry{}, MapError(registry.ErrNotFound)
}

func (s *Service) provisioningConfig(path, root, key, sessionID string) (config.Config, error) {
	if strings.TrimSpace(path) == "" {
		path = s.dependencies.GlobalConfigPath
	}
	effective, err := s.dependencies.Configs.Load(path, root)
	if err != nil {
		return config.Config{}, MapError(err)
	}
	repo := effective.Config.Repos[key]
	if sessionID != CLISessionID && repo.Protocol == "https" && repo.AuthPrompt {
		return config.Config{}, &Error{Code: ErrorConfig, Message: "The starter requires a terminal Git prompt. Configure a Git credential helper and set authPrompt to false before retrying."}
	}
	return effective.Config, nil
}

func provisioningContext(ctx context.Context, sessionID string) context.Context {
	if sessionID == CLISessionID {
		return ctx
	}
	return workspace.ForBrowser(ctx)
}

func provisioningError(err error, sessionID, failure, recovery string) error {
	if errors.Is(err, sitebuild.ErrUnsupported) {
		return &Error{Code: ErrorConfig, Message: "This starter cannot provide separate public and admin builds. Use a matching CouchFusion starter and check the cloned files before retrying.", cause: err}
	}
	if errors.Is(err, homepage.ErrUnavailable) || errors.Is(err, homepage.ErrConflict) {
		return MapError(err)
	}
	if errors.Is(err, workspace.ErrEditorExists) || errors.Is(err, workspace.ErrEditorLogin) ||
		errors.Is(err, workspace.ErrEditorUnavailable) || errors.Is(err, workspace.ErrEditorIncomplete) {
		return MapError(err)
	}
	if sessionID != CLISessionID && errors.Is(err, workspace.ErrUnsafePath) {
		return &Error{Code: ErrorConflict, Message: "Setup stopped at a link or an unexpected file type. Check the workspace folders and generated files in the starter before retrying.", cause: err}
	}
	if sessionID != CLISessionID && errors.Is(err, gitutil.ErrUnattendedClone) {
		return &Error{Code: ErrorGit, Message: "Git could not clone the starter. Check the URL and branch, then verify the credential helper or SSH agent and known host before retrying.", cause: err}
	}
	if sessionID != CLISessionID && (errors.Is(err, workspace.ErrCredentialsRequired) || errors.Is(err, workspace.ErrAuthUnavailable)) {
		return &Error{Code: ErrorConfig, Message: "Auth needs local CouchDB admin credentials and a cookie secret. Check CouchDB or enter credentials for this site and try again. No site was cloned.", cause: err}
	}
	if sessionID != CLISessionID && errors.Is(err, workspace.ErrTargetNotEmpty) {
		return &Error{Code: ErrorConflict, Message: recovery, cause: err}
	}
	return &Error{Code: ErrorGit, Message: failure, cause: err}
}

func requireHomepageChoice(site project.Site) error {
	if site.Homepage != nil && site.Homepage.Template == homepage.Pending {
		return &Error{Code: ErrorConflict, Message: "Choose an empty site or homepage template after installing dependencies."}
	}
	return nil
}

func (s *Service) resolveTask(ctx context.Context, workspaceID, siteID, taskID string) (project.Site, project.Task, project.Command, error) {
	site, err := s.Site(ctx, workspaceID, siteID)
	if err != nil {
		return project.Site{}, project.Task{}, project.Command{}, err
	}
	switch taskID {
	case "script:dev", "script:build", "script:preview", "script:generate",
		"script:build:public", "script:build:admin", "script:preview:public", "script:preview:admin":
		if err := requireHomepageChoice(site); err != nil {
			return project.Site{}, project.Task{}, project.Command{}, err
		}
	}
	var selected project.Task
	found := false
	for _, task := range s.dependencies.Tasks.Tasks(site) {
		if task.ID == taskID {
			selected = task
			found = true
			break
		}
	}
	if !found {
		return project.Site{}, project.Task{}, project.Command{}, MapError(project.ErrTaskNotFound)
	}
	command, err := s.dependencies.Tasks.Resolve(site, taskID)
	if err != nil {
		return project.Site{}, project.Task{}, project.Command{}, MapError(err)
	}
	return site, selected, command, nil
}

type registryCompletionHook struct {
	tasks    TaskCatalog
	commands CommandRunner
}

func NewRegistryCompletionHook(tasks TaskCatalog, commands CommandRunner) conversations.CompletionHook {
	return registryCompletionHook{tasks: tasks, commands: commands}
}

func (h registryCompletionHook) Complete(ctx context.Context, request conversations.CompletionRequest) model.RegistryResult {
	if h.tasks == nil || h.commands == nil {
		return model.RegistryResult{State: model.RegistryFailed, Problem: "Registry rebuild failed"}
	}
	site := project.InspectSiteRoot(request.SiteRoot, request.SiteID)
	if !hasComponentRegistryTask(h.tasks.Tasks(site)) {
		return model.RegistryResult{State: model.RegistryFailed, Problem: "Registry rebuild failed"}
	}
	command, err := h.tasks.Resolve(site, "script:registry:build")
	if err != nil || strings.TrimSpace(command.Executable) == "" {
		return model.RegistryResult{State: model.RegistryFailed, Problem: "Registry rebuild failed"}
	}
	resolvedDir, err := filepath.Abs(filepath.Clean(command.Dir))
	if err != nil || resolvedDir != filepath.Clean(request.SiteRoot) {
		return model.RegistryResult{State: model.RegistryFailed, Problem: "Registry rebuild failed"}
	}
	if err := h.commands.Run(ctx, command, boundedAgentReporter{}); err != nil {
		return model.RegistryResult{State: model.RegistryFailed, Problem: "Registry rebuild failed"}
	}
	return model.RegistryResult{State: model.RegistrySucceeded, GeneratedComponentID: generatedComponentID(request.ChangedFiles)}
}

type boundedAgentReporter struct{}

func (boundedAgentReporter) Event(string, string, string) {}
func (boundedAgentReporter) Progress(string, string, int) {}
func (boundedAgentReporter) Secret(string)                {}

func generatedComponentID(changes []model.ChangedFile) string {
	paths := make([]string, 0, len(changes))
	for _, change := range changes {
		path := filepath.ToSlash(change.Path)
		if change.Kind == model.ChangeAdded && strings.HasSuffix(strings.ToLower(path), ".vue") &&
			(strings.Contains(path, "/components/content/") || strings.HasPrefix(path, "components/content/") || strings.HasPrefix(path, "app/components/content/")) {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return ""
	}
	sort.Strings(paths)
	name := strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
	var result strings.Builder
	for index, character := range name {
		if unicode.IsUpper(character) && index > 0 {
			result.WriteByte('-')
		}
		result.WriteRune(unicode.ToLower(character))
	}
	return result.String()
}

type unavailableAgentConversations struct{}

func (unavailableAgentConversations) Busy() bool { return false }

func (unavailableAgentConversations) Readiness(context.Context) model.AgentReadiness {
	return model.AgentReadiness{Status: model.AgentMissing, Problem: "Codex component generation is unavailable"}
}
func (unavailableAgentConversations) ListSite(context.Context, string, string) ([]model.Conversation, error) {
	return []model.Conversation{}, nil
}
func (unavailableAgentConversations) Get(context.Context, string) (model.Conversation, error) {
	return model.Conversation{}, conversations.ErrUnavailable
}
func (unavailableAgentConversations) Create(context.Context, conversations.CreateRequest) (model.Conversation, error) {
	return model.Conversation{}, conversations.ErrUnavailable
}
func (unavailableAgentConversations) StartTurn(context.Context, string, conversations.TurnRequest) (model.Conversation, error) {
	return model.Conversation{}, conversations.ErrUnavailable
}
func (unavailableAgentConversations) AnswerQuestion(context.Context, string, string, map[string]string) error {
	return conversations.ErrUnavailable
}
func (unavailableAgentConversations) ResolveApproval(context.Context, string, string, conversations.ApprovalDecision) error {
	return conversations.ErrUnavailable
}
func (unavailableAgentConversations) GrantConsent(context.Context, string, string, model.ConsentKind, bool) error {
	return conversations.ErrUnavailable
}
func (unavailableAgentConversations) Interrupt(context.Context, string) error {
	return conversations.ErrUnavailable
}
func (unavailableAgentConversations) Subscribe(context.Context, string, uint64) (<-chan model.Event, error) {
	return nil, conversations.ErrUnavailable
}
func (unavailableAgentConversations) Recover(context.Context, []conversations.RecoveryBinding) error {
	return nil
}
func (unavailableAgentConversations) Shutdown(context.Context) error { return nil }

func NewCommandRunner() CommandRunner { return execCommandRunner{} }

// LocalConfigs preserves the previous implicit Codex choice for journeys
// already using a workspace before the system settings step existed.
type LocalConfigs struct{ LegacyCodex bool }

func (c LocalConfigs) Load(globalPath, workspaceRoot string) (config.Effective, error) {
	result, err := config.LoadEffective(globalPath, workspaceRoot)
	if err == nil && c.LegacyCodex {
		if result.Sources["agent.provider"] == config.SourceEmbedded {
			result.Config.Agent.Provider = model.ProviderCodex
		}
		if result.Inherited.Sources["agent.provider"] == config.SourceEmbedded {
			result.Inherited.Config.Agent.Provider = model.ProviderCodex
		}
	}
	return result, err
}
func (LocalConfigs) WriteWorkspace(workspaceRoot, globalPath string, override config.Override) error {
	return config.WriteWorkspace(workspaceRoot, globalPath, override)
}
func (LocalConfigs) WriteGlobalOverride(path string, override config.Override) error {
	return config.WriteGlobalOverride(path, override)
}

type workspaceProvisioner struct{}

func (workspaceProvisioner) Initialize(ctx context.Context, cfg config.Config, request InitializeWorkspaceRequest, reporter jobs.Reporter) error {
	return workspace.Init(ctx, &cfg, workspace.InitRequest{Root: request.Root, LayerBranch: request.LayerBranch, Force: request.Force}, workspace.Dependencies{Events: workspaceEventReporter{reporter: reporter}})
}

func (workspaceProvisioner) CreateSite(ctx context.Context, cfg config.Config, root string, request CreateSiteRequest, reporter jobs.Reporter) error {
	var auth *workspace.AuthCredentials
	if request.Username != "" || request.Password != "" {
		auth = &workspace.AuthCredentials{Username: request.Username, Password: request.Password}
	}
	return workspace.CreateSite(ctx, &cfg, workspace.CreateSiteRequest{
		Root: root, Name: request.Name, Runtime: request.Runtime, Modules: append([]string{}, request.Modules...),
		RequireSplitBuilds: request.RequireSplitBuilds,
		DBLoginPrefix:      request.DBLoginPrefix, Homepage: request.Homepage, Branch: request.Branch, Force: request.Force, Auth: auth, Editor: request.Editor,
	}, workspace.Dependencies{Events: workspaceEventReporter{reporter: reporter}})
}

func (workspaceProvisioner) CreateLayer(ctx context.Context, cfg config.Config, root string, request CreateLayerRequest, reporter jobs.Reporter) error {
	return workspace.CreateLayer(ctx, &cfg, workspace.CreateLayerRequest{Root: root, Name: request.Name, Branch: request.Branch, Force: request.Force}, workspace.Dependencies{Events: workspaceEventReporter{reporter: reporter}})
}

type workspaceEventReporter struct{ reporter jobs.Reporter }

func (r workspaceEventReporter) Emit(event workspace.Event) {
	r.reporter.Event(string(event.Level), event.Code, event.Message)
}

type systemHealth struct {
	git     gitsetup.Prober
	bun     bun.Prober
	couchDB couchdb.Prober
}

func (h systemHealth) Check(ctx context.Context, _ string) (Health, error) {
	gitProbe := h.git
	if gitProbe == nil {
		gitProbe = gitsetup.CommandProber{}
	}
	bunProbe := h.bun
	if bunProbe == nil {
		bunProbe = bun.CommandProber{}
	}
	couchProbe := h.couchDB
	if couchProbe == nil {
		couchProbe = couchdb.HTTPProber{BaseURL: couchdb.DefaultURL}
	}
	gitStatus, err := gitProbe.Probe(ctx)
	if err != nil {
		return Health{}, err
	}
	bunCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	bunStatus, bunErr := bunProbe.Probe(bunCtx)
	cancel()
	if err := ctx.Err(); err != nil {
		return Health{}, err
	}
	couchStatus, err := couchProbe.Probe(ctx)
	if err != nil {
		return Health{}, err
	}
	host := inspectRepairHost(ctx)
	health := Health{
		Git:     DependencyHealth{Available: gitStatus.Available, Version: gitStatus.Version, Path: gitStatus.Path},
		Bun:     DependencyHealth{Available: bunStatus.Available, Version: bunStatus.Version, Path: bunStatus.Path},
		Node:    inspectNode(ctx, host),
		CouchDB: DependencyHealth{Available: couchStatus.Running, Version: couchStatus.Version, URL: couchStatus.URL},
	}
	host.describe("git", &health.Git)
	if bunErr != nil {
		// A broken optional executable must not block a working Node site.
		health.Bun = DependencyHealth{Problem: "Could not check Bun. Check its location on PATH."}
	} else {
		host.describe("bun", &health.Bun)
	}
	host.describe("couchdb", &health.CouchDB)
	return health, nil
}

func probeCommand(ctx context.Context, name string, args ...string) DependencyHealth {
	path, err := exec.LookPath(name)
	if err != nil {
		return DependencyHealth{Available: false, Problem: name + " was not found on PATH"}
	}
	output, err := exec.CommandContext(ctx, path, args...).Output()
	if err != nil {
		return DependencyHealth{Available: false, Path: path, Problem: name + " did not report a version"}
	}
	return DependencyHealth{Available: true, Version: strings.TrimSpace(string(output)), Path: path}
}

type systemInstaller struct{}

func (systemInstaller) Install(ctx context.Context, component string, reporter jobs.Reporter) error {
	switch component {
	case "git":
		result, err := (gitsetup.Manager{AutoApprove: true, Installer: gitsetup.SystemInstaller{Runner: webInstallRunner{}}}).Ensure(ctx)
		if err == nil {
			reporter.Event("success", "git.ready", "Git is ready ("+result.Status.Version+")")
		}
		return err
	case "bun":
		reporter.Event("info", "bun.install", "Downloading and setting up Bun")
		result, err := (bun.Manager{AutoApprove: true, Shell: os.Getenv("SHELL"), Installer: bun.SystemInstaller{NonInteractive: true, Runner: webBunRunner{}}}).Ensure(ctx)
		if err == nil {
			reporter.Event("success", "bun.ready", "Bun is ready ("+result.Status.Version+")")
		}
		return err
	case "node":
		return installNode(ctx, reporter)
	case "couchdb":
		reporter.Event("info", "couchdb.check", "Checking for an existing CouchDB service")
		result, err := (couchdb.Manager{
			AutoApprove: true, FreshInstall: true,
			Installer: couchdb.SystemInstaller{Runner: couchDBRunner(ctx, reporter), SkipPhoton: true},
		}).Ensure(ctx)
		if err == nil {
			reporter.Event("success", "couchdb.ready", "CouchDB is ready ("+result.Status.Version+")")
			if result.AdminPassword != "" {
				reporter.Secret(result.AdminPassword)
			}
		}
		return err
	default:
		return errors.New("unsupported dependency")
	}
}

type execCommandRunner struct{}

func (execCommandRunner) Run(ctx context.Context, command project.Command, reporter jobs.Reporter) error {
	cmd := processes.TaskCommand(ctx, command)
	wait, err := processes.StartWithOutput(cmd, func(stream, line string) {
		level := "info"
		if stream == "stderr" {
			level = "error"
		}
		reporter.Event(level, "task.output", line)
	}, func() {
		reporter.Event("warn", "task.output_error", "Task output could not be read completely")
	})
	if err != nil {
		return err
	}
	return wait()
}
