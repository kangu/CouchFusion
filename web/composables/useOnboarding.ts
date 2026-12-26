import { computed, readonly } from 'vue'
import type { OnboardingAction, OnboardingState, OnboardingStatus, ProcessSnapshot, SiteRuntime, SystemHealth } from '../types/api'

export function needsSystemSettings(state?: OnboardingState) {
  return Boolean(state && state.status !== 'completed' && !state.workspaceId && !state.activeJobId && !state.settingsReviewedAt)
}

export function shouldAutoOpenOnboarding(status?: OnboardingStatus) {
  return status === 'not_started' || status === 'active'
}

export interface MilestoneEvidence {
  runtime?: SiteRuntime
  state: OnboardingState | undefined
  health: SystemHealth | undefined
  workspaceValid: boolean
  siteValid: boolean
  process: ProcessSnapshot | undefined
  componentValid: boolean
  homepage?: string | undefined
  dependenciesInstalled?: boolean | undefined
}

export function deriveOnboardingMilestone(evidence: MilestoneEvidence) {
  if (evidence.state?.status === 'completed') return 6
  const health = evidence.health
  if (!health || !health.git.available || !health[evidence.runtime ?? 'bun'].available || !health.couchdb.available) return 1
  if (!evidence.state?.workspaceId || !evidence.workspaceValid) return 2
  if (!evidence.state.siteId || !evidence.siteValid) return 3
  if (evidence.homepage) {
    if (!evidence.dependenciesInstalled) return 4
    return evidence.homepage === 'pending' ? 5 : 6
  }
  if (!validatedDevURL(evidence.process)) return 4
  if (!evidence.state.componentId || !evidence.componentValid || !evidence.state.previewConfirmedAt) return 5
  return 6
}

export function validatedDevURL(process?: ProcessSnapshot) {
  return process?.taskId === 'script:dev' ? loopbackOrigin(process) : ''
}

/** Production previews have independent listeners and never count as a dev server. */
export function sitePreview(process?: ProcessSnapshot) {
  if (!process || !['script:preview', 'script:preview:public', 'script:preview:admin'].includes(process.taskId)) return
  const origin = loopbackOrigin(process, true)
  if (!origin) return
  const admin = process.taskId === 'script:preview:admin'
  return {
    origin, label: admin ? 'Private admin preview' : 'Public preview',
    builderURL: admin ? new URL('/login', origin).href : '',
  }
}

function loopbackOrigin(process: ProcessSnapshot, rootOnly = false) {
  if (process.status !== 'running') return ''
  for (const candidate of process.urls) {
    try {
      const url = new URL(candidate)
      if (url.username || url.password) continue
      if (rootOnly && (url.pathname !== '/' || url.search || url.hash)) continue
      if ((url.protocol === 'http:' || url.protocol === 'https:') && isLoopbackHost(url.hostname)) return url.origin
    } catch { /* ignore advisory output that is not a URL */ }
  }
  return ''
}

export function builderURL(process?: ProcessSnapshot) {
  const origin = validatedDevURL(process)
  // The starter deliberately hides /builder when signed out. /login also
  // redirects an already authenticated editor to the Builder.
  return origin ? new URL('/login', origin).toString() : ''
}

function isLoopbackHost(hostname: string) {
  const normalized = hostname.replace(/^\[|\]$/g, '').toLowerCase()
  if (normalized === 'localhost' || normalized === '::1') return true
  const pieces = normalized.split('.').map(Number)
  return pieces.length === 4 && pieces.every(Number.isInteger) && pieces[0] === 127 && pieces.every(value => value >= 0 && value <= 255)
}

export function useOnboarding() {
  const api = useApi()
  const state = useState<OnboardingState | undefined>('onboarding-state', () => undefined)
  const loading = useState('onboarding-loading', () => false)
  const error = useState('onboarding-error', () => '')

  async function load(force = false) {
    if (state.value && !force) return state.value
    loading.value = true
    try {
      state.value = await api.get<OnboardingState>('/onboarding')
      error.value = ''
      return state.value
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'Could not load onboarding state.'
      throw cause
    } finally {
      loading.value = false
    }
  }

  async function dispatch(action: OnboardingAction) {
    loading.value = true
    try {
      state.value = await api.patch<OnboardingState>('/onboarding', action)
      error.value = ''
      return state.value
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'Could not update onboarding state.'
      throw cause
    } finally {
      loading.value = false
    }
  }

  return {
    state: readonly(state),
    loading: readonly(loading),
    error: readonly(error),
    autoOpen: computed(() => shouldAutoOpenOnboarding(state.value?.status)),
    load,
    dispatch,
  }
}
