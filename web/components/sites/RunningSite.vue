<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ origin: string; builderUrl?: string; label?: string | undefined }>()
const homepage = computed(() => new URL('/', props.origin))

function openSite() {
  window.open(homepage.value.href, '_blank', 'popup,noopener,noreferrer')
}
</script>

<template>
  <div class="running-site">
    <div role="status">
      <strong>{{ label || 'Site running' }}</strong>
      <code>{{ homepage.host }}</code>
    </div>
    <div class="running-actions">
      <a :href="homepage.href" target="_blank" rel="noopener noreferrer"
        title="Open the homepage in a new window" @click.exact.prevent="openSite">
        Open site
        <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <path d="M9 2h5v5M14 2 7 9M6 3H3a1 1 0 0 0-1 1v9a1 1 0 0 0 1 1h9a1 1 0 0 0 1-1v-3" />
        </svg>
      </a>
      <a v-if="builderUrl" :href="builderUrl" class="builder-link" target="_blank" rel="noopener noreferrer"
        title="Sign in with your editor account in a new tab">Open Content Builder</a>
    </div>
  </div>
</template>

<style scoped>
.running-site {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: .875rem;
  margin-bottom: 1.25rem;
  padding: 1rem;
  background: #edf5f1;
  border-left: 3px solid #116d69;
  font: 500 1rem/1.35 var(--studio-ui);
  color: #173c36;
}
.running-site code {
  display: block;
  margin-top: .2rem;
  font: .8125rem/1.4 var(--studio-type);
  overflow-wrap: anywhere;
}
.running-actions { display: flex; flex-wrap: wrap; gap: .6rem; max-width: 100%; }
.running-site a {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: .5rem;
  min-height: 2.85rem;
  padding: .65rem 1rem;
  border-radius: .35rem;
  background: #0e605a;
  color: white;
  font-size: .9375rem;
  font-weight: 650;
  text-decoration: none;
  overflow-wrap: normal;
  text-align: center;
  flex: 1 0 auto;
  max-width: 100%;
}
.running-site .builder-link { background: transparent; color: #0a514c; border: 1px solid #0e605a; }
.running-site .builder-link:hover { background: #d7eae2; }
.running-site a:hover { background: #07433f; }
.running-site a:active { background: #052f2c; }
.running-site a:focus-visible { outline: 2px solid #116d69; outline-offset: 3px; }
</style>
