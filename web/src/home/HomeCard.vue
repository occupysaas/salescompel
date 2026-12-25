<script setup lang="ts">
// One card of a home page. It loads and fails alone, and is absent when the person can't read what it needs.
import { t } from '../i18n';
import ErrorText from '../app/ErrorText.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import type { CardResult } from './home-api.ts';
defineProps<{ title: string; to?: string; result?: CardResult }>();
defineEmits<{ retry: [] }>();
</script>
<template>
  <section v-if="result?.state !== 'hidden'" class="p-panel home-card" :aria-label="title" :aria-busy="!result">
    <h2><RouterLink v-if="to" :to="to">{{ title }}</RouterLink><template v-else>{{ title }}</template></h2>
    <LoadingSpinner v-if="!result" />
    <p v-else-if="result.state === 'error'" class="p-error" role="alert"><ErrorText :code="result.code" /> <button type="button" @click="$emit('retry')">{{ t('app.retry') }}</button></p>
    <slot v-else />
  </section>
</template>
<style scoped>
.home-card { margin: 0; padding: 20px; min-block-size: 8rem; box-sizing: border-box; }
h2 { margin: 0 0 1rem; font-size: 1rem; }
</style>
