package conversations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/agent/claude"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/agent/store"
)

// Simulate an app-server connection whose transport dies without a final
// turn/completed event, and a live server that rejects an interrupt once.
type runtimeClient struct {
	*fakeClient
	done   chan struct{}
	reject bool
}

func (c *runtimeClient) Done() <-chan struct{} { return c.done }
func (c *runtimeClient) Call(ctx context.Context, method string, params, result any) error {
	if method == "turn/interrupt" && c.reject {
		return errors.New("temporary rejection")
	}
	return c.fakeClient.Call(ctx, method, params, result)
}

func TestRuntimeDisconnectDuringApproval(t *testing.T) {
	manager, _, client, _, requests := newTestManager(t, Options{})
	runtime := &runtimeClient{fakeClient: client, done: make(chan struct{})}
	manager.options.Client = func(context.Context) (RPCClient, error) { return runtime, nil }
	first := createTestConversation(t, manager, "workspace", "site")
	sendCommandApproval(requests, "101", client.lastTurnThread(), first.ActiveTurn.ID, "bun run test")
	pending := waitForInteraction(t, manager, first.ID, model.InteractionApproval)
	close(runtime.done)
	stopped := waitForStatus(t, manager, first.ID, model.ConversationInterrupted)
	if stopped.PendingInteraction != nil || stopped.ActiveTurn != nil || stopped.LastTurn == nil || stopped.LastTurn.Status != model.TurnInterrupted {
		t.Fatalf("stale turn: %+v", stopped)
	}
	if err := manager.ResolveApproval(t.Context(), first.ID, pending.RequestID, ApprovalApproveOnce); err == nil || client.responseCount() != 0 {
		t.Fatal("approved dead request")
	}
	if manager.Busy() {
		t.Fatal("retained lease after confirmed exit")
	}
}

func TestRuntimeReplacementCannotReceiveOldRPC(t *testing.T) {
	var generation atomic.Uint64
	manager, _, client, _, requests := newTestManager(t, Options{RuntimeGeneration: generation.Load})
	first := createTestConversation(t, manager, "workspace", "site")
	sendCommandApproval(requests, "102", client.lastTurnThread(), first.ActiveTurn.ID, "bun run test")
	pending := waitForInteraction(t, manager, first.ID, model.InteractionApproval)
	replacement := newFakeClient()
	manager.options.Client = replacement.provider
	generation.Add(1)
	if err := manager.ResolveApproval(t.Context(), first.ID, pending.RequestID, ApprovalApproveOnce); err == nil || client.responseCount() != 0 || replacement.responseCount() != 0 {
		t.Fatal("approved a stale RPC after restart")
	}
	if manager.Busy() {
		t.Fatal("lease survived an app-server generation change")
	}
}

func TestRuntimeLiveInterruptCanRetryAfterSignOut(t *testing.T) {
	manager, _, client, events, requests := newTestManager(t, Options{})
	runtime := &runtimeClient{fakeClient: client, done: make(chan struct{}), reject: true}
	manager.options.Client = func(context.Context) (RPCClient, error) { return runtime, nil }
	first := createTestConversation(t, manager, "workspace", "site")
	sendCommandApproval(requests, "103", client.lastTurnThread(), first.ActiveTurn.ID, "bun run test")
	pending := waitForInteraction(t, manager, first.ID, model.InteractionApproval)
	manager.options.Client = func(context.Context) (RPCClient, error) { return nil, ErrUnavailable }
	if manager.Interrupt(t.Context(), first.ID) == nil {
		t.Fatal("ignored failed interrupt")
	}
	still, err := manager.Get(t.Context(), first.ID)
	if err != nil || still.Status != model.ConversationWaiting || still.PendingInteraction == nil || still.PendingInteraction.RequestID != pending.RequestID || !manager.Busy() {
		t.Fatal("live failure lost pending approval or disabled retry")
	}
	runtime.reject = false
	if err := manager.Interrupt(t.Context(), first.ID); err != nil || !client.called("turn/interrupt") {
		t.Fatalf("could not stop through the original client: %v", err)
	}
	completeTurn(events, client.lastTurnThread(), first.ActiveTurn.ID, "interrupted")
	waitForStatus(t, manager, first.ID, model.ConversationReady)
}

func TestRecoveryOnlyTouchesAbandonedTurnsForCurrentSite(t *testing.T) {
	manager, repo, _, _, _ := newTestManager(t, Options{})
	live := createTestConversation(t, manager, "workspace", "site")
	current := repo.document(live.ID)
	unrelated := current
	unrelated.ConversationID = "unrelated"
	unrelated.SiteID = "other"
	repo.seed(unrelated)
	req := testCreateRequest("workspace", "site")
	if err := manager.Recover(t.Context(), []RecoveryBinding{{WorkspaceID: req.WorkspaceID, SiteID: req.SiteID, AppsRoot: req.AppsRoot, SiteRoot: req.SiteRoot}}); err != nil {
		t.Fatal(err)
	}
	if repo.document(live.ID).Status != store.StatusActive || repo.document(unrelated.ConversationID).Status != store.StatusActive {
		t.Fatal("interrupted a live or unrelated turn")
	}
}

