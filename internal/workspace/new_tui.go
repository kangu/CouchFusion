package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/nuxt-apps/couchfusion/internal/config"
	"github.com/nuxt-apps/couchfusion/internal/gitutil"
	"github.com/nuxt-apps/couchfusion/internal/homepage"
	"github.com/nuxt-apps/couchfusion/internal/ui"
)

var ErrAborted = errors.New("operation cancelled by user")

type newAppStep int

const (
	stepName newAppStep = iota
	stepModules
	stepAuth
	stepSummary
	stepRunning
	stepHomepage
	stepDone
	stepError
)

type newAppResultMsg struct {
	err       error
	pendingAt string
}

type CreateSiteOperation func(context.Context, CreateSiteRequest, *ui.LogBuffer) error

type newAppModel struct {
	ctx                context.Context
	cfg                *config.Config
	branch             string
	force              bool
	requireSplitBuilds bool

	logs *ui.LogBuffer

	step newAppStep

	nameInput     textinput.Model
	prefixInput   textinput.Model
	nameField     int
	nameError     string
	prefixError   string
	appName       string
	dbLoginPrefix string
	moduleView    moduleSelectModel
	modules       []string
	defaults      []string
	authUserInput textinput.Model
	authPassInput textinput.Model
	authField     int
	authError     string
	authUsername  string
	authPassword  string
	homepageDir   string
	homepageIndex int
	homepageError string

	spinner spinner.Model
	status  string

	err       error
	aborted   bool
	done      bool
	operation CreateSiteOperation
}

func newAppModelWithDefaults(ctx context.Context, cfg *config.Config, nameHint string, moduleHints []string, dbLoginPrefixHint, branch string, force bool, logs *ui.LogBuffer) *newAppModel {
	return newAppModelWithOperation(ctx, cfg, nameHint, moduleHints, dbLoginPrefixHint, branch, force, logs, nil)
}

func newAppModelWithOperation(ctx context.Context, cfg *config.Config, nameHint string, moduleHints []string, dbLoginPrefixHint, branch string, force bool, logs *ui.LogBuffer, operation CreateSiteOperation) *newAppModel {
	if operation == nil {
		operation = func(ctx context.Context, request CreateSiteRequest, logs *ui.LogBuffer) error {
			logWriter := logs.Writer(ui.Info)
			return runNewSite(ctx, cfg, request, gitutil.WithOutput(logWriter), gitutil.WithLogger(func(format string, args ...any) {
				logs.Infof(format, args...)
			}))
		}
	}
	defaults := cfg.DefaultModuleSelection()
	modulesList := availableModules(cfg)

	initialModules := moduleHints
	if len(initialModules) == 0 {
		initialModules = defaults
	}

	nameInput := textinput.New()
	nameInput.Placeholder = "app-name"
	nameInput.CharLimit = 64
	nameInput.Prompt = ""
	nameInput.Focus()
	prefixInput := textinput.New()
	prefixInput.Placeholder = "ac"
	prefixInput.CharLimit = 2
	prefixInput.Prompt = ""

	authUser := textinput.New()
	authUser.Placeholder = "CouchDB admin username"
	authUser.CharLimit = 128
	authUser.Prompt = ""

	authPass := textinput.New()
	authPass.Placeholder = "CouchDB admin password"
	authPass.CharLimit = 256
	authPass.Prompt = ""
	authPass.EchoMode = textinput.EchoPassword
	authPass.EchoCharacter = '•'

	sanitizedName := sanitizeName(nameHint)
	if sanitizedName != "" {
		nameInput.SetValue(sanitizedName)
		nameInput.CursorEnd()
	}
	if ValidateDBLoginPrefix(dbLoginPrefixHint) == nil {
		prefixInput.SetValue(dbLoginPrefixHint)
		prefixInput.CursorEnd()
	}

	spin := spinner.New()
	spin.Spinner = spinner.Dot
	spin.Style = lipgloss.NewStyle().Foreground(ui.PrimaryLight)

	starterName := filepath.Base(strings.TrimSuffix(cfg.Repos["new"].URL, ".git"))
	model := &newAppModel{
		requireSplitBuilds: strings.EqualFold(starterName, "CouchFusion-StarterApp"),
		ctx:                ctx,
		cfg:                cfg,
		branch:             branch,
		force:              force,
		logs:               logs,
		nameInput:          nameInput,
		prefixInput:        prefixInput,
		moduleView:         newModuleSelectModel(modulesList, initialModules),
		defaults:           defaults,
		authUserInput:      authUser,
		authPassInput:      authPass,
		spinner:            spin,
		operation:          operation,
	}

	if sanitizedName != "" && ValidateDBLoginPrefix(dbLoginPrefixHint) == nil {
		model.appName = sanitizedName
		model.dbLoginPrefix = dbLoginPrefixHint
		model.step = stepModules
	} else {
		model.step = stepName
		if sanitizedName != "" {
			model.nameField = 1
			model.focusNameField()
		}
	}

	return model
}

