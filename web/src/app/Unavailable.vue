<script setup lang="ts">
import { computed } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { t } from '../i18n';
import { limitMessage } from '../records/errors.ts';
const route = useRoute();
const router = useRouter();
const limit = computed(() => typeof route.query.limit === 'string' ? limitMessage(route.query.limit) : undefined);
function retry() {
  const target = route.query.return;
  void router.replace(typeof target === 'string' && target.startsWith('/') && !target.startsWith('//') && !target.startsWith('/unavailable') ? target : '/');
}
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('app.serverUnavailable') }}</h1>
    <p v-if="limit" role="status">{{ t(limit.key, limit.values) }}</p>
    <button @click="retry">{{ t('app.retry') }}</button>
  </section>
</template>