func TestLauncherOwnershipCoversRecoveryAndEndsWhenAllSitesAreIdle(t *testing.T) {
	dir := t.TempDir()
	manager, repo, client, events, _ := newTestManager(t, Options{})
	manager.options.RuntimeDir = dir
	other := NewManager(Options{RuntimeDir: dir, Repository: repo, Client: client.provider})
	t.Cleanup(func() { _ = other.Shutdown(context.Background()) })
	first := createTestConversation(t, manager, "first", "shop")
	second := createTestConversation(t, manager, "second", "store")
	binding := testCreateRequest("first", "shop")
	bindings := []RecoveryBinding{{WorkspaceID: binding.WorkspaceID, SiteID: binding.SiteID, AppsRoot: binding.AppsRoot, SiteRoot: binding.SiteRoot}}
	if err := other.Recover(t.Context(), bindings); !errors.Is(err, ErrRuntimeBusy) {
		t.Fatalf("parallel recovery: %v", err)
	}
	completeTurn(events, repo.document(first.ID).CodexThreadID, first.ActiveTurn.ID, "completed")
	waitForStatus(t, manager, first.ID, model.ConversationReady)
	if _, err := other.AcquireRuntime(); !errors.Is(err, ErrRuntimeBusy) {
		t.Fatalf("lost ownership while a second site is running: %v", err)
	}
	completeTurn(events, repo.document(second.ID).CodexThreadID, second.ActiveTurn.ID, "completed")
	waitForStatus(t, manager, second.ID, model.ConversationReady)
	// A terminal notification can precede release by a few instructions.
	state, _ := manager.state(second.ID)
	state.opMu.Lock()
	state.opMu.Unlock()
	if err := other.Recover(t.Context(), bindings); err != nil {
		t.Fatal(err)
	}
	if repo.document(first.ID).Status != store.StatusReady {
		t.Fatal("overwrote completed turn")
	}
}

type completionFailure struct {
	*fakeRepository
	failAt store.Status
}

func (r completionFailure) Update(ctx context.Context, document store.Document) (store.Document, error) {
	if document.Status == r.failAt {
		return store.Document{}, store.ErrConflict
	}
	return r.fakeRepository.Update(ctx, document)
}

func TestClaudeApprovalChecksRevisionAndReportsPersistenceFailure(t *testing.T) {
	for _, status := range []store.Status{"stale", "completed", "rebuilding_registry", "ready"} {
		stale := status == "stale"
		site := t.TempDir()
		manager, repo, _, _, _ := newTestManager(t, Options{Provider: func() string { return model.ProviderClaude },
			ClaudeDraft: func(context.Context, string, claude.Component, string) (claude.Proposal, error) {
				return claude.Proposal{Name: "SafeCard", Source: "<template><p>Safe card</p></template>"}, nil
			}})
		manager.options.Repository = completionFailure{repo, status}
		req := testCreateRequest("w", "site")
		req.AppsRoot, req.SiteRoot = filepath.Dir(site), site
		started, err := manager.Create(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		// The conflicting write must happen after the original waiting
		// revision was committed, not between staging and persisting it.
		waitForStatus(t, manager, started.ID, model.ConversationWaiting)
		pending := waitForInteraction(t, manager, started.ID, model.InteractionApproval)
		if stale {
			other := repo.document(started.ID)
			other.Status = store.StatusInterrupted
			if _, err := repo.Update(t.Context(), other); err != nil {
				t.Fatal(err)
			}
		}
		err = manager.ResolveApproval(t.Context(), started.ID, pending.RequestID, ApprovalApproveOnce)
		state, _ := manager.Get(t.Context(), started.ID)
		_, statErr := os.Stat(filepath.Join(site, "app/components/content/SafeCard.vue"))
		if stale {
			if !os.IsNotExist(statErr) || err == nil {
				t.Error("applied stale proposal")
			}
			if repo.document(started.ID).Status != store.StatusInterrupted {
				t.Error("overwrote a newer record")
			}
		} else if statErr != nil || state.Registry.State != model.RegistryFailed || !strings.Contains(state.Registry.Problem, "record") {
			t.Errorf("post-write persistence failure at %s was silent", status)
		}
		if manager.Busy() || state.ActiveTurn != nil || state.PendingInteraction != nil || !state.ReadOnly {
			t.Error("unsafe state after storage failure")
		}
	}
}