func (m *newAppModel) Init() tea.Cmd {
	if m.step == stepRunning {
		return tea.Batch(m.spinner.Tick, m.runCreateCmd())
	}
	return nil
}

func (m *newAppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch m.step {
		case stepName:
			return m.updateNameStep(msg)
		case stepModules:
			return m.updateModuleStep(msg)
		case stepAuth:
			return m.updateAuthStep(msg)
		case stepSummary:
			return m.updateSummaryStep(msg)
		case stepHomepage:
			return m.updateHomepageStep(msg)
		case stepRunning:
			if msg.String() == "ctrl+c" || msg.String() == "q" {
				m.aborted = true
				return m, tea.Quit
			}
		case stepDone, stepError:
			if msg.String() == "enter" || msg.String() == "q" {
				return m, tea.Quit
			}
		}
	case spinner.TickMsg:
		if m.step == stepRunning {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	case newAppResultMsg:
		if msg.err != nil {
			m.err = msg.err
			m.logs.Errorf("App creation failed: %v", msg.err)
			m.step = stepError
			return m, nil
		}
		m.step = stepDone
		m.done = true
		m.logs.Successf("App '%s' created successfully.", m.appName)
		if msg.pendingAt != "" {
			m.homepageDir = msg.pendingAt
			m.step = stepHomepage
		}
		return m, nil
	}
	return m, nil
}

func (m *newAppModel) updateNameStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.aborted = true
		return m, tea.Quit
	case "tab", "down", "right":
		m.nameField = (m.nameField + 1) % 2
		m.focusNameField()
		return m, nil
	case "shift+tab", "up", "left":
		if m.nameField == 0 {
			m.nameField = 1
		} else {
			m.nameField = 0
		}
		m.focusNameField()
		return m, nil
	case "enter":
		value := sanitizeName(m.nameInput.Value())
		if value == "" {
			m.nameError = "Name cannot be empty."
		} else {
			m.nameError = ""
		}
		prefix := m.prefixInput.Value()
		if err := ValidateDBLoginPrefix(prefix); err != nil {
			m.prefixError = err.Error() + "."
		} else {
			m.prefixError = ""
		}
		if m.nameError != "" || m.prefixError != "" {
			return m, nil
		}
		m.appName = value
		m.dbLoginPrefix = prefix
		m.step = stepModules
		return m, nil
	}

	var cmd tea.Cmd
	if m.nameField == 0 {
		m.nameInput, cmd = m.nameInput.Update(msg)
	} else {
		m.prefixInput, cmd = m.prefixInput.Update(msg)
	}
	return m, cmd
}

func (m *newAppModel) updateModuleStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		m.aborted = true
		return m, tea.Quit
	case "b":
		m.step = stepName
		return m, nil
	case "enter":
		selected := m.moduleView.SelectedNames()
		if len(selected) == 0 {
			selected = append([]string{}, m.defaults...)
		}
		m.modules = selected
		if containsModule(selected, "auth") {
			if username, password, ok := storedCouchDBCredentials(); ok {
				m.authUsername = username
				m.authPassword = password
				m.step = stepSummary
				return m, nil
			}
			m.enterAuthStep()
		} else {
			m.step = stepSummary
		}
		return m, nil
	}

	m.moduleView.HandleKey(msg.String())
	return m, nil
}

