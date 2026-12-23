package conversations

import (
	"context"
	"errors"

	"github.com/nuxt-apps/couchfusion/internal/agent/claude"
	"github.com/nuxt-apps/couchfusion/internal/agent/model"
)

func (m *Manager) supportsProvider(provider string) bool {
	return provider == model.ProviderCodex || (provider == model.ProviderClaude && m.options.ClaudeDraft != nil)
}

// Draft operations run under the same per-conversation operation lock and
// workspace lease as Codex turns. The CLI has no direct access to the site.
func (m *Manager) startDraft(ctx context.Context, state *conversationState, instruction string) error {
	turnID := opaqueID()
	state.mu.Lock()
	m.clearEphemeralLocked(state)
	state.conversation.ActiveTurn = &model.ConversationTurn{ID: turnID, Status: model.TurnActive, StartedAt: m.options.Now()}
	siteRoot := state.siteRoot
	prior := claude.Component{Name: state.document.ClaudeComponent, Digest: state.document.ClaudeDigest}
	state.mu.Unlock()
	if err := m.transition(ctx, state, model.ConversationActive, model.EventTurnStarted, nil); err != nil {
		m.clearActiveTurn(state)
		return err
	}
	work, cancel := context.WithCancel(m.ctx)
	state.cancelDraft = cancel
	m.draftMessage(state, "userMessage", instruction)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		proposal, err := m.options.ClaudeDraft(work, siteRoot, prior, instruction)
		state.opMu.Lock()
		defer state.opMu.Unlock()
		if work.Err() != nil {
			return
		}
		if err != nil {
			m.endDraft(state, model.TurnFailed, draftError(err))
			return
		}
		id := opaqueID()
		state.mu.Lock()
		state.pending = &pendingRequest{publicID: id, turnID: turnID, proposal: &proposal, action: model.ApprovalFileChange}
		state.conversation.PendingInteraction = &model.Interaction{
			RequestID: id, Kind: model.InteractionApproval, Action: model.ApprovalFileChange,
			Summary:       "Review the proposed Vue component before writing it to this site.",
			AffectedPaths: []string{proposal.Path()}, ProposedSource: proposal.Source,
		}
		state.mu.Unlock()
		if err := m.transition(m.ctx, state, model.ConversationWaiting, model.EventInteractionRequested, nil); err != nil {
			m.endDraft(state, model.TurnFailed, "Could not record the proposal. No files were written.")
		}
	}()
	return nil
}

func (m *Manager) resolveDraft(state *conversationState, pending *pendingRequest, decision ApprovalDecision) error {
	if decision == ApprovalDecline || decision == ApprovalCancel {
		m.endDraft(state, model.TurnInterrupted, "Draft declined. No files were written.")
		return nil
	}
	if decision != ApprovalApproveOnce {
		return ErrInvalidInteraction
	}
	if m.ctx.Err() != nil || m.options.Provider() != model.ProviderClaude {
		m.endDraft(state, model.TurnInterrupted, "The coding tool changed. No files were written.")
		return ErrUnavailable
	}
	if err := m.checkRevision(m.ctx, state); err != nil {
		state.cancelDraft()
		state.cancelDraft = nil
		m.recordFailure(state, "The approval record changed or is unavailable. No files were written. Reload this site.")
		m.releaseStateLease(state)
		return err
	}
	state.mu.RLock()
	siteRoot := state.siteRoot
	prior := claude.Component{Name: state.document.ClaudeComponent, Digest: state.document.ClaudeDigest}
	state.mu.RUnlock()
	result, err := pending.proposal.Apply(siteRoot, prior)
	if err != nil {
		m.endDraft(state, model.TurnFailed, draftError(err))
		return nil
	}
	state.mu.Lock()
	state.document.ClaudeComponent, state.document.ClaudeDigest = result.Name, result.Digest
	state.mu.Unlock()
	m.endDraft(state, model.TurnCompleted, "Saved "+pending.proposal.Path()+".")
	return nil
}

func (m *Manager) draftMessage(state *conversationState, kind, text string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	item := model.ConversationItem{ID: opaqueID(), TurnID: state.conversation.ActiveTurn.ID, Type: kind, Text: text, Status: "completed"}
	state.conversation.Items = append(state.conversation.Items, item)
	m.publishLocked(state, model.Event{Type: model.EventItemCompleted, Item: &item, TurnID: item.TurnID})
}

func (m *Manager) endDraft(state *conversationState, status model.TurnStatus, message string) {
	defer m.releaseStateLease(state)
	state.cancelDraft()
	state.cancelDraft = nil
	state.mu.Lock()
	m.clearEphemeralLocked(state)
	state.mu.Unlock()
	m.draftMessage(state, "agentMessage", message)
	if status == model.TurnCompleted {
		m.completeSuccessfulTurn(state)
		return
	}
	m.setLastTurn(state, status)
	m.clearActiveTurn(state)
	_ = m.transition(m.ctx, state, model.ConversationReady, model.EventTurnCompleted, nil)
}

func draftError(err error) string {
	if errors.Is(err, claude.ErrChanged) {
		return claude.ErrChanged.Error()
	}
	return claude.ErrGeneration.Error()
}
