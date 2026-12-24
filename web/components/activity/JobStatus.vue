<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { formatSecs } from '../../composables/useDevStartProgress'
import type { JobSnapshot } from '../../types/api'
import { jobSummary } from '../../utils/job'
import JobPassword from './JobPassword.vue'

const props = defineProps<{
  job: JobSnapshot
  workspaceName?: string | undefined
  localActions?: boolean
  reconnecting?: boolean
  cancelling?: boolean
  showDetails?: boolean
}>()
const emit = defineEmits<{ cancel: [jobId: string] }>()
const summary = computed(() => jobSummary(props.job, props.workspaceName))
const siteInstall = computed(() => props.job.type === 'task.run' && props.job.taskId === 'install')
const installing = computed(() => (siteInstall.value || props.job.type.startsWith('dependency.install.')) && props.job.status === 'running'
  && !props.reconnecting && !props.cancelling)
const now = ref(Date.now())
watch(installing, (active, _, onCleanup) => {
  if (!active) return
  now.value = Date.now()
  const timer = setInterval(() => { now.value = Date.now() }, 1000)
  onCleanup(() => clearInterval(timer))
}, { immediate: true })
const stage = computed(() => {
  if (siteInstall.value) return props.job.events.find(event => event.code === 'site.install')
  const last = props.job.events.at(-1)
  return last && !last.code.startsWith('job.') ? last : undefined
})
const stageLabel = computed(() => stage.value?.text || (siteInstall.value ? 'Installing site dependencies' : 'Preparing the installer'))
function secondsSince(timestamp: string) {
  const start = Date.parse(timestamp)
  return Number.isFinite(start) ? Math.max(0, Math.floor((now.value - start) / 1000)) : 0
}
const elapsed = computed(() => secondsSince(props.job.startedAt || props.job.createdAt))
const quiet = computed(() => secondsSince(props.job.events.at(-1)?.time || props.job.startedAt || props.job.createdAt))
</script>

<template>
  <article class="activity-card">
    <div class="job-outcome">
      <div class="job-heading">
        <h3>{{ summary.title }}</h3>
        <span class="job-status" :class="`job-status--${job.status}`" role="status">
          {{ reconnecting ? 'Reconnecting' : cancelling ? 'Stopping' : summary.status }}
        </span>
        <span v-if="installing" role="timer" class="job-elapsed">{{ formatSecs(elapsed) }} elapsed</span>
      </div>
      <div v-if="installing" class="install-progress">
        <div role="status">
          <strong>{{ stageLabel }}</strong>
          <span v-if="stage?.percent != null">{{ stage.percent }}%</span>
        </div>
        <progress :aria-label="stageLabel" max="100" :value="stage?.percent" />
      </div>
      <p v-if="summary.target" class="job-target">{{ summary.target }}</p>
      <p v-if="showDetails && job.status === 'failed' && job.error" role="alert" class="notice notice--error">{{ job.error.message }}</p>
      <p v-if="installing && quiet >= 30">No new output for {{ formatSecs(quiet) }}. Package commands can take several minutes.</p>
      <p v-else>{{ reconnecting ? 'Checking the same job. You don’t need to submit again.' : summary.guidance }}</p>
      <small v-if="showDetails">Job {{ job.id }}</small>
    </div>
    <button v-if="localActions && summary.running" class="compact-button compact-button--danger" type="button"
      :disabled="cancelling || reconnecting || job.status === 'stopping'" @click="emit('cancel', job.id)">Cancel job</button>
    <NuxtLink v-else-if="(showDetails || summary.editorPending) && summary.link" class="compact-button" :to="summary.link.to">{{ summary.link.label }}</NuxtLink>
  </article>
  <JobPassword v-if="localActions && job.type === 'dependency.install.couchdb' && job.status === 'succeeded'"
    :key="job.id" :job-id="job.id" />
</template>

<style scoped>
.activity-card { flex-wrap: wrap; margin-block: .75rem; overflow-wrap: anywhere; }
.job-outcome { flex: 1 1 16rem; min-width: 0; }
.job-heading { display: flex; flex-wrap: wrap; align-items: baseline; gap: .45rem .8rem; }
.job-heading h3 { font-size: 1.1rem; text-transform: none; line-height: 1.3; }
.job-status { color: #565f5b; font-size: .9rem; font-weight: 650; }
.job-status--succeeded { color: #12645c; }
.job-status--failed { color: #983a2b; }
.job-elapsed, .install-progress span { font-variant-numeric: tabular-nums; white-space: nowrap; }
.job-elapsed { font-size: .86rem; }
.install-progress { margin: .75rem 0 .45rem; }
.install-progress div { display: flex; justify-content: space-between; gap: .75rem; align-items: baseline; font-size: .95rem; }
.install-progress progress { display: block; width: 100%; height: .55rem; margin-top: .35rem; accent-color: var(--cyan-deep); }
@media (prefers-reduced-motion: reduce) { .install-progress progress:indeterminate { visibility: hidden; } }
.job-outcome p { margin: .35rem 0; font-size: .94rem; line-height: 1.45; }
.job-target { font-weight: 600; }
.job-outcome small { font-size: .75rem; }
.activity-card .compact-button { display: inline-flex; align-items: center; justify-content: center; font: 600 .94rem/1.3 var(--body); text-transform: none; text-decoration: none; letter-spacing: normal; border-radius: .35rem; }
.activity-card .compact-button--danger { color: #9d3828; border-color: currentColor; }
</style>
