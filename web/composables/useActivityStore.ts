import type { JobSnapshot, ProcessSnapshot } from '../types/api'
import { runningJob } from '../utils/job'

export function useActivityStore() {
  const jobs = useState<JobSnapshot[]>('activity-jobs', () => [])
  const processes = useState<ProcessSnapshot[]>('activity-processes', () => [])

  function trackJob(job: JobSnapshot) {
    const previous = jobs.value.find(item => item.id === job.id)
    if (previous && !runningJob(previous) && runningJob(job)) return
    jobs.value = upsert(jobs.value, job)
  }

  function trackProcess(process: ProcessSnapshot) {
    processes.value = upsert(processes.value, process)
  }

  return { jobs, processes, trackJob, trackProcess }
}

function upsert<T extends { id: string }>(items: T[], item: T) {
  if (!items.some(candidate => candidate.id === item.id)) return [item, ...items]
  return items.map(candidate => candidate.id === item.id ? item : candidate)
}
