<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue';
import { t } from '../i18n';
import { errorCode } from '../records/errors.ts';
import ErrorText from '../app/ErrorText.vue';
import LoadingSpinner from '../app/LoadingSpinner.vue';
import { screenFlowsApi, type LookupRecord } from './screen-flows-api.ts';
defineOptions({ inheritAttrs: false });
const props = defineProps<{ runId: string; field: string; initialLabel: string; modelValue: string; disabled: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [answer: string | null] }>();
const control = ref<HTMLInputElement>();
const text = ref(props.initialLabel || props.modelValue), records = ref<LookupRecord[]>([]);
const loading = ref(false), searched = ref(false), error = ref('');
let pending: AbortController | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
function cancel() {
  clearTimeout(timer);
  pending?.abort();
  loading.value = false;
  error.value = ''; searched.value = false; records.value = [];
}
onBeforeUnmount(cancel);
async function search() {
  cancel();
  if (!text.value.trim()) return;
  const request = new AbortController();
  pending = request;
  loading.value = true;
  try {
    const rows = await screenFlowsApi.lookup(props.runId, props.field, text.value, request.signal);
    if (!request.signal.aborted) { records.value = rows; searched.value = true; }
  } catch (e) { if (!request.signal.aborted) error.value = errorCode(e); }
  finally { if (!request.signal.aborted) loading.value = false; }
}
function input(e: Event) {
  text.value = (e.target as HTMLInputElement).value;
  cancel();
  const answer = text.value.trim() ? text.value : null;
  emit('update:modelValue', answer);
  if (answer !== null) timer = setTimeout(search, 250);
}
function choose(row: LookupRecord) {
  cancel();
  text.value = row.name;
  emit('update:modelValue', row.id);
  control.value?.focus();
}
</script>
<template>
  <input ref="control" v-bind="$attrs" :value="text" type="search" :disabled="disabled" autocomplete="off" @input="input" />
  <div :aria-busy="loading">
    <LoadingSpinner v-if="loading" inline />
    <p v-if="error" role="alert"><ErrorText :code="error" /> <button type="button" :disabled="disabled" @click="search">{{ t('app.retry') }}</button></p>
    <p v-else-if="searched && !records.length" role="status">{{ t('search.empty') }}</p>
    <ul v-if="records.length">
      <li v-for="row in records" :key="row.id"><button type="button" :disabled="disabled" @click="choose(row)"><bdi>{{ row.name }}</bdi></button></li>
    </ul>
  </div>
</template>
