import type { JobSnapshot, ProcessSnapshot } from '../types/api'
import { validatedDevURL } from '../composables/useOnboarding'

export interface ActivityWindow {
  buckets: number[]
  running: Record<string, number>
}

export type ActivityRange = 30 | 60

// The launcher returns the last hour as 48 equal intervals, oldest first.
export function activityColumns(buckets: number[], range: ActivityRange) {
  if (range === 30) return buckets.slice(-24)
  return Array.from({ length: 24 }, (_, i) => (buckets[i * 2] ?? 0) + (buckets[i * 2 + 1] ?? 0))
}

export function activityReadout(range: ActivityRange, index: number) {
  const format = (seconds: number) => {
    const m = Math.floor(seconds / 60)
    const s = seconds % 60
    return [m && `${m}m`, s && `${s}s`].filter(Boolean).join(' ')
  }
  const step = range * 60 / 24
  const end = (23 - index) * step
  return format(end + step) + (end ? ` – ${format(end)} ago` : ' ago – now')
}

// Older launchers have no summary endpoint. Use only snapshots observed in
// this tab, without persisting command output, preferences or event history.
export function sessionActivity(id: string | undefined, jobs: JobSnapshot[], processes: ProcessSnapshot[], now: number): ActivityWindow {
  const buckets = Array<number>(48).fill(0)
  const running: Record<string, number> = Object.create(null)
  for (const item of [...jobs, ...processes]) {
    if (id && item.workspaceId !== id) continue
    for (const event of item.events ?? []) {
      const age = now - Date.parse(event.time)
      if (age >= 0 && age < 3_600_000) {
        const index = 47 - Math.floor(age / 75_000)
        buckets[index] = (buckets[index] ?? 0) + 1
      }
    }
    if (!id || !('taskId' in item) || item.status !== 'running' || item.taskId !== 'script:dev') continue
    const origin = validatedDevURL(item)
    running[item.siteId] = origin ? Number(new URL(origin).port) : 0
  }
  return { buckets, running }
}

export function siteStatus(window: ActivityWindow | undefined, siteId: string) {
  if (!window) return { label: 'Unknown' } as const
  if (!Object.hasOwn(window.running, siteId)) return { label: 'Idle' } as const
  return { label: 'Running', port: window.running[siteId] ?? 0 } as const
}
