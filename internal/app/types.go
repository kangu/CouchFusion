package app

import (
	"context"
	"errors"
	"os"

	"github.com/nuxt-apps/couchfusion/internal/activity"
	"github.com/nuxt-apps/couchfusion/internal/agent/appserver"
	"github.com/nuxt-apps/couchfusion/internal/agent/conversations"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/agent/prompt"
	agentstore "github.com/nuxt-apps/couchfusion/internal/agent/store"
	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/homepage"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
	"github.com/nuxt-apps/couchfusion/internal/mutationlease"
	"github.com/nuxt-apps/couchfusion/internal/onboarding"
	"github.com/nuxt-apps/couchfusion/internal/preview"
	"github.com/nuxt-apps/couchfusion/internal/processes"
	"github.com/nuxt-apps/couchfusion/internal/project"
	"github.com/nuxt-apps/couchfusion/internal/registry"
	"github.com/nuxt-apps/couchfusion/internal/workspace"
)

type ErrorCode string

const (
	ErrorValidation  ErrorCode = "validation"
	ErrorConflict    ErrorCode = "conflict"
	ErrorNotFound    ErrorCode = "not_found"
	ErrorUnavailable ErrorCode = "unavailable"
	ErrorFilesystem  ErrorCode = "filesystem"
	ErrorGit         ErrorCode = "git"
	ErrorProcess     ErrorCode = "process"
	ErrorConfig      ErrorCode = "config"
	ErrorInternal    ErrorCode = "internal"
)