func (m *newAppModel) updateAuthStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		m.aborted = true
		return m, tea.Quit
	case "b":
		m.step = stepModules
		return m, nil
	case "tab", "down", "right":
		m.authField = (m.authField + 1) % 2
		m.focusAuthField()
		return m, nil
	case "shift+tab", "up", "left":
		if m.authField == 0 {
			m.authField = 1
		} else {
			m.authField = 0
		}
		m.focusAuthField()
		return m, nil
	case "enter":
		if m.authField == 0 {
			m.authField = 1
			m.focusAuthField()
			return m, nil
		}
		username := strings.TrimSpace(m.authUserInput.Value())
		password := strings.TrimSpace(m.authPassInput.Value())
		if username == "" || password == "" {
			m.authError = "Username and password are required."
			return m, nil
		}
		m.authUsername = username
		m.authPassword = password
		m.authError = ""
		m.step = stepSummary
		return m, nil
	}

	var cmd tea.Cmd
	if m.authField == 0 {
		m.authUserInput, cmd = m.authUserInput.Update(msg)
	} else {
		m.authPassInput, cmd = m.authPassInput.Update(msg)
	}
	return m, cmd
}

func (m *newAppModel) updateSummaryStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		m.aborted = true
		return m, tea.Quit
	case "m":
		m.step = stepModules
		return m, nil
	case "s":
		m.requireSplitBuilds = !m.requireSplitBuilds
		return m, nil
	case "n":
		m.step = stepName
		return m, nil
	case "enter":
		if len(m.modules) == 0 {
			m.modules = append([]string{}, m.defaults...)
		}
		m.step = stepRunning
		m.logs.Infof("Scaffolding app '%s'...", m.appName)
		return m, tea.Batch(m.spinner.Tick, m.runCreateCmd())
	}
	return m, nil
}

func (m *newAppModel) runCreateCmd() tea.Cmd {
	name := m.appName
	modules := append([]string{}, m.modules...)
	request := CreateSiteRequest{
		Name: name, Modules: modules, Branch: m.branch, Force: m.force,
		DBLoginPrefix: m.dbLoginPrefix, RequireSplitBuilds: m.requireSplitBuilds,
	}
	ctx := m.ctx
	logs := m.logs
	if containsModule(modules, "auth") && m.authUsername != "" && m.authPassword != "" {
		request.Auth = &AuthCredentials{Username: m.authUsername, Password: m.authPassword}
	}

	root, _ := os.Getwd()
	targetDir := filepath.Join(root, "apps", name)

	return func() tea.Msg {
		logs.Infof("Target directory: %s", targetDir)
		logs.Infof("Selected modules: %s", strings.Join(modules, ", "))

		if containsModule(modules, "auth") {
			if request.Auth != nil {
				logs.Infof("Using provided CouchDB admin user '%s'", request.Auth.Username)
			} else {
				logs.Warnf("Auth module selected; CouchDB credentials will be requested during setup.")
			}
		}

		logs.Infof("Cloning starter repository...")
		err := m.operation(ctx, request, logs)
		if err != nil {
			return newAppResultMsg{err: err}
		}
		// Only the matching Content starter opts into the picker. Explicit
		// --homepage choices have already been applied by the site job.
		if containsModule(modules, "content") {
			if setup := homepage.Inspect(targetDir); setup != nil && setup.Template == homepage.Pending {
				return newAppResultMsg{pendingAt: targetDir}
			}
		}
		return newAppResultMsg{}
	}
}

func (m *newAppModel) updateHomepageStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	options := homepage.Options()
	switch msg.String() {
	case "ctrl+c", "q", "esc":
		// Scaffolding succeeded. A later Workbench session can finish setup.
		return m, tea.Quit
	case "up", "k":
		m.homepageIndex = (m.homepageIndex + len(options) - 1) % len(options)
	case "down", "j":
		m.homepageIndex = (m.homepageIndex + 1) % len(options)
	case "enter":
		option := options[m.homepageIndex]
		if err := homepage.Choose(m.homepageDir, option.ID); err != nil {
			m.homepageError = err.Error()
			return m, nil
		}
		m.logs.Successf("Starting point saved: %s", option.Name)
		m.step = stepDone
	}
	return m, nil
}

func (m *newAppModel) enterAuthStep() {
	if m.authUsername != "" {
		m.authUserInput.SetValue(m.authUsername)
	} else {
		m.authUserInput.SetValue("")
	}
	if m.authPassword != "" {
		m.authPassInput.SetValue(m.authPassword)
	} else {
		m.authPassInput.SetValue("")
	}
	m.authField = 0
	m.focusAuthField()
	m.authError = ""
	m.step = stepAuth
}

