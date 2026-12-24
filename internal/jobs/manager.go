package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/activity"
	"github.com/nuxt-apps/couchfusion/internal/logging"
	"github.com/nuxt-apps/couchfusion/internal/mutationlease"
)

var (
	ErrNotFound          = errors.New("job was not found")
	ErrShuttingDown      = errors.New("job manager is shutting down")
	ErrSecretForbidden   = errors.New("job secret belongs to another session")
	ErrSecretUnavailable = errors.New("job secret is unavailable")
)

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Stopping  Status = "stopping"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

type Event struct {
	ID     uint64    `json:"id"`
	Time   time.Time `json:"time"`
	Level  string    `json:"level,omitempty"`
	Stream string    `json:"stream,omitempty"`
	Code   string    `json:"code"`
	Text   string    `json:"text"`
	// Percent measures the current operation only. Zero means no measurement yet.
	Percent int `json:"percent,omitempty"`
}

type SafeError struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Fields  json.RawMessage `json:"fields,omitempty"`
}

type Snapshot struct {
	ID          string     `json:"id"`
	Type        string     `json:"type"`
	WorkspaceID string     `json:"workspaceId,omitempty"`
	SiteID      string     `json:"siteId,omitempty"`
	LayerID     string     `json:"layerId,omitempty"`
	TaskID      string     `json:"taskId,omitempty"`
	Status      Status     `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	StartedAt   time.Time  `json:"startedAt,omitzero"`
	CompletedAt time.Time  `json:"completedAt,omitzero"`
	Events      []Event    `json:"events"`
	Error       *SafeError `json:"error,omitempty"`
	// Each managed operation owns its result schema, including saved AI proposals.
	Result json.RawMessage `json:"result,omitempty"`
}

type Reporter interface {
	Event(level, code, text string)
	Progress(code, text string, percent int)
	Secret(value string)
}

type Request struct {
	Type        string
	WorkspaceID string
	// System jobs may need an exclusive resource without a workspace.
	SystemScope string
	SiteID      string
	LayerID     string
	TaskID      string
	SessionID   string
	Run         func(context.Context, Reporter) error
}

type Options struct {
	MaxEvents  int
	MaxJobs    int
	SecretKeys []string
	Now        func() time.Time
	NewID      func() (string, error)
	Leases     *mutationlease.Manager
}

type ConflictError struct {
	WorkspaceID string
	ActiveJobID string
}

func (e ConflictError) Error() string {
	return fmt.Sprintf("workspace %q already has active job %q", e.WorkspaceID, e.ActiveJobID)
}

type Manager struct {
	mu           sync.Mutex
	jobs         map[string]*job
	order        []string
	leases       *mutationlease.Manager
	options      Options
	redactor     logging.Redactor
	rootContext  context.Context
	rootCancel   context.CancelFunc
	shuttingDown bool
	wg           sync.WaitGroup
}

type job struct {
	snapshot       Snapshot
	cancel         context.CancelFunc
	nextEventID    uint64
	subscribers    map[uint64]chan Event
	nextSubscriber uint64
	secret         string
	sessionID      string
	secretConsumed bool
	releaseLease   func()
}

type jobReporter struct {
	manager *Manager
	jobID   string
}

func NewManager(options Options) *Manager {
	if options.MaxEvents <= 0 {
		options.MaxEvents = 200
	}
	if options.MaxJobs <= 0 {
		options.MaxJobs = 100
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	if options.NewID == nil {
		options.NewID = randomID
	}
	if options.Leases == nil {
		options.Leases = mutationlease.NewManager()
	}
	rootContext, rootCancel := context.WithCancel(context.Background())
	return &Manager{
		jobs:        map[string]*job{},
		leases:      options.Leases,
		options:     options,
		redactor:    logging.NewRedactor(options.SecretKeys),
		rootContext: rootContext,
		rootCancel:  rootCancel,
	}
}

func (m *Manager) CountActivity(workspaceID, root string, window *activity.Window) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.jobs {
		s := &job.snapshot
		// Initialization takes its lease on the root before registration assigns an ID.
		if s.WorkspaceID != workspaceID && !(s.Type == "workspace.initialize" && s.WorkspaceID == root) {
			continue
		}
		for _, event := range s.Events {
			window.Record(event.Time)
		}
	}
}

func (m *Manager) Start(request Request) (Snapshot, error) {
	if request.Run == nil {
		return Snapshot{}, errors.New("job run function is required")
	}
	if strings.TrimSpace(request.Type) == "" {
		return Snapshot{}, errors.New("job type is required")
	}

	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		return Snapshot{}, ErrShuttingDown
	}
	m.pruneCompletedLocked()
	id, err := m.options.NewID()
	if err != nil {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("create job id: %w", err)
	}
	if _, exists := m.jobs[id]; exists {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("create job id: duplicate id %q", id)
	}
	scope := request.WorkspaceID
	if scope == "" && request.SystemScope != "" {
		scope = "system:" + request.SystemScope
	}
	releaseLease, err := m.leases.Acquire(scope, id, "job")
	if err != nil {
		m.mu.Unlock()
		var conflict mutationlease.ConflictError
		if errors.As(err, &conflict) {
			return Snapshot{}, ConflictError{WorkspaceID: request.WorkspaceID, ActiveJobID: conflict.ActiveOwnerID}
		}
		return Snapshot{}, err
	}
	ctx, cancel := context.WithCancel(m.rootContext)
	created := m.options.Now()
	state := &job{
		snapshot: Snapshot{
			ID:          id,
			Type:        request.Type,
			WorkspaceID: request.WorkspaceID,
			SiteID:      request.SiteID,
			LayerID:     request.LayerID,
			TaskID:      request.TaskID,
			Status:      Queued,
			CreatedAt:   created,
			Events:      []Event{},
		},
		cancel:       cancel,
		subscribers:  map[uint64]chan Event{},
		sessionID:    request.SessionID,
		releaseLease: releaseLease,
	}
	m.jobs[id] = state
	m.order = append(m.order, id)
	snapshot := cloneSnapshot(state.snapshot)
	m.wg.Add(1)
	m.mu.Unlock()

	go m.execute(ctx, id, request.Run)
	return snapshot, nil
}

// ForSession recovers the launcher's bounded history, newest first. A reload
// must never turn an empty cookie, CLI run or other session into a match.
func (m *Manager) ForSession(sessionID string) []Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []Snapshot{}
	if sessionID == "" {
		return result
	}
	for i := len(m.order) - 1; i >= 0; i-- {
		state := m.jobs[m.order[i]]
		if state.sessionID == sessionID {
			result = append(result, cloneSnapshot(state.snapshot))
		}
	}
	return result
}

func (m *Manager) Get(id string) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, exists := m.jobs[id]
	if !exists {
		return Snapshot{}, ErrNotFound
	}
	return cloneSnapshot(state.snapshot), nil
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	state, exists := m.jobs[id]
	if !exists {
		m.mu.Unlock()
		return ErrNotFound
	}
	if terminal(state.snapshot.Status) || state.snapshot.Status == Stopping {
		m.mu.Unlock()
		return nil
	}
	state.snapshot.Status = Stopping
	m.addEventLocked(state, "info", "job.stopping", "Cancellation requested")
	cancel := state.cancel
	m.mu.Unlock()
	cancel()
	return nil
}

func (m *Manager) Subscribe(id string, afterEventID uint64) (<-chan Event, func(), error) {
	m.mu.Lock()
	state, exists := m.jobs[id]
	if !exists {
		m.mu.Unlock()
		return nil, nil, ErrNotFound
	}
	capacity := m.options.MaxEvents + 4
	if capacity < 16 {
		capacity = 16
	}
	stream := make(chan Event, capacity)
	for _, event := range state.snapshot.Events {
		if event.ID > afterEventID {
			stream <- event
		}
	}
	if terminal(state.snapshot.Status) {
		close(stream)
		m.mu.Unlock()
		return stream, func() {}, nil
	}
	state.nextSubscriber++
	subscriberID := state.nextSubscriber
	state.subscribers[subscriberID] = stream
	m.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			state, exists := m.jobs[id]
			if !exists {
				return
			}
			if subscriber, exists := state.subscribers[subscriberID]; exists {
				delete(state.subscribers, subscriberID)
				close(subscriber)
			}
		})
	}
	return stream, unsubscribe, nil
}

func (m *Manager) ConsumeSecret(id, sessionID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, exists := m.jobs[id]
	if !exists {
		return "", ErrNotFound
	}
	if state.sessionID == "" || state.sessionID != sessionID {
		return "", ErrSecretForbidden
	}
	if state.snapshot.Status != Succeeded || state.secret == "" || state.secretConsumed {
		return "", ErrSecretUnavailable
	}
	secret := state.secret
	state.secret = ""
	state.secretConsumed = true
	return secret, nil
}

func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	if !m.shuttingDown {
		m.shuttingDown = true
		m.rootCancel()
	}
	cancels := make([]context.CancelFunc, 0, len(m.jobs))
	for _, state := range m.jobs {
		if !terminal(state.snapshot.Status) {
			cancels = append(cancels, state.cancel)
		}
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		m.mu.Lock()
		for _, state := range m.jobs {
			state.secret = ""
			state.secretConsumed = true
		}
		m.mu.Unlock()
		return nil
	}
}

func (m *Manager) execute(ctx context.Context, id string, run func(context.Context, Reporter) error) {
	defer m.wg.Done()
	var runErr error
	panicked := false
	defer func() {
		if recover() != nil {
			panicked = true
		}
		m.finish(id, ctx.Err(), runErr, panicked)
	}()

	m.mu.Lock()
	state, exists := m.jobs[id]
	if !exists {
		m.mu.Unlock()
		return
	}
	if state.snapshot.Status == Stopping || ctx.Err() != nil {
		state.cancel()
		m.mu.Unlock()
		return
	}
	state.snapshot.Status = Running
	state.snapshot.StartedAt = m.options.Now()
	m.addEventLocked(state, "info", "job.started", "Job started")
	m.mu.Unlock()

	runErr = run(ctx, jobReporter{manager: m, jobID: id})
}

func (m *Manager) finish(id string, contextErr, runErr error, panicked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, exists := m.jobs[id]
	if !exists {
		return
	}
	switch {
	case contextErr != nil:
		state.snapshot.Status = Cancelled
		state.snapshot.Error = &SafeError{Code: "cancelled", Message: "Job was cancelled"}
		m.addEventLocked(state, "warn", "job.cancelled", "Job cancelled")
		state.secret = ""
		state.secretConsumed = true
	case panicked:
		state.snapshot.Status = Failed
		state.snapshot.Error = &SafeError{Code: "internal", Message: "Job failed unexpectedly"}
		m.addEventLocked(state, "error", "job.failed", "Job failed unexpectedly")
		state.secret = ""
		state.secretConsumed = true
	case runErr != nil:
		message := m.redactor.Text(runErr.Error())
		state.snapshot.Status = Failed
		state.snapshot.Error = &SafeError{Code: "job_failed", Message: message}
		m.addEventLocked(state, "error", "job.failed", message)
		state.secret = ""
		state.secretConsumed = true
	default:
		state.snapshot.Status = Succeeded
		m.addEventLocked(state, "success", "job.succeeded", "Job completed")
	}
	state.snapshot.CompletedAt = m.options.Now()
	if state.releaseLease != nil {
		state.releaseLease()
		state.releaseLease = nil
	}
	for subscriberID, subscriber := range state.subscribers {
		close(subscriber)
		delete(state.subscribers, subscriberID)
	}
}

func (r jobReporter) Event(level, code, text string) {
	r.report(Event{Level: level, Code: code, Text: text})
}

func (r jobReporter) Progress(code, text string, percent int) {
	if percent < 0 || percent > 100 {
		percent = 0
	}
	r.report(Event{Level: "info", Code: code, Text: text, Percent: percent})
}

func (r jobReporter) report(event Event) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	state, exists := r.manager.jobs[r.jobID]
	if !exists || terminal(state.snapshot.Status) {
		return
	}
	r.manager.recordEventLocked(state, event)
}

func (r jobReporter) Secret(value string) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	state, exists := r.manager.jobs[r.jobID]
	if !exists || terminal(state.snapshot.Status) || state.sessionID == "" {
		return
	}
	state.secret = value
	state.secretConsumed = false
}

func (m *Manager) addEventLocked(state *job, level, code, text string) {
	m.recordEventLocked(state, Event{Level: level, Code: code, Text: text})
}

func (m *Manager) recordEventLocked(state *job, event Event) {
	state.nextEventID++
	event.ID = state.nextEventID
	event.Time = m.options.Now()
	event.Level = strings.TrimSpace(event.Level)
	event.Code = strings.TrimSpace(event.Code)
	event.Text = m.redactor.Text(event.Text)
	state.snapshot.Events = append(state.snapshot.Events, event)
	if excess := len(state.snapshot.Events) - m.options.MaxEvents; excess > 0 {
		state.snapshot.Events = append([]Event{}, state.snapshot.Events[excess:]...)
	}
	for _, subscriber := range state.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (m *Manager) pruneCompletedLocked() {
	for len(m.jobs) >= m.options.MaxJobs {
		removed := false
		for index, id := range m.order {
			state := m.jobs[id]
			if state == nil || !terminal(state.snapshot.Status) {
				continue
			}
			delete(m.jobs, id)
			m.order = append(m.order[:index], m.order[index+1:]...)
			removed = true
			break
		}
		if !removed {
			return
		}
	}
}

func cloneSnapshot(snapshot Snapshot) Snapshot {
	copy := snapshot
	copy.Result = slices.Clone(snapshot.Result)
	copy.Events = append([]Event{}, snapshot.Events...)
	if snapshot.Error != nil {
		errorCopy := *snapshot.Error
		errorCopy.Fields = slices.Clone(snapshot.Error.Fields)
		copy.Error = &errorCopy
	}
	return copy
}

func terminal(status Status) bool {
	return status == Succeeded || status == Failed || status == Cancelled
}

func randomID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}
