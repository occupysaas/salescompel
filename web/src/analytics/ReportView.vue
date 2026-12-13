<script setup lang="ts">
import RequestError from '../app/RequestError.vue';
import { onBeforeUnmount, reactive, watch, computed } from 'vue';
import { t, language, languages } from '../i18n';
import ReportTable from './ReportTable.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { ReportState } from './state.ts';
const props = defineProps<{ id: string }>();
const state = reactive(new ReportState());
const locale = computed(() => languages.find(l => l.code === language.value)?.bcp47 ?? 'en-US');
watch(() => props.id, id => { void state.load(id); }, { immediate: true });
onBeforeUnmount(() => state.cancel());
</script>
<template>
  <section :aria-busy="state.loading">
    <div class="p-title">
      <h1 tabindex="-1"><bdi>{{ state.report?.label ?? t('analytics.report') }}</bdi></h1>
      <RouterLink v-if="state.report?.canEdit" :to="`/analytics/reports/${encodeURIComponent(id)}/edit`">{{ t('analytics.edit') }}</RouterLink>
      <button :disabled="state.loading" @click="state.load(id)">{{ t('analytics.run') }}</button>
    </div>
    <LoadingSpinner v-if="state.loading" />
    <p v-if="state.error" role="alert"><RequestError :code="state.error" /><button @click="state.load(id)">{{ t('app.retry') }}</button></p>
    <ReportTable v-if="state.result" :key="id" :result="state.result" :measures="state.report?.definition.measures ?? []" :fields="state.fields" :locale="locale" :currency="state.currency" />
  </section>
</template>
