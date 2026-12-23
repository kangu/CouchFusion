<script setup lang="ts">
defineProps<{ index: number }>()
</script>

<template>
  <svg aria-hidden="true" class="site-mark" :class="'site-mark--' + (index % 3)" viewBox="0 0 24 24" width="16" height="16" fill="currentColor">
    <path v-if="index % 3 === 0" d="M1 20 9.9 4h4.5L5.5 20Zm6.6 0 8.9-16h4.6l-9 16Zm7 0 4.9-8.7L24 20Z" />
    <g v-else-if="index % 3 === 1">
      <rect v-for="i in 11" :key="i" x="10.6" y=".7" width="2.8" height="10.9" rx="1" :transform="'rotate(' + i * 360 / 11 + ' 12 12)'" />
      <circle cx="12" cy="12" r="2" />
    </g>
    <path v-else d="m11.9 0.9 10 5.6-10 5.8L2 6.5ZM1.8 8.2l9.4 5.3v9.8l-9.4-5.5Zm20.4 0-9.3 5.3v9.8l9.3-5.5Z" />
  </svg>
</template>
