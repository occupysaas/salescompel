<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router';
import { t } from '../i18n';
const route = useRoute();
const router = useRouter();
function retry() {
  const target = route.query.return;
  void router.replace(typeof target === 'string' && target.startsWith('/') && !target.startsWith('//') && !target.startsWith('/unavailable') ? target : '/');
}
</script>
<template>
  <section class="p-panel">
    <h1 tabindex="-1">{{ t('app.serverUnavailable') }}</h1>
    <button @click="retry">{{ t('app.retry') }}</button>
  </section>
</template>
