package conversations

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/agent/model"
	"github.com/nuxt-apps/couchfusion/internal/agent/protocol"
	"github.com/nuxt-apps/couchfusion/internal/agent/store"
	"github.com/nuxt-apps/couchfusion/internal/dirlock"
)

var ErrRuntimeBusy = errors.New("another launcher owns component generation")

// AcquireRuntime coordinates recovery, active turns and provider changes
// across launchers for this account. Concurrent sites within the same
// launcher share one lock. No lock is held while the workbench is idle.
func (m *Manager) AcquireRuntime() (func(), error) {
	m.runtimeMu.Lock()
	defer m.runtimeMu.Unlock()
	if m.ctx.Err() != nil {
		return nil, ErrUnavailable
	}
	if m.runtimeRefs == 0 && m.options.RuntimeDir != "" {
		unlock, err := dirlock.Try(m.options.RuntimeDir)
		if errors.Is(err, dirlock.ErrBusy) {
			return nil, ErrRuntimeBusy
		}
		if err != nil {
			return nil, err
		}
		m.runtimeUnlock = unlock
	}
	m.runtimeRefs++
	return sync.OnceFunc(func() {
		m.runtimeMu.Lock()
		defer m.runtimeMu.Unlock()
		m.runtimeRefs--
		if m.runtimeRefs == 0 && m.runtimeUnlock != nil {
			m.runtimeUnlock()
			m.runtimeUnlock = nil
		}
	}), nil
}

func (m *Manager) acquireTurn(workspaceID, conversationID, provider string) (func(), error) {
	unlock, err := m.AcquireRuntime()
	if err != nil {
		return nil, err
	}
	if provider != m.options.Provider() {
		unlock()
		return nil, ErrProviderChanged
	}
	release, err := m.options.Leases.Acquire(workspaceID, conversationID, "agent_conversation")
	if err != nil {
		unlock()
		return nil, err
	}
	return sync.OnceFunc(func() { release(); unlock() }), nil
}

func (m *Manager) checkRevision(ctx context.Context, state *conversationState) error {
	state.mu.RLock()
	doc := state.document
	state.mu.RUnlock()
	latest, err := m.options.Repository.Get(ctx, doc.ConversationID)
	if err != nil {
		return err
	}
	if latest.Revision != doc.Revision || latest.ReadOnly || latest.Status != doc.Status || latest.SiteRootFingerprint != doc.SiteRootFingerprint {
		return store.ErrConflict
	}
	return nil
}

// These helpers run with state.opMu held. The original connection owns
// both the turn and its RPC request IDs, even if a new login becomes ready.
func (m *Manager) bindClient(state *conversationState, client RPCClient) {
	state.activeClient = client
	stream, ok := client.(interface{ Done() <-chan struct{} })
	if !ok {
		return
	}
	done := stream.Done()
	watch, cancel := context.WithCancel(m.ctx)
	state.stopWatching = cancel
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		select {
		case <-watch.Done():
			return
		case <-done:
		}
		state.opMu.Lock()
		defer state.opMu.Unlock()
		if watch.Err() == nil {
			m.disconnected(state)
		}
	}()
}

func (m *Manager) turnClient(state *conversationState) (RPCClient, error) {
	if state.activeClient == nil {
		return nil, ErrUnavailable
	}
	if state.runtimeGeneration != m.runtimeGeneration() {
		m.disconnected(state)
		return nil, ErrUnavailable
	}
	if stream, ok := state.activeClient.(interface{ Done() <-chan struct{} }); ok {
		select {
		case <-stream.Done():
			m.disconnected(state)
			return nil, ErrUnavailable
		default:
		}
	}
	return state.activeClient, nil
}

func (m *Manager) disconnected(state *conversationState) {
	defer m.releaseStateLease(state)
	m.setLastTurn(state, model.TurnInterrupted)
	m.clearActiveTurn(state)
	state.mu.Lock()
	state.conversation.LastTurn.Summary = "Codex disconnected. Review the site files before trying again."
	state.mu.Unlock()
	if err := m.transition(m.ctx, state, model.ConversationInterrupted, model.EventConversationInterrupted, nil); err != nil {
		m.recordFailure(state, "Codex disconnected and the interruption could not be recorded. Reload this site.")
	}
}

// The server accepted a turn, but its activation could not be stored.
// Retain ownership until the original server confirms completion or exits.
func (m *Manager) stopUnrecordedTurn(state *conversationState, client RPCClient) {
	ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
	defer cancel()
	state.mu.Lock()
	state.conversation.Status = model.ConversationActive
	threadID, turnID := state.codexThreadID, state.codexTurnID
	state.mu.Unlock()
	_ = m.interruptCodex(ctx, state, client, threadID, turnID)
}

func (m *Manager) interruptCodex(ctx context.Context, state *conversationState, client RPCClient, threadID, turnID string) error {
	// A rejected RPC leaves the live turn and any pending approval retryable.
	if err := client.Call(ctx, "turn/interrupt", protocol.TurnInterruptParams{ThreadID: threadID, TurnID: turnID}, nil); err != nil {
		return err
	}
	state.mu.Lock()
	m.clearEphemeralLocked(state)
	state.mu.Unlock()
	return m.transition(m.ctx, state, model.ConversationInterrupting, model.EventConversationInterrupted, nil)
}

// If control storage is stale or unreachable, publish the failure locally.
// Never overwrite a newer revision or present a partial write as a success.
func (m *Manager) recordFailure(state *conversationState, message string) {
	m.clearActiveTurn(state)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.conversation.Status = model.ConversationFailed
	state.conversation.ReadOnly = true
	state.conversation.LastTurn = &model.LastTurn{Status: model.TurnFailed, Summary: message}
	state.conversation.Registry = model.RegistryResult{State: model.RegistryFailed, Problem: message}
	m.publishLocked(state, model.Event{Type: model.EventConversationFailed, Status: model.ConversationFailed})
}
