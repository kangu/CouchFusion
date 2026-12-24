<script setup lang="ts">
import { computed } from 'vue'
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
</script>

<template>
  <article class="activity-card">
    <div class="job-outcome">
      <div class="job-heading">
        <h3>{{ summary.title }}</h3>
        <span class="job-status" :class="`job-status--${job.status}`" role="status">
          {{ reconnecting ? 'Reconnecting' : cancelling ? 'Stopping' : summary.status }}
        </span>
      </div>
      <p v-if="summary.target" class="job-target">{{ summary.target }}</p>
      <p v-if="showDetails && job.status === 'failed' && job.error" role="alert" class="notice notice--error">{{ job.error.message }}</p>
      <p>{{ reconnecting ? 'Checking the same job. You don’t need to submit again.' : summary.guidance }}</p>
      <small v-if="showDetails">Job {{ job.id }}</small>
    </div>
    <button v-if="localActions && summary.running" class="compact-button compact-button--danger" type="button"
      :disabled="cancelling || reconnecting || job.status === 'stopping'" @click="emit('cancel', job.id)">Cancel job</button>
    <NuxtLink v-else-if="showDetails && summary.link" class="compact-button" :to="summary.link.to">{{ summary.link.label }}</NuxtLink>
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
.job-outcome p { margin: .35rem 0; font-size: .94rem; line-height: 1.45; }
.job-target { font-weight: 600; }
.job-outcome small { font-size: .75rem; }
.activity-card .compact-button { display: inline-flex; align-items: center; justify-content: center; font: 600 .94rem/1.3 var(--body); text-transform: none; text-decoration: none; letter-spacing: normal; border-radius: .35rem; }
.activity-card .compact-button--danger { color: #9d3828; border-color: currentColor; }
</style>