type Error struct {
	Code    ErrorCode         `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func MapError(err error) error {
	if err == nil {
		return nil
	}
	var appError *Error
	if errors.As(err, &appError) {
		return appError
	}
	switch {
	case errors.Is(err, homepage.ErrUnavailable):
		return &Error{Code: ErrorConfig, Message: "Use a matching CouchFusion starter and Content layer for homepage templates.", cause: err}
	case errors.Is(err, homepage.ErrConflict):
		return &Error{Code: ErrorConflict, Message: "Homepage setup has already finished or the starter files changed. Reload the site to check its status.", cause: err}
	case errors.Is(err, workspace.ErrEditorExists):
		return &Error{Code: ErrorConflict, Message: "This editor username is taken. Use the existing account or choose a different username.", cause: err}
	case errors.Is(err, workspace.ErrEditorLogin):
		return &Error{Code: ErrorValidation, Message: "Could not verify editor access. Check this site’s username, password and editor role.", cause: err}
	case errors.Is(err, workspace.ErrEditorSite):
		return &Error{Code: ErrorConfig, Message: "Check the site’s local CouchDB login in .env and its two-letter database prefix in nuxt.config.ts.", cause: err}
	case errors.Is(err, workspace.ErrEditorUnavailable):
		return &Error{Code: ErrorUnavailable, Message: "Could not check the editor account. Check local CouchDB and try again.", cause: err}
	case errors.Is(err, workspace.ErrEditorIncomplete):
		return &Error{Code: ErrorUnavailable, Message: "The site was created, but editor setup could not be confirmed. Open Set up editor in the site workbench to verify or retry.", cause: err}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, jobs.ErrShuttingDown), errors.Is(err, processes.ErrShuttingDown):
		return &Error{Code: ErrorUnavailable, Message: "The requested operation is unavailable", cause: err}
	case errors.Is(err, registry.ErrDuplicate), isJobConflict(err):
		return &Error{Code: ErrorConflict, Message: "The requested operation conflicts with active state", cause: err}
	case errors.Is(err, conversations.ErrRuntimeBusy):
		return &Error{Code: ErrorConflict, Message: "Another CouchFusion launcher is using component generation. Finish there and reload this site.", cause: err}
	case errors.Is(err, conversations.ErrProviderChanged):
		return &Error{Code: ErrorConflict, Message: "The coding tool changed. Your prompt was not sent. Copy it and reload the site to check the selected tool.", cause: err}
	case errors.Is(err, conversations.ErrConflict), errors.Is(err, conversations.ErrInteractionResolved), errors.Is(err, agentstore.ErrConflict), isMutationConflict(err):
		return &Error{Code: ErrorConflict, Message: "The requested operation conflicts with active state", cause: err}
	case errors.Is(err, registry.ErrNotFound), errors.Is(err, project.ErrNotFound), errors.Is(err, project.ErrComponentNotFound), errors.Is(err, jobs.ErrNotFound), errors.Is(err, processes.ErrNotFound), errors.Is(err, conversations.ErrNotFound), errors.Is(err, conversations.ErrInteractionNotFound), errors.Is(err, agentstore.ErrNotFound):
		return &Error{Code: ErrorNotFound, Message: "The requested resource was not found", cause: err}
	case errors.Is(err, registry.ErrInvalidWorkspace), errors.Is(err, registry.ErrInvalidName), errors.Is(err, project.ErrPathEscape), errors.Is(err, project.ErrTaskNotFound), errors.Is(err, project.ErrComponentRegistryInvalid), errors.Is(err, conversations.ErrBindingChanged), errors.Is(err, conversations.ErrInvalidInteraction), errors.Is(err, conversations.ErrConsentRequired), errors.Is(err, prompt.ErrInvalidPrompt):
		return &Error{Code: ErrorValidation, Message: "The request is invalid", cause: err}
	case errors.Is(err, conversations.ErrUnavailable), errors.Is(err, appserver.ErrUnavailable), errors.Is(err, appserver.ErrUnsupported):
		return &Error{Code: ErrorUnavailable, Message: "Component generation is unavailable", cause: err}
	case errors.Is(err, config.ErrInvalidConfig):
		return &Error{Code: ErrorConfig, Message: "The CouchFusion configuration is invalid", cause: err}
	case errors.Is(err, config.ErrConfigChanged):
		return &Error{Code: ErrorConflict, Message: "Configuration changed since you opened it. Reload and review your changes before saving.", cause: err}
	case errors.Is(err, processes.ErrAlreadyRunning):
		return &Error{Code: ErrorProcess, Message: "The managed process conflicts with active state", cause: err}
	}
	var pathError *os.PathError
	if errors.As(err, &pathError) {
		return &Error{Code: ErrorFilesystem, Message: "A filesystem operation failed", cause: err}
	}
	return &Error{Code: ErrorInternal, Message: "An internal operation failed", cause: err}
}

func ValidationError(field, message string) error {
	fields := map[string]string{}
	if field != "" {
		fields[field] = message
	}
	return &Error{Code: ErrorValidation, Message: "The request is invalid", Fields: fields}
}

func isJobConflict(err error) bool {
	var conflict jobs.ConflictError
	return errors.As(err, &conflict)
}

func isMutationConflict(err error) bool {
	var conflict mutationlease.ConflictError
	return errors.As(err, &conflict)
}

// CLISessionID is reserved for the local terminal commands. The web server
// assigns its own random session IDs and never takes them from a job payload.
const CLISessionID = "cli"

type InitializeWorkspaceRequest struct {
	Root        string
	Name        string
	LayerBranch string
	Force       bool
	ConfigPath  string
}

type EditorAccount = workspace.EditorAccount

type CreateSiteRequest struct {
	Name               string
	Runtime            string
	Modules            []string
	DBLoginPrefix      string
	Homepage           string
	RequireSplitBuilds bool
	Branch             string
	Force              bool
	Username           string
	Password           string
	Editor             *EditorAccount
	ConfigPath         string
}

type CreateLayerRequest struct {
	Name       string
	Branch     string
	Force      bool
	ConfigPath string
}

type DependencyHealth = controlapi.DependencyHealth
type Health = controlapi.Health

type AgentPromptRequest struct {
	Prompt           string
	ExpectedProvider string
	IdempotencyKey   string
}

type AgentConversationCollection struct {
	Readiness     model.AgentReadiness `json:"readiness"`
	Conversations []model.Conversation `json:"conversations"`
}

type TaskRunResult struct {
	Job     *jobs.Snapshot      `json:"job,omitempty"`
	Process *processes.Snapshot `json:"process,omitempty"`
}

type Registry interface {
	List(context.Context) ([]registry.Entry, error)
	Register(context.Context, string, string) (registry.Entry, error)
	Forget(context.Context, string) error
	Relink(context.Context, string, string) (registry.Entry, error)
	Rename(context.Context, string, string) (registry.Entry, error)
	Touch(context.Context, string) error
}

type ConfigService interface {
	Load(globalPath, workspaceRoot string) (config.Effective, error)
	WriteWorkspace(workspaceRoot, globalPath string, override config.Override) error
	WriteGlobalOverride(path string, override config.Override) error
}

type ProjectService interface {
	Workspace(context.Context, registry.Entry) (project.Workspace, error)
	Site(context.Context, string, string) (project.Site, error)
}

type TaskCatalog interface {
	Tasks(project.Site) []project.Task
	Resolve(project.Site, string) (project.Command, error)
}

type ContentComponentService interface {
	Inspect(context.Context, string) project.ComponentRegistry
	ResolveSource(context.Context, string, string) (string, error)
}

type FileOpener interface {
	Open(string) error
}

type ComponentRegistryView struct {
	project.ComponentRegistry
	CanRebuild bool `json:"canRebuild"`
}

type Provisioner interface {
	Initialize(context.Context, config.Config, InitializeWorkspaceRequest, jobs.Reporter) error
	CreateSite(context.Context, config.Config, string, CreateSiteRequest, jobs.Reporter) error
	CreateLayer(context.Context, config.Config, string, CreateLayerRequest, jobs.Reporter) error
}

type HealthChecker interface {
	Check(context.Context, string) (Health, error)
}

type DependencyInstaller interface {
	Install(context.Context, string, jobs.Reporter) error
}

type CommandRunner interface {
	Run(context.Context, project.Command, jobs.Reporter) error
}

type JobManager interface {
	CountActivity(string, string, *activity.Window)
	Start(jobs.Request) (jobs.Snapshot, error)
	ForSession(string) []jobs.Snapshot
	Get(string) (jobs.Snapshot, error)
	Cancel(string) error
	Subscribe(string, uint64) (<-chan jobs.Event, func(), error)
	ConsumeSecret(string, string) (string, error)
	Shutdown(context.Context) error
}

type ProcessManager interface {
	CountActivity(string, *activity.Window)
	Start(context.Context, processes.StartRequest) (processes.Snapshot, error)
	Stop(context.Context, string) error
	Restart(context.Context, string) (processes.Snapshot, error)
	Get(string) (processes.Snapshot, error)
	Find(string, string, string) (processes.Snapshot, error)
	Subscribe(string, uint64) (<-chan processes.Event, func(), error)
	Shutdown(context.Context) error
}

type OnboardingStore interface {
	Load(context.Context) (onboarding.State, error)
	Save(context.Context, onboarding.State) error
}

type ComponentPreviewHosts interface {
	Start(context.Context, string, string, project.Command) (preview.View, error)
	Status(context.Context, string, string) (preview.View, error)
	Stop(context.Context, string, string) (preview.View, error)
}

type AgentConversationService interface {
	Readiness(context.Context) model.AgentReadiness
	Busy() bool
	ListSite(context.Context, string, string) ([]model.Conversation, error)
	Get(context.Context, string) (model.Conversation, error)
	Create(context.Context, conversations.CreateRequest) (model.Conversation, error)
	StartTurn(context.Context, string, conversations.TurnRequest) (model.Conversation, error)
	AnswerQuestion(context.Context, string, string, map[string]string) error
	ResolveApproval(context.Context, string, string, conversations.ApprovalDecision) error
	GrantConsent(context.Context, string, string, model.ConsentKind, bool) error
	Interrupt(context.Context, string) error
	Subscribe(context.Context, string, uint64) (<-chan model.Event, error)
	Recover(context.Context, []conversations.RecoveryBinding) error
	Shutdown(context.Context) error
}

type Dependencies struct {
	Registry             Registry
	Configs              ConfigService
	Projects             ProjectService
	Tasks                TaskCatalog
	Components           ContentComponentService
	Files                FileOpener
	Provisioner          Provisioner
	Health               HealthChecker
	Installer            DependencyInstaller
	Commands             CommandRunner
	Jobs                 JobManager
	Processes            ProcessManager
	PreviewHosts         ComponentPreviewHosts
	AgentConversations   AgentConversationService
	CheckCodingTool      func(context.Context, string) model.AgentReadiness
	ConnectSiteDatabase  func(context.Context, string) error
	DisconnectCodingTool func()
	LockCodingTool       func() (func(), error)
	Onboarding           OnboardingStore
	GlobalConfigPath     string
}
