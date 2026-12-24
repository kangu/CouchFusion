import { describe, expect, it } from 'vitest'
import { activityColumns, activityReadout, sessionActivity, siteStatus, type ActivityWindow } from '../utils/navigation'
import type { JobSnapshot, ProcessSnapshot } from '../types/api'

describe('sidebar activity', () => {
  it('only treats a running process as a live dev server', () => {
    const jobs: JobSnapshot[] = [{ id: 'one', workspaceId: 'ws', type: 'task.run', siteId: 'a', taskId: 'script:dev', status: 'running', createdAt: '', events: [] }]
    expect(siteStatus(sessionActivity('ws', jobs, [], Date.now()), 'a').label).toBe('Idle')
  })

  it('uses the same latest events for both ranges without inventing half-interval counts', () => {
    const buckets = Array.from({ length: 48 }, (_, index) => index)
    expect(activityColumns(buckets, 60)).toEqual(Array.from({ length: 24 }, (_, i) => i * 4 + 1))
    expect(activityColumns(buckets, 30)).toEqual(buckets.slice(-24))
    expect(activityColumns(buckets, 60).slice(-12).reduce((a,b) => a+b)).toBe(activityColumns(buckets, 30).reduce((a,b) => a+b))
    expect(activityReadout(60, 23)).toBe('2m 30s ago – now')
    expect(activityReadout(30, 0)).toBe('30m – 28m 45s ago')
  })

  it('scopes session fallback events and excludes malformed, old and future timestamps', () => {
    const now = Date.parse('2026-12-23T12:00:00Z')
    const events = [0, 75000, 3600000, -1].map(age => ({ time: new Date(now-age).toISOString() }))
    const jobs = [{ workspaceId: 'ws', events: [...events, { time: 'invalid' }] }, { workspaceId: 'another', events }] as JobSnapshot[]
    const processes = [
      { workspaceId: 'ws', siteId: 'a', status: 'running', taskId: 'script:dev', urls: ['http://localhost:3410'], events },
      { workspaceId: 'ws', siteId: 'b', status: 'stopped', taskId: 'script:dev', urls: [], events: [] },
      { workspaceId: 'other', siteId: 'a', status: 'running', taskId: 'script:dev', urls: ['http://localhost:1001'], events },
    ] as ProcessSnapshot[]
    const result = sessionActivity('ws', jobs, processes, now)
    expect(result.buckets.slice(-2)).toEqual([2, 2])
    expect(result.buckets.reduce((a,b) => a+b)).toBe(4)
    expect(result.running).toEqual({ a: 3410 })
    expect(sessionActivity(undefined, jobs, processes, now).buckets[47]).toBe(4)
    expect(sessionActivity(undefined, jobs, processes, now).running).toEqual({})
  })

  it('keeps a running site without a detected port distinct from an idle or unknown site', () => {
    const activity: ActivityWindow = { running: { a: 0, b: 3200 }, buckets: [] }
    expect(siteStatus(activity, 'a')).toEqual({ label: 'Running', port: 0 })
    expect(siteStatus(activity, 'b')).toEqual({ label: 'Running', port: 3200 })
    expect(siteStatus(activity, 'constructor')).toEqual({ label: 'Idle' })
    expect(siteStatus(undefined, 'a')).toEqual({ label: 'Unknown' })
  })
})
