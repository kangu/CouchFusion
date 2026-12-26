<script setup lang="ts">
import { computed } from 'vue'
import type { ProcessSnapshot, Task } from '../../types/api'
const props = defineProps<{
  tasks: Task[]
  busyTask?: string
  activeProcess?: ProcessSnapshot | undefined
  processes?: Record<string, ProcessSnapshot>
  awaitingHomepage?: boolean
  splitBuilds?: boolean | undefined
}>()
const emit = defineEmits<{ run: [taskId: string]; start: [taskId: string]; select: [taskId: string] }>()
const targets: Record<string, string> = {
  'script:build:public': 'Visitor site · .output/dist',
  'script:build:admin': 'Private admin · .output_admin/dist',
  'script:preview:public': 'Preview the visitor site locally',
  'script:preview:admin': 'Preview the private admin locally',
}
// The starter keeps build and preview as aliases for the public commands.
const visibleTasks = computed(() => props.splitBuilds
  ? props.tasks.filter(task => task.id !== 'script:build' && task.id !== 'script:preview')
  : props.tasks)
function processLabel(task: Task) {
  if (props.awaitingHomepage && (targets[task.id] || ['script:dev', 'script:build', 'script:preview', 'script:generate'].includes(task.id))) return 'Setup pending'
  if (task.kind === 'build' && props.busyTask === task.id) return 'Building…'
  if (!task.longRunning || task.id !== props.activeProcess?.taskId) return ''
  if (props.activeProcess.status === 'running') return 'Running'
  return props.activeProcess.status === 'stopping' ? 'Stopping…' : ''
}
function execute(task: Task) {
  if (canSelect(task)) emit('select', task.id)
  else if (task.longRunning) emit('start', task.id)
  else emit('run', task.id)
}
function canSelect(task: Task) {
  const process = props.processes?.[task.id]
  return task.longRunning && process && process.id !== props.activeProcess?.id &&
    (process.status === 'running' || process.status === 'stopping')
}
</script>

<template>
  <div class="task-list">
    <article v-for="task in visibleTasks" :key="task.id" class="task-row" :aria-busy="busyTask === task.id">
      <div>
        <strong>{{ task.name || task.id }}</strong>
        <small v-if="splitBuilds && targets[task.id]" class="target">{{ targets[task.id] }}</small>
        <small v-else>{{ task.longRunning ? 'Managed process' : 'Finite job' }} · {{ task.kind }}</small>
      </div>
      <button class="compact-button" type="button" :data-task="task.id"
        :disabled="busyTask === task.id || Boolean(processLabel(task))" @click="execute(task)">
        {{ processLabel(task) || (canSelect(task) ? 'View' : task.longRunning ? 'Start' : 'Run') }}
      </button>
    </article>
  </div>
</template>

<style scoped>
.task-list {
  border-top: 1px solid var(--line-paper);
}

.task-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: .75rem;
  padding: .55rem 0;
  border-bottom: 1px solid var(--line-paper);
}

.task-row > div {
  display: grid;
  min-width: 0;
  gap: .18rem;
}

.task-row strong {
  overflow: hidden;
  font: 700 .75rem/1.2 var(--mono);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-row small {
  color: #67716c;
  font: .56rem/1.2 var(--mono);
  letter-spacing: .02em;
}
.task-row .target { font-size: .72rem; line-height: 1.4; overflow-wrap: anywhere; }

.task-row .compact-button {
  min-height: 2.25rem;
  padding: .55rem .75rem;
}
</style>