func (m *newAppModel) focusAuthField() {
	m.authUserInput.Blur()
	m.authPassInput.Blur()
	if m.authField == 0 {
		m.authUserInput.Focus()
	} else {
		m.authPassInput.Focus()
	}
}

func (m *newAppModel) focusNameField() {
	m.nameInput.Blur()
	m.prefixInput.Blur()
	if m.nameField == 0 {
		m.nameInput.Focus()
	} else {
		m.prefixInput.Focus()
	}
}

func (m *newAppModel) View() string {
	switch m.step {
	case stepName:
		return m.viewNameStep()
	case stepModules:
		return m.viewModuleStep()
	case stepAuth:
		return m.viewAuthStep()
	case stepSummary:
		return m.viewSummaryStep()
	case stepRunning:
		return m.viewRunningStep()
	case stepHomepage:
		return m.viewHomepageStep()
	case stepDone:
		return m.viewDoneStep()
	case stepError:
		return m.viewErrorStep()
	default:
		return ""
	}
}

func (m *newAppModel) viewNameStep() string {
	errorLines := []string{}
	if m.nameError != "" {
		errorLines = append(errorLines, ui.LogError.Render(m.nameError))
	}
	if m.prefixError != "" {
		errorLines = append(errorLines, ui.LogError.Render(m.prefixError))
	}

	lines := []string{
		ui.Title.Render("Name your application"),
		ui.Subtitle.Render("Choose the app name and its two-letter database login prefix."),
		"",
		ui.Content.Render("App name : " + m.nameInput.View()),
		ui.Content.Render("Database : " + m.prefixInput.View() + "-"),
		"",
	}
	lines = append(lines, errorLines...)
	content := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return ui.Content.Render(content)
}

func (m *newAppModel) viewModuleStep() string {
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		ui.Title.Render("Select layers"),
		ui.Subtitle.Render("Use space to toggle layers. Leave empty to accept defaults."),
		"",
		m.moduleView.ViewList(),
		"",
		ui.Content.Render(renderSummary(m.moduleView.selectedNames())),
	)
	return ui.Content.Render(content)
}

func (m *newAppModel) viewAuthStep() string {
	lines := []string{
		ui.Title.Render("CouchDB admin credentials"),
		ui.Subtitle.Render("These values seed COUCHDB_ADMIN_AUTH and COUCHDB_COOKIE_SECRET."),
		"",
		ui.Content.Render("Username: " + m.authUserInput.View()),
		ui.Content.Render("Password: " + m.authPassInput.View()),
	}
	if m.authError != "" {
		lines = append(lines, "", ui.LogError.Render(m.authError))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m *newAppModel) viewSummaryStep() string {
	modList := m.modules
	if len(modList) == 0 {
		modList = m.defaults
	}
	builds := "Public + private admin when supported"
	if m.requireSplitBuilds {
		builds = "Public + private admin required"
	}
	lines := []string{
		fmt.Sprintf("App Name   : %s", ui.Content.Render(m.appName)),
		fmt.Sprintf("Database   : %s", ui.Content.Render(m.dbLoginPrefix+"-")),
		fmt.Sprintf("Modules    : %s", ui.Content.Render(strings.Join(modList, ", "))),
		fmt.Sprintf("Builds     : %s", builds),
		"             Only build:public belongs on the visitor URL.",
		fmt.Sprintf("Branch     : %s", branchLabel(m.branch)),
		fmt.Sprintf("Force      : %v", m.force),
	}
	if containsModule(modList, "auth") {
		credStatus := "will prompt during scaffolding"
		if m.authUsername != "" {
			credStatus = fmt.Sprintf("username %s", m.authUsername)
		}
		lines = append(lines, fmt.Sprintf("Auth       : %s", credStatus))
	}

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		ui.Title.Render("Review & Confirm"),
		ui.Subtitle.Render("Press Enter to scaffold the app, or navigate back to adjust details."),
		"",
		ui.Content.Render(strings.Join(lines, "\n")),
	)
	return content
}

func (m *newAppModel) viewRunningStep() string {
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		ui.Title.Render("Scaffolding app"),
		ui.Subtitle.Render("Hang tight while we clone the template and write configuration files."),
		"",
		ui.Content.Render(fmt.Sprintf("%s  %s", m.spinner.View(), "Working...")),
	)
	return content
}

