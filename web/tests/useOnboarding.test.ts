import { describe, expect, it } from 'vitest'
import { builderURL, deriveOnboardingMilestone, shouldAutoOpenOnboarding, needsSystemSettings, validatedDevURL } from '../composables/useOnboarding'
import type { OnboardingState, ProcessSnapshot, SystemHealth } from '../types/api'

const available = { available: true }
const health: SystemHealth = { git: available, bun: available, node: available, couchdb: available, agent: { status: 'ready', available: true } }
const process: ProcessSnapshot = { id: 'p', workspaceId: 'w', siteId: 's', taskId: 'script:dev', status: 'running', startedAt: '', urls: ['http://127.0.0.1:3000/'], events: [] }

function state(value: Partial<OnboardingState> = {}): OnboardingState {
  return { version: 1, status: 'active', ...value }
}

describe('onboarding milestone derivation', () => {
  it('resumes new sites at install, choice or launch without requiring a manual component lesson', () => {
    const site = { state: state({ workspaceId: 'w', siteId: 'shop' }), health, workspaceValid: true, siteValid: true, process: undefined, componentValid: false }
    expect(deriveOnboardingMilestone({ ...site, homepage: 'pending', dependenciesInstalled: false })).toBe(4)
    expect(deriveOnboardingMilestone({ ...site, homepage: 'pending', dependenciesInstalled: true })).toBe(5)
    for (const homepage of ['empty', 'forma']) {
      expect(deriveOnboardingMilestone({ ...site, homepage, dependenciesInstalled: true })).toBe(6)
      expect(deriveOnboardingMilestone({ ...site, homepage, dependenciesInstalled: true, process })).toBe(6)
    }
  })

  it('requires only the selected site runtime', () => {
    const start = { state: state(), process: undefined, workspaceValid: false, siteValid: false, componentValid: false }
    const bunOnly = { ...health, node: { available: false } }
    const nodeOnly = { ...health, bun: { available: false } }
    expect(deriveOnboardingMilestone({ ...start, health: bunOnly })).toBe(2)
    expect(deriveOnboardingMilestone({ ...start, health: nodeOnly, runtime: 'node' })).toBe(2)
    expect(deriveOnboardingMilestone({ ...start, health: bunOnly, runtime: 'node' })).toBe(1)
    expect(deriveOnboardingMilestone({ ...start, health: nodeOnly, runtime: 'bun' })).toBe(1)
  })

  it('only asks for system settings before a workspace or job and preserves existing journeys', () => {
    expect(needsSystemSettings(undefined)).toBe(false)
    expect(needsSystemSettings(state({ status: 'not_started' }))).toBe(true)
    expect(needsSystemSettings(state({ settingsReviewedAt: 'now' }))).toBe(false)
    expect(needsSystemSettings(state({ activeJobId: 'running' }))).toBe(false)
    expect(needsSystemSettings(state({ workspaceId: 'w' }))).toBe(false)
    expect(needsSystemSettings(state({ status: 'completed' }))).toBe(false)
  })
  it('auto-opens only unfinished, unpaused journeys', () => {
    expect(shouldAutoOpenOnboarding('not_started')).toBe(true)
    expect(shouldAutoOpenOnboarding('active')).toBe(true)
    expect(shouldAutoOpenOnboarding('paused')).toBe(false)
    expect(shouldAutoOpenOnboarding('completed')).toBe(false)
  })
  it('returns the earliest technical milestone and re-enters run locally after a restart', () => {
    expect(deriveOnboardingMilestone({ state: state(), health, process: undefined, workspaceValid: false, siteValid: false, componentValid: false })).toBe(2)
    expect(deriveOnboardingMilestone({ state: state({ workspaceId: 'w', siteId: 's', componentId: 'hero', previewConfirmedAt: 'now' }), health, process: undefined, workspaceValid: true, siteValid: true, componentValid: true })).toBe(4)
    expect(deriveOnboardingMilestone({ state: state({ workspaceId: 'w', siteId: 's' }), health, workspaceValid: true, siteValid: true, process, componentValid: false })).toBe(5)
  })

  it('keeps completed journeys completed when local state changes', () => {
    expect(deriveOnboardingMilestone({ state: state({ status: 'completed' }), health: undefined, process: undefined, workspaceValid: false, siteValid: false, componentValid: false })).toBe(6)
  })
})

describe('safe builder handoff', () => {
  it('accepts only running loopback HTTP origins', () => {
    expect(validatedDevURL(process)).toBe('http://127.0.0.1:3000')
    expect(builderURL(process)).toBe('http://127.0.0.1:3000/login')
    expect(builderURL({ ...process, urls: ['https://remote.invalid/'] })).toBe('')
    expect(validatedDevURL({ ...process, urls: ['http://[::1]:3010/a?query#test'] })).toBe('http://[::1]:3010')
    expect(validatedDevURL({ ...process, urls: [] })).toBe('')
    expect(validatedDevURL({ ...process, taskId: 'script:preview' })).toBe('')
    expect(validatedDevURL({ ...process, urls: ['http://user:pass@localhost:3000'] })).toBe('')
    expect(validatedDevURL({ ...process, urls: ['https://example.com'] })).toBe('')
    expect(validatedDevURL({ ...process, status: 'stopped' })).toBe('')
  })
})
