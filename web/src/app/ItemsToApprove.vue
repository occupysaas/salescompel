<script setup lang="ts">
import ErrorText from './ErrorText.vue';
import { ref, onMounted, watch } from 'vue';
import { t, i18n } from '../i18n';
import LoadingSpinner from './LoadingSpinner.vue';
import { loadItemsToApprove, type ApprovalItem } from '../records/approval-state.ts';
import { errorCode } from '../records/record-data.ts';
const props = defineProps<{ load?: () => Promise<ApprovalItem[]>; /** Loads again whenever this changes, keeping the list until then. */ reloads?: number }>();
const items = ref<ApprovalItem[]>([]), loading = ref(false), error = ref('');
const locale = () => String(i18n.global.locale.value).replace('_', '-');
const date = (v: string) => { const d = new Date(v); return v && !Number.isNaN(d.getTime()) ? new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'short' }).format(d) : ''; };
let version = 0;
async function open() {
  const current = ++version;
  loading.value = true; error.value = '';
  try { const found = await (props.load ?? loadItemsToApprove)(); if (current === version) items.value = found; }
  catch (e) { if (current === version) { items.value = []; error.value = errorCode(e); } }
  finally { if (current === version) loading.value = false; }
}
onMounted(open);
watch(() => props.reloads, open);
</script>
<template>
  <section class="p-panel" data-panel="items-to-approve">
    <h2>{{ t('approval.itemsHeading') }}</h2>
    <div :aria-busy="loading">
      <p v-if="error" class="p-error" role="alert"><ErrorText :code="error" /> <button :disabled="loading" @click="open">{{ t('app.retry') }}</button></p>
      <LoadingSpinner v-if="loading && !items.length" />
      <div v-else-if="items.length" class="p-table-wrap"><table>
        <caption>{{ t('approval.itemsHeading') }}</caption>
        <thead><tr><th scope="col">{{ t('approval.record') }}</th><th scope="col">{{ t('approval.submitter') }}</th><th scope="col">{{ t('approval.date') }}</th></tr></thead>
        <tbody><tr v-for="item in items" :key="item.id">
          <td><RouterLink v-if="item.object" :to="`/r/${encodeURIComponent(item.object)}/${item.target}`"><bdi>{{ item.name }}</bdi></RouterLink><bdi v-else>{{ item.name }}</bdi></td>
          <td><bdi>{{ item.submitter }}</bdi></td><td>{{ date(item.date) }}</td>
        </tr></tbody>
      </table></div>
      <p v-else-if="!error" role="status">{{ t('approval.itemsEmpty') }}</p>
    </div>
  </section>
</template>