func (m *newAppModel) viewHomepageStep() string {
	lines := []string{
		ui.Title.Render("Choose a homepage"),
		ui.Subtitle.Render("On first start, a template creates an editable Home page in an unused database."),
		"",
	}
	for i, option := range homepage.Options() {
		line := "  " + option.Name
		if i == m.homepageIndex {
			line = ui.LogSuccess.Render("› " + option.Name)
		}
		lines = append(lines, line, ui.Subtitle.Render("    "+option.Description))
	}
	if m.homepageError != "" {
		lines = append(lines, ui.LogError.Render(m.homepageError))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m *newAppModel) viewDoneStep() string {
	modList := m.modules
	if len(modList) == 0 {
		modList = m.defaults
	}
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		ui.Title.Render("All set!"),
		ui.Subtitle.Render("Your app has been created with the following layers:"),
		"",
		ui.Content.Render(strings.Join(modList, ", ")),
		"",
		ui.LogSuccess.Render("Press Enter to exit."),
	)
	return content
}

func (m *newAppModel) viewErrorStep() string {
	msg := ui.LogError.Render(fmt.Sprintf("Error: %v", m.err))
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		ui.Title.Render("Something went wrong"),
		ui.Subtitle.Render("Review the log output for details."),
		"",
		msg,
		ui.Hint.Render("Press Enter to exit."),
	)
	return content
}

func branchLabel(branch string) string {
	if strings.TrimSpace(branch) == "" {
		return "default"
	}
	return branch
}

func (m *newAppModel) Hints() []string {
	switch m.step {
	case stepName:
		return []string{"Tab switch field", "Enter to continue", "Ctrl+C to cancel"}
	case stepModules:
		return []string{"↑/↓ move", "Space toggle", "Enter accept", "b back", "Ctrl+C cancel"}
	case stepAuth:
		return []string{"Tab switch field", "Enter next/confirm", "b back", "Ctrl+C cancel"}
	case stepSummary:
		return []string{"Enter confirm", "s require split builds", "m modules", "n rename", "Ctrl+C cancel"}
	case stepHomepage:
		return []string{"↑/↓ move", "Enter choose", "Esc decide in Workbench"}
	case stepRunning:
		return []string{"Ctrl+C abort (best effort)"}
	case stepDone:
		return []string{"Enter to finish"}
	case stepError:
		return []string{"Enter to exit"}
	default:
		return nil
	}
}

func (m *newAppModel) Result() (string, []string, error) {
	if m.aborted && m.err == nil {
		return "", nil, ErrAborted
	}
	if m.err != nil {
		return "", nil, m.err
	}
	mods := m.modules
	if len(mods) == 0 {
		mods = append([]string{}, m.defaults...)
	}
	return m.appName, mods, nil
}

// RunNewTUI runs the interactive Bubble Tea experience for scaffolding a new app.
func RunNewTUI(ctx context.Context, cfg *config.Config, nameHint string, modulesHint string, dbLoginPrefixHint string, branch string, force bool) (string, []string, error) {
	return RunNewTUIWithOperation(ctx, cfg, nameHint, modulesHint, dbLoginPrefixHint, branch, force, false, nil)
}

func RunNewTUIWithOperation(ctx context.Context, cfg *config.Config, nameHint string, modulesHint string, dbLoginPrefixHint string, branch string, force, requireSplitBuilds bool, operation CreateSiteOperation) (string, []string, error) {
	logBuffer := ui.NewLogBuffer(128)

	initialModules := parseModules(modulesHint)
	model := newAppModelWithOperation(ctx, cfg, nameHint, initialModules, dbLoginPrefixHint, branch, force, logBuffer, operation)
	model.requireSplitBuilds = model.requireSplitBuilds || requireSplitBuilds

	root := ui.NewRootModel("Create Nuxt App", "Scaffold a new Nuxt application with CouchFusion layers.", model, logBuffer, nil)
	finalModel, err := ui.Run(root, tea.WithAltScreen())
	if err != nil {
		return "", nil, err
	}

	rootResult, ok := finalModel.(*ui.RootModel)
	if !ok {
		return "", nil, errors.New("unexpected root model result")
	}

	child, ok := rootResult.Child.(*newAppModel)
	if !ok {
		return "", nil, errors.New("unexpected child model result")
	}

	return child.Result()
}

func containsModule(mods []string, target string) bool {
	for _, m := range mods {
		if m == target {
			return true
		}
	}
	return false
}
