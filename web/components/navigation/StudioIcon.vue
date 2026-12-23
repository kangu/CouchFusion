<script setup lang="ts">
import type { StudioSymbol } from '../../types/navigation'

withDefaults(defineProps<{ name: StudioSymbol; size?: number }>(), { size: 18 })
</script>

<template>
  <svg aria-hidden="true" :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor"
    stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
    <g v-if="name === 'search'"><circle cx="10.6" cy="10.6" r="6.9"/><path d="m15.7 15.7 5 5"/></g>
    <g v-else-if="name === 'panel'"><rect x="3" y="4.3" width="18" height="15.4" rx="3"/><path d="M9.3 4.5v15"/></g>
    <g v-else-if="name === 'plus'"><path d="M12 5v14M5 12h14"/></g>
    <g v-else-if="name === 'down'"><path d="m6.5 9.5 5.5 5.3 5.5-5.3"/></g>
    <g v-else-if="name === 'right'"><path d="m9.5 6.5 5.3 5.5-5.3 5.5"/></g>
    <g v-else-if="name === 'updown'"><path d="m7.5 9 4.5-4.5L16.5 9m-9 6 4.5 4.5 4.5-4.5"/></g>
    <g v-else-if="name === 'select'"><path d="m4.5 12.5 5 5 10-11"/></g>
    <g v-else-if="name === 'overview'"><rect x="3" y="3" width="7.2" height="10.3" rx="1.5"/><rect x="13.8" y="3" width="7.2" height="6.3" rx="1.5"/><rect x="13.8" y="12.8" width="7.2" height="8.2" rx="1.5"/><rect x="3" y="16.8" width="7.2" height="4.2" rx="1.5"/></g>
    <g v-else-if="name === 'sites'"><circle cx="12" cy="12" r="9.25"/><ellipse cx="12" cy="12" rx="4" ry="9.25"/><path d="M2.8 12h18.4"/></g>
    <g v-else-if="name === 'layers'"><path d="m12 2.4 9.7 5.2-9.7 5.2L2.3 7.6zM2.3 12l9.7 5.2 9.7-5.2M2.3 16.4l9.7 5.2 9.7-5.2" /></g>
    <g v-else-if="name === 'configuration'"><circle cx="8" cy="7" r="2.6"/><path d="M3 7h2.4m5.2 0H21M3 17h10.4m5.2 0H21"/><circle cx="16" cy="17" r="2.6"/></g>
    <g v-else-if="name === 'workspaces'"><rect x="3" y="3" width="7" height="7" rx="1.65"/><rect x="14" y="3" width="7" height="7" rx="1.65"/><rect x="14" y="14" width="7" height="7" rx="1.65"/><rect x="3" y="14" width="7" height="7" rx="1.65"/></g>
    <g v-else-if="name === 'folder'"><path d="M3 8V6.4A2.4 2.4 0 0 1 5.4 4h3.4c1.7 0 1.8 2.75 4 2.75h5.8a2.4 2.4 0 0 1 2.4 2.4V17a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 17Z"/><path d="M3.3 9.5h17.3"/></g>
    <g v-else-if="name === 'activity'"><path d="M2 12.1h4.5l3.25-9 4.6 17.8 3.2-8.8H22"/></g>
    <g v-else-if="name === 'system'"><rect x="5" y="5" width="14" height="14" rx="3"/><rect x="9.15" y="9.15" width="5.7" height="5.7" rx="1"/><path d="M9 2v3m6-3v3m4 4h3m-3 6h3M9 19v3m6-3v3M2 9h3m-3 6h3"/></g>
    <g v-else-if="name === 'getting'"><path d="M12 6.2C9.2 4.5 6 4.1 2.4 4.6v13.8c3.5-.55 6.8-.1 9.6 1.4 2.8-1.5 6.1-1.95 9.6-1.4V4.6c-3.6-.5-6.8-.1-9.6 1.6v13.2"/></g>
    <g v-else-if="name === 'local'"><rect x="2.6" y="3.6" width="18.8" height="13.4" rx="2.8"/><path d="M12 17v3.6M7.5 20.6h9M7 8.3l2.2 2.1-2.2 2.1m5.3 0H16"/></g>
    <g v-else-if="name === 'terminal'"><path d="m5 6.5 5.6 5.5L5 17.5m8-1h6.2" stroke-width="2.2"/></g>
    <g v-else-if="name === 'settings'"><circle cx="12" cy="12" r="3.3"/><path d="M9.35 3.8 10.1 2h3.8l.75 1.8 1.95.88 1.98-.61 2.1 2.92-1.21 1.73.31 2.1L22 12l-.65 3.52-2.21.39-1.32 1.68.22 2.11-3.2 1.64-1.57-1.51h-2.54l-1.57 1.51-3.2-1.64.22-2.11-1.32-1.68-2.21-.39L2 12l2.22-1.18.31-2.1-1.21-1.73 2.1-2.92 1.98.61Z"/></g>
    <g v-else-if="name === 'sun'"><circle cx="12" cy="12" r="4.3"/><path d="M12 1.8v2.5M12 19.7v2.5M1.8 12h2.5m15.4 0h2.5M4.8 4.8l1.8 1.8m10.8 10.8 1.8 1.8m0-14.4-1.8 1.8M6.6 17.4l-1.8 1.8"/></g>
    <g v-else-if="name === 'moon'"><path d="M20.9 14.2a9.3 9.3 0 0 1-11.1-11A9.2 9.2 0 1 0 20.9 14.2Z"/></g>
    <g v-else-if="name === 'close'"><path d="m6 6 12 12M6 18 18 6"/></g>
  </svg>
</template>
