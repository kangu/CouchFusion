package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nuxt-apps/couchfusion/internal/agent/baseline"
	"github.com/nuxt-apps/couchfusion/internal/agent/claude"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
)

func TestProviderChangeAfterRecoveryCannotRedirectAPrompt(t *testing.T) {
	manager, repo, client, _, _ := newTestManager(t, Options{})
	req := testCreateRequest("w", "site")
	if err := json.Unmarshal([]byte(`{"expectedProvider":"claude"}`), &req); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(t.Context(), req); err == nil || client.called("thread/start") || repo.count() != 0 {
		t.Fatal("sent a Claude request to Codex")
	}
}

func TestCodexReconnectResumesBeforeFollowUp(t *testing.T) {
	var generation uint64 = 1
	manager, repo, client, events, _ := newTestManager(t, Options{RuntimeGeneration: func() uint64 { return generation }})
	first := createTestConversation(t, manager, "w", "site")
	thread := repo.document(first.ID).CodexThreadID
	completeTurn(events, thread, first.ActiveTurn.ID, "completed")
	waitForStatus(t, manager, first.ID, model.ConversationReady)
	generation++
	if _, err := manager.StartTurn(t.Context(), first.ID, TurnRequest{Prompt: "Revise after reconnect"}); err != nil {
		t.Fatal(err)
	}
	if !client.called("thread/resume") || client.lastTurnThread() != thread {
		t.Fatal("sent a follow-up to a disconnected thread")
	}
}

func TestClaudeDraftUsesConversationReviewAndRegistry(t *testing.T) {
	site := t.TempDir()
	provider := "claude"
	generated := 0
	hook := &fakeCompletionHook{complete: func(_ context.Context, req CompletionRequest) model.RegistryResult {
		if len(req.ChangedFiles) != 1 || req.SiteRoot != site {
			t.Errorf("unexpected registry request: %#v", req)
		}
		return model.RegistryResult{State: model.RegistrySucceeded, GeneratedComponentID: "test-banner"}
	}}
	manager, repo, codex, _, _ := newTestManager(t, Options{
		Provider: func() string { return provider },
		ClaudeDraft: func(ctx context.Context, root string, prior claude.Component, instruction string) (claude.Proposal, error) {
			if root != site || instruction == "" || (generated == 1 && prior.Name != "TestBanner") {
				t.Error("wrong generation inputs")
			}
			generated++
			return claude.Proposal{Name: "TestBanner", Source: "<template><p>Reviewable result</p></template>"}, nil
		},
		Compare: func(context.Context, string, baseline.Snapshot) ([]model.ChangedFile, error) {
			return []model.ChangedFile{{Kind: model.ChangeAdded, Path: "app/components/content/TestBanner.vue"}}, nil
		}, Completion: hook,
	})
	request := testCreateRequest("w", "site")
	request.AppsRoot, request.SiteRoot = filepath.Dir(site), site
	created, err := manager.Create(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForStatus(t, manager, created.ID, model.ConversationWaiting)
	if !manager.Busy() {
		t.Fatal("provider can change with a pending approval")
	}
	interaction := waiting.PendingInteraction
	if waiting.Provider != "claude" || interaction == nil || interaction.Action != model.ApprovalFileChange || !strings.Contains(interaction.ProposedSource, "Reviewable result") {
		t.Fatalf("missing proposal: %#v", waiting)
	}
	if codex.called("thread/start") || codex.called("turn/start") {
		t.Fatal("Claude request was routed to Codex")
	}
	raw, _ := json.Marshal(repo.document(created.ID))
	if strings.Contains(string(raw), "Reviewable result") {
		t.Fatal("stored unapproved source")
	}
	path := filepath.Join(site, "app", "components", "content", "TestBanner.vue")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote before review")
	}
	if err := manager.ResolveApproval(t.Context(), created.ID, interaction.RequestID, ApprovalApproveOnce); err != nil {
		t.Fatal(err)
	}
	ready := waitForStatus(t, manager, created.ID, model.ConversationReady)
	if ready.GeneratedComponentID != "test-banner" || hook.calls != 1 || ready.PendingInteraction != nil || !ready.BindingValid {
		t.Fatalf("completion: %#v", ready)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "Reviewable result") {
		t.Fatal("approved edit missing")
	}
	if _, err := manager.StartTurn(t.Context(), created.ID, TurnRequest{Prompt: "Revise the copy"}); err != nil {
		t.Fatal(err)
	}
	second := waitForStatus(t, manager, created.ID, model.ConversationWaiting)
	if err := manager.ResolveApproval(t.Context(), created.ID, second.PendingInteraction.RequestID, ApprovalDecline); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, manager, created.ID, model.ConversationReady)
	if manager.Busy() {
		t.Fatal("declining the proposal left the coding tool busy")
	}
	if hook.calls != 1 {
		t.Fatal("decline ran registry")
	}
	provider = "codex"
	if _, err := manager.Create(t.Context(), request); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("replayed a request across providers: %v", err)
	}
	listed, err := manager.ListSite(t.Context(), request.WorkspaceID, request.SiteID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("Claude conversation offered to Codex: %#v, %v", listed, err)
	}
	if _, err := manager.StartTurn(t.Context(), created.ID, TurnRequest{Prompt: "Keep the thread"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cross-provider followup accepted: %v", err)
	}
	if codex.called("turn/start") {
		t.Fatal("sent Claude context to Codex")
	}
	provider = "off"
	if _, err := manager.Create(t.Context(), request); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("replayed a request after disconnect: %v", err)
	}
	request.IdempotencyKey = "other"
	if _, err := manager.Create(t.Context(), request); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("disabled provider created a thread: %v", err)
	}
	provider = "claude"
	listed, err = manager.ListSite(t.Context(), request.WorkspaceID, request.SiteID)
	if err != nil || len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("switching back lost the Claude conversation: %#v, %v", listed, err)
	}
}

func TestClaudeCancellationStopsWorkAndReleasesWorkspace(t *testing.T) {
	cancelled := make(chan struct{})
	manager, _, client, _, _ := newTestManager(t, Options{Provider: func() string { return "claude" }, ClaudeDraft: func(ctx context.Context, _ string, _ claude.Component, _ string) (claude.Proposal, error) {
		<-ctx.Done()
		close(cancelled)
		return claude.Proposal{}, ctx.Err()
	}})
	created := createTestConversation(t, manager, "workspace", "site")
	if err := manager.Interrupt(t.Context(), created.ID); err != nil {
		t.Fatal(err)
	}
	ready := waitForStatus(t, manager, created.ID, model.ConversationReady)
	if ready.LastTurn == nil || ready.LastTurn.Status != model.TurnInterrupted || client.called("turn/interrupt") {
		t.Fatal("cancel was not handled by the active provider")
	}
	<-cancelled
	release, err := manager.options.Leases.Acquire("workspace", "next", "test")
	if err != nil {
		t.Fatal(err)
	}
	release()
}
